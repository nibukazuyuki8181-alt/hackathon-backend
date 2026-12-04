package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// 評価は、取引が終わったあとに、当事者がそれぞれ1回だけ。
func TestRate(t *testing.T) {
	ctx := context.Background()
	buyer, seller := domain.User{ID: 100}, domain.User{ID: 200}
	uc, trades, _ := setupTrade(false, false)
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
	// 相手の画面には、自分が付けた評価は出ない（相手はまだ評価できる）。相手役でなければ、自動の評価もない
	if v, _ := uc.Trade(ctx, seller, 12); !v.CanRate || v.MyRating != nil || len(trades.ratings) != 1 {
		t.Errorf("partner's view = %v %+v ratings=%d", v.CanRate, v.MyRating, len(trades.ratings))
	}
	if err := uc.Rate(ctx, seller, 12, 3, ""); err != nil || trades.ratings[200].Stars != 3 {
		t.Errorf("partner rates: %v", err)
	}
}

// 相手役（テスト用アカウント）は、利用者が評価したら、自動で星5を付ける。
func TestRate_DemoPartnerRatesBack(t *testing.T) {
	ctx := context.Background()
	uc, trades, _ := setupTrade(false, true) // 出品者が相手役
	trades.order.Status = domain.OrderDelivered
	if err := uc.Rate(ctx, domain.User{ID: 100}, 12, 4, ""); err != nil {
		t.Fatal(err)
	}
	if r, ok := trades.ratings[200]; !ok || r.Stars != 5 || trades.ratings[100].Stars != 4 {
		t.Errorf("ratings = %+v", trades.ratings)
	}
	// 利用者が評価する前には、相手役は評価しない
	uc, trades, _ = setupTrade(true, false) // 購入者が相手役
	trades.order.Status = domain.OrderDelivered
	if v, _ := uc.Trade(ctx, domain.User{ID: 200}, 12); !v.CanRate || len(trades.ratings) != 0 {
		t.Errorf("before the user rates: %+v", trades.ratings)
	}
	if err := uc.Rate(ctx, domain.User{ID: 200}, 12, 5, "ありがとうございました"); err != nil || trades.ratings[100].Stars != 5 {
		t.Errorf("demo buyer rates back: %v %+v", err, trades.ratings)
	}
}
