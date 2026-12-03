package usecase

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// TradeUsecase は、取引の画面（配送の状況・手数料と利益・キャンセルの申請）と、マイページの住所・支払い方法。
type TradeUsecase struct {
	trades  domain.TradeRepository
	reviews domain.ReviewRepository
	users   domain.UserRepository
	profile func(ctx context.Context, userID uint64) (domain.PublicProfile, error)
	step    time.Duration // 配送の状況が「発送中」「配達中」へ進む間隔
	now     func() time.Time
}

// NewTradeUsecase を作る。
func NewTradeUsecase(trades domain.TradeRepository, reviews domain.ReviewRepository, users domain.UserRepository,
	profile func(ctx context.Context, userID uint64) (domain.PublicProfile, error), step time.Duration, now func() time.Time) *TradeUsecase {
	return &TradeUsecase{trades: trades, reviews: reviews, users: users, profile: profile, step: step, now: now}
}

var (
	errOrderNotFound = domain.NewError(domain.KindNotFound, "not_found", "取引が見つかりません")
	errOrderState    = domain.NewError(domain.KindConflict, "order_state", "取引の状態が変わりました。画面を開き直してください")
)

// Address は住所（なければ nil）。
func (u *TradeUsecase) Address(ctx context.Context, user domain.User) (*domain.Address, error) {
	return u.trades.Address(ctx, user.ID)
}

// SetAddress は住所を登録する。
func (u *TradeUsecase) SetAddress(ctx context.Context, user domain.User, a domain.Address) (domain.Address, error) {
	a, err := domain.NormalizeAddress(a)
	if err != nil {
		return a, domain.NewError(domain.KindBadRequest, "invalid_address", err.Error())
	}
	return a, u.trades.SetAddress(ctx, user.ID, a)
}

// Payment は支払い方法（なければ空）。
func (u *TradeUsecase) Payment(ctx context.Context, user domain.User) (domain.PaymentMethod, string, error) {
	return u.trades.Payment(ctx, user.ID)
}

// SetPayment は支払い方法を登録する。カードは会社名と下4桁だけを受け取る。
func (u *TradeUsecase) SetPayment(ctx context.Context, user domain.User, m domain.PaymentMethod, brand, last4 string) (string, error) {
	label, err := domain.PaymentLabel(m, brand, strings.TrimSpace(last4))
	if err != nil {
		return "", domain.NewError(domain.KindBadRequest, "invalid_payment", err.Error())
	}
	return label, u.trades.SetPayment(ctx, user.ID, m, label)
}

// TradeView は取引の画面。手数料と利益は出品者にだけ、発送先は当事者にだけ見せる。
type TradeView struct {
	Order   domain.Order
	Role    domain.Side
	Stage   domain.ShipStage
	Partner domain.PublicProfile
	MyStars *uint8
	// 配送の状況の時刻（その段階に進んだとき）。まだなら nil
	ShippedAt, InTransitAt, OutForDeliveryAt, DeliveredAt *time.Time
	PartnerIsDemo                                         bool
}

func (u *TradeUsecase) find(ctx context.Context, user domain.User, id uint64) (domain.Order, domain.Side, error) {
	o, err := u.trades.FindOrder(ctx, id)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && o.BuyerID != user.ID && o.SellerID != user.ID) {
		return o, "", errOrderNotFound
	}
	if err != nil {
		return o, "", err
	}
	role := domain.SideBuyer
	if o.SellerID == user.ID {
		role = domain.SideSeller
	}
	return o, role, nil
}

func (u *TradeUsecase) isDemo(ctx context.Context, id uint64) bool {
	usr, err := u.users.FindByID(ctx, id)
	return err == nil && usr.IsDemo
}

// rateByDemo は、相手役（テスト用アカウント）から相手に星5の評価を付ける（受け取りのあと）。
func (u *TradeUsecase) rateByDemo(ctx context.Context, o domain.Order) {
	for _, id := range []uint64{o.BuyerID, o.SellerID} {
		if u.isDemo(ctx, id) {
			if err := u.reviews.Rate(ctx, o.ID, id, 5, "ありがとうございました。"); err != nil && !errors.Is(err, domain.ErrConflict) {
				slog.WarnContext(ctx, "auto rate failed", "order_id", o.ID, "error", err)
			}
		}
	}
}

