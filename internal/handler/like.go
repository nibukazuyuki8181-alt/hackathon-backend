package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

// likeHandler は、候補の商品への「いいね」（PUT・DELETE /items/{id}/like）。返り値は {"liked": いまの状態}。
type likeHandler struct {
	likes *usecase.LikeUsecase
}

func (h *likeHandler) put(w http.ResponseWriter, r *http.Request) { h.set(w, r, true) }

func (h *likeHandler) delete(w http.ResponseWriter, r *http.Request) { h.set(w, r, false) }

func (h *likeHandler) set(w http.ResponseWriter, r *http.Request, liked bool) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	user := userFrom(r.Context())
	if liked {
		err = h.likes.Like(r.Context(), user, id)
	} else {
		err = h.likes.Unlike(r.Context(), user, id)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"liked": liked})
}
