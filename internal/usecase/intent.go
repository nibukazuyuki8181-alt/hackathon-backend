package usecase

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// IntentUsecase は探しもの（X1）。欲しいものの文章を条件に直して登録する。
type IntentUsecase struct {
	intents    domain.IntentRepository
	categories domain.CategoryRepository
	ai         domain.AIClient
	dailyLimit int
	now        func() time.Time

	usage        domain.AIUsageRepository // nil なら回数を数えない
	aiDailyLimit int                      // 1人が1日に文章を読み取れる回数（0 以下なら上限なし）
}

// WithAIDailyLimit は、1人あたりの1日の文章の読み取り（Parse）の回数に上限を付ける（AI_DAILY_LIMIT）。
func (u *IntentUsecase) WithAIDailyLimit(usage domain.AIUsageRepository, limit int) *IntentUsecase {
	u.usage, u.aiDailyLimit = usage, limit
	return u
}

// NewIntentUsecase を作る。
func NewIntentUsecase(intents domain.IntentRepository, categories domain.CategoryRepository, ai domain.AIClient, dailyLimit int, now func() time.Time) *IntentUsecase {
	return &IntentUsecase{intents: intents, categories: categories, ai: ai, dailyLimit: dailyLimit, now: now}
}

var (
	errIntentNotFound = domain.NewError(domain.KindNotFound, "not_found", "探しものが見つかりません")
	errIntentText     = domain.NewError(domain.KindBadRequest, "invalid_text", "欲しいものを1000文字以内で書いてください")
	errParseFailed    = domain.NewError(domain.KindUnavailable, "parse_failed", "文章を条件にできませんでした。少し言い換えて、もう一度お試しください")
)

// Parse は、欲しいものの文章を条件に直す（登録はしない）。
func (u *IntentUsecase) Parse(ctx context.Context, user domain.User, text string) (domain.ParsedIntent, error) {
	if !domain.ValidIntentText(text) {
		return domain.ParsedIntent{}, errIntentText
	}
	cats, err := u.categories.List(ctx)
	if err != nil {
		return domain.ParsedIntent{}, err
	}
	if err := checkAIUsage(ctx, u.usage, user.ID, domain.UsageParseIntent, u.aiDailyLimit, u.now); err != nil {
		return domain.ParsedIntent{}, err
	}
	raw, err := u.ai.ParseIntent(ctx, domain.ParseIntentInput{Text: text, Categories: cats})
	if err != nil {
		slog.ErrorContext(ctx, "parse intent failed", "user_id", user.ID, "error", err)
		return domain.ParsedIntent{}, errParseFailed
	}
	parsed := domain.NormalizeIntent(raw, cats)
	// 出品禁止物のルール: 探しものには block だけを使う（AI の判定と、文章・まとめの言葉の照合）
	parsed.Restriction = domain.DecideIntent(raw.RestrictionCode, raw.RestrictionCertainty, domain.CheckText(text, parsed.Conditions.Summary))
	// 探しものとして受け付けない文（AI への指示・無料で欲しい・あいさつ など）は、理由を返して画面がチャットで伝える
	parsed.Issue = domain.DecideIntentIssue(raw.Issue, text, raw.BudgetYen)
	if parsed.Issue.Blocking() {
		slog.InfoContext(ctx, "intent issue", "user_id", user.ID, "issue", string(parsed.Issue), "ai", raw.Issue)
	}
	return parsed, nil
}

// checkIntentRestriction は、取引できないものを探す登録を断る（422 prohibited_intent）。
// 文章と、条件（まとめ・値）の言葉を照らす。
func checkIntentRestriction(text string, c domain.IntentConditions) error {
	// AI への指示や、無料で欲しいという文は、登録でも断る（言葉の照合だけ。AI は使わない）
	if issue := domain.DetectIntentIssue(text); issue.Blocking() {
		return domain.NewError(domain.KindUnprocessable, "intent_issue", issue.Message())
	}
	texts := []string{text, c.Summary}
	for _, cr := range append(append([]domain.Criterion{}, c.Required...), c.Preferred...) {
		texts = append(texts, cr.Label+" "+cr.Value)
	}
	if r := domain.DecideIntent("", "", domain.CheckText(texts...)); r.Blocked() {
		return domain.RestrictionError(domain.ErrProhibitedIntent, r)
	}
	return nil
}

