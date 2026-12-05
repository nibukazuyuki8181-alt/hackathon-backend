package usecase

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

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
	autoApprove bool              // 相手役（テスト用アカウント）の買い手は自動で購入する（FEATURE_DEMO_AUTO_APPROVE）
	terms       domain.TradeTerms // 発送の期限・自動完了までの日数
}

// WithTerms は、取引の期限（発送の期限・自動完了までの日数）を決める。決めなければ既定（7日・9日）。
func (u *NegotiationUsecase) WithTerms(t domain.TradeTerms) *NegotiationUsecase {
	u.terms = t
	return u
}

// shipDeadline は、いま購入が確定したときの発送の期限。
func (u *NegotiationUsecase) shipDeadline() time.Time {
	return u.now().Add(u.terms.OrDefault().ShipWithin)
}

// autoCompleteAt は、いま発送したときに、受け取りの確認がなくても自動で完了する日時。
func (u *NegotiationUsecase) autoCompleteAt() time.Time {
	return u.now().Add(u.terms.OrDefault().AutoCompleteAfter)
}

// WithReview は、確認（購入・見送り・期限切れ）と取引に使う依存を足す。
func (u *NegotiationUsecase) WithReview(reviews domain.ReviewRepository, users domain.UserRepository, autoApprove bool) *NegotiationUsecase {
	u.reviews, u.users, u.autoApprove = reviews, users, autoApprove
	return u
}

// NewNegotiationUsecase を作る。expiry は、まとまってから購入者が承認するまでの期限（3日ルール）。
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
// Gemini の出力が2回続けて使えなくても不成立にする（交渉が止まったままにならないように）。
// ただし、混雑・タイムアウト・通信エラー（ErrAIBusy）はあとでやり直し、設定の誤り（ErrAIConfig）は仕事の失敗にして、交渉は閉じない。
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
	if item.MinPrice == nil {
		// 「これ以上なら売る」が空欄のまま始まっていた交渉は続けない（下限を守れないので）。持ち主に金額を決めてもらう
		return u.negs.Fail(ctx, negID, "出品の金額が空欄")
	}
	itemView := domain.NewItemPublicView(item, u.categoryName(ctx, item.CategoryID))
	intentView := domain.NewIntentPublicView(intent)
	side := n.NextTurn
	ref := domain.RefereeInput{Side: side, Negotiation: n, MaxPrice: intent.MaxPrice, MinPrice: *item.MinPrice}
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
			mv, version, err = u.agents.SellerMove(ctx, domain.SellerView{Item: itemView, MinPrice: *item.MinPrice, Style: item.NegotiationStyle,
				Intent: intentView, History: n.Messages, RoundsLeft: roundsLeft, Feedback: feedback, Instruction: instruction})
		}
		if err != nil {
			slog.WarnContext(ctx, "agent failed", "negotiation_id", negID, "side", side, "attempt", attempt, "error", err)
			if errors.Is(err, domain.ErrAIBusy) {
				// AI が混んでいる・時間切れ・通信エラーなので、不成立にせず、少し待ってこの発言からやり直す
				return domain.ErrAIBusy
			}
			if errors.Is(err, domain.ErrAIConfig) {
				// 設定の誤り（モデル名・権限 など）。交渉の出来とは関係がないので交渉は閉じず、仕事の失敗にする
				return err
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
	if domain.StaleAccept(ref, mv) {
		// 交渉の途中で、相手が自分の金額（これ以上なら売る／これ以下なら買う）を変えたので、前の提示はもう有効でない。
		// その提示ではまとめず、この交渉は終わらせる（相手の新しい金額は、交渉係にも画面にも伝えない）
		return u.negs.Fail(ctx, negID, "金額の変更で、受け入れた提示が有効でなくなった")
	}

	out := domain.Advance(n, side, mv)
	var expires *time.Time
	if out.Status == domain.NegAgreed {
		e := u.now().Add(u.expiry)
		expires = &e
	}
	err = u.negs.Record(ctx, negID, side, len(n.Messages), mv, version, out, expires)
	if errors.Is(err, domain.ErrConflict) {
		return nil // ほかの処理が先に進めた
	}
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "negotiation move", "negotiation_id", negID, "side", side, "action", mv.Action, "status", out.Status)
	if out.Status == domain.NegAgreed && out.Agreed != nil {
		u.autoApproveDemo(ctx, n, *out.Agreed)
	}
	return nil
}

