package usecase

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// memTrades は、取引1件だけを持つ。
type memTrades struct {
	domain.TradeRepository // 使わない口は nil のまま
	order                  domain.Order
	requested              []domain.CancelReasonCode
	responded              int
	completed              int
	ratings                map[uint64]domain.Rating // 評価した人 → 付けた評価
}

func (m *memTrades) Rate(_ context.Context, id, rater uint64, r domain.Rating, now time.Time) error {
	switch {
	case id != m.order.ID || (rater != m.order.BuyerID && rater != m.order.SellerID):
		return domain.ErrNotFound
	case m.order.Status != domain.OrderDelivered:
		return domain.ErrNotDelivered
	case !domain.RatingOpen(m.order.DeliveredAt, now):
		return domain.ErrRatingClosed
	}
	if _, done := m.ratings[rater]; done {
		return domain.ErrAlreadyRated
	}
	if m.ratings == nil {
		m.ratings = map[uint64]domain.Rating{}
	}
	m.ratings[rater] = r
	return nil
}
func (m *memTrades) RatingBy(_ context.Context, _, rater uint64) (*domain.Rating, error) {
	if r, ok := m.ratings[rater]; ok {
		return &r, nil
	}
	return nil, nil
}

func (m *memTrades) FindOrder(_ context.Context, id uint64) (domain.Order, error) {
	if id != m.order.ID {
		return domain.Order{}, domain.ErrNotFound
	}
	return m.order, nil
}
func (m *memTrades) RequestCancel(_ context.Context, _ uint64, by domain.Side, code domain.CancelReasonCode, _ string, now time.Time) (bool, error) {
	m.requested = append(m.requested, code)
	return domain.CancelIsImmediate(by, m.order.Status, m.order.ShipDeadline, now), nil
}
func (m *memTrades) RespondCancel(context.Context, uint64, domain.Side, bool) error {
	m.responded++
	return nil
}
func (m *memTrades) AutoComplete(context.Context, uint64) (bool, error) {
	m.completed++
	m.order.Status = domain.OrderDelivered
	return true, nil
}

func setupTrade(buyerDemo, sellerDemo bool) (*TradeUsecase, *memTrades, *time.Time) {
	users := newFakeUsers()
	users.byUID["b"] = domain.User{ID: 100, FirebaseUID: "b", IsDemo: buyerDemo}
	users.byUID["s"] = domain.User{ID: 200, FirebaseUID: "s", IsDemo: sellerDemo}
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	deadline := now.Add(24 * time.Hour)
	trades := &memTrades{order: domain.Order{ID: 12, BuyerID: 100, SellerID: 200, Status: domain.OrderAwaitingShipment, ShipDeadline: &deadline}}
	uc := NewTradeUsecase(trades, &memReviews{}, users, func(context.Context, uint64) (domain.PublicProfile, error) { return domain.PublicProfile{}, nil },
		time.Minute, func() time.Time { return now })
	return uc, trades, &now
}

// S4: 取り消しの申請は、理由を選ぶ。reason_code がなければ other。自由記述は任意。
func TestRequestCancel_ReasonCode(t *testing.T) {
	ctx := context.Background()
	buyer := domain.User{ID: 100}
	uc, trades, _ := setupTrade(false, false)
	if err := uc.RequestCancel(ctx, buyer, 12, "not_as_described", ""); err != nil {
		t.Fatalf("reason without a note: %v", err)
	}
	if err := uc.RequestCancel(ctx, buyer, 12, "", "気が変わりました"); err != nil {
		t.Fatalf("no reason_code: %v", err)
	}
	if len(trades.requested) != 2 || trades.requested[0] != domain.CancelNotAsDescribed || trades.requested[1] != domain.CancelOther {
		t.Errorf("requested = %v", trades.requested)
	}
	if err := uc.RequestCancel(ctx, buyer, 12, "because", ""); codeOf(err) != "invalid_reason" || kindOf(err) != domain.KindBadRequest {
		t.Errorf("unknown reason: %v", err)
	}
	if err := uc.RequestCancel(ctx, domain.User{ID: 999}, 12, "other", ""); kindOf(err) != domain.KindNotFound {
		t.Errorf("outsider: %v", err)
	}
}

// S3: 発送の期限を過ぎていれば、購入者の申請はすぐに成立する（相手役の自動の同意にも頼らない）。
func TestRequestCancel_ImmediateAfterShipDeadline(t *testing.T) {
	ctx := context.Background()
	uc, trades, now := setupTrade(false, true)
	// 期限の前: 相手役の出品者が、すぐに同意する（いままでどおり）
	if err := uc.RequestCancel(ctx, domain.User{ID: 100}, 12, "mistake", ""); err != nil || trades.responded != 1 {
		t.Fatalf("before the deadline: %v responded=%d", err, trades.responded)
	}
	// 期限のあと: 申請だけで成立するので、同意は呼ばない
	*now = now.Add(48 * time.Hour)
	if err := uc.RequestCancel(ctx, domain.User{ID: 100}, 12, "not_shipped", ""); err != nil || trades.responded != 1 {
		t.Fatalf("after the deadline: %v responded=%d", err, trades.responded)
	}
}

