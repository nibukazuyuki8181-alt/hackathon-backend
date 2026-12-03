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

// NegotiationUsecase は交渉（X3）。交渉係（Gemini）が1手ずつ出し、Go の審判が確かめてから記録する。
type NegotiationUsecase struct {
	negs       domain.NegotiationRepository
	items      domain.ItemRepository
	intents    domain.IntentRepository
	categories domain.CategoryRepository
	agents     domain.NegotiationAgents
	expiry     time.Duration
	now        func() time.Time

	reviews     domain.ReviewRepository
	users       domain.UserRepository
	autoApprove bool // テスト用アカウント側は自動で承認する（FEATURE_DEMO_AUTO_APPROVE）
}

// WithReview は、確認（承認・見送り・期限切れ）と取引に使う依存を足す。
func (u *NegotiationUsecase) WithReview(reviews domain.ReviewRepository, users domain.UserRepository, autoApprove bool) *NegotiationUsecase {
	u.reviews, u.users, u.autoApprove = reviews, users, autoApprove
	return u
}

// NewNegotiationUsecase を作る。expiry は、まとまってから確認までの期限（3日ルール）。
func NewNegotiationUsecase(negs domain.NegotiationRepository, items domain.ItemRepository, intents domain.IntentRepository,
	categories domain.CategoryRepository, agents domain.NegotiationAgents, expiry time.Duration, now func() time.Time) *NegotiationUsecase {
	return &NegotiationUsecase{negs: negs, items: items, intents: intents, categories: categories, agents: agents, expiry: expiry, now: now}
}

