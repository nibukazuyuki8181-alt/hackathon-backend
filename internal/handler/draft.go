package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type draftHandler struct {
	drafts  *usecase.DraftUsecase
	storage domain.ImageStorage
}

type draftImage struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type draftResponse struct {
	ID        uint64          `json:"id"`
	Name      string          `json:"name"`
	Data      json.RawMessage `json:"data,omitempty"`
	Images    []draftImage    `json:"images"`
	UpdatedAt time.Time       `json:"updated_at"`
}

func (h *draftHandler) toResponse(r *http.Request, v usecase.DraftView, withData bool) draftResponse {
	out := draftResponse{ID: v.Draft.ID, Name: v.Draft.Fields().Name, Images: []draftImage{}, UpdatedAt: v.Draft.UpdatedAt}
	if withData {
		out.Data = v.Draft.Data
	}
	for _, img := range v.Images {
		out.Images = append(out.Images, draftImage{ID: strconv.FormatUint(img.ID, 10), Kind: string(img.Kind), URL: signedURL(r, h.storage, img.ObjectName)})
	}
	return out
}

func (h *draftHandler) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.drafts.List(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]draftResponse, 0, len(list))
	for _, v := range list {
		out = append(out, h.toResponse(r, v, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *draftHandler) get(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := h.drafts.Get(r.Context(), userFrom(r.Context()), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toResponse(r, v, true))
}

// save は POST /drafts（新しく作る）と PUT /drafts/{id}（書き換える）。本文は {"data": {...}}。
func (h *draftHandler) save(w http.ResponseWriter, r *http.Request) {
	var id uint64
	if r.PathValue("id") != "" {
		var err error
		if id, err = pathID(r); err != nil {
			writeError(w, r, err)
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxDraftBytes+1024)
	var req struct {
		Data json.RawMessage `json:"data"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	user := userFrom(r.Context())
	d, err := h.drafts.Save(r.Context(), user, id, req.Data)
	if err != nil {
		writeError(w, r, err)
		return
	}
	v, err := h.drafts.Get(r.Context(), user, d.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if id == 0 {
		status = http.StatusCreated
	}
	writeJSON(w, status, h.toResponse(r, v, true))
}

func (h *draftHandler) delete(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := h.drafts.Delete(r.Context(), userFrom(r.Context()), id); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type todoResponse struct {
	Kind     string     `json:"kind"`
	RefID    uint64     `json:"ref_id"`
	Title    string     `json:"title"`
	Link     string     `json:"link"`
	Deadline *time.Time `json:"deadline"`
	At       time.Time  `json:"at"`
}

// todoLink は、やることを片付ける画面。
func todoLink(t domain.Todo) string {
	switch t.Kind {
	case domain.TodoApprove:
		return fmt.Sprintf("/negotiations/%d/review", t.RefID)
	case domain.TodoShip, domain.TodoRate, domain.TodoCancel:
		return fmt.Sprintf("/orders/%d", t.RefID)
	default:
		return fmt.Sprintf("/items/new?draft=%d", t.RefID)
	}
}

func (h *draftHandler) todos(w http.ResponseWriter, r *http.Request) {
	list, err := h.drafts.Todos(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]todoResponse, 0, len(list))
	for _, t := range list {
		out = append(out, todoResponse{Kind: string(t.Kind), RefID: t.RefID, Title: t.Title, Link: todoLink(t), Deadline: t.Deadline, At: t.At})
	}
	writeJSON(w, http.StatusOK, out)
}
