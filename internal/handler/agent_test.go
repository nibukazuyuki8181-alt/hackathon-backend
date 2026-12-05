package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// agentNow は、テストの中の「いま」。
var agentNow = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

type fakeDeals struct {
	unrated []domain.Deal
	deals   []domain.Deal
	notices []domain.NoticeWithDeal
}

func (f *fakeDeals) ActiveDeals(context.Context, uint64) ([]domain.Deal, error) { return f.deals, nil }
func (f *fakeDeals) UnratedDeals(context.Context, uint64, time.Time) ([]domain.Deal, error) {
	return f.unrated, nil
}
func (f *fakeDeals) UnreadNotices(context.Context, uint64, []domain.NotificationType, int) ([]domain.NoticeWithDeal, error) {
	return f.notices, nil
}

// 使わない口は、埋め込んだインターフェース（nil）のままにしておく。
type fakeOwnItems struct {
	domain.ItemRepository
	list []domain.ItemSummary
}

func (f *fakeOwnItems) ListByOwner(context.Context, uint64) ([]domain.ItemSummary, error) {
	return f.list, nil
}

type fakeOwnIntents struct {
	domain.IntentRepository
	list []domain.Intent
}

func (f *fakeOwnIntents) ListByUser(context.Context, uint64) ([]domain.Intent, error) {
	return f.list, nil
}

type fakeStorage struct{}

func (fakeStorage) Put(context.Context, string, []byte, string) error { return nil }
func (fakeStorage) Get(context.Context, string) ([]byte, error)       { return nil, nil }
func (fakeStorage) SignedURL(_ context.Context, name string, _ time.Duration) (string, error) {
	return "https://img.example/" + name, nil
}

func agentRouter(deals *fakeDeals, items []domain.ItemSummary, intents []domain.Intent) (http.Handler, string) {
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	for i := range deals.deals {
		deals.deals[i].BuyerID = u.ID
	}
	for i := range deals.unrated {
		deals.unrated[i].BuyerID = u.ID
	}
	for i := range deals.notices {
		deals.notices[i].Deal.BuyerID = u.ID
	}
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Agent: usecase.NewAgentUsecase(deals, &fakeOwnItems{list: items}, &fakeOwnIntents{list: intents}, func() time.Time { return agentNow })})
	return h, "token-v1"
}

