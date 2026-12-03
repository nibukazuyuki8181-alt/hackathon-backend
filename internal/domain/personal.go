package domain

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Personal は、会員登録で集める本人の情報。取引の相手にも、交渉係（AI）にも渡さない。本人の画面にだけ出す。
type Personal struct {
	FamilyName string
	GivenName  string
	FamilyKana string
	GivenKana  string
	BirthDate  *time.Time // 日付だけ（UTC の 0時）
}

const maxPersonalName = 30

var kanaRe = regexp.MustCompile(`^[ァ-ヶー・　 ]+$`)

// PersonalError は、本人の情報の入力の誤り（どの項目かと理由）。
type PersonalError struct{ Field, Message string }

func (e PersonalError) Error() string { return e.Message }

// NormalizePersonal は、本人の情報を確かめて整える。birth は YYYY-MM-DD。today より後の生年月日や、120歳を超える生年月日は受け付けない。
func NormalizePersonal(family, given, familyKana, givenKana, birth string, today time.Time) (Personal, error) {
	clean := func(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "　", " ")) }
	p := Personal{FamilyName: clean(family), GivenName: clean(given), FamilyKana: clean(familyKana), GivenKana: clean(givenKana)}
	for _, f := range []struct{ v, field, label string }{
		{p.FamilyName, "family_name", "姓"}, {p.GivenName, "given_name", "名"},
		{p.FamilyKana, "family_kana", "セイ"}, {p.GivenKana, "given_kana", "メイ"},
	} {
		if f.v == "" {
			return Personal{}, PersonalError{f.field, f.label + "を入力してください"}
		}
		if utf8.RuneCountInString(f.v) > maxPersonalName {
			return Personal{}, PersonalError{f.field, f.label + "は30文字以内で入力してください"}
		}
	}
	if !kanaRe.MatchString(p.FamilyKana) || !kanaRe.MatchString(p.GivenKana) {
		return Personal{}, PersonalError{"family_kana", "フリガナはカタカナで入力してください"}
	}
	d, err := time.Parse("2006-01-02", strings.TrimSpace(birth))
	if err != nil {
		return Personal{}, PersonalError{"birth_date", "生年月日を入力してください"}
	}
	if d.After(today) || d.Before(today.AddDate(-120, 0, 0)) {
		return Personal{}, PersonalError{"birth_date", "生年月日を確かめてください"}
	}
	p.BirthDate = &d
	return p, nil
}
