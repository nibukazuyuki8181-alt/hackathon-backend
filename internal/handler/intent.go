package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// intentHandler は探しもの（X1）の API。本人だけが使う。
type intentHandler struct {
	intents *usecase.IntentUsecase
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
	NegotiationID    *uint64        `json:"negotiation_id"`
	// ConversationID は、金額がまとまった相手とのメッセージ（いま有効なもの）。なければ null
	ConversationID *uint64 `json:"conversation_id"`
}

func toOwnIntent(it domain.Intent) ownIntent {
	return ownIntent{ID: it.ID, OriginalText: it.OriginalText, Conditions: toConditionsBody(it.Conditions), MaxPrice: it.MaxPrice,
		NegotiationStyle: string(it.NegotiationStyle), Status: string(it.Status), NegotiationID: it.NegotiationID, ConversationID: it.ConversationID}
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
		"restriction": toRestrictionBody(p.Restriction)})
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
	writeJSON(w, http.StatusCreated, toOwnIntent(it))
}

func (h *intentHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.intents.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]ownIntent, 0, len(list))
	for _, it := range list {
		out = append(out, toOwnIntent(it))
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
	writeJSON(w, http.StatusOK, toOwnIntent(it))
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
	writeJSON(w, http.StatusOK, toOwnIntent(it))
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
