package updatecheck

import "testing"

// Review R27-6 (R29 2/4): "this computer gave its name an address" read as the computer's own name. The words name
// whose name it is (GitHub's) and who gave the address (the name server).
func TestErrTextBlocked_SaysWhoseName(t *testing.T) {
	want := "HOPS didn't contact GitHub, because the name server this computer uses gave GitHub's name an address HOPS " +
		"never connects to. Check that name server, then click Check now again"
	if ErrTextBlocked != want {
		t.Errorf("ErrTextBlocked = %q, want %q", ErrTextBlocked, want)
	}
}
