package domain

import "testing"

func TestNormalizeAgentName(t *testing.T) {
	for _, ok := range []string{"ソラ", " ポチ ", "Robo-1", "あいうえおかきくけこさし"} {
		if _, err := NormalizeAgentName(ok); err != nil {
			t.Errorf("%q should be ok: %v", ok, err)
		}
	}
	for _, ng := range []string{"", "   ", "あいうえおかきくけこさしす", "a\nb", "http://x", "www.x.jp"} {
		if _, err := NormalizeAgentName(ng); err == nil {
			t.Errorf("%q should be rejected", ng)
		}
	}
	if n := RandomAgentName(); n == "" {
		t.Error("empty default name")
	}
}
