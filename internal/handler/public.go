package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ログインなしで読める口（ヘルプや、対話の中の案内に使う）。利用者ごとの情報は返さない。

// restrictionEntry は、出品できないもの・確かめてから出品するものの一覧の1行。
// reason は理由（block は出品できない理由、confirm は確かめる理由）、ask は confirm のときに確かめること（block では空文字）。
type restrictionEntry struct {
	Code     string   `json:"code"`
	Level    string   `json:"level"`
	Label    string   `json:"label"`
	Examples []string `json:"examples"`
	Reason   string   `json:"reason"`
	Ask      string   `json:"ask"`
}

// restrictions は、出品禁止物のルールの一覧（block → confirm の順）。?lang=en なら英語で返す。
func restrictions(w http.ResponseWriter, r *http.Request) {
	en := r.URL.Query().Get("lang") == string(domain.LangEn)
	out := make([]restrictionEntry, 0, len(domain.Restrictions))
	for _, d := range domain.Restrictions {
		e := restrictionEntry{Code: string(d.Code), Level: string(d.Level), Label: d.Label, Examples: d.Examples, Reason: d.Reason, Ask: d.Ask}
		if en {
			e.Label, e.Examples, e.Reason, e.Ask = d.LabelEn, d.ExamplesEn, d.ReasonEn, d.AskEn
		}
		out = append(out, e)
	}
	writeJSON(w, http.StatusOK, out)
}

// PublicConfig は、画面に出す決まりの数字（手数料の率・期限の日数・金額の範囲）。
type PublicConfig struct {
	FeePercent          int `json:"fee_percent"`
	ShipDeadlineDays    int `json:"ship_deadline_days"`
	AutoCompleteDays    int `json:"auto_complete_days"`
	ConfirmDeadlineDays int `json:"confirm_deadline_days"`
	MinPrice            int `json:"min_price"`
	MaxPrice            int `json:"max_price"`
}

// get は、設定を返す（ログインなしで読める）。出品の確認の「販売手数料」「受け取れる金額」や、期限の案内に使う。
func (c PublicConfig) get(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, c)
}
