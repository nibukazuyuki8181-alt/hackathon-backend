package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// 使わない口は、埋め込んだインターフェース（nil）のままにしておく。
type chatConvs struct {
	domain.ConversationRepository
	conv domain.Conversation
}

func (f *chatConvs) Find(_ context.Context, id uint64) (domain.Conversation, error) {
	if id != f.conv.ID {
		return domain.Conversation{}, domain.ErrNotFound
	}
	return f.conv, nil
}

func (f *chatConvs) ListByUser(context.Context, uint64) ([]domain.Conversation, error) {
	return []domain.Conversation{f.conv}, nil
}

// chatUsers は、ID で探せる利用者（相手の名前とアイコンを引くため）。
type chatUsers struct {
	*memUsers
	byID map[uint64]domain.User
}

func (f chatUsers) FindByID(_ context.Context, id uint64) (domain.User, error) {
	u, ok := f.byID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

// chatDeps は、出品者（token-v1）・購入者（ID 50）・関係のない人（token-v2）がいる会話のルーターの材料を作る。
func chatDeps(conv domain.Conversation) (Deps, *chatConvs) {
	mem := &memUsers{m: map[string]domain.User{}, ratingAvg: 4.5, received: []domain.ReceivedRating{{Stars: 5, Comment: "ていねいでした", Role: domain.SideBuyer}}}
	seller, _ := mem.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "売る人"})
	_, _ = mem.Create(context.Background(), domain.User{FirebaseUID: "v2", Email: "v2@example.com", DisplayName: "ほかの人"})
	users := chatUsers{memUsers: mem, byID: map[uint64]domain.User{
		seller.ID: seller,
		50:        {ID: 50, Email: "secret@example.com", DisplayName: "買う人", Bio: "よろしくお願いします", AvatarName: "avatars/50.jpg"},
	}}
	conv.SellerID, conv.BuyerID = seller.ID, 50
	convs := &chatConvs{conv: conv}
	profile := func(ctx context.Context, id uint64) (domain.PublicProfile, error) {
		u, err := users.FindByID(ctx, id)
		if err != nil {
			return domain.PublicProfile{}, err
		}
		avg := 4.5
		return domain.PublicProfile{DisplayName: u.DisplayName, Bio: u.Bio, AvatarName: u.AvatarName, CompletedTrades: 3, RatingAvg: &avg, RatingCount: 1, RecentRatings: mem.received}, nil
	}
	return Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Conversations: usecase.NewConversationUsecase(convs, users).WithProfile(profile)}, convs
}

func chatRouter(conv domain.Conversation) http.Handler {
	d, _ := chatDeps(conv)
	return NewRouter(d)
}

