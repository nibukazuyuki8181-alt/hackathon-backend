package handler

import (
	"net/http"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type notificationHandler struct {
	notes *usecase.NotificationUsecase
}

type notificationResponse struct {
	ID        uint64    `json:"id"`
	Type      string    `json:"type"`
	RefID     uint64    `json:"ref_id"`
	Link      string    `json:"link"`
	Read      bool      `json:"read"`
	CreatedAt time.Time `json:"created_at"`
}

func (h *notificationHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.notes.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]notificationResponse, 0, len(list))
	for _, n := range list {
		out = append(out, notificationResponse{ID: n.ID, Type: string(n.Type), RefID: n.RefID, Link: usecase.LinkFor(n), Read: n.ReadAt != nil, CreatedAt: n.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *notificationHandler) unread(w http.ResponseWriter, r *http.Request) {
	n, err := h.notes.Unread(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": n})
}

func (h *notificationHandler) read(w http.ResponseWriter, r *http.Request) {
	if err := h.notes.MarkAllRead(r.Context(), userFrom(r.Context())); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
