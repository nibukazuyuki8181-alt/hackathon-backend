package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

const (
	// MaxItemImages は、1つの商品に付けられる写真の枚数の上限（種類ごとに何枚でもよい）。
	MaxItemImages = 20
	// MaxAnalyzeImages は、読み取り（Gemini）に送る写真の枚数の上限。速さと費用のために絞る。
	MaxAnalyzeImages = 8
	// MaxDescriptionLength は、説明文の最大の文字数。
	MaxDescriptionLength = 2000
)

// AnalyzeUsecase は、写真と説明文から出品の項目を読み取る（M5）。
type AnalyzeUsecase struct {
	images     domain.ItemImageRepository
	storage    domain.ImageStorage
	categories domain.CategoryRepository
	ai         domain.AIClient

	usage      domain.AIUsageRepository // nil なら回数を数えない
	dailyLimit int                      // 1人が1日に読み取れる回数（0 以下なら上限なし）
	now        func() time.Time
}

// WithDailyLimit は、1人あたりの1日の読み取りの回数に上限を付ける（AI_DAILY_LIMIT）。
func (u *AnalyzeUsecase) WithDailyLimit(usage domain.AIUsageRepository, limit int, now func() time.Time) *AnalyzeUsecase {
	u.usage, u.dailyLimit, u.now = usage, limit, now
	return u
}

// checkAIUsage は、AI の呼び出しを1回数えて、1日の上限を超えていれば domain.ErrAIDailyLimit を返す。
// 失敗した呼び出しも数える（失敗を繰り返して呼び続けられないように）。
func checkAIUsage(ctx context.Context, usage domain.AIUsageRepository, userID uint64, kind domain.AIUsageKind, limit int, now func() time.Time) error {
	if usage == nil || limit <= 0 {
		return nil
	}
	n, err := usage.Increment(ctx, userID, kind, domain.UsageDay(now()))
	if err != nil {
		return err
	}
	if domain.OverDailyLimit(n, limit) {
		return domain.ErrAIDailyLimit
	}
	return nil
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

// Analyze は、自分がアップロードした写真（1〜20枚）と説明文から、項目を読み取る。
// Gemini には、種類が偏らないように選んだ最大8枚を送る。
func (u *AnalyzeUsecase) Analyze(ctx context.Context, user domain.User, imageIDs []uint64, description string) (domain.AnalyzeResult, error) {
	if len(imageIDs) == 0 || len(imageIDs) > MaxItemImages {
		return domain.AnalyzeResult{}, domain.NewError(domain.KindBadRequest, "invalid_images", "写真は1〜20枚にしてください")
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

	// 入力を確かめたあと、Gemini を呼ぶ前に数える
	if err := checkAIUsage(ctx, u.usage, user.ID, domain.UsageAnalyzeItem, u.dailyLimit, u.now); err != nil {
		return domain.AnalyzeResult{}, err
	}

	cats = domain.Leaves(cats) // 出品で選べるのは子のない分類だけ
	in := domain.AnalyzeInput{Description: description, Categories: cats}
	for _, img := range pickForAnalyze(imgs, MaxAnalyzeImages) {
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
	res := domain.NormalizeAnalyze(raw, cats)

	// 出品禁止物のルール: AI の判定（分類と確かさ）と、商品名・説明の言葉の照合を合わせて段階を決める
	hits := domain.CheckText(res.Name, description)
	res.Restriction = domain.Decide(raw.RestrictionCode, raw.RestrictionCertainty, hits)
	res.Prohibited = res.Restriction.Blocked()
	// AI の判定は、読み取った写真に残す。出品のとき、サーバー側でもう一度判定するのに使う（画面から送られる値は信用しない）
	code, certainty := "", ""
	if _, ok := domain.FindRestriction(domain.RestrictionCode(raw.RestrictionCode)); ok {
		code, certainty = raw.RestrictionCode, raw.RestrictionCertainty
	}
	if err := u.images.SetRestriction(ctx, user.ID, imageIDs, code, certainty); err != nil {
		return domain.AnalyzeResult{}, err
	}
	// 電池を内蔵する製品は出品を止めない。PSE マークを「未確認の項目」として足し、型番ラベルの写真をお願いする
	if domain.HasBattery(raw.RestrictionCode, hits) && !res.Prohibited {
		res.Attributes = domain.WithPSEMark(res.Attributes, nil)
		res.MissingKeys = append(res.MissingKeys, domain.PSEMarkKey)
		if res.PhotoHint == "" {
			res.PhotoHint = domain.PSEPhotoHint
		}
	}
	return res, nil
}

// pickForAnalyze は、種類（本体・型番ラベル・傷や汚れ・付属品）ごとに1枚ずつ順に選び、最大 n 枚にする。
// 型番ラベルを本体の次に優先する（型番や出力が読める）。
func pickForAnalyze(imgs []domain.ItemImage, n int) []domain.ItemImage {
	if len(imgs) <= n {
		return imgs
	}
	order := []domain.ImageKind{domain.ImageMain, domain.ImageLabel, domain.ImageDamage, domain.ImageAccessory}
	byKind := map[domain.ImageKind][]domain.ItemImage{}
	for _, img := range imgs {
		byKind[img.Kind] = append(byKind[img.Kind], img)
	}
	var out []domain.ItemImage
	for i := 0; len(out) < n; i++ {
		added := false
		for _, k := range order {
			if i < len(byKind[k]) && len(out) < n {
				out = append(out, byKind[k][i])
				added = true
			}
		}
		if !added {
			break
		}
	}
	return out
}
