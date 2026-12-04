package usecase

import (
	"context"
	"errors"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ReportUsecase は、通報（問題を報告する）と、相手を避ける設定。
type ReportUsecase struct {
	reports domain.ReportRepository
}

// NewReportUsecase を作る。
func NewReportUsecase(reports domain.ReportRepository) *ReportUsecase {
	return &ReportUsecase{reports: reports}
}

var errReportTarget = domain.NewError(domain.KindNotFound, "not_found", "報告する取引が見つかりません")

// Create は通報を記録する。自分が当事者の取引・交渉・会話だけ受け付ける（ほかは「見つからない」と同じ）。
// block なら、相手を「今後取引しない」設定に入れる（エージェントは、その相手を交渉の相手にしない）。
func (u *ReportUsecase) Create(ctx context.Context, user domain.User, r domain.Report, block bool) (uint64, error) {
	r.ReporterID = user.ID
	r, msg := domain.NormalizeReport(r)
	if msg != "" {
		return 0, domain.NewError(domain.KindBadRequest, "invalid_report", msg)
	}
	buyer, seller, err := u.reports.Parties(ctx, r.TargetType, r.TargetID)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && buyer != user.ID && seller != user.ID) {
		return 0, errReportTarget
	}
	if err != nil {
		return 0, err
	}
	var blockID uint64
	if block {
		blockID = seller
		if seller == user.ID {
			blockID = buyer
		}
	}
	return u.reports.Create(ctx, r, blockID)
}