// GET /me/agent の形は、実装指示の B 章のとおり（フロントエンドとの約束）。
func TestAgent_ResponseShape(t *testing.T) {
	price := uint32(18000)
	min := uint32(3000)
	deadline := time.Date(2026, 12, 7, 0, 40, 0, 0, time.UTC)
	created := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	agreed := domain.Deal{NegotiationID: 5, ConversationID: 3, ItemID: 77, IntentID: 9, SellerID: 999, ItemName: "相手のダウン", ItemImage: "items/9/a.jpg",
		IntentSummary: "ダウンジャケット", Status: domain.NegAgreed, AgreedPrice: &price, ExpiresAt: &deadline, MaxRounds: 4}
	running := domain.Deal{NegotiationID: 6, ItemID: 78, IntentID: 10, SellerID: 999, ItemName: "相手の靴", ItemImage: "items/9/b.jpg",
		IntentSummary: "スニーカー", Status: domain.NegRunning, Round: 1, MaxRounds: 4}
	deals := &fakeDeals{deals: []domain.Deal{agreed, running},
		notices: []domain.NoticeWithDeal{{Notification: domain.Notification{ID: 31, Type: domain.NotifyMessage, RefID: 3, CreatedAt: created}, Deal: agreed}}}
	items := []domain.ItemSummary{{Item: domain.Item{ID: 22, Name: "Anker の充電器", Status: domain.ItemActive, AcceptOffers: true, MinPrice: &min},
		MainImage: &domain.ItemImage{ObjectName: "items/1/c.jpg"}}}
	h, token := agentRouter(deals, items, nil)

	rec := do(h, http.MethodGet, "/me/agent", token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body)
	}
	var got map[string][]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	same := func(name string, row map[string]any, want map[string]any) {
		t.Helper()
		if len(row) != len(want) {
			t.Errorf("%s: keys = %v, want %d keys", name, row, len(want))
		}
		for k, v := range want {
			g, ok := row[k]
			if !ok {
				t.Errorf("%s: missing %q", name, k)
			} else if g != v {
				t.Errorf("%s: %s = %v (%T), want %v", name, k, g, g, v)
			}
		}
	}
	if len(got["notices"]) != 1 || len(got["your_turn"]) != 1 || len(got["negotiating"]) != 1 || len(got["searching"]) != 1 {
		t.Fatalf("sections = %s", rec.Body)
	}
	same("notice", got["notices"][0], map[string]any{"id": 31.0, "type": "message", "title": "ダウンジャケット", "negotiation_id": 5.0, "order_id": nil,
		"conversation_id": 3.0, "item_id": nil, "intent_id": 9.0, "created_at": "2026-12-04T10:00:00Z"})
	same("your_turn", got["your_turn"][0], map[string]any{"kind": "purchase", "side": "buy", "title": "ダウンジャケット", "image_url": "https://img.example/items/9/a.jpg",
		"price": 18000.0, "negotiation_id": 5.0, "order_id": nil, "item_id": nil, "intent_id": 9.0, "conversation_id": 3.0, "deadline": "2026-12-07T00:40:00Z"})
	// 探しもの側の「相談中」には、相手の商品の写真を出さない
	same("negotiating", got["negotiating"][0], map[string]any{"side": "buy", "title": "スニーカー", "image_url": nil, "round": 1.0, "max_rounds": 4.0, "agreed": false,
		"negotiating_count": 1.0, "matched_count": 0.0, "negotiation_id": 6.0, "item_id": nil, "intent_id": 10.0})
	same("searching", got["searching"][0], map[string]any{"side": "sell", "title": "Anker の充電器", "image_url": "https://img.example/items/1/c.jpg",
		"item_id": 22.0, "intent_id": nil, "has_request": false, "paused": false})
	// 自分の非公開の金額は入れない
	for _, word := range []string{"min_price", "max_price", "3000"} {
		if bytes := rec.Body.String(); len(bytes) > 0 && containsWord(bytes, word) {
			t.Errorf("response must not contain %q: %s", word, bytes)
		}
	}
}

func containsWord(s, w string) bool {
	for i := 0; i+len(w) <= len(s); i++ {
		if s[i:i+len(w)] == w {
			return true
		}
	}
	return false
}

// 何もない人には、4つの空の並びを返す（null にしない）。ログインしていなければ 401。
func TestAgent_EmptyAndAuth(t *testing.T) {
	h, token := agentRouter(&fakeDeals{}, nil, nil)
	rec := do(h, http.MethodGet, "/me/agent", token, "")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"notices":[],"your_turn":[],"negotiating":[],"trading":[],"searching":[]}`+"\n" {
		t.Errorf("empty = %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodGet, "/me/agent", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
}

// GET /me/agent の your_turn に、評価（rate）が出る。形はほかの「やること」と同じ。
func TestAgent_RateTurn(t *testing.T) {
	delivered := agentNow.Add(-24 * time.Hour)
	done := domain.Deal{NegotiationID: 5, OrderID: 12, ConversationID: 3, ItemID: 77, IntentID: 9, SellerID: 999, ItemName: "相手のダウン", ItemImage: "items/9/a.jpg",
		IntentSummary: "ダウンジャケット", Status: domain.NegCompleted, OrderStatus: domain.OrderDelivered, OrderPrice: 18000, DeliveredAt: &delivered}
	old := done
	longAgo := agentNow.Add(-15 * 24 * time.Hour)
	old.OrderID, old.DeliveredAt = 13, &longAgo
	h, token := agentRouter(&fakeDeals{unrated: []domain.Deal{done, old}}, nil, nil)
	rec := do(h, http.MethodGet, "/me/agent", token, "")
	var got map[string][]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got["your_turn"]) != 1 {
		t.Fatalf("your_turn = %s", rec.Body)
	}
	turn := got["your_turn"][0]
	for k, want := range map[string]any{"kind": "rate", "side": "buy", "title": "ダウンジャケット", "image_url": "https://img.example/items/9/a.jpg",
		"price": 18000.0, "order_id": 12.0, "negotiation_id": 5.0, "intent_id": 9.0, "item_id": nil, "conversation_id": 3.0, "deadline": "2027-01-02T00:00:00Z"} {
		if turn[k] != want {
			t.Errorf("%s = %v, want %v", k, turn[k], want)
		}
	}
}
