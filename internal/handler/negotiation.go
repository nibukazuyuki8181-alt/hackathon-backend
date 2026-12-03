package handler

import (
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type negotiationHandler struct {
	negs    *usecase.NegotiationUsecase
	storage domain.ImageStorage
}

type negMessage struct {
	Side      string    `json:"side"`
	Mine      bool      `json:"mine"`
	Action    string    `json:"action"`
	Price     *uint32   `json:"price"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type negResponse struct {
	ID          uint64       `json:"id"`
	Role        string       `json:"role"`
	Status      string       `json:"status"`
	Round       int          `json:"round"`
	MaxRounds   int          `json:"max_rounds"`
	NextTurn    *string      `json:"next_turn"`
	AgreedPrice *uint32      `json:"agreed_price"`
	ExpiresAt   *time.Time   `json:"expires_at"`
	Item        negItem      `json:"item"`
	Messages    []negMessage `json:"messages"`
}

type negItem struct {
	ID       uint64 `json:"id"`
	Name     string `json:"name"`
	ImageURL string `json:"image_url"`
}

func (h *negotiationHandler) toResponse(r *http.Request, v usecase.NegotiationView, withMessages bool) negResponse {
	n := v.Negotiation
	img := ""
	if len(v.Item.Images) > 0 {
		if u, err := h.storage.SignedURL(r.Context(), v.Item.Images[0].ObjectName, usecase.SignedURLTTL); err == nil {
			img = u
		}
	}
	out := negResponse{ID: n.ID, Role: string(v.Role), Status: string(n.Status), Round: n.Round, MaxRounds: n.MaxRounds,
		AgreedPrice: n.AgreedPrice, ExpiresAt: n.ExpiresAt, Item: negItem{ID: v.Item.ID, Name: v.Item.Name, ImageURL: img}, Messages: []negMessage{}}
	if n.NextTurn != "" {
		s := string(n.NextTurn)
		out.NextTurn = &s
	}
	if withMessages {
		for _, m := range n.Messages {
			var p *uint32
			if m.Move.Price > 0 {
				x := m.Move.Price
				p = &x
			}
			out.Messages = append(out.Messages, negMessage{Side: string(m.Side), Mine: m.Side == v.Role, Action: string(m.Move.Action),
				Price: p, Message: m.Move.Message, CreatedAt: m.CreatedAt})
		}
	}
	return out
}

func (h *negotiationHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := h.negs.View(r.Context(), userFrom(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(r, v, true))
}

func (h *negotiationHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.negs.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]negResponse, 0, len(list))
	for _, v := range list {
		out = append(out, h.toResponse(r, v, false))
	}
	writeJSON(w, http.StatusOK, out)
}