func (u *IntentUsecase) category(ctx context.Context, id uint32) (domain.Category, error) {
	cats, err := u.categories.List(ctx)
	if err != nil {
		return domain.Category{}, err
	}
	for _, c := range cats {
		if c.ID == id {
			return c, nil
		}
	}
	return domain.Category{}, badRequest("invalid_category", "カテゴリを選んでください")
}

// CreateIntentInput は探しものの登録の入力。条件は Parse の結果を本人が確認・修正したもの。
type CreateIntentInput struct {
	Text             string
	Conditions       domain.IntentConditions
	MaxPrice         int64
	NegotiationStyle domain.NegotiationStyle
}

// Create は探しものを登録し、マッチングの job を積む。
func (u *IntentUsecase) Create(ctx context.Context, user domain.User, in CreateIntentInput) (domain.Intent, error) {
	if !domain.ValidIntentText(in.Text) {
		return domain.Intent{}, errIntentText
	}
	price, err := validatePrice(in.MaxPrice)
	if err != nil {
		return domain.Intent{}, badRequest("price_out_of_range", "「これ以下なら買う」は300円から9,999,999円の間で入力してください")
	}
	style := in.NegotiationStyle
	if style == "" {
		style = domain.StyleBalanced
	}
	if !style.Valid() {
		return domain.Intent{}, badRequest("invalid_style", "交渉の進め方を選んでください")
	}
	cat, err := u.category(ctx, in.Conditions.CategoryID)
	if err != nil {
		return domain.Intent{}, err
	}
	conditions := domain.NormalizeConditions(cat, in.Conditions)
	if err := checkIntentRestriction(in.Text, conditions); err != nil {
		return domain.Intent{}, err
	}
	if u.dailyLimit > 0 {
		n, err := u.intents.CountCreatedSince(ctx, user.ID, u.now().Add(-24*time.Hour))
		if err != nil {
			return domain.Intent{}, err
		}
		if n >= u.dailyLimit {
			return domain.Intent{}, domain.NewError(domain.KindConflict, "daily_limit", "1日に登録できる数の上限に達しました。明日もう一度お試しください")
		}
	}
	created, err := u.intents.Create(ctx, domain.Intent{
		UserID: user.ID, OriginalText: strings.TrimSpace(in.Text), Conditions: conditions,
		MaxPrice: price, NegotiationStyle: style, Status: domain.IntentActive,
	})
	if err != nil {
		return domain.Intent{}, err
	}
	return u.intents.Find(ctx, created.ID)
}

// Get は自分の探しもの。他人のものは「見つからない」と同じにする。
func (u *IntentUsecase) Get(ctx context.Context, user domain.User, id uint64) (domain.Intent, error) {
	it, err := u.intents.Find(ctx, id)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && (it.UserID != user.ID || it.Status == domain.IntentDeleted)) {
		return domain.Intent{}, errIntentNotFound
	}
	return it, err
}

// List は自分の探しもの（削除したものは除く）。
func (u *IntentUsecase) List(ctx context.Context, user domain.User) ([]domain.Intent, error) {
	return u.intents.ListByUser(ctx, user.ID)
}

// UpdateIntentInput は探しものの変更。nil の項目は変えない。
type UpdateIntentInput struct {
	Text             *string
	Conditions       *domain.IntentConditions
	MaxPrice         *int64
	NegotiationStyle *domain.NegotiationStyle
	Paused           *bool
}

