package domain

import (
	"testing"
	"time"
)

func TestNormalizePersonal(t *testing.T) {
	today := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	p, err := NormalizePersonal(" 山田 ", "太郎", "ヤマダ", "タロウ", "2004-04-01", today)
	if err != nil || p.FamilyName != "山田" || p.BirthDate.Format("2006-01-02") != "2004-04-01" {
		t.Fatalf("ok case = %+v %v", p, err)
	}
	for name, in := range map[string][5]string{
		"empty":    {"", "太郎", "ヤマダ", "タロウ", "2004-04-01"},
		"hiragana": {"山田", "太郎", "やまだ", "タロウ", "2004-04-01"},
		"future":   {"山田", "太郎", "ヤマダ", "タロウ", "2027-01-01"},
		"too old":  {"山田", "太郎", "ヤマダ", "タロウ", "1890-01-01"},
		"bad date": {"山田", "太郎", "ヤマダ", "タロウ", "2004/04/01"},
		"too long": {"山田山田山田山田山田山田山田山田山田山田山田山田山田山田山田山", "太郎", "ヤマダ", "タロウ", "2004-04-01"},
	} {
		if _, err := NormalizePersonal(in[0], in[1], in[2], in[3], in[4], today); err == nil {
			t.Errorf("%s: should fail", name)
		}
	}
}