// autoApproveDemo は、購入者が相手役（テスト用アカウント）なら、まとまった金額ですぐに購入する
// （デモで1人でも流れを見せられるように。相手役は住所・支払い方法がなくても通す）。
// 出品者が相手役のときは、何もしなくてよい（出品者の承認はない）。
func (u *NegotiationUsecase) autoApproveDemo(ctx context.Context, n domain.Negotiation, agreed uint32) {
	if !u.autoApprove || u.reviews == nil || u.users == nil {
		return
	}
	buyer, err := u.users.FindByID(ctx, n.BuyerID)
	if err != nil || !buyer.IsDemo {
		return
	}
	if _, err := u.reviews.Approve(ctx, n.ID, agreed, false, u.shipDeadline()); err != nil {
		slog.WarnContext(ctx, "auto purchase failed", "negotiation_id", n.ID, "error", err)
		return
	}
	u.afterOrderDemo(ctx, n.ID)
}

var (
	errNotAgreed       = domain.NewError(domain.KindConflict, "not_agreed", "この交渉は、もう確認できる状態ではありません")
	errSoldOut         = domain.NewError(domain.KindConflict, "already_sold", "この商品はすでに売れました")
	errItemUnavailable = domain.NewError(domain.KindConflict, "item_unavailable", "この商品は、いま購入できません")
	errBuyerOnly       = domain.NewError(domain.KindForbidden, "buyer_only", "この操作ができるのは購入者だけです")
	errPriceChanged    = domain.NewError(domain.KindConflict, "price_changed", "金額が変わりました。内容を確かめ直してください")
	errAddressRequired = domain.NewError(domain.KindConflict, "address_required", "お届け先の住所を登録してください")
	errPaymentRequired = domain.NewError(domain.KindConflict, "payment_required", "支払い方法を登録してください")
)

// purchaseError は、購入できない理由を画面に出すエラーに直す（理由ごとに code を分ける）。
func purchaseError(err error) error {
	switch {
	case errors.Is(err, domain.ErrNotAgreed):
		return errNotAgreed
	case errors.Is(err, domain.ErrPriceChanged):
		return errPriceChanged
	case errors.Is(err, domain.ErrAddressRequired):
		return errAddressRequired
	case errors.Is(err, domain.ErrPaymentRequired):
		return errPaymentRequired
	case errors.Is(err, domain.ErrAlreadySold):
		return errSoldOut
	case errors.Is(err, domain.ErrItemUnavailable):
		return errItemUnavailable
	}
	return err
}

// Approve は購入者の「この内容で購入する」。承認＝購入＋支払い（決済はモック）で、取引が成立する。
// expectedPrice は画面で見ていた金額。いまの合意金額と違えば price_changed。
func (u *NegotiationUsecase) Approve(ctx context.Context, user domain.User, id uint64, expectedPrice uint32) (uint64, error) {
	v, err := u.View(ctx, user, id)
	if err != nil {
		return 0, err
	}
	if v.Role != domain.SideBuyer {
		return 0, errBuyerOnly
	}
	// 相手役（テスト用アカウント）は、住所・支払い方法がなくても通す
	orderID, err := u.reviews.Approve(ctx, id, expectedPrice, !user.IsDemo, u.shipDeadline())
	if err != nil {
		return 0, purchaseError(err)
	}
	u.afterOrderDemo(ctx, id)
	return orderID, nil
}

