package handler

import (
	"io"
	"net/http"
	"strconv"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type itemHandler struct {
	images  *usecase.ImageUsecase
	analyze *usecase.AnalyzeUsecase
}

type categoryResponse struct {
	ID               uint32   `json:"id"`
	ParentID         *uint32  `json:"parent_id"`
	Name             string   `json:"name"` // この段の名前
	Path             string   `json:"path"` // 大分類からつないだ名前
	AttributeKeys    []string `json:"attribute_keys"`
	PromptLabelPhoto bool     `json:"prompt_label_photo"`
	Leaf             bool     `json:"leaf"` // 子がない（出品で選べる）
}

func (h *itemHandler) categories(w http.ResponseWriter, r *http.Request) {
	cats, err := h.analyze.Categories(r.Context())
	if err != nil {
		writeError(w, r, err)
		return
	}
	out := make([]categoryResponse, 0, len(cats))
	for _, c := range cats {
		out = append(out, categoryResponse{c.ID, c.ParentID, c.Label, c.Name, c.AttributeKeys, c.PromptLabelPhoto, c.Leaf})
	}
	writeJSON(w, http.StatusOK, out)
}

var errNoFile = domain.NewError(domain.KindBadRequest, "invalid_image", "写真を選んでください")

// uploadImage は multipart/form-data の file と kind を受け取る。
func (h *itemHandler) uploadImage(w http.ResponseWriter, r *http.Request) {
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
	res, err := h.images.Upload(r.Context(), userFrom(r.Context()), domain.ImageKind(r.FormValue("kind")), data)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"image_id": strconv.FormatUint(res.ID, 10), "url": res.URL})
}

type attributeResponse struct {
	Key                string  `json:"key"`
	Value              *string `json:"value"`
	VerificationStatus string  `json:"verification_status"`
	Source             *string `json:"source"`
}

func toAttributes(attrs []domain.Attribute) []attributeResponse {
	out := make([]attributeResponse, 0, len(attrs))
	for _, a := range attrs {
		var src *string
		if a.Source != nil {
			s := string(*a.Source)
			src = &s
		}
		out = append(out, attributeResponse{a.Key, a.Value, string(a.Status), src})
	}
	return out
}

func (h *itemHandler) analyzeItem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ImageIDs    []string `json:"image_ids"`
		Description string   `json:"description"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	ids := make([]uint64, 0, len(req.ImageIDs))
	for _, s := range req.ImageIDs {
		id, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			writeError(w, r, domain.NewError(domain.KindBadRequest, "invalid_images", "写真が見つかりません。もう一度選んでください"))
			return
		}
		ids = append(ids, id)
	}
	res, err := h.analyze.Analyze(r.Context(), userFrom(r.Context()), ids, req.Description)
	if err != nil {
		writeError(w, r, err)
		return
	}
	missing := res.MissingKeys
	if missing == nil {
		missing = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"category_id":    res.CategoryID,
		"name":           res.Name,
		"condition":      res.Condition,
		"attributes":     toAttributes(res.Attributes),
		"multiple_items": res.MultipleItems,
		"prohibited":     res.Prohibited, // restriction.level が block のときと同じ
		"restriction":    toRestrictionBody(res.Restriction),
		"missing_keys":   missing,
		"photo_hint":     res.PhotoHint,
		// AI が作った説明文の下書き（作れなかった・出せないときは空文字）
		"generated_description": res.GeneratedDescription,
		// 出品の対話で聞く項目と、押すだけで答えられる選択肢（傷や汚れは必ず要る）
		"questions": toSellQuestions(domain.SellQuestions(res.Attributes, res.MissingKeys)),
	})
}

type sellChoiceResponse struct {
	Value     string `json:"value"`
	Condition string `json:"condition,omitempty"` // 選んだときに合わせる商品の状態（傷や汚れのときだけ）
}

type sellQuestionResponse struct {
	Key      string               `json:"key"`
	Required bool                 `json:"required"`
	Choices  []sellChoiceResponse `json:"choices"`
}

func toSellQuestions(qs []domain.SellQuestion) []sellQuestionResponse {
	out := make([]sellQuestionResponse, 0, len(qs))
	for _, q := range qs {
		cs := make([]sellChoiceResponse, 0, len(q.Choices))
		for _, c := range q.Choices {
			cs = append(cs, sellChoiceResponse{c.Value, string(c.Condition)})
		}
		out = append(out, sellQuestionResponse{q.Key, q.Required, cs})
	}
	return out
}
