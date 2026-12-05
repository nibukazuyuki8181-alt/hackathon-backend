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
	items      domain.ItemRepository // 出品した商品に写真を足すとき（AddPhotos）だけ使う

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
	raw, res, err := u.read(ctx, imgs, description, cats, nil)
	if err != nil {
		slog.ErrorContext(ctx, "analyze failed", "user_id", user.ID, "error", err)
		return domain.AnalyzeResult{}, errAnalyzeFailed
	}

	// 出品禁止物のルール: AI の判定（分類と確かさ）と、商品名・説明の言葉の照合を合わせて段階を決める
	hits := domain.CheckText(res.Name, description)
	res.Restriction = domain.Decide(raw.RestrictionCode, raw.RestrictionCertainty, hits)
	res.Prohibited = res.Restriction.Blocked()
	// 説明文の下書き: 出品できないものには出さない。出してよい文か（返品に応じない記載・連絡先・金額がないか）は Go で確かめる
	if !res.Prohibited {
		res.GeneratedDescription = domain.NormalizeGeneratedDescription(raw.Description)
	}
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
		if res.PSEMarkVisible {
			// 写真に PSE マークがはっきり写っていれば、はじめから確認済みにする
			res.Attributes, _, _ = domain.MergePhotoAttributes(res.Attributes, nil, true)
			return res, nil
		}
		res.MissingKeys = append(res.MissingKeys, domain.PSEMarkKey)
		if res.PhotoHint == "" {
			res.PhotoHint = domain.PSEPhotoHint
		}
	}
	return res, nil
}

// read は、写真（種類が偏らないように選んだ最大8枚）と説明文を Gemini に読ませて、検証した結果を返す。
// known があれば、すでに出品されている商品に足す写真として読ませる。
func (u *AnalyzeUsecase) read(ctx context.Context, imgs []domain.ItemImage, description string, cats []domain.Category, known *domain.KnownItem) (domain.RawAnalyzeResult, domain.AnalyzeResult, error) {
	in := domain.AnalyzeInput{Description: description, Categories: cats, Known: known}
	for _, img := range pickForAnalyze(imgs, MaxAnalyzeImages) {
		data, err := u.storage.Get(ctx, img.ObjectName)
		if err != nil {
			return domain.RawAnalyzeResult{}, domain.AnalyzeResult{}, err
		}
		in.Images = append(in.Images, domain.AnalyzeImage{Kind: img.Kind, ContentType: "image/jpeg", Data: data})
	}
	raw, err := u.ai.AnalyzeItem(ctx, in)
	if err != nil {
		return domain.RawAnalyzeResult{}, domain.AnalyzeResult{}, err
	}
	return raw, domain.NormalizeAnalyze(raw, cats), nil
}

// AddPhotosResult は、出品した商品に写真を足した結果。
type AddPhotosResult struct {
	Item      domain.ItemDetail
	Filled    []string                   // 今回確認済みになった項目のキー（なければ空）
	Conflicts []domain.AttributeConflict // すでにある値と、写真から読めた値の食い違い（書き換えていない）
	Analyzed  bool                       // 読み取りができたか（Gemini が混んでいる・失敗したときは false。写真は足してある）
}

var (
	errAddImagesInvalid = domain.NewError(domain.KindBadRequest, "invalid_images", "写真が見つかりません。もう一度選んでください")
	errAddImagesTooMany = domain.NewError(domain.KindBadRequest, "too_many_images", "写真は20枚までです（1回に足せるのは8枚まで）")
	errAddUnavailable   = domain.NewError(domain.KindConflict, "item_unavailable", "売れた商品・削除した商品には、写真を足せません")
	errAddNegotiating   = domain.NewError(domain.KindConflict, "negotiating", "金額がまとまって購入を待っている人がいる間は、写真を足せません")
	errAddItemNotFound  = domain.NewError(domain.KindNotFound, "not_found", "商品が見つかりません")
	errAddNotConfigured = errors.New("analyze usecase: item repository is not set")
)

// WithItems は、出品した商品に写真を足す（AddPhotos）のに使う出品の読み書きを足す。
func (u *AnalyzeUsecase) WithItems(items domain.ItemRepository) *AnalyzeUsecase {
	u.items = items
	return u
}

