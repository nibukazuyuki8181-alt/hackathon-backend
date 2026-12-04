package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 評価は、取引が終わったあとに、当事者がそれぞれ1回だけ。
func TestRate(t *testing.T) {
	ctx := context.Background()
	buyer, seller := domain.User{ID: 100}, domain.User{ID: 200}
	uc, trades, now := setupTrade(false, false)
	delivered := now.Add(-time.Hour)
	trades.order.DeliveredAt = &delivered
	// 終わる前（発送待ち・発送済み）は評価できない
	for _, st := range []domain.OrderStatus{domain.OrderAwaitingShipment, domain.OrderShipped, domain.OrderCancelled} {
		trades.order.Status = st
		if err := uc.Rate(ctx, buyer, 12, 5, ""); codeOf(err) != "not_delivered" || kindOf(err) != domain.KindConflict {
			t.Errorf("%s: %v", st, err)
		}
		if v, _ := uc.Trade(ctx, buyer, 12); v.CanRate || v.MyRating != nil {
			t.Errorf("%s: can_rate = %v", st, v.CanRate)
		}
	}
	trades.order.Status = domain.OrderDelivered // 受け取り済み（自動完了でも同じ状態になる）
	if v, _ := uc.Trade(ctx, buyer, 12); !v.CanRate || v.MyRating != nil {
		t.Errorf("delivered: can_rate = %v my_rating = %v", v.CanRate, v.MyRating)
	}
	// 星は 1〜5、ひとことは200文字まで
	for name, f := range map[string]func() error{
		"星0":     func() error { return uc.Rate(ctx, buyer, 12, 0, "") },
		"星6":     func() error { return uc.Rate(ctx, buyer, 12, 6, "") },
		"長いひとこと": func() error { return uc.Rate(ctx, buyer, 12, 5, strings.Repeat("あ", 201)) },
	} {
		if err := f(); codeOf(err) != "invalid_rating" || kindOf(err) != domain.KindBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
	// ひとことにも、メッセージと同じ検出をかける（保存しない）
	for text, reason := range map[string]string{"次は LINE のIDを教えてください": "contact", "次回は PayPayで払ってもいいですか": "outside_payment"} {
		err := uc.Rate(ctx, buyer, 12, 5, text)
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "message_blocked" || de.Kind != domain.KindUnprocessable || de.Fields["reason"] != reason {
			t.Errorf("%q: %v", text, err)
		}
	}
	if len(trades.ratings) != 0 {
		t.Fatalf("nothing should be stored yet: %+v", trades.ratings)
	}
	// 当事者でない人には、取引が見つからない
	if err := uc.Rate(ctx, domain.User{ID: 999}, 12, 5, ""); kindOf(err) != domain.KindNotFound {
		t.Errorf("outsider: %v", err)
	}
	if err := uc.Rate(ctx, buyer, 12, 4, "  丁寧でした  "); err != nil {
		t.Fatal(err)
	}
	// 2回目は断る。相手は、まだ評価できる
	if err := uc.Rate(ctx, buyer, 12, 5, ""); codeOf(err) != "already_rated" || kindOf(err) != domain.KindConflict {
		t.Errorf("second rating: %v", err)
	}
	if v, _ := uc.Trade(ctx, buyer, 12); v.CanRate || v.MyRating == nil || v.MyRating.Stars != 4 || v.MyRating.Comment != "丁寧でした" {
		t.Errorf("after rating = %v %+v", v.CanRate, v.MyRating)
	}
	// 片方だけのとき: 相手には、付けられた評価はまだ見えない（先に見て仕返しするのを避ける）。相手役でなければ、自動の評価もない
	if v, _ := uc.Trade(ctx, seller, 12); !v.CanRate || v.MyRating != nil || v.PartnerRating != nil || len(trades.ratings) != 1 {
		t.Errorf("partner's view = %v %+v %+v ratings=%d", v.CanRate, v.MyRating, v.PartnerRating, len(trades.ratings))
	}
	if v, _ := uc.Trade(ctx, buyer, 12); v.PartnerRating != nil {
		t.Errorf("nothing to see yet: %+v", v.PartnerRating)
	}
	// 両方そろうと、おたがいの評価が見える
	if err := uc.Rate(ctx, seller, 12, 3, "また機会があれば"); err != nil || trades.ratings[200].Stars != 3 {
		t.Errorf("partner rates: %v", err)
	}
	if v, _ := uc.Trade(ctx, seller, 12); v.PartnerRating == nil || v.PartnerRating.Stars != 4 || v.PartnerRating.Comment != "丁寧でした" || v.MyRating.Stars != 3 {
		t.Errorf("seller sees the buyer's rating: %+v", v.PartnerRating)
	}
	if v, _ := uc.Trade(ctx, buyer, 12); v.PartnerRating == nil || v.PartnerRating.Stars != 3 {
		t.Errorf("buyer sees the seller's rating: %+v", v.PartnerRating)
	}
}

// 相手役（テスト用アカウント）は、利用者が評価したら、自動で星5を付ける。
func TestRate_DemoPartnerRatesBack(t *testing.T) {
	ctx := context.Background()
	uc, trades, now := setupTrade(false, true) // 出品者が相手役
	delivered := now.Add(-time.Hour)
	trades.order.Status, trades.order.DeliveredAt = domain.OrderDelivered, &delivered
	if err := uc.Rate(ctx, domain.User{ID: 100}, 12, 4, ""); err != nil {
		t.Fatal(err)
	}
	// 両方そろったので、相手役が付けた星5がすぐ見える
	if v, _ := uc.Trade(ctx, domain.User{ID: 100}, 12); v.PartnerRating == nil || v.PartnerRating.Stars != 5 {
		t.Errorf("demo partner's rating should be visible: %+v", v.PartnerRating)
	}
	if r, ok := trades.ratings[200]; !ok || r.Stars != 5 || trades.ratings[100].Stars != 4 {
		t.Errorf("ratings = %+v", trades.ratings)
	}
	// 利用者が評価する前には、相手役は評価しない
	uc, trades, now = setupTrade(true, false) // 購入者が相手役
	delivered = now.Add(-time.Hour)
	trades.order.Status, trades.order.DeliveredAt = domain.OrderDelivered, &delivered
	if v, _ := uc.Trade(ctx, domain.User{ID: 200}, 12); !v.CanRate || len(trades.ratings) != 0 {
		t.Errorf("before the user rates: %+v", trades.ratings)
	}
	if err := uc.Rate(ctx, domain.User{ID: 200}, 12, 5, "ありがとうございました"); err != nil || trades.ratings[100].Stars != 5 {
		t.Errorf("demo buyer rates back: %v %+v", err, trades.ratings)
	}
}

// 受け取りから14日たつと、評価の受け付けが終わり、片方だけの評価も見えるようになる。
func TestRate_ClosesAndRevealsAfter14Days(t *testing.T) {
	ctx := context.Background()
	buyer, seller := domain.User{ID: 100}, domain.User{ID: 200}
	uc, trades, now := setupTrade(false, false)
	delivered := *now
	trades.order.Status, trades.order.DeliveredAt = domain.OrderDelivered, &delivered
	if err := uc.Rate(ctx, buyer, 12, 2, "説明と少し違いました"); err != nil {
		t.Fatal(err)
	}
	// 13日目: 出品者には、まだ見えない。評価はできる
	*now = delivered.Add(13 * 24 * time.Hour)
	if v, _ := uc.Trade(ctx, seller, 12); v.PartnerRating != nil || !v.CanRate {
		t.Errorf("day 13: %+v can_rate=%v", v.PartnerRating, v.CanRate)
	}
	// 15日目: 見えるようになる。見てから評価する（仕返し）ことはできない
	*now = delivered.Add(15 * 24 * time.Hour)
	v, _ := uc.Trade(ctx, seller, 12)
	if v.PartnerRating == nil || v.PartnerRating.Stars != 2 || v.CanRate {
		t.Errorf("day 15: %+v can_rate=%v", v.PartnerRating, v.CanRate)
	}
	if err := uc.Rate(ctx, seller, 12, 1, ""); codeOf(err) != "rating_closed" || kindOf(err) != domain.KindConflict {
		t.Errorf("rating after it closed: %v", err)
	}
	// 評価されなかった側（購入者）には、見るものがない
	if v, _ := uc.Trade(ctx, buyer, 12); v.PartnerRating != nil || v.CanRate || v.MyRating == nil {
		t.Errorf("buyer's view = %+v", v)
	}
}

// 相手のプロフィールと自分の /me には、公開された評価の平均（小数1桁。0件なら null）と件数を出す。
func TestProfile_RatingSummary(t *testing.T) {
	ctx := context.Background()
	uc, _, _ := setupReview(&scriptAgents{}, false, false)
	users := uc.users.(*fakeUsers)
	p, err := uc.Profile(ctx, 200)
	if err != nil || p.RatingAvg != nil || p.RatingCount != 0 || len(p.RecentRatings) != 0 {
		t.Fatalf("no ratings = %+v %v", p, err)
	}
	users.ratingAvg, users.ratingCount = 4.75, 4
	for i := 0; i < 7; i++ {
		users.received = append(users.received, domain.ReceivedRating{Stars: 5, Role: domain.SideSeller})
	}
	p, _ = uc.Profile(ctx, 200)
	if p.RatingAvg == nil || *p.RatingAvg != 4.8 || p.RatingCount != 4 || len(p.RecentRatings) != domain.RecentRatingsLimit {
		t.Errorf("profile = %v %d %d", p.RatingAvg, p.RatingCount, len(p.RecentRatings))
	}
	me := NewUserUsecase(users, nil)
	if avg, n, err := me.RatingSummary(ctx, 200); err != nil || avg == nil || *avg != 4.8 || n != 4 {
		t.Errorf("me = %v %d %v", avg, n, err)
	}
	if list, _ := me.Ratings(ctx, domain.User{ID: 200}); len(list) != 7 {
		t.Errorf("my ratings = %d", len(list))
	}
}
