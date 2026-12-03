package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type conversationHandler struct {
	convs   *usecase.ConversationUsecase
	storage domain.ImageStorage
}

type messageResponse struct {
	ID        uint64    `json:"id"`
	Mine      bool      `json:"mine"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

type conversationResponse struct {
	ID            uint64 `json:"id"`
	NegotiationID uint64 `json:"negotiation_id"`
	// Stage は reviewing（確認待ち・交渉し直し中）、ordered（取引が成立）、closed（まとまらずに終わった。読むだけ）
	Stage       string           `json:"stage"`
	Role        string           `json:"role"`
	PartnerName string           `json:"partner_name"`
	Item        negItem          `json:"item"`
	Last        *messageResponse `json:"last"`
}

func toMessage(m domain.Message, me uint64) messageResponse {
	return messageResponse{ID: m.ID, Mine: m.SenderID == me, Body: m.Body, CreatedAt: m.CreatedAt}
}

func (h *conversationHandler) toResponse(r *http.Request, v usecase.ConversationView, me uint64) conversationResponse {
	c := v.Conversation
	stage := "reviewing"
	switch {
	case c.OrderID != 0:
		stage = "ordered"
	case !c.Open():
		stage = "closed"
	}
	out := conversationResponse{ID: c.ID, NegotiationID: c.NegotiationID, Stage: stage, Role: string(v.Role), PartnerName: v.PartnerName,
		Item: negItem{Name: c.ItemName, ImageURL: signedURL(r, h.storage, c.ItemImage)}}
	if c.Last != nil {
		m := toMessage(*c.Last, me)
		out.Last = &m
	}
	return out
}

func (h *conversationHandler) list(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	list, err := h.convs.List(r.Context(), user)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]conversationResponse, 0, len(list))
	for _, v := range list {
		out = append(out, h.toResponse(r, v, user.ID))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *conversationHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	user := userFrom(r.Context())
	v, err := h.convs.Get(r.Context(), user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(r, v, user.ID))
}

func (h *conversationHandler) messages(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	after, _ := strconv.ParseUint(r.URL.Query().Get("after"), 10, 64)
	user := userFrom(r.Context())
	ms, err := h.convs.Messages(r.Context(), user, id, after)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]messageResponse, 0, len(ms))
	for _, m := range ms {
		out = append(out, toMessage(m, user.ID))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *conversationHandler) send(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	user := userFrom(r.Context())
	m, err := h.convs.Send(r.Context(), user, id, req.Body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toMessage(m, user.ID))
}
