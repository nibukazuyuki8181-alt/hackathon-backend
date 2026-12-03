package usecase

import "testing"

func TestValidDraft(t *testing.T) {
	for in, want := range map[string]bool{`{"name":"a"}`: true, ` {} `: true, `[]`: false, `"x"`: false, `{`: false, ``: false} {
		if got := validDraft([]byte(in)); got != want {
			t.Errorf("validDraft(%q) = %v", in, got)
		}
	}
}