func (u *NegotiationUsecase) categoryName(ctx context.Context, id uint32) string {
	cats, err := u.categories.List(ctx)
	if err != nil {
		return ""
	}
	for _, c := range cats {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

// Turn は、交渉の1手を進める（negotiate_turn の job）。
// 審判に違反と判定されたら理由を伝えて1回だけ出し直させ、それでも違反なら不成立にする。
// Gemini が2回続けて失敗しても不成立にする（交渉が止まったままにならないように）。
func (u *NegotiationUsecase) Turn(ctx context.Context, negID uint64) error {
	n, err := u.negs.Find(ctx, negID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if n.Status != domain.NegRunning {
		return nil
	}
	item, err := u.items.FindDetail(ctx, n.ItemID)
	if err != nil {
		return err
	}
	intent, err := u.intents.Find(ctx, n.IntentID)
	if err != nil {
		return err
	}
	itemView := domain.NewItemPublicView(item, u.categoryName(ctx, item.CategoryID))
	intentView := domain.NewIntentPublicView(intent)
	side := n.NextTurn
	ref := domain.RefereeInput{Side: side, Negotiation: n, MaxPrice: intent.MaxPrice, MinPrice: item.MinPrice}
	for _, a := range item.Attributes {
		if a.Value != nil {
			ref.KnownValues = append(ref.KnownValues, *a.Value)
		}
	}
	roundsLeft := n.MaxRounds - n.Round
	instruction, err := u.negs.LatestInstruction(ctx, negID, side)
	if err != nil {
		return err
	}

	var mv domain.Move
	var version, feedback string
	for attempt := 0; ; attempt++ {
		if side == domain.SideBuyer {
			mv, version, err = u.agents.BuyerMove(ctx, domain.BuyerView{Intent: intentView, MaxPrice: intent.MaxPrice, Style: intent.NegotiationStyle,
				Item: itemView, History: n.Messages, RoundsLeft: roundsLeft, Feedback: feedback, Instruction: instruction})
		} else {
			mv, version, err = u.agents.SellerMove(ctx, domain.SellerView{Item: itemView, MinPrice: item.MinPrice, Style: item.NegotiationStyle,
				Intent: intentView, History: n.Messages, RoundsLeft: roundsLeft, Feedback: feedback, Instruction: instruction})
		}
		if err != nil {
			slog.WarnContext(ctx, "agent failed", "negotiation_id", negID, "side", side, "attempt", attempt, "error", err)
			if errors.Is(err, domain.ErrAIBusy) {
				// AI が混んでいるだけなので、不成立にせず、少し待ってこの発言からやり直す
				return domain.ErrAIBusy
			}
			if attempt >= 1 {
				return u.negs.Fail(ctx, negID, "交渉係の呼び出しに続けて失敗")
			}
			continue
		}
		v := domain.CheckMove(ref, mv)
		if v == "" {
			break
		}
		slog.InfoContext(ctx, "referee rejected move", "negotiation_id", negID, "side", side, "attempt", attempt, "reason", v)
		if attempt >= 1 {
			return u.negs.Fail(ctx, negID, "ルール違反の繰り返し: "+v)
		}
		feedback = v
	}

	out := domain.Advance(n, side, mv)
	var expires *time.Time
	if out.Status == domain.NegAgreed {
		e := u.now().Add(u.expiry)
		expires = &e
	}
	err = u.negs.Record(ctx, negID, side, mv, version, out, expires)
	if errors.Is(err, domain.ErrConflict) {
		return nil // ほかの処理が先に進めた
	}
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "negotiation move", "negotiation_id", negID, "side", side, "action", mv.Action, "status", out.Status)
	if out.Status == domain.NegAgreed {
		u.autoApproveDemo(ctx, n)
	}
	return nil
}

// autoApproveDemo は、テスト用アカウント側の承認を自動で行う（デモで1人でも流れを見せられるように）。
func (u *NegotiationUsecase) autoApproveDemo(ctx context.Context, n domain.Negotiation) {
	if !u.autoApprove || u.reviews == nil || u.users == nil {
		return
	}
	for side, id := range map[domain.Side]uint64{domain.SideBuyer: n.BuyerID, domain.SideSeller: n.SellerID} {
		usr, err := u.users.FindByID(ctx, id)
		if err != nil || !usr.IsDemo {
			continue
		}
		res, err := u.reviews.Approve(ctx, n.ID, side)
		if err != nil {
			slog.WarnContext(ctx, "auto approve failed", "negotiation_id", n.ID, "side", side, "error", err)
			continue
		}
		if res.Completed {
			u.autoRateDemo(ctx, n.ID)
		}
	}
}

var (
	errNotAgreed = domain.NewError(domain.KindConflict, "not_agreed", "この交渉は、もう確認できる状態ではありません")
	errSoldOut   = domain.NewError(domain.KindConflict, "already_sold", "この商品はすでに売れました")
)

// Approve は「この内容で購入する／売る」。双方そろうと取引が成立する。
func (u *NegotiationUsecase) Approve(ctx context.Context, user domain.User, id uint64) (domain.ApproveResult, error) {
	v, err := u.View(ctx, user, id)
	if err != nil {
		return domain.ApproveResult{}, err
	}
	if v.Negotiation.Status != domain.NegAgreed {
		return domain.ApproveResult{}, errNotAgreed
	}
	res, err := u.reviews.Approve(ctx, id, v.Role)
	if errors.Is(err, domain.ErrConflict) {
		return res, errSoldOut
	}
	if err == nil && res.Completed {
		u.autoRateDemo(ctx, id)
	}
	return res, err
}

// Decline は「見送る」。出品と探しものは募集中に戻り、別の相手を探し直す。
func (u *NegotiationUsecase) Decline(ctx context.Context, user domain.User, id uint64) error {
	if _, err := u.View(ctx, user, id); err != nil {
		return err
	}
	if err := u.reviews.Decline(ctx, id); errors.Is(err, domain.ErrConflict) {
		return errNotAgreed
	} else if err != nil {
		return err
	}
	return nil
}

// Expire は、確認の期限（3日）を過ぎた交渉を終わらせる（expire_negotiation の job）。期限が延びていれば何もしない。
func (u *NegotiationUsecase) Expire(ctx context.Context, id uint64) error {
	ok, err := u.reviews.Expire(ctx, id, u.now())
	if err == nil && ok {
		slog.InfoContext(ctx, "negotiation expired", "negotiation_id", id)
	}
	return err
}

// ReviewInfo は、取引内容の確認の画面に出す情報。
type ReviewInfo struct {
	MyApproved      bool
	PartnerApproved bool
	PriceChanged    bool // まとまったあと、出品者が金額を変えた
	Unconfirmed     []string
	Partner         domain.PublicProfile
}

// Review は確認の画面の情報。当事者だけ。
func (u *NegotiationUsecase) Review(ctx context.Context, user domain.User, v NegotiationView) (ReviewInfo, error) {
	b, s, unconfirmed, err := u.reviews.Approvals(ctx, v.Negotiation.ID)
	if err != nil {
		return ReviewInfo{}, err
	}
	partnerID := v.Negotiation.SellerID
	my, partner := b, s
	if v.Role == domain.SideSeller {
		partnerID, my, partner = v.Negotiation.BuyerID, s, b
	}
	p, err := u.Profile(ctx, partnerID)
	if err != nil {
		return ReviewInfo{}, err
	}
	if unconfirmed == nil {
		unconfirmed = []string{}
	}
	changed, err := u.reviews.PriceChanged(ctx, v.Negotiation.ID)
	if err != nil {
		return ReviewInfo{}, err
	}
	return ReviewInfo{MyApproved: my, PartnerApproved: partner, Unconfirmed: unconfirmed, Partner: p, PriceChanged: changed}, nil
}

// Profile は、取引の相手に見せてよいプロフィール。
func (u *NegotiationUsecase) Profile(ctx context.Context, userID uint64) (domain.PublicProfile, error) {
	usr, err := u.users.FindByID(ctx, userID)
	if err != nil {
		return domain.PublicProfile{}, err
	}
	n, err := u.users.CompletedTrades(ctx, userID)
	if err != nil {
		return domain.PublicProfile{}, err
	}
	avg, count, err := u.users.RatingSummary(ctx, userID)
	if err != nil {
		return domain.PublicProfile{}, err
	}
	return domain.PublicProfile{DisplayName: usr.DisplayName, Bio: usr.Bio, AvatarName: usr.AvatarName, CompletedTrades: n,
		RatingAvg: avg, RatingCount: count}, nil
}

// ChangePrice は、まとまった金額を出品者が変える（承認の前に、メッセージで相談した結果を反映できるように）。
// 出品者はその金額で承認したことになり、購入者はもう一度確かめて承認する。
func (u *NegotiationUsecase) ChangePrice(ctx context.Context, user domain.User, id uint64, price int64) error {
	v, err := u.View(ctx, user, id)
	if err != nil {
		return err
	}
	if v.Role != domain.SideSeller {
		return domain.NewError(domain.KindForbidden, "seller_only", "金額を変えられるのは出品者だけです")
	}
	if v.Negotiation.Status != domain.NegAgreed {
		return errNotAgreed
	}
	p, err := validatePrice(price)
	if err != nil {
		return err
	}
	if err := u.reviews.ChangePrice(ctx, id, p); errors.Is(err, domain.ErrConflict) {
		return errNotAgreed
	} else if err != nil {
		return err
	}
	// 相手役（テスト用の買い手）は、自分の予算の範囲なら自動で承認する
	if buyer, err := u.users.FindByID(ctx, v.Negotiation.BuyerID); err == nil && buyer.IsDemo && u.autoApprove {
		if in, err := u.intents.Find(ctx, v.Negotiation.IntentID); err == nil && p <= in.MaxPrice {
			if res, err := u.reviews.Approve(ctx, id, domain.SideBuyer); err == nil && res.Completed {
				u.autoRateDemo(ctx, id)
			}
		}
	}
	return nil
}

// Rate は、取引の相手を評価する（星1〜5、ひとことは200文字まで、1回だけ）。
func (u *NegotiationUsecase) Rate(ctx context.Context, user domain.User, orderID uint64, stars int, comment string) error {
	if stars < 1 || stars > 5 {
		return domain.NewError(domain.KindBadRequest, "invalid_stars", "評価は星1〜5で選んでください")
	}
	comment = strings.TrimSpace(comment)
	if utf8.RuneCountInString(comment) > domain.MaxRatingComment {
		return domain.NewError(domain.KindBadRequest, "comment_too_long", "ひとことは200文字以内で入力してください")
	}
	err := u.reviews.Rate(ctx, orderID, user.ID, uint8(stars), comment)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return domain.NewError(domain.KindNotFound, "not_found", "取引が見つかりません")
	case errors.Is(err, domain.ErrConflict):
		return domain.NewError(domain.KindConflict, "already_rated", "この取引は評価済みです")
	}
	return err
}

// autoRateDemo は、取引が成立したとき、相手役（テスト用アカウント）から相手に星5の評価を付ける。
func (u *NegotiationUsecase) autoRateDemo(ctx context.Context, negID uint64) {
	if u.reviews == nil || u.users == nil {
		return
	}
	o, err := u.reviews.FindOrderByNegotiation(ctx, negID)
	if err != nil {
		return
	}
	for _, id := range []uint64{o.BuyerID, o.SellerID} {
		if usr, err := u.users.FindByID(ctx, id); err == nil && usr.IsDemo {
			if err := u.reviews.Rate(ctx, o.ID, id, 5, "ありがとうございました。"); err != nil && !errors.Is(err, domain.ErrConflict) {
				slog.WarnContext(ctx, "auto rate failed", "order_id", o.ID, "error", err)
			}
		}
	}
}

// OrderView は取引の一覧の1行。
type OrderView struct {
	Order   domain.Order
	Role    domain.Side
	Partner domain.PublicProfile
}

// Orders は自分の取引（購入と売却）。
func (u *NegotiationUsecase) Orders(ctx context.Context, user domain.User) ([]OrderView, error) {
	os, err := u.reviews.ListOrders(ctx, user.ID)
	if err != nil {
		return nil, err
	}
	out := make([]OrderView, 0, len(os))
	for _, o := range os {
		role, partnerID := domain.SideBuyer, o.SellerID
		if o.SellerID == user.ID {
			role, partnerID = domain.SideSeller, o.BuyerID
		}
		p, err := u.Profile(ctx, partnerID)
		if err != nil {
			return nil, err
		}
		out = append(out, OrderView{Order: o, Role: role, Partner: p})
	}
	return out, nil
}

// Ship は出品者の「発送した」。
func (u *NegotiationUsecase) Ship(ctx context.Context, user domain.User, orderID uint64) error {
	err := u.reviews.Ship(ctx, orderID, user.ID)
	if errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "cannot_ship", "この取引は発送の操作ができません")
	}
	return err
}

