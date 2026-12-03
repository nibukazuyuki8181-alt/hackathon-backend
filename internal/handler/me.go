package handler

import (
	"io"
	"math"
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type meHandler struct {
	users   *usecase.UserUsecase
	images  *usecase.ImageUsecase
	storage domain.ImageStorage
}

// meResponse は openapi.yaml の Me。メールアドレスは本人にだけ返す。
type meResponse struct {
	ID          uint64 `json:"id"`
	DisplayName string `json:"display_name"`
	Bio         string `json:"bio"`
	AvatarURL   string `json:"avatar_url"`
	Email       string `json:"email"`
	Role        string `json:"role"`
	IsDemo      bool   `json:"is_demo"`
	EmailNotify bool   `json:"email_notify"`
	// 成立した取引の数と、受けた評価（プロフィールに出す）
	CompletedTrades int     `json:"completed_trades"`
	RatingAvg       float64 `json:"rating_avg"`
	RatingCount     int     `json:"rating_count"`
}

func (h *meHandler) toMe(r *http.Request, u domain.User) meResponse {
	out := meResponse{ID: u.ID, DisplayName: u.DisplayName, Bio: u.Bio, AvatarURL: signedURL(r, h.storage, u.AvatarName),
		Email: u.Email, Role: string(u.Role), IsDemo: u.IsDemo, EmailNotify: u.EmailNotify}
	if trades, avg, count, err := h.users.Stats(r.Context(), u.ID); err == nil {
		out.CompletedTrades, out.RatingAvg, out.RatingCount = trades, roundRating(avg), count
	}
	return out
}

// roundRating は、評価の平均を小数第1位にそろえる。
func roundRating(v float64) float64 { return math.Round(v*10) / 10 }

// signedURL は、保存した写真を期限付きで見られるURLにする。名前が空なら空。
func signedURL(r *http.Request, s domain.ImageStorage, name string) string {
	if name == "" || s == nil {
		return ""
	}
	u, err := s.SignedURL(r.Context(), name, usecase.SignedURLTTL)
	if err != nil {
		return ""
	}
	return u
}

func (h *meHandler) get(w http.ResponseWriter, r *http.Request) {
	u, err := h.users.Me(r.Context(), identityFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toMe(r, u))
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
	writeJSON(w, http.StatusOK, h.toMe(r, u))
}

func (h *meHandler) update(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisplayName *string `json:"display_name"`
		Bio         *string `json:"bio"`
		EmailNotify *bool   `json:"email_notify"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	u, err := h.users.UpdateProfile(r.Context(), userFrom(r.Context()), req.DisplayName, req.Bio)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if req.EmailNotify != nil {
		if u, err = h.users.SetEmailNotify(r.Context(), u, *req.EmailNotify); err != nil {
			writeError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, h.toMe(r, u))
}

func (h *meHandler) avatar(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, usecase.MaxUploadBytes+(1<<20))
	if err := r.ParseMultipartForm(usecase.MaxUploadBytes); err != nil {
		writeError(w, r, domain.NewError(domain.KindBadRequest, "image_too_large", "写真は10MBまでです"))
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, errNoFile)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeError(w, r, errNoFile)
		return
	}
	user := userFrom(r.Context())
	name, err := h.images.UploadAvatar(r.Context(), user, data)
	if err != nil {
		writeError(w, r, err)
		return
	}
	u, err := h.users.SetAvatar(r.Context(), user, name)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, h.toMe(r, u))
}