// AddPhotos は、出品した商品に、あとから写真を足す（「商品からのお願い」に写真で答える）。
// 足した写真だけを、いまの商品名・カテゴリ・説明を文脈にして読み取り、いま未確認か推定の項目だけを、
// 写真からはっきり読めた値で埋める（domain.MergePhotoAttributes）。商品名・カテゴリ・状態・金額は変えない。
// 金額を相談中でも足せる（足した情報が、次の1手から交渉に効く）。まとまって購入者を待っている間は足せない。
// 読み取りができなくても（Gemini の混雑・失敗、1日の回数の上限）、写真は足す（Analyzed=false）。
// 足した写真で「出品できないもの」と判定されたら、写真を足さずに 422 prohibited_item。
func (u *AnalyzeUsecase) AddPhotos(ctx context.Context, user domain.User, itemID uint64, imageIDs []uint64) (AddPhotosResult, error) {
	if u.items == nil {
		return AddPhotosResult{}, errAddNotConfigured
	}
	d, err := u.items.FindDetail(ctx, itemID)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && d.OwnerID != user.ID) {
		return AddPhotosResult{}, errAddItemNotFound // 他人の出品は、あるかどうかも見せない
	}
	if err != nil {
		return AddPhotosResult{}, err
	}
	// 足せるのは、募集中の出品（金額を相談中の相手がいてもよい）。金額がまとまって購入を待っている人がいる間は、内容を変えない
	switch err := domain.CanAddPhotos(d.Status, d.MatchedCount); {
	case errors.Is(err, domain.ErrItemNegotiating):
		return AddPhotosResult{}, errAddNegotiating
	case err != nil:
		return AddPhotosResult{}, errAddUnavailable
	}
	seen := map[uint64]bool{}
	for _, id := range imageIDs {
		if seen[id] {
			return AddPhotosResult{}, errAddImagesInvalid
		}
		seen[id] = true
	}
	if len(imageIDs) == 0 {
		return AddPhotosResult{}, errAddImagesInvalid
	}
	if len(imageIDs) > domain.MaxAddImages || len(d.Images)+len(imageIDs) > domain.MaxItemImageCount {
		return AddPhotosResult{}, errAddImagesTooMany
	}
	imgs, err := u.images.FindOwned(ctx, user.ID, imageIDs)
	if errors.Is(err, domain.ErrNotFound) {
		return AddPhotosResult{}, errAddImagesInvalid
	}
	if err != nil {
		return AddPhotosResult{}, err
	}
	for _, img := range imgs {
		if img.ItemID != nil {
			return AddPhotosResult{}, errAddImagesInvalid // すでに出品に使われている写真
		}
	}

	res := AddPhotosResult{Filled: []string{}, Conflicts: []domain.AttributeConflict{}}
	var attrs *[]domain.Attribute
	if raw, read, ok := u.readAdded(ctx, user, d, imgs); ok {
		res.Analyzed = true
		// 出品禁止物のルール: 足した写真の AI の判定と、いまの商品名・説明の言葉の照合。block なら足さない。confirm は止めない
		if r := domain.Decide(raw.RestrictionCode, raw.RestrictionCertainty, domain.CheckText(d.Name, d.Description)); r.Blocked() {
			return AddPhotosResult{}, domain.RestrictionError(domain.ErrProhibitedItem, r)
		}
		code, certainty := "", ""
		if _, known := domain.FindRestriction(domain.RestrictionCode(raw.RestrictionCode)); known {
			code, certainty = raw.RestrictionCode, raw.RestrictionCertainty
		}
		if err := u.images.SetRestriction(ctx, user.ID, imageIDs, code, certainty); err != nil {
			return AddPhotosResult{}, err
		}
		merged, filled, conflicts := domain.MergePhotoAttributes(d.Attributes, read.Attributes, read.PSEMarkVisible)
		res.Filled, res.Conflicts = filled, conflicts
		if len(filled) > 0 {
			attrs = &merged
		}
	}

	switch err := u.items.AddImages(ctx, d.ID, user.ID, imageIDs, attrs, res.Filled); {
	case errors.Is(err, domain.ErrNotFound):
		return AddPhotosResult{}, errAddItemNotFound
	case errors.Is(err, domain.ErrItemNegotiating):
		return AddPhotosResult{}, errAddNegotiating
	case errors.Is(err, domain.ErrItemUnavailable):
		return AddPhotosResult{}, errAddUnavailable
	case errors.Is(err, domain.ErrTooManyImages):
		return AddPhotosResult{}, errAddImagesTooMany
	case errors.Is(err, domain.ErrConflict):
		return AddPhotosResult{}, errAddImagesInvalid
	case err != nil:
		return AddPhotosResult{}, err
	}
	if res.Item, err = u.items.FindDetail(ctx, d.ID); err != nil {
		return AddPhotosResult{}, err
	}
	return res, nil
}

// readAdded は、足した写真だけを読み取る。カテゴリは出品のものに固定する（読み取りでカテゴリを変えさせない）。
// 読み取れなかったとき（1日の回数の上限・Gemini の混雑や失敗・カテゴリが見つからない）は ok=false。写真を足すことは止めない。
func (u *AnalyzeUsecase) readAdded(ctx context.Context, user domain.User, d domain.ItemDetail, imgs []domain.ItemImage) (domain.RawAnalyzeResult, domain.AnalyzeResult, bool) {
	cats, err := u.categories.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "add photos: categories", "item_id", d.ID, "error", err)
		return domain.RawAnalyzeResult{}, domain.AnalyzeResult{}, false
	}
	var own []domain.Category
	for _, c := range cats {
		if c.ID == d.CategoryID {
			own = []domain.Category{c}
		}
	}
	if own == nil {
		return domain.RawAnalyzeResult{}, domain.AnalyzeResult{}, false
	}
	// 1日の回数の上限（analyze の枠）に数える。上限に達していたら、読み取らずに写真だけ足す
	if err := checkAIUsage(ctx, u.usage, user.ID, domain.UsageAnalyzeItem, u.dailyLimit, u.now); err != nil {
		slog.WarnContext(ctx, "add photos: not analyzed", "item_id", d.ID, "error", err)
		return domain.RawAnalyzeResult{}, domain.AnalyzeResult{}, false
	}
	raw, read, err := u.read(ctx, imgs, d.Description, own, &domain.KnownItem{CategoryName: own[0].Name, Name: d.Name})
	if err != nil {
		slog.WarnContext(ctx, "add photos: analyze failed", "item_id", d.ID, "error", err)
		return domain.RawAnalyzeResult{}, domain.AnalyzeResult{}, false
	}
	return raw, read, true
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
