package usecase

import (
	"context"
	"errors"
	"log/slog"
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

	var mv domain.Move
	var version, feedback string
	for attempt := 0; ; attempt++ {
		if side == domain.SideBuyer {
			mv, version, err = u.agents.BuyerMove(ctx, domain.BuyerView{Intent: intentView, MaxPrice: intent.MaxPrice, Style: intent.NegotiationStyle,
				Item: itemView, History: n.Messages, RoundsLeft: roundsLeft, Feedback: feedback})
		} else {
			mv, version, err = u.agents.SellerMove(ctx, domain.SellerView{Item: itemView, MinPrice: item.MinPrice, Style: item.NegotiationStyle,
				Intent: intentView, History: n.Messages, RoundsLeft: roundsLeft, Feedback: feedback})
		}
		if err != nil {
			slog.WarnContext(ctx, "agent failed", "negotiation_id", negID, "side", side, "attempt", attempt, "error", err)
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
	if err == nil {
		slog.InfoContext(ctx, "negotiation move", "negotiation_id", negID, "side", side, "action", mv.Action, "status", out.Status)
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
