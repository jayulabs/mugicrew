//go:build linux

package tui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// instrMaxPasses bounds the re-listing of /proc/self/task at open.
const instrMaxPasses = 20

type instrFD struct {
	fd, tid int
	atom    bool
}

// instrAttr is the counter attr both the real counters and the probe open: an
// instructions counter on pmu, with the given bits.
func instrAttr(pmu uint64, bits uint64) *unix.PerfEventAttr {
	return &unix.PerfEventAttr{
		Type:        unix.PERF_TYPE_HARDWARE,
		Size:        uint32(unsafe.Sizeof(unix.PerfEventAttr{})),
		Config:      pmu<<32 | unix.PERF_COUNT_HW_INSTRUCTIONS,
		Read_format: unix.PERF_FORMAT_TOTAL_TIME_ENABLED | unix.PERF_FORMAT_TOTAL_TIME_RUNNING,
		Bits:        bits,
	}
}

// instrCounters holds an instructions counter per PMU per thread.
type instrCounters struct{ fds []instrFD }

// perfOpenInstr opens one inherited user-space instructions counter on tid.
func perfOpenInstr(tid int, atom bool) (int, error) {
	pmu := uint64(pmuCore)
	if atom {
		pmu = pmuAtom
	}
	attr := instrAttr(pmu, unix.PerfBitInherit|unix.PerfBitExcludeKernel|unix.PerfBitExcludeHv|1<<35) // 35: inherit_thread
	return unix.PerfEventOpen(attr, tid, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)
}

// openInstrCounters opens, on every thread of this process, user-space
// instruction counters for both PMUs, inherited by threads cloned later and not
// by child processes (inherit_thread). It re-lists /proc/self/task until a pass
// adds no tid, up to instrMaxPasses. On error nothing stays open.
func openInstrCounters() (*instrCounters, error) {
	return openInstrCountersFrom(selfTids, func(tid int, atom bool) (int, error) { return perfOpenInstr(tid, atom) })
}

// openInstrCountersFrom is openInstrCounters over an injectable thread lister
// and opener. A listing that fails, or a set that ends with no counter open, is
// an error: an unreadable ruler must stand the guard down, not read as zero.
func openInstrCountersFrom(list func() ([]int, error), open func(tid int, atom bool) (int, error)) (*instrCounters, error) {
	c := &instrCounters{}
	seen := map[int]bool{}
	for pass := 0; pass < instrMaxPasses; pass++ {
		tids, err := list()
		if err != nil {
			c.Close()
			return nil, fmt.Errorf("list threads: %w", err)
		}
		added := false
		for _, tid := range tids {
			if seen[tid] {
				continue
			}
			seen[tid] = true
			added = true
			for _, atom := range []bool{false, true} {
				fd, err := open(tid, atom)
				if err != nil {
					if errors.Is(err, syscall.ESRCH) {
						continue // the thread exited between the listing and the open
					}
					c.Close()
					en, _ := err.(syscall.Errno)
					return nil, &instrError{Op: "open", PMU: pmuName(atom), Tid: tid, Errno: en}
				}
				c.fds = append(c.fds, instrFD{fd, tid, atom})
			}
		}
		if !added {
			break
		}
	}
	if len(c.fds) == 0 {
		return nil, errors.New("open counters: no thread of this process could be counted")
	}
	return c, nil
}

// Read sums each PMU's counters, unscaled: a per-PMU task counter runs only while
// the thread is on that PMU's CPUs. A short or failed read on any fd fails the
// whole reading.
func (c *instrCounters) Read() (instrReading, error) {
	var r instrReading
	buf := make([]byte, 24)
	for _, f := range c.fds {
		n, err := unix.Read(f.fd, buf)
		if err != nil || n != 24 {
			e := &instrError{Op: "read", PMU: pmuName(f.atom), Tid: f.tid, Short: err == nil}
			if err != nil {
				e.Errno, _ = err.(syscall.Errno)
			}
			return instrReading{}, e
		}
		v := binary.LittleEndian.Uint64(buf[0:8])
		if f.atom {
			r.Atom += v
		} else {
			r.Core += v
		}
	}
	return r, nil
}

