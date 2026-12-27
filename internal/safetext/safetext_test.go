package safetext

import "testing"

func TestCell(t *testing.T) {
	for in, want := range map[string]string{"": "", "S01": "S01", "=1+1": "'=1+1", "@sum": "'@sum", "-host": "'-host", "\t=1": "'\t=1"} {
		if got := Cell(in); got != want {
			t.Errorf("%q gives %q, want %q", in, got, want)
		}
	}
}

func TestTerminal(t *testing.T) {
	if got := Terminal("a\x1b]0;x\x07b\n\tc"); got != "a\ufffd]0;x\ufffdb\n c" {
		t.Errorf("got %q", got)
	}
}