// GET /conversations/{id} は、相手のアイコン（partner_avatar_url）と、まとまった金額（price）を返す。
// 見ているのは出品者。出品者には、購入が確定するまで、まとまった金額を返さない（売れたときに初めて分かる）。
func TestConversation_PartnerAvatarAndPrice(t *testing.T) {
	price := uint32(5700)
	h := chatRouter(domain.Conversation{ID: 3, NegotiationID: 8, NegotiationStatus: domain.NegCompleted, OrderID: 12, OrderStatus: domain.OrderAwaitingShipment,
		ItemName: "充電器", ItemImage: "items/1/a.jpg", Price: &price})
	rec := do(h, http.MethodGet, "/conversations/3", "token-v1", "")
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got["partner_name"] != "買う人" || got["partner_avatar_url"] != "https://img.example/avatars/50.jpg" || got["price"] != float64(5700) || got["role"] != "seller" || got["stage"] != "ordered" {
		t.Errorf("body = %s", rec.Body)
	}

	// 金額がまとまって、購入を待っている間: 出品者には price を返さない（一覧でも同じ）
	// （購入者が質問を1通送ってある。送る前は、出品者には会話そのものを見せない。下の確認）
	h = chatRouter(domain.Conversation{ID: 3, NegotiationID: 8, NegotiationStatus: domain.NegAgreed, ItemName: "充電器", ItemImage: "items/1/a.jpg", Price: &price, Last: &domain.Message{ID: 1, Body: "箱はありますか？"}})
	for _, path := range []string{"/conversations/3", "/conversations"} {
		rec = do(h, http.MethodGet, path, "token-v1", "")
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "5700") || !strings.Contains(rec.Body.String(), `"price":null`) {
			t.Errorf("%s: the seller must not see the agreed price before the purchase: %d %s", path, rec.Code, rec.Body)
		}
	}

	// 購入者がまだ何も送っていない購入の前の会話は、出品者には見せない（まとまったことが伝わらないように。12/8）
	h = chatRouter(domain.Conversation{ID: 3, NegotiationID: 8, NegotiationStatus: domain.NegAgreed, ItemName: "充電器", Price: &price})
	for path, want := range map[string]int{"/conversations/3": http.StatusNotFound, "/conversations/3/messages": http.StatusNotFound, "/conversations/3/partner": http.StatusNotFound} {
		if rec := do(h, http.MethodGet, path, "token-v1", ""); rec.Code != want {
			t.Errorf("%s before the buyer's first message: %d %s, want %d", path, rec.Code, rec.Body, want)
		}
	}
	if rec := do(h, http.MethodGet, "/conversations", "token-v1", ""); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("/conversations before the buyer's first message: %d %s, want []", rec.Code, rec.Body)
	}

	// 金額がまとまっていない（交渉し直し中）・アイコンがない: price は null、partner_avatar_url は空文字（項目は必ずある）
	h = chatRouter(domain.Conversation{ID: 3, NegotiationStatus: domain.NegRunning, ItemName: "充電器", Last: &domain.Message{ID: 1, Body: "箱はありますか？"}})
	rec = do(h, http.MethodGet, "/conversations/3", "token-v1", "")
	got = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if v, ok := got["price"]; !ok || v != nil {
		t.Errorf("price = %#v (present %v), want null", v, ok)
	}
	if _, ok := got["partner_avatar_url"].(string); !ok {
		t.Errorf("partner_avatar_url must always be a string: %s", rec.Body)
	}
}

// GET /conversations/{id}/partner は、交渉・取引の画面の partner と同じ形。メールアドレスや本名は返さない。当事者だけが見られる。
func TestConversationPartner_Shape(t *testing.T) {
	h := chatRouter(domain.Conversation{ID: 3, NegotiationStatus: domain.NegDeclined, ItemName: "充電器", Last: &domain.Message{ID: 1, Body: "箱はありますか？"}})
	rec := do(h, http.MethodGet, "/conversations/3/partner", "token-v1", "")
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	want := map[string]bool{"display_name": true, "bio": true, "avatar_url": true, "completed_trades": true, "rating_avg": true, "rating_count": true, "recent_ratings": true}
	if len(keys) != len(want) {
		t.Errorf("keys = %v", keys)
	}
	for _, k := range keys {
		if !want[k] {
			t.Errorf("unexpected key %q", k)
		}
	}
	if got["display_name"] != "買う人" || got["bio"] != "よろしくお願いします" || got["avatar_url"] != "https://img.example/avatars/50.jpg" || got["rating_avg"] != 4.5 || got["rating_count"] != float64(1) {
		t.Errorf("body = %s", rec.Body)
	}
	ratings, _ := got["recent_ratings"].([]any)
	if len(ratings) != 1 || ratings[0].(map[string]any)["stars"] != float64(5) {
		t.Errorf("recent_ratings = %v", got["recent_ratings"])
	}
	if s := rec.Body.String(); strings.Contains(s, "secret@example.com") || strings.Contains(s, "email") {
		t.Errorf("the profile leaks an email: %s", s)
	}
	for _, c := range []struct {
		name, path, token string
		want              int
	}{
		{"当事者でない人", "/conversations/3/partner", "token-v2", http.StatusNotFound},
		{"ない会話", "/conversations/4/partner", "token-v1", http.StatusNotFound},
		{"ログインなし", "/conversations/3/partner", "", http.StatusUnauthorized},
	} {
		if rec := do(h, http.MethodGet, c.path, c.token, ""); rec.Code != c.want {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
}