// Decline は購入者の「見送る」。空いた枠で、探しものは次の候補を、出品はほかの相手を探す。
func (u *NegotiationUsecase) Decline(ctx context.Context, user domain.User, id uint64) error {
	v, err := u.View(ctx, user, id)
	if err != nil {
		return err
	}
	if v.Role != domain.SideBuyer {
		return errBuyerOnly
	}
	if err := u.reviews.Decline(ctx, id); errors.Is(err, domain.ErrConflict) {
		return errNotAgreed
	} else if err != nil {
		return err
	}
	return nil
}

// Expire は、購入者の承認待ちの期限（3日）を過ぎた交渉を終わらせる（expire_negotiation の job）。
// まだ期限でなければ（job が少し早く動いた・交渉し直しで期限が延びた）、期限まで待つように job を積み直させる。
// もう確認待ちでなければ（購入・見送り・交渉し直し中）何もしない。
func (u *NegotiationUsecase) Expire(ctx context.Context, id uint64) error {
	now := u.now()
	ok, expiresAt, err := u.reviews.Expire(ctx, id, now)
	if err != nil {
		return err
	}
	if ok {
		slog.InfoContext(ctx, "negotiation expired", "negotiation_id", id)
		return nil
	}
	if wait := domain.ExpiryWait(expiresAt, now); wait > 0 {
		return NotYetError{Wait: wait}
	}
	return nil
}

// ExpireOverdue は、期限を過ぎたのに確認待ちのまま残っている交渉を終わらせる（tick ごとに拾う。
// expire_negotiation の job が失われても、期限切れにならないままにしない）。終わらせた数を返す。
func (u *NegotiationUsecase) ExpireOverdue(ctx context.Context) (int, error) {
	now := u.now()
	ids, err := u.reviews.OverdueAgreed(ctx, now, 50)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		ok, _, err := u.reviews.Expire(ctx, id, now)
		if err != nil {
			return n, err
		}
		if ok {
			n++
			slog.InfoContext(ctx, "overdue negotiation expired", "negotiation_id", id)
		}
	}
	return n, nil
}

// ReviewInfo は、取引内容の確認の画面に出す情報。
type ReviewInfo struct {
	MyApproved      bool
	PartnerApproved bool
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
	return ReviewInfo{MyApproved: my, PartnerApproved: partner, Unconfirmed: unconfirmed, Partner: p}, nil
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
	// もらった評価は、公開されたものだけ（その取引で両方が評価したか、受け付けが終わったもの）
	publicBefore := domain.PublicBefore(u.now())
	avg, count, err := u.users.RatingSummary(ctx, userID, publicBefore)
	if err != nil {
		return domain.PublicProfile{}, err
	}
	recent, err := u.users.ReceivedRatings(ctx, userID, publicBefore, domain.RecentRatingsLimit)
	if err != nil {
		return domain.PublicProfile{}, err
	}
	return domain.PublicProfile{DisplayName: usr.DisplayName, Bio: usr.Bio, AvatarName: usr.AvatarName, CompletedTrades: n,
		RatingAvg: domain.RatingAverage(avg, count), RatingCount: count, RecentRatings: recent}, nil
}

// afterOrderDemo は、取引が成立したとき、出品者が相手役（テスト用アカウント）ならすぐに発送する
// （来場者が配送の状況の進み方と、受け取りまでを試せるように）。
func (u *NegotiationUsecase) afterOrderDemo(ctx context.Context, negID uint64) {
	if u.reviews == nil || u.users == nil {
		return
	}
	o, err := u.reviews.FindOrderByNegotiation(ctx, negID)
	if err != nil {
		return
	}
	if usr, err := u.users.FindByID(ctx, o.SellerID); err == nil && usr.IsDemo {
		if err := u.reviews.Ship(ctx, o.ID, o.SellerID, u.autoCompleteAt()); err != nil && !errors.Is(err, domain.ErrConflict) {
			slog.WarnContext(ctx, "auto ship failed", "order_id", o.ID, "error", err)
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
	err := u.reviews.Ship(ctx, orderID, user.ID, u.autoCompleteAt())
	if errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "cannot_ship", "この取引は発送の操作ができません")
	}
	return err
}

