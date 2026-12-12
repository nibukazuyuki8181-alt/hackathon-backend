package handler

import (
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// intentHandler は探しもの（X1）の API。本人だけが使う。
type intentHandler struct {
	intents *usecase.IntentUsecase
	storage domain.ImageStorage // 候補の商品の写真の URL を作る（nil なら image_url は null）
}

type conditionsBody struct {
	CategoryID       uint32             `json:"category_id"`
	Required         []domain.Criterion `json:"required"`
	Preferred        []domain.Criterion `json:"preferred"`
	DesiredCondition string             `json:"desired_condition"`
	Summary          string             `json:"summary"`
}

func toConditionsBody(c domain.IntentConditions) conditionsBody {
	req, pref := c.Required, c.Preferred
	if req == nil {
		req = []domain.Criterion{}
	}
	if pref == nil {
		pref = []domain.Criterion{}
	}
	return conditionsBody{CategoryID: c.CategoryID, Required: req, Preferred: pref, DesiredCondition: string(c.DesiredCondition), Summary: c.Summary}
}

func (b conditionsBody) toDomain() domain.IntentConditions {
	return domain.IntentConditions{CategoryID: b.CategoryID, Required: b.Required, Preferred: b.Preferred,
		DesiredCondition: domain.Condition(b.DesiredCondition), Summary: b.Summary}
}

// ownIntent は openapi.yaml の OwnIntent。原文と金額は本人にだけ返す。
type ownIntent struct {
	ID               uint64         `json:"id"`
	OriginalText     string         `json:"original_text"`
	Conditions       conditionsBody `json:"conditions"`
	MaxPrice         uint32         `json:"max_price"`
	NegotiationStyle string         `json:"negotiation_style"`
	Status           string         `json:"status"`
	// NegotiationID は、進行中の交渉のうち、いちばん新しいもの（互換のために残す。候補は candidates）
	NegotiationID *uint64 `json:"negotiation_id"`
	// ConversationID は、金額がまとまった相手とのメッセージ（いま有効なもの）。なければ null
	ConversationID *uint64 `json:"conversation_id"`
	// MatchedCount は金額がまとまっている候補の件数、NegotiatingCount は金額を相談中の候補の件数（合わせて最大 INTENT_MAX_PARALLEL 件）
	MatchedCount     int `json:"matched_count"`
	NegotiatingCount int `json:"negotiating_count"`
	// Candidates は、並んでいる候補（金額がまとまったもの → 相談中）。空でも []
	Candidates []intentCandidate `json:"candidates"`
}

// intentCandidate は、探しものに並んでいる候補1つ。status は matched（金額がまとまった。購入できる）か negotiating（金額を相談中）。
// 商品名・写真は、すべての候補に入る。金額・期限は、金額がまとまった候補にだけ入る（相談中の候補は null。12/7 に、相談中も写真で見せると決めた）。
// 購入の確認の画面は GET /negotiations/{negotiation_id}（写真は全枚数）。
// item_id と liked は、いいね（PUT・DELETE /items/{item_id}/like）に使う。liked は本人のいいねだけ（探しものは本人にしか返さない）。
type intentCandidate struct {
	NegotiationID uint64     `json:"negotiation_id"`
	Status        string     `json:"status"`
	ItemID        uint64     `json:"item_id"`
	Liked         bool       `json:"liked"`
	ItemName      *string    `json:"item_name"`
	AgreedPrice   *uint32    `json:"agreed_price"`
	ImageURL      *string    `json:"image_url"`
	ExpiresAt     *time.Time `json:"expires_at"`
}

func (h *intentHandler) toOwnIntent(r *http.Request, it domain.Intent) ownIntent {
	out := ownIntent{ID: it.ID, OriginalText: it.OriginalText, Conditions: toConditionsBody(it.Conditions), MaxPrice: it.MaxPrice,
		NegotiationStyle: string(it.NegotiationStyle), Status: string(domain.IntentDisplayStatus(it)), NegotiationID: it.NegotiationID, ConversationID: it.ConversationID,
		MatchedCount: it.MatchedCount(), NegotiatingCount: it.NegotiatingCount(), Candidates: make([]intentCandidate, 0, len(it.Candidates))}
	for _, c := range it.Candidates {
		name := c.ItemName
		cand := intentCandidate{NegotiationID: c.NegotiationID, Status: "matched", ItemID: c.ItemID, Liked: c.Liked, ItemName: &name, AgreedPrice: c.AgreedPrice, ExpiresAt: c.ExpiresAt}
		if c.Status != domain.NegAgreed {
			// 相談中は、金額（と期限）を伏せて、商品名と写真だけを返す（探すタブで写真の四角に並べる。12/7 決定）
			cand = intentCandidate{NegotiationID: c.NegotiationID, Status: "negotiating", ItemID: c.ItemID, Liked: c.Liked, ItemName: &name}
		}
		if u := signedURL(r, h.storage, c.ItemImage); u != "" {
			cand.ImageURL = &u
		}
		out.Candidates = append(out.Candidates, cand)
	}
	return out
}

func (h *intentHandler) parse(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	p, err := h.intents.Parse(r.Context(), userFrom(r.Context()), req.Text)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conditions": toConditionsBody(p.Conditions), "budget_hint": p.BudgetHint,
		"restriction": toRestrictionBody(p.Restriction), "issue": toIssueBody(p.Issue)})
}

// toIssueBody は、探しものとして受け付けない理由（受け付けるときは null）。画面は code から自分の文を出す
func toIssueBody(i domain.IntentIssue) any {
	if !i.Blocking() {
		return nil
	}
	return map[string]string{"code": string(i), "message": i.Message()}
}

func (h *intentHandler) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text             string         `json:"text"`
		Conditions       conditionsBody `json:"conditions"`
		MaxPrice         int64          `json:"max_price"`
		NegotiationStyle string         `json:"negotiation_style"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	it, err := h.intents.Create(r.Context(), userFrom(r.Context()), usecase.CreateIntentInput{
		Text: req.Text, Conditions: req.Conditions.toDomain(), MaxPrice: req.MaxPrice, NegotiationStyle: domain.NegotiationStyle(req.NegotiationStyle),
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, h.toOwnIntent(r, it))
}

func (h *intentHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.intents.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]ownIntent, 0, len(list))
	for _, it := range list {
		out = append(out, h.toOwnIntent(r, it))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *intentHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	it, err := h.intents.Get(r.Context(), userFrom(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toOwnIntent(r, it))
}

func (h *intentHandler) update(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Text             *string         `json:"text"`
		Conditions       *conditionsBody `json:"conditions"`
		MaxPrice         *int64          `json:"max_price"`
		NegotiationStyle *string         `json:"negotiation_style"`
		Paused           *bool           `json:"paused"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	in := usecase.UpdateIntentInput{Text: req.Text, MaxPrice: req.MaxPrice, Paused: req.Paused}
	if req.Conditions != nil {
		c := req.Conditions.toDomain()
		in.Conditions = &c
	}
	if req.NegotiationStyle != nil {
		s := domain.NegotiationStyle(*req.NegotiationStyle)
		in.NegotiationStyle = &s
	}
	it, err := h.intents.Update(r.Context(), userFrom(r.Context()), id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toOwnIntent(r, it))
}

func (h *intentHandler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.intents.Delete(r.Context(), userFrom(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
