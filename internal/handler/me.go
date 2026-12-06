package handler

import (
	"io"
	"net/http"
	"time"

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
	NotifyLang  string `json:"notify_lang"` // お知らせのメールの言語（ja / en）
	// 成立した取引の数
	CompletedTrades int `json:"completed_trades"`
	// 自分がもらった評価（公開されたものだけ）の平均（小数1桁。0件なら null）と件数
	RatingAvg   *float64 `json:"rating_avg"`
	RatingCount int      `json:"rating_count"`
	// 本人の情報（本人にだけ返す。取引の相手には返さない）
	FamilyName    string     `json:"family_name"`
	GivenName     string     `json:"given_name"`
	FamilyKana    string     `json:"family_kana"`
	GivenKana     string     `json:"given_kana"`
	BirthDate     string     `json:"birth_date"` // YYYY-MM-DD。未登録なら空
	TermsAgreedAt *time.Time `json:"terms_agreed_at"`
}

func (h *meHandler) toMe(r *http.Request, u domain.User) meResponse {
	out := meResponse{ID: u.ID, DisplayName: u.DisplayName, Bio: u.Bio, AvatarURL: signedURL(r, h.storage, u.AvatarName),
		Email: u.Email, Role: string(u.Role), IsDemo: u.IsDemo, EmailNotify: u.EmailNotify, NotifyLang: string(u.NotifyLang)}
	p := u.Personal
	out.FamilyName, out.GivenName, out.FamilyKana, out.GivenKana, out.TermsAgreedAt = p.FamilyName, p.GivenName, p.FamilyKana, p.GivenKana, u.TermsAgreed
	if p.BirthDate != nil {
		out.BirthDate = p.BirthDate.Format("2006-01-02")
	}
	if trades, err := h.users.CompletedTrades(r.Context(), u.ID); err == nil {
		out.CompletedTrades = trades
	}
	if avg, count, err := h.users.RatingSummary(r.Context(), u.ID); err == nil {
		out.RatingAvg, out.RatingCount = avg, count
	}
	return out
}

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
		FamilyName  string `json:"family_name"`
		GivenName   string `json:"given_name"`
		FamilyKana  string `json:"family_kana"`
		GivenKana   string `json:"given_kana"`
		BirthDate   string `json:"birth_date"`
		AgreeTerms  bool   `json:"agree_terms"`
		EmailNotify bool   `json:"email_notify"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	u, err := h.users.Register(r.Context(), identityFrom(r.Context()), usecase.RegisterInput{
		DisplayName: req.DisplayName, FamilyName: req.FamilyName, GivenName: req.GivenName, FamilyKana: req.FamilyKana,
		GivenKana: req.GivenKana, BirthDate: req.BirthDate, AgreeTerms: req.AgreeTerms, EmailNotify: req.EmailNotify,
	})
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
		NotifyLang  *string `json:"notify_lang"`
		// 本人の情報。直すときは5つまとめて送る
		Personal *struct {
			FamilyName string `json:"family_name"`
			GivenName  string `json:"given_name"`
			FamilyKana string `json:"family_kana"`
			GivenKana  string `json:"given_kana"`
			BirthDate  string `json:"birth_date"`
		} `json:"personal"`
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
	if p := req.Personal; p != nil {
		if u, err = h.users.SetPersonal(r.Context(), u, p.FamilyName, p.GivenName, p.FamilyKana, p.GivenKana, p.BirthDate); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if req.EmailNotify != nil {
		if u, err = h.users.SetEmailNotify(r.Context(), u, *req.EmailNotify); err != nil {
			writeError(w, r, err)
			return
		}
	}
	if req.NotifyLang != nil {
		if u, err = h.users.SetNotifyLang(r.Context(), u, *req.NotifyLang); err != nil {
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

// myRatingResponse は、自分がもらった評価1件（本人向け。商品名つき）。
type myRatingResponse struct {
	Stars     uint8     `json:"stars"`
	Comment   string    `json:"comment"`
	Role      string    `json:"role"`
	ItemName  string    `json:"item_name"`
	RaterName string    `json:"rater_name"`
	CreatedAt time.Time `json:"created_at"`
}

// ratings は、自分がもらった公開済みの評価の一覧（新しい順、最大50件）。
func (h *meHandler) ratings(w http.ResponseWriter, r *http.Request) {
	list, err := h.users.Ratings(r.Context(), userFrom(r.Context()))
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]myRatingResponse, 0, len(list))
	for _, rt := range list {
		out = append(out, myRatingResponse{Stars: rt.Stars, Comment: rt.Comment, Role: string(rt.Role), ItemName: rt.ItemName, RaterName: rt.RaterName, CreatedAt: rt.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}
