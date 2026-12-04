package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// GET /restrictions は、ログインなしで読める。出品できないもの（block）→ 確かめてから出品するもの（confirm）の順。
func TestRestrictions_PublicList(t *testing.T) {
	h := NewRouter(Deps{})
	rec := do(h, http.MethodGet, "/restrictions", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != len(domain.Restrictions) {
		t.Fatalf("entries = %d", len(list))
	}
	byCode := map[string]map[string]any{}
	sawConfirm := false
	for _, e := range list {
		if len(e) != 6 {
			t.Errorf("fields = %v", e)
		}
		byCode[e["code"].(string)] = e
		switch e["level"] {
		case "confirm":
			sawConfirm = true
			if e["ask"] == "" {
				t.Errorf("confirm needs ask: %v", e)
			}
		case "block":
			if sawConfirm {
				t.Errorf("block entries come first: %v", e["code"])
			}
			if e["ask"] != "" || e["reason"] == "" {
				t.Errorf("block has a reason and nothing to ask: %v", e)
			}
		default:
			t.Errorf("level = %v", e["level"])
		}
	}
	m := byCode["medicine"]
	if m["label"] != "医薬品" || m["reason"] != "医薬品は、法律で許可のない人が売ることができません。" || len(m["examples"].([]any)) == 0 {
		t.Errorf("medicine = %v", m)
	}
	if byCode["no_return_clause"]["label"] != "返品に応じないという記載" || byCode["battery"]["level"] != "confirm" {
		t.Errorf("no_return_clause = %v battery = %v", byCode["no_return_clause"], byCode["battery"])
	}
	// 英語
	rec = do(h, http.MethodGet, "/restrictions?lang=en", "", "")
	var en []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &en)
	if len(en) != len(list) || en[0]["label"] != "Controlled drugs" || en[0]["code"] != list[0]["code"] {
		t.Errorf("english = %v", en[0])
	}
}

// 出品禁止物のルールで断るときは 422。本文に code・message と、画面にそのまま出せる restriction を入れる。
func TestWriteError_RestrictionBody(t *testing.T) {
	cases := []struct {
		err   error
		code  string
		level string
		rcode string
		ask   bool
	}{
		{domain.RestrictionError(domain.ErrProhibitedItem, domain.Decide("medicine", "clear", nil)), "prohibited_item", "block", "medicine", false},
		{domain.RestrictionError(domain.ErrRestrictionConfirm, domain.Decide("brand", "clear", nil)), "restriction_confirm_required", "confirm", "brand", true},
		{domain.RestrictionError(domain.ErrProhibitedIntent, domain.DecideIntent("", "", domain.CheckText("ライブのチケット"))), "prohibited_intent", "block", "ticket", false},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeError(rec, httptest.NewRequest(http.MethodPost, "/items", nil), c.err)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: status = %d", c.code, rec.Code)
		}
		var body struct {
			Code        string            `json:"code"`
			Message     string            `json:"message"`
			Restriction map[string]string `json:"restriction"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		r := body.Restriction
		if body.Code != c.code || body.Message == "" || len(r) != 5 || r["level"] != c.level || r["code"] != c.rcode || r["label"] == "" || r["message"] == "" || (r["ask"] != "") != c.ask {
			t.Errorf("%s: body = %s", c.code, rec.Body)
		}
	}
	// 判定の結果を足しても、元のエラー（共有している値）は変わらない
	if len(domain.ErrProhibitedItem.Fields) != 0 {
		t.Error("the base error must not be mutated")
	}
	// 制限なしの restriction は、level のほかは空文字
	if b := toRestrictionBody(domain.NoRestriction); b != (restrictionBody{Level: "none"}) {
		t.Errorf("none = %+v", b)
	}
}
