package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// memLikes は、いいねを覚えておく。candidates は、購入者として交渉したことのある商品（user_id → item_id）。
type memLikes struct {
	candidates map[[2]uint64]bool
	liked      map[[2]uint64]bool
}

func newMemLikes() *memLikes {
	return &memLikes{candidates: map[[2]uint64]bool{}, liked: map[[2]uint64]bool{}}
}

func (f *memLikes) CanLike(_ context.Context, userID, itemID uint64) (bool, error) {
	return f.candidates[[2]uint64{userID, itemID}], nil
}
func (f *memLikes) Like(_ context.Context, userID, itemID uint64) error {
	f.liked[[2]uint64{userID, itemID}] = true
	return nil
}
func (f *memLikes) Unlike(_ context.Context, userID, itemID uint64) error {
	delete(f.liked, [2]uint64{userID, itemID})
	return nil
}
func (f *memLikes) Liked(_ context.Context, userID, itemID uint64) (bool, error) {
	return f.liked[[2]uint64{userID, itemID}], nil
}

// PUT・DELETE /items/{id}/like: 何度呼んでも同じ。候補として見えた商品（購入者として交渉した商品）だけ、いいねできる。
func TestLike_PutDelete(t *testing.T) {
	users := &memUsers{m: map[string]domain.User{}}
	u, _ := users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	likes := newMemLikes()
	likes.candidates[[2]uint64{u.ID, 21}] = true
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), RequireEmailVerified: true, Likes: usecase.NewLikeUsecase(likes)})

	for i := 0; i < 2; i++ {
		rec := do(h, http.MethodPut, "/items/21/like", "token-v1", "")
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"liked":true}` {
			t.Fatalf("put #%d = %d %s", i, rec.Code, rec.Body)
		}
	}
	if !likes.liked[[2]uint64{u.ID, 21}] {
		t.Fatal("like was not saved")
	}
	for i := 0; i < 2; i++ {
		rec := do(h, http.MethodDelete, "/items/21/like", "token-v1", "")
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"liked":false}` {
			t.Fatalf("delete #%d = %d %s", i, rec.Code, rec.Body)
		}
	}
	if len(likes.liked) != 0 {
		t.Errorf("like was not removed: %v", likes.liked)
	}
	// 候補として見ていない商品・ない商品は「見つからない」（あるかどうかも分からないように）
	for _, path := range []string{"/items/22/like", "/items/abc/like"} {
		if rec := do(h, http.MethodPut, path, "token-v1", ""); rec.Code != http.StatusNotFound {
			t.Errorf("put %s = %d %s", path, rec.Code, rec.Body)
		}
	}
	if len(likes.liked) != 0 {
		t.Errorf("must not like a non-candidate: %v", likes.liked)
	}
	// ログインが要る
	if rec := do(h, http.MethodPut, "/items/21/like", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d", rec.Code)
	}
}

// GET /negotiations/{id}: 購入者の確認の画面（review）には liked が入る。出品者には、売れたあとでも入れない（いいねは押した本人だけのもの）。
func TestLike_InReviewForBuyerOnly(t *testing.T) {
	mem := &memUsers{m: map[string]domain.User{}}
	seller, _ := mem.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "売る人"})
	buyer, _ := mem.Create(context.Background(), domain.User{FirebaseUID: "v2", Email: "v2@example.com", DisplayName: "買う人"})
	users := chatUsers{memUsers: mem, byID: map[uint64]domain.User{seller.ID: seller, buyer.ID: buyer}}
	min := uint32(3000)
	items := &photoItems{item: domain.ItemDetail{Item: domain.Item{ID: 21, OwnerID: seller.ID, CategoryID: 106, Name: "充電器 65W", Condition: domain.ConditionGood,
		MinPrice: &min, NegotiationStyle: domain.StyleBalanced, Status: domain.ItemActive}}}
	p := uint32(4000)
	negs := &sellerNegs{rows: map[uint64]domain.Negotiation{
		5: {ID: 5, ItemID: 21, IntentID: 31, BuyerID: buyer.ID, SellerID: seller.ID, Status: domain.NegAgreed, Round: 1, MaxRounds: 4, AgreedPrice: &p},
		8: {ID: 8, ItemID: 21, IntentID: 31, BuyerID: buyer.ID, SellerID: seller.ID, Status: domain.NegCompleted, Round: 1, MaxRounds: 4, AgreedPrice: &p},
	}}
	likes := newMemLikes()
	likes.candidates[[2]uint64{buyer.ID, 21}] = true
	uc := usecase.NewNegotiationUsecase(negs, items, &refIntents{}, photoCategories{}, nil, time.Now).WithReview(sellerReviews{}, users, false)
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), Storage: fakeStorage{}, RequireEmailVerified: true,
		Negotiations: uc, Likes: usecase.NewLikeUsecase(likes)})

	review := func(id, token string) map[string]any {
		t.Helper()
		rec := do(h, http.MethodGet, "/negotiations/"+id, token, "")
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body)
		}
		r, _ := got["review"].(map[string]any)
		if r == nil {
			t.Fatalf("%s: no review: %s", id, rec.Body)
		}
		return r
	}
	if r := review("5", "token-v2"); r["liked"] != false {
		t.Errorf("before like: liked = %#v, want false", r["liked"])
	}
	if rec := do(h, http.MethodPut, "/items/21/like", "token-v2", ""); rec.Code != http.StatusOK {
		t.Fatalf("like = %d %s", rec.Code, rec.Body)
	}
	if r := review("5", "token-v2"); r["liked"] != true {
		t.Errorf("after like: liked = %#v, want true", r["liked"])
	}
	// 出品者は、自分の商品にいいねできない（候補ではない）。売れた交渉の確認の内容にも liked は入らない
	if rec := do(h, http.MethodPut, "/items/21/like", "token-v1", ""); rec.Code != http.StatusNotFound {
		t.Errorf("seller like = %d", rec.Code)
	}
	if r := review("8", "token-v1"); r["liked"] != nil {
		t.Errorf("the seller must not see the buyer's like: %v", r)
	}
	if rec := do(h, http.MethodGet, "/negotiations/8", "token-v1", ""); strings.Contains(rec.Body.String(), "liked") {
		t.Errorf("seller response mentions liked: %s", rec.Body)
	}
}
