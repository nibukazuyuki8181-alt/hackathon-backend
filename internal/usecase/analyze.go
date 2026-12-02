package usecase

import (
	"context"
	"errors"
	"log/slog"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

const (
	// MaxAnalyzeImages は、読み取りに使う写真の枚数の上限。
	MaxAnalyzeImages = 4
	// MaxDescriptionLength は、説明文の最大の文字数。
	MaxDescriptionLength = 2000
)

// AnalyzeUsecase は、写真と説明文から出品の項目を読み取る（M5）。
type AnalyzeUsecase struct {
	images     domain.ItemImageRepository
	storage    domain.ImageStorage
	categories domain.CategoryRepository
	ai         domain.AIClient
}

// NewAnalyzeUsecase を作る。
func NewAnalyzeUsecase(images domain.ItemImageRepository, storage domain.ImageStorage, categories domain.CategoryRepository, ai domain.AIClient) *AnalyzeUsecase {
	return &AnalyzeUsecase{images: images, storage: storage, categories: categories, ai: ai}
}

// Categories はカテゴリの一覧。
func (u *AnalyzeUsecase) Categories(ctx context.Context) ([]domain.Category, error) {
	return u.categories.List(ctx)
}

var errAnalyzeFailed = domain.NewError(domain.KindUnavailable, "analyze_failed", "写真を読み取れませんでした。項目は手で入力して出品できます")

// Analyze は、自分がアップロードした写真（1〜4枚）と説明文から、項目を読み取る。
func (u *AnalyzeUsecase) Analyze(ctx context.Context, user domain.User, imageIDs []uint64, description string) (domain.AnalyzeResult, error) {
	if len(imageIDs) == 0 || len(imageIDs) > MaxAnalyzeImages {
		return domain.AnalyzeResult{}, domain.NewError(domain.KindBadRequest, "invalid_images", "写真は1〜4枚にしてください")
	}
	if utf8.RuneCountInString(description) > MaxDescriptionLength {
		return domain.AnalyzeResult{}, domain.NewError(domain.KindBadRequest, "description_too_long", "説明は2000文字以内にしてください")
	}
	imgs, err := u.images.FindOwned(ctx, user.ID, imageIDs)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.AnalyzeResult{}, domain.NewError(domain.KindBadRequest, "invalid_images", "写真が見つかりません。もう一度選んでください")
	}
	if err != nil {
		return domain.AnalyzeResult{}, err
	}
	cats, err := u.categories.List(ctx)
	if err != nil {
		return domain.AnalyzeResult{}, err
	}

	in := domain.AnalyzeInput{Description: description, Categories: cats}
	for _, img := range imgs {
		data, err := u.storage.Get(ctx, img.ObjectName)
		if err != nil {
			return domain.AnalyzeResult{}, err
		}
		in.Images = append(in.Images, domain.AnalyzeImage{Kind: img.Kind, ContentType: "image/jpeg", Data: data})
	}

	raw, err := u.ai.AnalyzeItem(ctx, in)
	if err != nil {
		slog.ErrorContext(ctx, "analyze failed", "user_id", user.ID, "error", err)
		return domain.AnalyzeResult{}, errAnalyzeFailed
	}
	return domain.NormalizeAnalyze(raw, cats), nil
}
