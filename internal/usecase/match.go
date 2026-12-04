package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// MatchUsecase はマッチング（X2）。出品・探しものが登録されたときに1回、相手の候補を判定して交渉を始める。
type MatchUsecase struct {
	matches    domain.MatchRepository
	items      domain.ItemRepository
	intents    domain.IntentRepository
	categories domain.CategoryRepository
	jobs       domain.JobRepository
	ai         domain.AIClient

	candidateLimit int
	maxRunning     int
	maxRounds      int
}

// NewMatchUsecase を作る。
func NewMatchUsecase(matches domain.MatchRepository, items domain.ItemRepository, intents domain.IntentRepository,
	categories domain.CategoryRepository, jobs domain.JobRepository, ai domain.AIClient, candidateLimit, maxRunning, maxRounds int) *MatchUsecase {
	return &MatchUsecase{matches: matches, items: items, intents: intents, categories: categories, jobs: jobs, ai: ai,
		candidateLimit: candidateLimit, maxRunning: maxRunning, maxRounds: maxRounds}
}

// ErrBusy は、同時に進める交渉が上限に達しているとき。job はあとでやり直す。
var ErrBusy = errors.New("too many running negotiations")

func (u *MatchUsecase) categoryName(ctx context.Context, id uint32) string {
	cats, err := u.categories.List(ctx)
	if err != nil {
		return ""
	}
	for _, c := range cats {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

// relatedCategories は、出品なら自分とその上の分類、探しものなら自分とその下の分類の ID。
func (u *MatchUsecase) relatedCategories(ctx context.Context, id uint32, up bool) ([]uint32, error) {
	cats, err := u.categories.List(ctx)
	if err != nil {
		return nil, err
	}
	if up {
		return domain.SelfAndAncestors(cats, id), nil
	}
	return domain.SelfAndDescendants(cats, id), nil
}

// judge は、1つの組み合わせを判定する。状態と金額は Go で先に判定し、合わなければ Gemini を呼ばない。
// AI が混んでいて判定できなかったときは、busy に印を付ける（job をあとでやり直す）。
func (u *MatchUsecase) judge(ctx context.Context, item domain.ItemDetail, intent domain.Intent, catName string, busy *bool) (domain.MatchJudgement, uint32) {
	if !domain.MeetsCondition(item.Condition, intent.Conditions.DesiredCondition) {
		return domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}, Reason: "商品の状態が希望に届かない"}, 0
	}
	if item.MinPrice == nil {
		// 「これ以上なら売る」が空欄の出品（必須にする前のもの）は、金額が決まるまで組み合わせない
		return domain.MatchJudgement{}, 0
	}
	ok, width := domain.PriceOverlap(*item.MinPrice, intent.MaxPrice)
	if !ok {
		return domain.MatchJudgement{Status: domain.MatchNoOverlap, UnconfirmedKeys: []string{}}, 0
	}
	in := domain.JudgeMatchInput{Intent: domain.NewIntentPublicView(intent), Item: domain.NewItemPublicView(item, catName)}
	j, err := u.ai.JudgeMatch(ctx, in)
	if err != nil {
		// 判定に失敗した組み合わせは保存せず、次の機会に判定し直す
		slog.WarnContext(ctx, "judge match failed", "item_id", item.ID, "intent_id", intent.ID, "error", err)
		if errors.Is(err, domain.ErrAIBusy) {
			*busy = true
		}
		return domain.MatchJudgement{}, 0
	}
	return domain.NormalizeJudgement(j, in), width
}