// NegotiationView は、当事者に見せる交渉の経過。相手の非公開の金額や理由は入らない。
type NegotiationView struct {
	Negotiation domain.Negotiation
	Role        domain.Side
	Item        domain.ItemDetail
}

var errNegotiationNotFound = domain.NewError(domain.KindNotFound, "not_found", "交渉が見つかりません")

// View は交渉の経過。当事者以外は「見つからない」と同じにする。
func (u *NegotiationUsecase) View(ctx context.Context, user domain.User, id uint64) (NegotiationView, error) {
	n, err := u.negs.Find(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return NegotiationView{}, errNegotiationNotFound
	}
	if err != nil {
		return NegotiationView{}, err
	}
	var role domain.Side
	switch user.ID {
	case n.BuyerID:
		role = domain.SideBuyer
	case n.SellerID:
		role = domain.SideSeller
	default:
		return NegotiationView{}, errNegotiationNotFound
	}
	item, err := u.items.FindDetail(ctx, n.ItemID)
	if err != nil {
		return NegotiationView{}, err
	}
	// 理由は自分の側も含めて画面には出さない（記録用）
	for i := range n.Messages {
		n.Messages[i].Move.Reason = ""
	}
	return NegotiationView{Negotiation: n, Role: role, Item: item}, nil
}

