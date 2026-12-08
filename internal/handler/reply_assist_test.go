package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type replyAI struct {
	raw   []string
	err   error
	calls int
}

func (f *replyAI) SuggestReplies(context.Context, domain.ReplyInput) ([]string, error) {
	f.calls++
	return f.raw, f.err
}

// replyConvs は、直近のメッセージも返す会話。
type replyConvs struct{ *chatConvs }

func (f replyConvs) RecentMessages(context.Context, uint64, int) ([]domain.Message, error) {
	return []domain.Message{{ID: 1, SenderID: f.conv.BuyerID, Body: "発送はいつごろですか？"}}, nil
}

// replyRouter は、返信アシストの口があるルーターを作る。limit は1日の回数の上限（0 なら上限なし）。
func replyRouter(ai *replyAI, conv domain.Conversation, limit int) http.Handler {
	d, convs := chatDeps(conv)
	d.Replies = usecase.NewReplyUsecase(replyConvs{convs}, ai).WithDailyLimit(&voiceUsage{}, limit, time.Now)
	return NewRouter(d)
}

func TestReplySuggestions(t *testing.T) {
	price := uint32(5700)
	open := domain.Conversation{ID: 3, NegotiationID: 8, NegotiationStatus: domain.NegCompleted, OrderID: 9, OrderStatus: domain.OrderAwaitingShipment, ItemName: "充電器", Price: &price}
	closed := domain.Conversation{ID: 3, NegotiationID: 8, NegotiationStatus: domain.NegFailed, ItemName: "充電器", Last: &domain.Message{ID: 1, Body: "箱はありますか？"}}
	cases := []struct {
		name       string
		path       string
		token      string
		conv       domain.Conversation
		raw        []string
		aiErr      error
		wantStatus int
		wantCode   string
		want       []any
	}{
		{name: "文案を返す（改行は空白に、送れない文案は捨てる）", path: "/conversations/3/reply-suggestions", token: "token-v1", conv: open,
			raw:        []string{"明日中に発送する予定です。", "2〜3日お時間をください。\n準備ができたらご連絡します。", "LINEのIDを教えてください"},
			wantStatus: http.StatusOK, want: []any{"明日中に発送する予定です。", "2〜3日お時間をください。 準備ができたらご連絡します。"}},
		{name: "文案が残らなければ 503", path: "/conversations/3/reply-suggestions", token: "token-v1", conv: open, raw: []string{"LINEのIDを教えてください"},
			wantStatus: http.StatusServiceUnavailable, wantCode: "suggest_failed"},
		{name: "Gemini の失敗は 503", path: "/conversations/3/reply-suggestions", token: "token-v1", conv: open, aiErr: domain.ErrAIBusy,
			wantStatus: http.StatusServiceUnavailable, wantCode: "suggest_failed"},
		{name: "当事者でない人には 404", path: "/conversations/3/reply-suggestions", token: "token-v2", conv: open, raw: []string{"はい"},
			wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "ない会話は 404", path: "/conversations/4/reply-suggestions", token: "token-v1", conv: open, raw: []string{"はい"},
			wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "数字でない ID は 404", path: "/conversations/abc/reply-suggestions", token: "token-v1", conv: open, wantStatus: http.StatusNotFound, wantCode: "not_found"},
		{name: "終わった会話は 409（送信と同じ）", path: "/conversations/3/reply-suggestions", token: "token-v1", conv: closed, raw: []string{"はい"},
			wantStatus: http.StatusConflict, wantCode: "conversation_closed"},
		{name: "ログインしていなければ 401", path: "/conversations/3/reply-suggestions", token: "", conv: open, wantStatus: http.StatusUnauthorized, wantCode: "unauthorized"},
	}
	for _, c := range cases {
		ai := &replyAI{raw: c.raw, err: c.aiErr}
		rec := do(replyRouter(ai, c.conv, 0), http.MethodPost, c.path, c.token, "")
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != c.wantStatus || (c.wantCode != "" && got["code"] != c.wantCode) {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body, c.wantStatus, c.wantCode)
			continue
		}
		if c.wantStatus == http.StatusOK && (len(got) != 1 || !reflect.DeepEqual(got["suggestions"], c.want)) {
			t.Errorf("%s: body = %s", c.name, rec.Body)
		}
		if c.wantCode != "" && c.wantCode != "suggest_failed" && ai.calls != 0 {
			t.Errorf("%s: Gemini must not be called", c.name)
		}
	}
}

// 1日の上限を超えたら 429 ai_daily_limit（Gemini は呼ばない）。
func TestReplySuggestions_DailyLimit(t *testing.T) {
	ai := &replyAI{raw: []string{"はい", "いいえ"}}
	h := replyRouter(ai, domain.Conversation{ID: 3, NegotiationStatus: domain.NegAgreed, Last: &domain.Message{ID: 1, Body: "箱はありますか？"}}, 2)
	for i := 0; i < 2; i++ {
		if rec := do(h, http.MethodPost, "/conversations/3/reply-suggestions", "token-v1", ""); rec.Code != http.StatusOK {
			t.Fatalf("suggest %d: %d %s", i+1, rec.Code, rec.Body)
		}
	}
	rec := do(h, http.MethodPost, "/conversations/3/reply-suggestions", "token-v1", "")
	var got map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusTooManyRequests || got["code"] != "ai_daily_limit" || got["message"] == "" || ai.calls != 2 {
		t.Errorf("over the limit: %d %s (calls %d)", rec.Code, rec.Body, ai.calls)
	}
}
