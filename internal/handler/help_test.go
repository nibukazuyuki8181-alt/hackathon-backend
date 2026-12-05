package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type helpAI struct {
	raw   domain.HelpRaw
	err   error
	got   domain.HelpInput
	calls int
}

func (f *helpAI) AnswerHelp(_ context.Context, in domain.HelpInput) (domain.HelpRaw, error) {
	f.got = in
	f.calls++
	return f.raw, f.err
}

// helpRouter は、メールアドレスの確認が済んだ人（token-v1）がいるルーターを作る。limit は1日の回数の上限（0 なら上限なし）。
func helpRouter(ai *helpAI, limit int) http.Handler {
	users := &memUsers{m: map[string]domain.User{}}
	_, _ = users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	help := usecase.NewHelpUsecase(ai).WithDailyLimit(&voiceUsage{}, limit, time.Now)
	return NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), RequireEmailVerified: true, Help: help})
}

func postHelp(h http.Handler, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/help/ask", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHelpAsk(t *testing.T) {
	type link = map[string]any
	long := strings.Repeat("あ", 301)
	cases := []struct {
		name       string
		body       string
		raw        domain.HelpRaw
		aiErr      error
		wantStatus int
		wantCode   string
		wantAnswer string
		wantKnown  bool
		wantLinks  []any
		wantAsked  string // Gemini に渡す質問（呼ばないときは空）
		wantLang   domain.Lang
		wantTurns  int
	}{
		{name: "正常", body: `{"question":" 手数料はいくら？ "}`, raw: domain.HelpRaw{Answer: " 販売手数料は5%です。", Known: true, LinkKeys: []string{"guide"}},
			wantStatus: 200, wantAnswer: "販売手数料は5%です。", wantKnown: true, wantLinks: []any{link{"label": "使い方", "path": "/guide"}}, wantAsked: "手数料はいくら？", wantLang: domain.LangJa},
		{name: "リンクなしは空の配列", body: `{"question":"q","lang":"ja"}`, raw: domain.HelpRaw{Answer: "答え", Known: true},
			wantStatus: 200, wantAnswer: "答え", wantKnown: true, wantLinks: []any{}, wantAsked: "q", wantLang: domain.LangJa},
		{name: "英語", body: `{"question":"How do I sell?","lang":"en","history":[]}`, raw: domain.HelpRaw{Answer: "Send a photo.", Known: true, LinkKeys: []string{"sell", "guide", "help"}},
			wantStatus: 200, wantAnswer: "Send a photo.", wantKnown: true, wantLinks: []any{link{"label": "Sell an item", "path": "/sell/new"}, link{"label": "How it works", "path": "/guide"}}, wantAsked: "How do I sell?", wantLang: domain.LangEn},
		{name: "一覧にない key は捨てる", body: `{"question":"q"}`, raw: domain.HelpRaw{Answer: "答え", Known: true, LinkKeys: []string{"https://evil.example", "agent", "wants"}},
			wantStatus: 200, wantAnswer: "答え", wantKnown: true, wantLinks: []any{link{"label": "探す", "path": "/wants"}}, wantAsked: "q", wantLang: domain.LangJa},
		{name: "分からないとき", body: `{"question":"今日の天気は？"}`, raw: domain.HelpRaw{Answer: "それについては分かりません。", Known: false},
			wantStatus: 200, wantAnswer: "それについては分かりません。", wantKnown: false, wantLinks: []any{link{"label": "使い方", "path": "/guide"}}, wantAsked: "今日の天気は？", wantLang: domain.LangJa},
		{name: "空の答えは決まった文", body: `{"question":"q"}`, raw: domain.HelpRaw{Answer: "", Known: true},
			wantStatus: 200, wantAnswer: domain.HelpUnknownAnswer(domain.LangJa).Answer, wantKnown: false, wantLinks: []any{link{"label": "使い方", "path": "/guide"}}, wantAsked: "q", wantLang: domain.LangJa},
		{name: "800文字で切る", body: `{"question":"q"}`, raw: domain.HelpRaw{Answer: strings.Repeat("あ", 801), Known: true},
			wantStatus: 200, wantAnswer: strings.Repeat("あ", 800), wantKnown: true, wantLinks: []any{}, wantAsked: "q", wantLang: domain.LangJa},
		{name: "履歴は新しい6件", body: `{"question":"それは？","history":[{"role":"user","text":"1"},{"role":"assistant","text":"2"},{"role":"user","text":"3"},{"role":"assistant","text":"4"},{"role":"user","text":"5"},{"role":"assistant","text":"6"},{"role":"user","text":"7"},{"role":"system","text":"x"}]}`,
			raw: domain.HelpRaw{Answer: "答え", Known: true}, wantStatus: 200, wantAnswer: "答え", wantKnown: true, wantLinks: []any{}, wantAsked: "それは？", wantLang: domain.LangJa, wantTurns: 6},
		{name: "質問なし", body: `{}`, wantStatus: 400, wantCode: "invalid_question"},
		{name: "空の質問", body: `{"question":"  "}`, wantStatus: 400, wantCode: "invalid_question"},
		{name: "長すぎる質問", body: `{"question":"` + long + `"}`, wantStatus: 400, wantCode: "invalid_question"},
		{name: "JSON でない", body: `question=x`, wantStatus: 400, wantCode: "invalid_json"},
		{name: "question が文字列でない", body: `{"question":1}`, wantStatus: 400, wantCode: "invalid_json"},
		{name: "Gemini の失敗", body: `{"question":"q"}`, aiErr: domain.ErrAIBusy, wantStatus: 503, wantCode: "help_failed", wantAsked: "q", wantLang: domain.LangJa},
	}
	for _, c := range cases {
		ai := &helpAI{raw: c.raw, err: c.aiErr}
		rec := postHelp(helpRouter(ai, 0), "token-v1", c.body)
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != c.wantStatus {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.wantStatus)
			continue
		}
		if c.wantStatus == http.StatusOK {
			// 返り値は answer・known・links だけ。links は必ず配列
			links, isArray := got["links"].([]any)
			if len(got) != 3 || got["answer"] != c.wantAnswer || got["known"] != c.wantKnown || !isArray || !reflect.DeepEqual(links, c.wantLinks) {
				t.Errorf("%s: unexpected body (%d keys, known=%v, links=%v)", c.name, len(got), got["known"], got["links"])
			}
		} else if got["code"] != c.wantCode || got["message"] == "" || len(got) != 2 {
			t.Errorf("%s: body = %s, want code %q", c.name, rec.Body, c.wantCode)
		}
		if ai.got.Question != c.wantAsked || ai.got.Lang != c.wantLang || len(ai.got.History) != c.wantTurns || (c.wantAsked == "") != (ai.calls == 0) {
			t.Errorf("%s: asked Gemini in %q with %d turns (calls %d)", c.name, ai.got.Lang, len(ai.got.History), ai.calls)
		}
	}
}

