package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type meHandler struct {
	users *usecase.UserUsecase
}

// meResponse は openapi.yaml の Me。メールアドレスは本人にだけ返す。
type meResponse struct {
	ID          uint64 `json:"id"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	IsDemo      bool   `json:"is_demo"`
}

func toMe(u domain.User) meResponse {
	return meResponse{ID: u.ID, DisplayName: u.DisplayName, Email: u.Email, Role: string(u.Role), IsDemo: u.IsDemo}
}

func (h *meHandler) get(w http.ResponseWriter, r *http.Request) {
	u, err := h.users.Me(r.Context(), identityFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMe(u))
}

func (h *meHandler) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	u, err := h.users.Register(r.Context(), identityFrom(r.Context()), req.DisplayName)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toMe(u))
}
