package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// ReplyUsecase は、返信アシスト。メッセージも文案も保存しない（ログにも出さない）。
type ReplyUsecase struct {
	convs domain.ConversationRepository
	ai    domain.ReplySuggester
	items domain.ItemRepository // 出品の公開の情報を文案に使う（WithItems）。nil なら渡さない

	usage      domain.AIUsageRepository // nil なら回数を数えない
	dailyLimit int                      // 1人が1日に頼める回数（0 以下なら上限なし）
	now        func() time.Time
}

// NewReplyUsecase を作る。
func NewReplyUsecase(convs domain.ConversationRepository, ai domain.ReplySuggester) *ReplyUsecase {
	return &ReplyUsecase{convs: convs, ai: ai, now: time.Now}
}

// WithItems は、出品の公開の情報（状態・説明・項目）を返信アシストに渡すための読み口（12/7）。
func (u *ReplyUsecase) WithItems(items domain.ItemRepository) *ReplyUsecase {
	u.items = items
	return u
}

// WithDailyLimit は、1人あたりの1日の回数に上限を付ける（AI_DAILY_LIMIT。読み取り・音声入力・使い方の質問とは別に数える）。
func (u *ReplyUsecase) WithDailyLimit(usage domain.AIUsageRepository, limit int, now func() time.Time) *ReplyUsecase {
	u.usage, u.dailyLimit, u.now = usage, limit, now
	return u
}

var errSuggestFailed = domain.NewError(domain.KindUnavailable, "suggest_failed", "文案を作れませんでした。ご自分で入力するか、時間をおいてもう一度お試しください")

// Suggest は、会話の当事者に、次に送る返信の文案を 2〜3 個返す（まだ1通もなければ、最初のあいさつ）。
// 当事者でなければ「見つからない」、終わった会話なら送信と同じ 409 conversation_closed。
// 文案は domain.NormalizeReplySuggestions を通す（送れない文案は捨てる）。1つも残らなければ 503 suggest_failed。
func (u *ReplyUsecase) Suggest(ctx context.Context, user domain.User, id uint64) ([]string, error) {
	c, err := u.convs.Find(ctx, id)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && c.BuyerID != user.ID && c.SellerID != user.ID) {
		return nil, errConvNotFound
	}
	if err != nil {
		return nil, err
	}
	if !c.Open() {
		return nil, errConvClosed
	}
	msgs, err := u.convs.RecentMessages(ctx, id, domain.MaxReplyContextMessages)
	if err != nil {
		return nil, err
	}
	role := domain.SideBuyer
	if c.SellerID == user.ID {
		role = domain.SideSeller
	}
	price := c.Price
	if role == domain.SideSeller && c.OrderID == 0 {
		// 出品者には、購入が確定するまで、まとまった金額を見せない。文案にも入らないように、AI にも渡さない
		price = nil
	}
	in := domain.ReplyInput{Role: role, ItemName: c.ItemName, Price: price, Stage: domain.ReplyStageOf(c), Now: u.now(),
		Messages: domain.ReplyContext(msgs, user.ID)}
	// 返信の言語は、会話の言語に合わせる（メッセージがなければ、頼んだ人のお知らせの言語）
	in.Lang = domain.ReplyLang(in.Messages, domain.HelpLang(string(user.NotifyLang)))
	// 出品の公開の情報（書いてあることで答え、書いてあることは聞かない）。読めなくても文案は作る
	if u.items != nil && c.ItemID != 0 {
		if d, err := u.items.FindDetail(ctx, c.ItemID); err == nil {
			attrs := make([]domain.Attribute, 0, len(d.Attributes))
			for _, a := range d.Attributes {
				if a.Value != nil && *a.Value != "" {
					attrs = append(attrs, a)
				}
			}
			in.Item = &domain.ReplyItem{Condition: d.Condition, Description: domain.MaskMoney(d.Description), Attributes: attrs}
		}
	}
	switch in.Stage {
	case domain.ReplyCancelRequested:
		in.CancelRequestedBy = c.CancelRequestedBy
	case domain.ReplyAwaitingShipment:
		in.ShipDeadline = c.ShipDeadline
	}

	// 入力を確かめたあと、Gemini を呼ぶ前に数える
	switch err := checkAIUsage(ctx, u.usage, user.ID, domain.UsageReplySuggest, u.dailyLimit, u.now); {
	case err == domain.ErrAIDailyLimit:
		return nil, domain.ErrReplyDailyLimit
	case err != nil:
		return nil, err
	}

	raw, err := u.ai.SuggestReplies(ctx, in)
	if err != nil {
		// ログには、失敗の理由と件数だけを出す（メッセージと文案は出さない）
		slog.ErrorContext(ctx, "reply suggest failed", "user_id", user.ID, "conversation_id", id, "messages", len(in.Messages), "stage", string(in.Stage), "error", err)
		return nil, errSuggestFailed
	}
	out := domain.NormalizeReplySuggestions(raw)
	if len(out) == 0 {
		slog.WarnContext(ctx, "reply suggest: no usable suggestion", "user_id", user.ID, "conversation_id", id, "raw", len(raw))
		return nil, errSuggestFailed
	}
	return out, nil
}
