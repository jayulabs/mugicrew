//go:build !linux

package reap

import "testing"

func reap(testing.TB, string) {}