func TestHelpAsk_RequiresLogin(t *testing.T) {
	ai := &helpAI{raw: domain.HelpRaw{Answer: "答え", Known: true}}
	h := helpRouter(ai, 0)
	if rec := postHelp(h, "", `{"question":"q"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: status = %d, want 401", rec.Code)
	}
	if rec := postHelp(h, "broken", `{"question":"q"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("broken token: status = %d, want 401", rec.Code)
	}
	if ai.calls != 0 {
		t.Errorf("Gemini must not be called: %d calls", ai.calls)
	}
	// Help を渡さなければ、呼び出し口を作らない
	users := &memUsers{m: map[string]domain.User{}}
	_, _ = users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	none := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), RequireEmailVerified: true})
	if rec := postHelp(none, "token-v1", `{"question":"q"}`); rec.Code != http.StatusNotFound {
		t.Errorf("without Help: status = %d, want 404", rec.Code)
	}
}

// 1日の回数の上限を超えると 429 ai_daily_limit（写真の読み取りと同じ status と code）。
func TestHelpAsk_DailyLimit(t *testing.T) {
	ai := &helpAI{raw: domain.HelpRaw{Answer: "答え", Known: true}}
	h := helpRouter(ai, 2)
	for i := 0; i < 2; i++ {
		if rec := postHelp(h, "token-v1", `{"question":"q"}`); rec.Code != http.StatusOK {
			t.Fatalf("ask %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	// 入力の誤りは数えない
	if rec := postHelp(h, "token-v1", `{"question":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad input: %d", rec.Code)
	}
	rec := postHelp(h, "token-v1", `{"question":"q"}`)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), `"ai_daily_limit"`) {
		t.Errorf("over the limit: %d %s", rec.Code, rec.Body)
	}
	if ai.calls != 2 {
		t.Errorf("Gemini must not be called over the limit: %d calls", ai.calls)
	}
}