// S2: 自動完了の仕事。まだ早ければ待ち、取り消しの申請に答えが出ていなければ完了しない。
func TestAutoComplete(t *testing.T) {
	ctx := context.Background()
	uc, trades, now := setupTrade(false, false)
	at := now.Add(9 * 24 * time.Hour)
	trades.order.Status, trades.order.AutoCompleteAt = domain.OrderShipped, &at
	err := uc.AutoComplete(ctx, 12)
	if !errors.Is(err, ErrNotYet) || trades.completed != 0 {
		t.Fatalf("too early: %v", err)
	}
	if w := NotYetWait(err); w < 9*24*time.Hour || w > 9*24*time.Hour+time.Minute {
		t.Errorf("wait = %v", w)
	}
	*now = at
	by := domain.SideBuyer
	trades.order.CancelRequestedBy = &by
	if err := uc.AutoComplete(ctx, 12); !errors.Is(err, ErrNotYet) || trades.completed != 0 {
		t.Fatalf("pending cancel request: %v", err)
	}
	trades.order.CancelRequestedBy = nil
	if err := uc.AutoComplete(ctx, 12); err != nil || trades.completed != 1 {
		t.Fatalf("auto complete: %v %d", err, trades.completed)
	}
	// もう受け取り済み・見つからない取引は、何もしない
	if err := uc.AutoComplete(ctx, 12); err != nil || trades.completed != 1 {
		t.Errorf("already delivered: %v", err)
	}
	if err := uc.AutoComplete(ctx, 999); err != nil {
		t.Errorf("missing order: %v", err)
	}
}

type memConvs struct {
	domain.ConversationRepository
	conv domain.Conversation
	sent []string
}

func (m *memConvs) Find(context.Context, uint64) (domain.Conversation, error) { return m.conv, nil }
func (m *memConvs) Send(_ context.Context, msg domain.Message) (domain.Message, error) {
	m.sent = append(m.sent, msg.Body)
	return msg, nil
}

// S5: 連絡先の交換と、アプリの外での支払いの話は、送る前に止める（保存しない）。普通の文は送れる。
func TestSend_MessageGuard(t *testing.T) {
	ctx := context.Background()
	users := newFakeUsers()
	users.byUID["s"] = domain.User{ID: 200, FirebaseUID: "s", DisplayName: "売る人"}
	convs := &memConvs{conv: domain.Conversation{ID: 3, BuyerID: 100, SellerID: 200, NegotiationStatus: domain.NegAgreed}}
	uc := NewConversationUsecase(convs, users)
	buyer := domain.User{ID: 100}
	for text, reason := range map[string]string{"LINEのIDを教えてください": "contact", "090-1234-5678 に電話ください": "contact", "PayPayで払ってもいいですか": "outside_payment"} {
		_, err := uc.Send(ctx, buyer, 3, text)
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "message_blocked" || de.Kind != domain.KindUnprocessable || de.Fields["reason"] != reason || de.Message == "" {
			t.Errorf("%q: %v", text, err)
		}
	}
	if len(convs.sent) != 0 {
		t.Fatalf("blocked messages must not be stored: %v", convs.sent)
	}
	for _, text := range []string{"よろしくお願いします。明日発送します。", "LINE のスタンプ柄です", "型番は 090-A です"} {
		if _, err := uc.Send(ctx, buyer, 3, text); err != nil {
			t.Errorf("%q should be sent: %v", text, err)
		}
	}
	if len(convs.sent) != 3 {
		t.Errorf("sent = %v", convs.sent)
	}
}

type memReports struct {
	created []domain.Report
	blocked []uint64
}

func (m *memReports) Parties(_ context.Context, target domain.ReportTarget, id uint64) (uint64, uint64, error) {
	if id != 12 {
		return 0, 0, domain.ErrNotFound
	}
	return 100, 200, nil
}
func (m *memReports) Create(_ context.Context, r domain.Report, block uint64) (uint64, error) {
	m.created, m.blocked = append(m.created, r), append(m.blocked, block)
	return uint64(len(m.created)), nil
}

// S6: 通報は、自分が当事者の対象だけ。「今後取引しない」を選ぶと、相手を避ける設定に入れる。
func TestReport(t *testing.T) {
	ctx := context.Background()
	reports := &memReports{}
	uc := NewReportUsecase(reports)
	rep := domain.Report{TargetType: domain.ReportOrder, TargetID: 12, ReasonCode: "not_shipped", Note: " 届きません "}
	// 購入者が通報して避ける → 相手（出品者）を避ける。出品者が通報 → 購入者を避ける
	if id, err := uc.Create(ctx, domain.User{ID: 100}, rep, true); err != nil || id != 1 || reports.blocked[0] != 200 || reports.created[0].ReporterID != 100 || reports.created[0].Note != "届きません" {
		t.Fatalf("buyer report = %d %v %+v", id, err, reports)
	}
	if _, err := uc.Create(ctx, domain.User{ID: 200}, rep, true); err != nil || reports.blocked[1] != 100 {
		t.Fatalf("seller report: %v %v", err, reports.blocked)
	}
	// 避けない通報は、記録だけ
	if _, err := uc.Create(ctx, domain.User{ID: 100}, rep, false); err != nil || reports.blocked[2] != 0 {
		t.Fatalf("report without block: %v %v", err, reports.blocked)
	}
	// 当事者でない対象・ない対象は「見つからない」。理由が決まったものでなければ 400
	if _, err := uc.Create(ctx, domain.User{ID: 999}, rep, true); kindOf(err) != domain.KindNotFound {
		t.Errorf("outsider: %v", err)
	}
	missing := rep
	missing.TargetID = 77
	if _, err := uc.Create(ctx, domain.User{ID: 100}, missing, true); kindOf(err) != domain.KindNotFound {
		t.Errorf("missing target: %v", err)
	}
	bad := rep
	bad.ReasonCode = "boring"
	if _, err := uc.Create(ctx, domain.User{ID: 100}, bad, true); codeOf(err) != "invalid_report" {
		t.Errorf("bad reason: %v", err)
	}
	if len(reports.created) != 3 {
		t.Errorf("created = %d", len(reports.created))
	}
}