// Trade は取引の画面。購入者が相手役で、配達中まで進んでいれば、相手役が受け取って評価する。
func (u *TradeUsecase) Trade(ctx context.Context, user domain.User, id uint64) (TradeView, error) {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return TradeView{}, err
	}
	now := u.now()
	if o.Status == domain.OrderShipped && domain.StageOf(o.Status, o.ShippedAt, now, u.step) == domain.StageOutForDel && u.isDemo(ctx, o.BuyerID) {
		if err := u.trades.Receive(ctx, o.ID, o.BuyerID); err == nil {
			u.rateByDemo(ctx, o)
			if o, _, err = u.find(ctx, user, id); err != nil {
				return TradeView{}, err
			}
		}
	}
	partnerID := o.SellerID
	if role == domain.SideSeller {
		partnerID = o.BuyerID
	}
	p, err := u.profile(ctx, partnerID)
	if err != nil {
		return TradeView{}, err
	}
	v := TradeView{Order: o, Role: role, Stage: domain.StageOf(o.Status, o.ShippedAt, now, u.step), Partner: p, PartnerIsDemo: u.isDemo(ctx, partnerID)}
	if os, err := u.reviews.ListOrders(ctx, user.ID); err == nil {
		for _, x := range os {
			if x.ID == o.ID {
				v.MyStars = x.MyStars
			}
		}
	}
	if o.ShippedAt != nil {
		s := *o.ShippedAt
		v.ShippedAt = &s
		at := func(n int) *time.Time {
			t := s.Add(time.Duration(n) * u.step)
			if o.Status == domain.OrderShipped && t.After(now) {
				return nil
			}
			if o.DeliveredAt != nil && t.After(*o.DeliveredAt) {
				return o.DeliveredAt
			}
			return &t
		}
		if o.Status != domain.OrderCancelled {
			v.InTransitAt, v.OutForDeliveryAt = at(1), at(2)
		}
	}
	v.DeliveredAt = o.DeliveredAt
	return v, nil
}

// Receive は、購入者が「受け取りました」を押す。出品者が相手役なら、相手役から評価する。
func (u *TradeUsecase) Receive(ctx context.Context, user domain.User, id uint64) error {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return err
	}
	if role != domain.SideBuyer {
		return domain.NewError(domain.KindForbidden, "buyer_only", "受け取りを押せるのは購入者だけです")
	}
	if err := u.trades.Receive(ctx, o.ID, user.ID); errors.Is(err, domain.ErrConflict) {
		return errOrderState
	} else if err != nil {
		return err
	}
	u.rateByDemo(ctx, o)
	return nil
}

// RequestCancel は、取引のキャンセルを申請する（理由は必須、500文字まで）。相手が相手役なら、すぐに同意する。
func (u *TradeUsecase) RequestCancel(ctx context.Context, user domain.User, id uint64, reason string) error {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > domain.MaxCancelReason {
		return domain.NewError(domain.KindBadRequest, "invalid_reason", "キャンセルの理由を500文字以内で入力してください")
	}
	if err := u.trades.RequestCancel(ctx, o.ID, role, reason); errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "cannot_cancel", "この取引は、いまキャンセルを申請できません")
	} else if err != nil {
		return err
	}
	partnerID, other := o.SellerID, domain.SideSeller
	if role == domain.SideSeller {
		partnerID, other = o.BuyerID, domain.SideBuyer
	}
	if u.isDemo(ctx, partnerID) {
		if err := u.trades.RespondCancel(ctx, o.ID, other, true); err != nil {
			slog.WarnContext(ctx, "auto cancel approve failed", "order_id", o.ID, "error", err)
		}
	}
	return nil
}

// RespondCancel は、相手の申請に同意するか断る。
func (u *TradeUsecase) RespondCancel(ctx context.Context, user domain.User, id uint64, approve bool) error {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return err
	}
	if err := u.trades.RespondCancel(ctx, o.ID, role, approve); errors.Is(err, domain.ErrConflict) {
		return errOrderState
	} else if err != nil {
		return err
	}
	return nil
}

// StageOf は、いまの配送の状況。
func (u *TradeUsecase) StageOf(o domain.Order) domain.ShipStage {
	return domain.StageOf(o.Status, o.ShippedAt, u.now(), u.step)
}