// MatchItem は、出品に合う探しものを判定し、いちばん良い相手と交渉を始める。
func (u *MatchUsecase) MatchItem(ctx context.Context, itemID uint64) error {
	item, err := u.items.FindDetail(ctx, itemID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.Status != domain.ItemActive || !item.AcceptOffers || item.MinPrice == nil {
		return nil // 金額が空欄の出品は、持ち主が金額を決めるまで相手を探さない
	}
	if err := u.checkCapacity(ctx); err != nil {
		return err
	}
	catIDs, err := u.relatedCategories(ctx, item.CategoryID, true)
	if err != nil {
		return err
	}
	intents, err := u.matches.CandidateIntents(ctx, item.Item, catIDs, u.candidateLimit)
	if err != nil {
		return err
	}
	catName := u.categoryName(ctx, item.CategoryID)
	var cands []domain.Candidate
	busy := false
	for _, in := range intents {
		j, width := u.judge(ctx, item, in, catName, &busy)
		if j.Status == "" {
			continue
		}
		matchID, err := u.matches.SaveMatch(ctx, item.ID, in.ID, j)
		if err != nil {
			return err
		}
		if j.Status == domain.MatchYes || j.Status == domain.MatchPossible {
			cands = append(cands, domain.Candidate{MatchID: matchID, ItemID: item.ID, IntentID: in.ID, Status: j.Status,
				OverlapWidth: width, PreferredHits: j.PreferredHits, RegisteredAt: in.CreatedAt})
		}
	}
	if err := u.start(ctx, cands); err != nil {
		return err
	}
	if busy {
		return domain.ErrAIBusy // 判定できなかった組み合わせを、少し待って判定し直す
	}
	return nil
}

// MatchIntent は、探しものに合う出品を判定し、いちばん良い相手と交渉を始める。
func (u *MatchUsecase) MatchIntent(ctx context.Context, intentID uint64) error {
	intent, err := u.intents.Find(ctx, intentID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if intent.Status != domain.IntentActive {
		return nil
	}
	if err := u.checkCapacity(ctx); err != nil {
		return err
	}
	catIDs, err := u.relatedCategories(ctx, intent.Conditions.CategoryID, false)
	if err != nil {
		return err
	}
	items, err := u.matches.CandidateItems(ctx, intent, catIDs, u.candidateLimit)
	if err != nil {
		return err
	}
	catName := u.categoryName(ctx, intent.Conditions.CategoryID)
	var cands []domain.Candidate
	busy := false
	for _, item := range items {
		j, width := u.judge(ctx, item, intent, catName, &busy)
		if j.Status == "" {
			continue
		}
		matchID, err := u.matches.SaveMatch(ctx, item.ID, intent.ID, j)
		if err != nil {
			return err
		}
		if j.Status == domain.MatchYes || j.Status == domain.MatchPossible {
			cands = append(cands, domain.Candidate{MatchID: matchID, ItemID: item.ID, IntentID: intent.ID, Status: j.Status,
				OverlapWidth: width, PreferredHits: j.PreferredHits, RegisteredAt: item.CreatedAt})
		}
	}
	if err := u.start(ctx, cands); err != nil {
		return err
	}
	if busy {
		return domain.ErrAIBusy // 判定できなかった組み合わせを、少し待って判定し直す
	}
	return nil
}

func (u *MatchUsecase) checkCapacity(ctx context.Context) error {
	if u.maxRunning <= 0 {
		return nil
	}
	n, err := u.matches.CountRunningNegotiations(ctx)
	if err != nil {
		return err
	}
	if n >= u.maxRunning {
		return ErrBusy
	}
	return nil
}

// start は、並べた順に交渉を始められる相手を探す（相手がほかで交渉中なら次へ）。
func (u *MatchUsecase) start(ctx context.Context, cands []domain.Candidate) error {
	for _, c := range domain.RankCandidates(cands) {
		id, ok, err := u.matches.StartNegotiation(ctx, c, u.maxRounds)
		if err != nil {
			return err
		}
		if ok {
			slog.InfoContext(ctx, "negotiation started", "negotiation_id", id, "item_id", c.ItemID, "intent_id", c.IntentID, "match", c.Status)
			return nil
		}
	}
	return nil
}

// RetryLater は、上限で待たされた job をあとでやり直すための待ち時間。
const RetryLater = 2 * time.Minute
