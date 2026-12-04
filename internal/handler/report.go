package handler

import (
	"net/http"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

type reportHandler struct {
	reports *usecase.ReportUsecase
}

// create は「問題を報告する」。本文は {target_type, target_id, reason_code, note, block}。
//   - target_type: order / negotiation / conversation（自分が当事者のものだけ）
//   - reason_code: not_shipped / not_as_described / suspicious / abusive / other
//   - note: 任意（500文字まで）
//   - block: true なら、相手を「今後取引しない」設定に入れる
func (h *reportHandler) create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetType string `json:"target_type"`
		TargetID   uint64 `json:"target_id"`
		ReasonCode string `json:"reason_code"`
		Note       string `json:"note"`
		Block      bool   `json:"block"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, r, err)
		return
	}
	id, err := h.reports.Create(r.Context(), userFrom(r.Context()), domain.Report{TargetType: domain.ReportTarget(req.TargetType),
		TargetID: req.TargetID, ReasonCode: req.ReasonCode, Note: req.Note}, req.Block)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]uint64{"id": id})
}
