package bddirect

import "testing"

func TestQuoteIDsEscapesQuotesAndBackslashes(t *testing.T) {
	if got, want := quoteIDs([]string{"mc-a", `x'y`, `p\q`}), `'mc-a','x''y','p\\q'`; got != want {
		t.Fatalf("quoteIDs = %s, want %s", got, want)
	}
}