// Update は探しものを変える。金額を相談中でも変えられる（12/5: 「交渉中は変えられない」をやめた）。見つかったあと（fulfilled）は変えられない。
// 進行中の交渉は、変更に合わせて取り消す（domain.IntentRepository.Update）:
//   - 条件を変えた／探すのを止めた → すべて取り消して、判定からやり直す（同じ商品とも、もう一度交渉できる）
//   - 「これ以下なら買う」を下げた → まとまっていた金額が超えるものだけ取り消す。上げたときは何も取り消さない
//   - 文章だけ・交渉の進め方 → 何も取り消さない
//
// いまと同じ値の送り直しは、変更に数えない。
func (u *IntentUsecase) Update(ctx context.Context, user domain.User, id uint64, in UpdateIntentInput) (domain.Intent, error) {
	it, err := u.Get(ctx, user, id)
	if err != nil {
		return domain.Intent{}, err
	}
	var ch domain.IntentChanges
	if in.Text != nil {
		text := strings.TrimSpace(*in.Text)
		if !domain.ValidIntentText(text) {
			return domain.Intent{}, errIntentText
		}
		ch.OriginalText = &text
	}
	if in.Conditions != nil {
		cat, err := u.category(ctx, in.Conditions.CategoryID)
		if err != nil {
			return domain.Intent{}, err
		}
		c := domain.NormalizeConditions(cat, *in.Conditions)
		ch.Conditions = &c
	}
	if in.MaxPrice != nil {
		p, err := validatePrice(*in.MaxPrice)
		if err != nil {
			return domain.Intent{}, badRequest("price_out_of_range", "「これ以下なら買う」は300円から9,999,999円の間で入力してください")
		}
		ch.MaxPrice = &p
	}
	if in.NegotiationStyle != nil {
		if !in.NegotiationStyle.Valid() {
			return domain.Intent{}, badRequest("invalid_style", "交渉の進め方を選んでください")
		}
		ch.NegotiationStyle = in.NegotiationStyle
	}
	ch.Paused = in.Paused

	// 文章か条件を変えるときは、出品禁止物のルールをもう一度当てはめる
	if ch.OriginalText != nil || ch.Conditions != nil {
		text, conditions := it.OriginalText, it.Conditions
		if ch.OriginalText != nil {
			text = *ch.OriginalText
		}
		if ch.Conditions != nil {
			conditions = *ch.Conditions
		}
		if err := checkIntentRestriction(text, conditions); err != nil {
			return domain.Intent{}, err
		}
	}

	if it.Status != domain.IntentActive && it.Status != domain.IntentPaused {
		return domain.Intent{}, domain.NewError(domain.KindConflict, "fulfilled", "見つかった探しものは変更できません")
	}
	// いまと同じ値は、変更に数えない
	if ch.OriginalText != nil && *ch.OriginalText == it.OriginalText {
		ch.OriginalText = nil
	}
	if ch.Conditions != nil && reflect.DeepEqual(normalizedConditions(*ch.Conditions), normalizedConditions(it.Conditions)) {
		ch.Conditions = nil
	}
	if ch.MaxPrice != nil && *ch.MaxPrice == it.MaxPrice {
		ch.MaxPrice = nil
	}
	if ch.NegotiationStyle != nil && *ch.NegotiationStyle == it.NegotiationStyle {
		ch.NegotiationStyle = nil
	}
	if ch.Paused != nil && *ch.Paused == (it.Status == domain.IntentPaused) {
		ch.Paused = nil
	}
	touches := ch.OriginalText != nil || ch.Conditions != nil || ch.MaxPrice != nil || ch.NegotiationStyle != nil
	resumed := ch.Paused != nil && !*ch.Paused && it.Status == domain.IntentPaused
	rematch := (it.Status == domain.IntentActive && touches) || resumed
	if err := u.intents.Update(ctx, id, ch, rematch); err != nil {
		return domain.Intent{}, err
	}
	return u.intents.Find(ctx, id)
}

// normalizedConditions は、比べるために、空の並びを nil にそろえる。
func normalizedConditions(c domain.IntentConditions) domain.IntentConditions {
	if len(c.Required) == 0 {
		c.Required = nil
	}
	if len(c.Preferred) == 0 {
		c.Preferred = nil
	}
	return c
}

// Delete は探しものを削除する。進行中の交渉は、すべて取り消す。
func (u *IntentUsecase) Delete(ctx context.Context, user domain.User, id uint64) error {
	it, err := u.Get(ctx, user, id)
	if err != nil {
		return err
	}
	if it.Status == domain.IntentFulfilled {
		return domain.NewError(domain.KindConflict, "fulfilled", "見つかった探しものは削除できません")
	}
	return u.intents.Delete(ctx, id)
}
