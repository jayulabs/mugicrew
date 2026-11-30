package bd

// SetBetweenHoldReads installs fn between HoldForeign's unlocked read and its land lock;
// it returns the restore.
func SetBetweenHoldReads(fn func()) (restore func()) {
	old := betweenHoldReads
	betweenHoldReads = fn
	return func() { betweenHoldReads = old }
}