// List は、その人が当事者の交渉（ホームの表示用）。
func (u *NegotiationUsecase) List(ctx context.Context, user domain.User) ([]NegotiationView, error) {
	ns, err := u.negs.ListByUser(ctx, user.ID, 30)
	if err != nil {
		return nil, err
	}
	out := make([]NegotiationView, 0, len(ns))
	for _, n := range ns {
		item, err := u.items.FindDetail(ctx, n.ItemID)
		if err != nil {
			continue
		}
		role := domain.SideBuyer
		if n.SellerID == user.ID {
			role = domain.SideSeller
		}
		out = append(out, NegotiationView{Negotiation: n, Role: role, Item: item})
	}
	return out, nil
}

// Redo は「条件を変えて交渉し直す」。まとまったあと・確認の前に、各側1回だけ。
// 希望金額は本人の範囲内かを確かめ、指示は自分の側の交渉係にだけ渡す（相手には見せない）。
func (u *NegotiationUsecase) Redo(ctx context.Context, user domain.User, id uint64, in domain.Instruction) error {
	v, err := u.View(ctx, user, id)
	if err != nil {
		return err
	}
	if v.Negotiation.Status != domain.NegAgreed {
		return errNotAgreed
	}
	intent, err := u.intents.Find(ctx, v.Negotiation.IntentID)
	if err != nil {
		return err
	}
	in.Note = strings.TrimSpace(in.Note)
	if msg := domain.CheckInstruction(v.Role, in, intent.MaxPrice, v.Item.MinPrice); msg != "" {
		return domain.NewError(domain.KindBadRequest, "invalid_redo", msg)
	}
	err = u.negs.Redo(ctx, id, v.Role, in)
	if errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "redo_limit", "交渉し直すは、1回の交渉につき1回までです")
	}
	return err
}

// RedoAvailable は、その人がまだ交渉し直すを使えるか。
func (u *NegotiationUsecase) RedoAvailable(ctx context.Context, v NegotiationView) bool {
	if v.Negotiation.Status != domain.NegAgreed {
		return false
	}
	b, s, err := u.negs.RedoUsed(ctx, v.Negotiation.ID)
	if err != nil {
		return false
	}
	if v.Role == domain.SideBuyer {
		return !b
	}
	return !s
}
