package handler

import (
	"net/http"
	"strconv"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type homeHandler struct {
	home *usecase.HomeUsecase
}

type streetResponse struct {
	Kind     string    `json:"kind"`
	Category string    `json:"category"`
	At       time.Time `json:"at"`
}

// street は「街のようす」（ホームに流すアプリ全体の出来事）。だれの取引か・商品名・金額は返さない。
func (h *homeHandler) street(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := h.home.Street(r.Context(), limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]streetResponse, 0, len(list))
	for _, e := range list {
		out = append(out, streetResponse{Kind: string(e.Kind), Category: e.Category, At: e.At})
	}
	writeJSON(w, http.StatusOK, out)
}

type featureCategoryResponse struct {
	CategoryID uint32 `json:"category_id"`
	Label      string `json:"label"`
	Path       string `json:"path"`
	Demand     int    `json:"demand"`
}

type featureResponse struct {
	ID         string                    `json:"id"`
	No         int                       `json:"no"`
	Title      string                    `json:"title"`
	Sub        string                    `json:"sub"`
	Lead       string                    `json:"lead"`
	Icon       string                    `json:"icon"`
	Demand     int                       `json:"demand"`
	Categories []featureCategoryResponse `json:"categories"`
}

// features は特集（今の季節に探されているもの）。人数は募集中の探しものの数で、だれが・いくらでは返さない。
func (h *homeHandler) features(w http.ResponseWriter, r *http.Request) {
	season, list, err := h.home.Features(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]featureResponse, 0, len(list))
	for _, f := range list {
		fr := featureResponse{ID: f.ID, No: f.No, Title: f.Title, Sub: f.Sub, Lead: f.Lead, Icon: f.Icon, Demand: f.Demand, Categories: []featureCategoryResponse{}}
		for _, c := range f.Categories {
			fr.Categories = append(fr.Categories, featureCategoryResponse{CategoryID: c.CategoryID, Label: c.Label, Path: c.Path, Demand: c.Demand})
		}
		out = append(out, fr)
	}
	writeJSON(w, http.StatusOK, map[string]any{"season": season, "features": out})
}