// Close closes every counter.
func (c *instrCounters) Close() {
	for _, f := range c.fds {
		unix.Close(f.fd)
	}
	c.fds = nil
}

// probeFD opens a disabled, user-only instructions counter for pmu on the
// calling thread: pid 0, cpu -1, not inherited.
func probeFD(pmu uint64, atom bool) (int, error) {
	attr := instrAttr(pmu, unix.PerfBitDisabled|unix.PerfBitExcludeKernel|unix.PerfBitExcludeHv)
	fd, err := unix.PerfEventOpen(attr, 0, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)
	if err != nil {
		en, _ := err.(syscall.Errno)
		return -1, &instrError{Op: "probe open", PMU: pmuName(atom), Errno: en}
	}
	return fd, nil
}

// pmuSelfCheck proves, without /sys, that the pinned ids count on the CPUs they
// claim: on one locked thread it pins to each allowed CPU in turn, runs a fixed
// loop under a probe counter per id and hands the table to the verdict. The
// thread exits with its goroutine, so no affinity leaks, and every probe fd is
// closed before it returns. A mask excluding every CPU of one type fails it.
func pmuSelfCheck(coreID, atomID uint64) error {
	var err error
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // never unlocked: the thread dies with this goroutine
		var rows []pmuRow
		var openErr error
		rows, openErr = pmuProbe(coreID, atomID)
		err = pmuSelfCheckVerdict(rows, openErr)
	}()
	<-done
	return err
}

func pmuProbe(coreID, atomID uint64) ([]pmuRow, error) {
	var mask unix.CPUSet
	if err := unix.SchedGetaffinity(0, &mask); err != nil {
		return nil, fmt.Errorf("pmu self-check: get affinity: %w", err)
	}
	core, err := probeFD(coreID, false)
	if err != nil {
		return nil, err
	}
	defer unix.Close(core)
	atom, err := probeFD(atomID, true)
	if err != nil {
		return nil, err
	}
	defer unix.Close(atom)
	defer unix.SchedSetaffinity(0, &mask)
	var cpus []int
	for c := 0; c < len(mask)*64; c++ {
		if mask.IsSet(c) {
			cpus = append(cpus, c)
		}
	}
	sort.Ints(cpus)
	buf := make([]byte, 24)
	read := func(fd int) uint64 {
		if n, err := unix.Read(fd, buf); err != nil || n != 24 {
			return 0
		}
		return binary.LittleEndian.Uint64(buf[0:8])
	}
	var rows []pmuRow
	for _, c := range cpus {
		var one unix.CPUSet
		one.Set(c)
		if err := unix.SchedSetaffinity(0, &one); err != nil {
			return nil, fmt.Errorf("pmu self-check: cpu %d: pin: %w", c, err)
		}
		for _, fd := range []int{core, atom} {
			for _, op := range []uint{unix.PERF_EVENT_IOC_RESET, unix.PERF_EVENT_IOC_ENABLE} {
				if err := unix.IoctlSetInt(fd, op, 0); err != nil {
					return nil, fmt.Errorf("pmu self-check: cpu %d: counter ioctl: %w", c, err)
				}
			}
		}
		instrLoop(pmuProbeN)
		for _, fd := range []int{core, atom} {
			if err := unix.IoctlSetInt(fd, unix.PERF_EVENT_IOC_DISABLE, 0); err != nil {
				return nil, fmt.Errorf("pmu self-check: cpu %d: counter disable: %w", c, err)
			}
		}
		rows = append(rows, pmuRow{CPU: c, Core: read(core), Atom: read(atom)})
	}
	return rows, nil
}
