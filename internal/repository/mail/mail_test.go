package mail

import "testing"

func TestAddress(t *testing.T) {
	if got := Address("wanted <a@example.com>"); got != "a@example.com" {
		t.Errorf("got %q", got)
	}
	if got := Address("a@example.com"); got != "a@example.com" {
		t.Errorf("got %q", got)
	}
}
