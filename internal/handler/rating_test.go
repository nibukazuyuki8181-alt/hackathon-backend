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

// GET /me に自分の評価の平均と件数、GET /me/ratings に自分がもらった公開済みの評価の一覧。
func TestMe_Ratings(t *testing.T) {
	users := &memUsers{m: map[string]domain.User{}}
	_, _ = users.Create(context.Background(), domain.User{FirebaseUID: "v1", Email: "v1@example.com", DisplayName: "v"})
	h := NewRouter(Deps{Auth: fakeVerifier{}, Users: usecase.NewUserUsecase(users, nil), RequireEmailVerified: true})

	// まだ評価がない: 平均は null、件数は 0、一覧は空の並び
	var me map[string]any
	_ = json.Unmarshal(do(h, http.MethodGet, "/me", "token-v1", "").Body.Bytes(), &me)
	if v, ok := me["rating_avg"]; !ok || v != nil || me["rating_count"] != 0.0 {
		t.Errorf("no ratings: avg=%v count=%v", me["rating_avg"], me["rating_count"])
	}
	if rec := do(h, http.MethodGet, "/me/ratings", "token-v1", ""); rec.Code != http.StatusOK || rec.Body.String() != "[]\n" {
		t.Errorf("empty list = %d %s", rec.Code, rec.Body)
	}

	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	users.ratingAvg = 4.666
	users.received = []domain.ReceivedRating{
		{Stars: 5, Comment: "丁寧な梱包でした", Role: domain.SideSeller, ItemName: "充電器", RaterName: "かう人", CreatedAt: at},
		{Stars: 4, Role: domain.SideBuyer, ItemName: "スニーカー", CreatedAt: at.Add(-time.Hour)},
		{Stars: 5, Role: domain.SideSeller, ItemName: "本", CreatedAt: at.Add(-2 * time.Hour)},
	}
	_ = json.Unmarshal(do(h, http.MethodGet, "/me", "token-v1", "").Body.Bytes(), &me)
	if me["rating_avg"] != 4.7 || me["rating_count"] != 3.0 {
		t.Errorf("me = avg %v count %v", me["rating_avg"], me["rating_count"])
	}
	rec := do(h, http.MethodGet, "/me/ratings", "token-v1", "")
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 3 {
		t.Fatalf("list = %s", rec.Body)
	}
	first := list[0]
	if len(first) != 6 || first["rater_name"] != "かう人" || first["stars"] != 5.0 || first["comment"] != "丁寧な梱包でした" || first["role"] != "seller" || first["item_name"] != "充電器" || first["created_at"] != "2026-12-05T09:00:00Z" {
		t.Errorf("first = %v", first)
	}
	if list[1]["role"] != "buyer" || list[1]["comment"] != "" {
		t.Errorf("second = %v", list[1])
	}
	if rec := do(h, http.MethodGet, "/me/ratings", "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
}

// 相手のプロフィールの形: rating_avg（0件なら null）、rating_count、recent_ratings（評価した人の表示名は入れる。商品名は入れない）。
func TestProfileResponse_Ratings(t *testing.T) {
	nh := &negotiationHandler{}
	req, _ := http.NewRequest(http.MethodGet, "/", nil)
	b, _ := json.Marshal(nh.toProfile(req, domain.PublicProfile{DisplayName: "売る人"}))
	var none map[string]any
	_ = json.Unmarshal(b, &none)
	if v, ok := none["rating_avg"]; !ok || v != nil || none["rating_count"] != 0.0 || len(none["recent_ratings"].([]any)) != 0 {
		t.Errorf("no ratings = %s", b)
	}
	avg := 4.8
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	b, _ = json.Marshal(nh.toProfile(req, domain.PublicProfile{DisplayName: "売る人", RatingAvg: &avg, RatingCount: 12,
		RecentRatings: []domain.ReceivedRating{{Stars: 5, Comment: "丁寧な梱包でした", Role: domain.SideSeller, ItemName: "充電器", RaterName: "かう人", CreatedAt: at}}}))
	var got map[string]any
	_ = json.Unmarshal(b, &got)
	recent := got["recent_ratings"].([]any)
	r := recent[0].(map[string]any)
	if got["rating_avg"] != 4.8 || got["rating_count"] != 12.0 || len(recent) != 1 || len(r) != 5 || r["rater_name"] != "かう人" || r["item_name"] != nil ||
		r["stars"] != 5.0 || r["comment"] != "丁寧な梱包でした" || r["role"] != "seller" || r["created_at"] != "2026-12-05T09:00:00Z" {
		t.Errorf("profile = %s", b)
	}
}