// NegotiationView は、当事者に見せる交渉の経過。相手の非公開の金額や理由は入らない。
// 出品者には、購入が確定する（completed）まで、金額（提示額・まとまった金額）と発言を入れない
// （1つの出品が複数の購入希望者と同時に交渉するので、出品者に見せるのは人数だけ。売れたときに初めて金額が分かる）。
type NegotiationView struct {
	Negotiation domain.Negotiation
	Role        domain.Side
	Item        domain.ItemDetail
	// Hidden は、金額と発言を伏せてあるか（出品者が、まだ売れていない交渉を見ている）
	Hidden bool
}

// hideFromSeller は、出品者に見せてはいけないもの（提示額・まとまった金額・発言・期限）を、交渉から取り除く。
func hideFromSeller(n domain.Negotiation) domain.Negotiation {
	n.AgreedPrice, n.ExpiresAt, n.Messages, n.EndReason = nil, nil, nil, ""
	return n
}

// sellerMaySee は、出品者がその交渉の金額と発言を見てよいか（購入が確定した交渉だけ）。
func sellerMaySee(n domain.Negotiation) bool { return n.Status == domain.NegCompleted }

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
	if role == domain.SideSeller && !sellerMaySee(n) {
		return NegotiationView{Negotiation: hideFromSeller(n), Role: role, Item: item, Hidden: true}, nil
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
		if n.SellerID == user.ID {
			if !sellerMaySee(n) {
				out = append(out, NegotiationView{Negotiation: hideFromSeller(n), Role: domain.SideSeller, Item: item, Hidden: true})
				continue
			}
			out = append(out, NegotiationView{Negotiation: n, Role: domain.SideSeller, Item: item})
			continue
		}
		out = append(out, NegotiationView{Negotiation: n, Role: domain.SideBuyer, Item: item})
	}
	return out, nil
}

// Redo は購入者の「条件を変えて交渉し直す」。まとまったあと・購入の前に、1回だけ。
// 希望金額は本人の範囲内かを確かめ、指示は探しものの交渉係にだけ渡す（相手には見せない）。
func (u *NegotiationUsecase) Redo(ctx context.Context, user domain.User, id uint64, in domain.Instruction) error {
	v, err := u.View(ctx, user, id)
	if err != nil {
		return err
	}
	if v.Role != domain.SideBuyer {
		return errBuyerOnly
	}
	if v.Negotiation.Status != domain.NegAgreed {
		return errNotAgreed
	}
	intent, err := u.intents.Find(ctx, v.Negotiation.IntentID)
	if err != nil {
		return err
	}
	in.Note = strings.TrimSpace(in.Note)
	if msg := domain.CheckInstruction(in, intent.MaxPrice); msg != "" {
		return domain.NewError(domain.KindBadRequest, "invalid_redo", msg)
	}
	err = u.negs.Redo(ctx, id, in)
	if errors.Is(err, domain.ErrConflict) {
		return domain.NewError(domain.KindConflict, "redo_limit", "交渉し直せるのは、1回の交渉につき1回までです")
	}
	return err
}

// RedoAvailable は、その人がまだ交渉し直すを使えるか（購入者だけ）。
func (u *NegotiationUsecase) RedoAvailable(ctx context.Context, v NegotiationView) bool {
	if v.Negotiation.Status != domain.NegAgreed || v.Role != domain.SideBuyer {
		return false
	}
	used, err := u.negs.RedoUsed(ctx, v.Negotiation.ID)
	return err == nil && !used
}
