package usecase

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// TradeUsecase は、取引の画面（配送の状況・手数料と利益・キャンセルの申請）と、マイページの住所・支払い方法。
type TradeUsecase struct {
	trades  domain.TradeRepository
	reviews domain.ReviewRepository
	users   domain.UserRepository
	profile func(ctx context.Context, userID uint64) (domain.PublicProfile, error)
	items   domain.ItemRepository // 取引の画面に、買った（売った）商品の写真・説明・項目を出す。nil なら出さない（WithItems）
	step    time.Duration         // 配送の状況が「発送中」「配達中」へ進む間隔
	now     func() time.Time
}

// WithItems は、取引の画面に商品の詳細（写真の全枚数・説明・項目）を出すための読み口を渡す（12/7）。
func (u *TradeUsecase) WithItems(items domain.ItemRepository) *TradeUsecase {
	u.items = items
	return u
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

// Address は住所。まだ登録していなければ、デモ用の見本の住所を登録して返す（12/7: デモなので、そのまま購入まで進めるようにする）。
// 購入手続きの画面は、購入の前にこれを読むので、購入のときには住所がある。
func (u *TradeUsecase) Address(ctx context.Context, user domain.User) (*domain.Address, error) {
	a, err := u.trades.Address(ctx, user.ID)
	if err != nil || a != nil {
		return a, err
	}
	d := domain.DefaultBuyerAddress(user.DisplayName)
	if err := u.trades.SetAddress(ctx, user.ID, d); err != nil {
		return nil, err
	}
	return &d, nil
}

// SetAddress は住所を登録する。
func (u *TradeUsecase) SetAddress(ctx context.Context, user domain.User, a domain.Address) (domain.Address, error) {
	a, err := domain.NormalizeAddress(a)
	if err != nil {
		return a, domain.NewError(domain.KindBadRequest, "invalid_address", err.Error())
	}
	return a, u.trades.SetAddress(ctx, user.ID, a)
}

// Payment は支払い方法。まだ登録していなければ、デモ用のカード（VISA の下4桁 4242）を登録して返す（12/7。住所と同じ理由）。
func (u *TradeUsecase) Payment(ctx context.Context, user domain.User) (domain.PaymentMethod, string, error) {
	m, label, err := u.trades.Payment(ctx, user.ID)
	if err != nil || m != "" {
		return m, label, err
	}
	label, err = domain.PaymentLabel(domain.PayCard, domain.DefaultPaymentBrand, domain.DefaultPaymentLast4)
	if err != nil {
		return "", "", err
	}
	if err := u.trades.SetPayment(ctx, user.ID, domain.PayCard, label); err != nil {
		return "", "", err
	}
	return domain.PayCard, label, nil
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
	// 配送の状況の時刻（その段階に進んだとき）。まだなら nil
	ShippedAt, InTransitAt, OutForDeliveryAt, DeliveredAt *time.Time
	PartnerIsDemo                                         bool
	// Item は、取引した商品の詳細（何を買ったか・売ったかが分かるように）。読めなければ nil
	Item *domain.ItemDetail
	// MyRating は自分が相手に付けた評価（まだなら nil）。CanRate は、終わっていて、受け付け中で、まだ自分が評価していないか
	MyRating *domain.Rating
	CanRate  bool
	// PartnerRating は、この取引で相手が自分に付けた評価（公開前・未評価なら nil）
	PartnerRating *domain.Rating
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

// Trade は取引の画面。購入者が相手役で、配達中まで進んでいれば、相手役が受け取る。
func (u *TradeUsecase) Trade(ctx context.Context, user domain.User, id uint64) (TradeView, error) {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return TradeView{}, err
	}
	now := u.now()
	if o.Status == domain.OrderShipped && domain.StageOf(o.Status, o.ShippedAt, now, u.step) == domain.StageOutForDel && u.isDemo(ctx, o.BuyerID) {
		if err := u.trades.Receive(ctx, o.ID, o.BuyerID); err == nil {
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
	if v.MyRating, err = u.trades.RatingBy(ctx, o.ID, user.ID); err != nil {
		return TradeView{}, err
	}
	v.CanRate = domain.CanRate(o.Status, v.MyRating, o.DeliveredAt, now)
	// 相手が付けた評価は、公開されてから見せる（両方が評価し終えたか、受け付けが終わったとき。先に見て仕返しするのを避ける）
	theirs, err := u.trades.RatingBy(ctx, o.ID, partnerID)
	if err != nil {
		return TradeView{}, err
	}
	if theirs != nil && o.Status == domain.OrderDelivered && domain.RatingPublic(v.MyRating != nil, o.DeliveredAt, now) {
		v.PartnerRating = theirs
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
	if u.items != nil {
		// 商品が消されていても、取引の画面は出す（詳細だけ出さない）
		if d, err := u.items.FindDetail(ctx, o.ItemID); err == nil {
			v.Item = &d
		} else if !errors.Is(err, domain.ErrNotFound) {
			return TradeView{}, err
		}
	}
	return v, nil
}

// Receive は、購入者が「受け取りました」を押す。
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
	return nil
}

var (
	errInvalidRating = domain.NewError(domain.KindBadRequest, "invalid_rating", "評価は星1〜5で選んでください（ひとことは200文字まで）")
	errNotDelivered  = domain.NewError(domain.KindConflict, "not_delivered", "評価は、取引が終わってからできます")
	errAlreadyRated  = domain.NewError(domain.KindConflict, "already_rated", "この取引は評価済みです")
	errRatingClosed  = domain.NewError(domain.KindConflict, "rating_closed", "評価の受け付けは終わりました（受け取りから14日まで）")
)

// demoRatingComments は、相手役（テスト用アカウント）が付ける評価のひとこと。毎回同じにならないよう、取引ごとに選ぶ。
// ratee（評価される人）の立場に合う文だけを使う（購入者には受け取りの連絡、出品者には発送や梱包のこと）。
var demoRatingComments = map[domain.Side][]string{
	domain.SideBuyer: {
		"ありがとうございました。",
		"すぐに受け取りの連絡をいただき、安心してお取引できました。",
		"スムーズなお取引でした。また機会があればよろしくお願いします。",
		"丁寧なメッセージをありがとうございました。気持ちよくお取引できました。",
		"お支払いから受け取りまで、とてもスムーズでした。",
	},
	domain.SideSeller: {
		"ありがとうございました。",
		"丁寧に梱包していただき、きれいな状態で届きました。",
		"すぐに発送していただき助かりました。",
		"説明どおりの状態で、満足しています。またよろしくお願いします。",
		"やりとりが分かりやすく、安心してお取引できました。",
	},
}

// demoRatingComment は、取引ごとに決まった（毎回変わらない）文を選ぶ。ratee は評価される人の立場。
func demoRatingComment(orderID uint64, ratee domain.Side) string {
	list := demoRatingComments[ratee]
	if len(list) == 0 {
		return "ありがとうございました。"
	}
	return list[orderID%uint64(len(list))]
}

// Rate は、取引の相手を評価する（星1〜5、ひとことは任意で200文字まで）。
// 取引が終わったあと（受け取り済み。自動完了を含む）の14日間に、当事者がそれぞれ1回だけ。
// ひとことにも、メッセージと同じ検出（連絡先の交換・アプリの外での支払い）をかける。
// 相手が相手役なら、相手役からも星5を付ける（来場者が、評価される側も試せるように）。
func (u *TradeUsecase) Rate(ctx context.Context, user domain.User, id uint64, stars int, comment string) error {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return err
	}
	rating, ok := domain.NormalizeRating(stars, comment)
	if !ok {
		return errInvalidRating
	}
	if reason, blocked := domain.CheckMessage(rating.Comment); blocked {
		return domain.MessageBlockedError(reason)
	}
	switch err := u.trades.Rate(ctx, o.ID, user.ID, rating, u.now()); {
	case errors.Is(err, domain.ErrNotFound):
		return errOrderNotFound
	case errors.Is(err, domain.ErrNotDelivered):
		return errNotDelivered
	case errors.Is(err, domain.ErrAlreadyRated):
		return errAlreadyRated
	case errors.Is(err, domain.ErrRatingClosed):
		return errRatingClosed
	case err != nil:
		return err
	}
	partnerID := o.SellerID
	if role == domain.SideSeller {
		partnerID = o.BuyerID
	}
	if u.isDemo(ctx, partnerID) {
		// 相手役が評価するのは、この人（role の側）。その立場に合う文を選ぶ
		err := u.trades.Rate(ctx, o.ID, partnerID, domain.Rating{Stars: 5, Comment: demoRatingComment(o.ID, role)}, u.now())
		if err != nil && !errors.Is(err, domain.ErrAlreadyRated) {
			slog.WarnContext(ctx, "auto rate failed", "order_id", o.ID, "error", err)
		}
	}
	return nil
}

// RequestCancel は、取引の取り消しを申請する（受け取りの前まで。理由を選ぶ。ひとことは任意で500文字まで）。
// 購入者の申請で、未発送のまま発送の期限を過ぎていれば、相手の同意なしで成立して全額が戻る。
// 相手が相手役なら、すぐに同意する。
func (u *TradeUsecase) RequestCancel(ctx context.Context, user domain.User, id uint64, reasonCode, reason string) error {
	o, role, err := u.find(ctx, user, id)
	if err != nil {
		return err
	}
	code, reason, ok := domain.NormalizeCancelReason(reasonCode, reason)
	if !ok {
		return domain.NewError(domain.KindBadRequest, "invalid_reason", "取り消しの理由を選んでください（ひとことは500文字まで）")
	}
	immediate, err := u.trades.RequestCancel(ctx, o.ID, role, code, reason, u.now())
	if errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "cannot_cancel", "この取引は、いまキャンセルを申請できません")
	} else if err != nil {
		return err
	}
	if immediate {
		return nil // 発送の期限を過ぎていたので、相手の同意なしで成立した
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

// SettleUnansweredCancels は、答えのないまま期限を過ぎた取り消しの申請を、申請どおりに成立させる（tick ごとの見回り。12/8）。
// 申請から3日たっても相手が答えないとき、または購入者の申請で、未発送のまま発送の期限を過ぎたとき。成立させた数を返す。
func (u *TradeUsecase) SettleUnansweredCancels(ctx context.Context, limit int) (int, error) {
	now := u.now()
	ids, err := u.trades.UnansweredCancels(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		ok, err := u.trades.SettleUnansweredCancel(ctx, id, now)
		if err != nil {
			return n, err
		}
		if ok {
			n++
			slog.InfoContext(ctx, "unanswered cancel settled", "order_id", id)
		}
	}
	return n, nil
}

// AutoComplete は、発送から一定の日数（既定 9日）がたった取引を、自動で受け取り済みにする（auto_complete_order の job）。
// 購入者が押し忘れても、出品者の売上が止まらないようにする。取り消しの申請に答えが出ていなければ、出るまで待つ。
func (u *TradeUsecase) AutoComplete(ctx context.Context, orderID uint64) error {
	o, err := u.trades.FindOrder(ctx, orderID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch action, wait := domain.AutoCompleteDecision(o.Status, o.CancelRequestedBy != nil, o.AutoCompleteAt, u.now()); action {
	case domain.AutoCompleteWait:
		return NotYetError{Wait: wait}
	case domain.AutoCompleteNow:
		ok, err := u.trades.AutoComplete(ctx, o.ID)
		if err == nil && ok {
			slog.InfoContext(ctx, "order auto completed", "order_id", o.ID)
		}
		return err
	}
	return nil
}

// StageOf は、いまの配送の状況。
func (u *TradeUsecase) StageOf(o domain.Order) domain.ShipStage {
	return domain.StageOf(o.Status, o.ShippedAt, u.now(), u.step)
}
