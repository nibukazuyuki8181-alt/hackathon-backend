package usecase

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// MatchUsecase はマッチング（X2）。出品・探しものが登録されたとき・枠が空いたときに、相手の候補を判定して交渉を始める。
// 交渉は、複数の相手と同時に進める（12/5 決定）: 1つの探しものに商品を limits.PerIntent 件まで並べ、
// 1つの出品は limits.PerItem 人までと同時に交渉する。候補は RankCandidates の順に、枠が埋まるまで始める。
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
	limits         domain.MatchLimits
}

// WithLimits は、同時に進める交渉の数の上限を決める（INTENT_MAX_PARALLEL・ITEM_MAX_PARALLEL）。決めなければ既定（3件・5人）。
func (u *MatchUsecase) WithLimits(l domain.MatchLimits) *MatchUsecase {
	u.limits = l
	return u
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
// 前の判定（一致・一致の可能性あり）が残っていれば、Gemini を呼び直さずにそれを使う。
// 判定できなかった（AI の失敗）ときは Status が空。AI が混んでいたときは domain.ErrAIBusy を返す。
func (u *MatchUsecase) judge(ctx context.Context, item domain.ItemDetail, intent domain.Intent, catName string) (domain.MatchJudgement, uint32, error) {
	if item.MinPrice == nil {
		// 「これ以上なら売る」が空欄の出品（必須にする前のもの）は、金額が決まるまで組み合わせない
		return domain.MatchJudgement{}, 0, nil
	}
	if !domain.MeetsCondition(item.Condition, intent.Conditions.DesiredCondition) {
		return domain.MatchJudgement{Status: domain.MatchNo, UnconfirmedKeys: []string{}, Reason: "商品の状態が希望に届かない"}, 0, nil
	}
	ok, width := domain.PriceOverlap(*item.MinPrice, intent.MaxPrice)
	if !ok {
		return domain.MatchJudgement{Status: domain.MatchNoOverlap, UnconfirmedKeys: []string{}}, 0, nil
	}
	stored, found, err := u.matches.StoredJudgement(ctx, item.ID, intent.ID)
	if err != nil {
		return domain.MatchJudgement{}, 0, err
	}
	if found {
		return stored, width, nil
	}
	in := domain.JudgeMatchInput{Intent: domain.NewIntentPublicView(intent), Item: domain.NewItemPublicView(item, catName)}
	j, err := u.ai.JudgeMatch(ctx, in)
	if err != nil {
		// 判定に失敗した組み合わせは保存せず、次の機会に判定し直す
		slog.WarnContext(ctx, "judge match failed", "item_id", item.ID, "intent_id", intent.ID, "error", err)
		if errors.Is(err, domain.ErrAIBusy) {
			return domain.MatchJudgement{}, 0, domain.ErrAIBusy
		}
		return domain.MatchJudgement{}, 0, nil
	}
	return domain.NormalizeJudgement(j, in), width, nil
}

// pair は、判定する組み合わせ1つ。registeredAt は相手（候補の側）が登録した日時。
type pair struct {
	item         domain.ItemDetail
	intent       domain.Intent
	registeredAt time.Time
}

// matchPairs は、組み合わせを順に判定して保存し、良い相手から順に、枠が埋まるまで交渉を始める。
// byItem は、出品の側から探しているか（MatchItem）。
// AI が混んでいたら、その回はそこで打ち切る（残りの組み合わせも同じように待たされるだけなので）。
// そこまでの判定は保存してあるので、やり直しのときは Gemini を呼び直さない。
func (u *MatchUsecase) matchPairs(ctx context.Context, pairs []pair, catName string, byItem bool) error {
	var cands []domain.Candidate
	for _, p := range pairs {
		j, width, err := u.judge(ctx, p.item, p.intent, catName)
		if err != nil {
			return err // ErrAIBusy なら、少し待ってこの job をやり直す
		}
		if j.Status == "" {
			continue
		}
		matchID, err := u.matches.SaveMatch(ctx, p.item.ID, p.intent.ID, j)
		if err != nil {
			return err
		}
		if j.Status == domain.MatchYes || j.Status == domain.MatchPossible {
			cands = append(cands, domain.Candidate{MatchID: matchID, ItemID: p.item.ID, IntentID: p.intent.ID, Status: j.Status,
				OverlapWidth: width, PreferredHits: j.PreferredHits, RegisteredAt: p.registeredAt})
		}
	}
	return u.start(ctx, cands, byItem)
}

// MatchItem は、出品に合う探しものを判定し、良い相手から順に、出品の枠が埋まるまで交渉を始める。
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
	limits := u.limits.OrDefault()
	if item.OpenNegotiations() >= limits.PerItem {
		return nil // 枠が埋まっている。空いたときに、もう一度探す（交渉が終わると job が積まれる）
	}
	if err := u.checkCapacity(ctx); err != nil {
		return err
	}
	catIDs, err := u.relatedCategories(ctx, item.CategoryID, true)
	if err != nil {
		return err
	}
	intents, err := u.matches.CandidateIntents(ctx, item.Item, catIDs, u.candidateLimit, limits.PerIntent)
	if err != nil {
		return err
	}
	pairs := make([]pair, 0, len(intents))
	for _, in := range intents {
		pairs = append(pairs, pair{item: item, intent: in, registeredAt: in.CreatedAt})
	}
	return u.matchPairs(ctx, pairs, u.categoryName(ctx, item.CategoryID), true)
}

// MatchIntent は、探しものに合う出品を判定し、良い商品から順に、探しものの枠が埋まるまで交渉を始める。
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
	limits := u.limits.OrDefault()
	if len(intent.Candidates) >= limits.PerIntent {
		return nil // 枠が埋まっている。空いたときに、もう一度探す（交渉が終わると job が積まれる）
	}
	if err := u.checkCapacity(ctx); err != nil {
		return err
	}
	catIDs, err := u.relatedCategories(ctx, intent.Conditions.CategoryID, false)
	if err != nil {
		return err
	}
	items, err := u.matches.CandidateItems(ctx, intent, catIDs, u.candidateLimit, limits.PerItem)
	if err != nil {
		return err
	}
	pairs := make([]pair, 0, len(items))
	for _, item := range items {
		pairs = append(pairs, pair{item: item, intent: intent, registeredAt: item.CreatedAt})
	}
	return u.matchPairs(ctx, pairs, u.categoryName(ctx, intent.Conditions.CategoryID), false)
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

// start は、並べた順に、枠が埋まるまで交渉を始める。
// 自分の側（byItem なら出品、そうでなければ探しもの）の枠が埋まったら終わり。相手の側の枠が埋まっていたら、その相手を飛ばして次へ
// （飛ばした相手は判定が残るので、相手の枠が空いたときに、相手の側から探し直して始まる）。
// 全体の上限（同時に進める交渉の数）に達したら ErrBusy を返し、この job をあとでやり直す（そこまでに始めた交渉はそのまま進む）。
func (u *MatchUsecase) start(ctx context.Context, cands []domain.Candidate, byItem bool) error {
	limits := u.limits.OrDefault()
	for _, c := range domain.RankCandidates(cands) {
		if err := u.checkCapacity(ctx); err != nil {
			return err
		}
		id, res, err := u.matches.StartNegotiation(ctx, c, u.maxRounds, limits)
		if err != nil {
			return err
		}
		switch res {
		case domain.StartOK:
			slog.InfoContext(ctx, "negotiation started", "negotiation_id", id, "item_id", c.ItemID, "intent_id", c.IntentID, "match", c.Status)
		case domain.StartItemFull:
			if byItem {
				return nil
			}
		case domain.StartIntentFull:
			if !byItem {
				return nil
			}
		}
	}
	return nil
}

// ErrNotYet は、job がまだ実行する時刻ではなかったとき（期限切れの job が少し早く動いた など）。
// NotYetError で包んで、あとどれだけ待つかを伝える。
var ErrNotYet = errors.New("not yet")

// NotYetError は「まだ早い。Wait だけ待ってからやり直す」。
type NotYetError struct{ Wait time.Duration }

func (e NotYetError) Error() string        { return "not yet: wait " + e.Wait.String() }
func (e NotYetError) Is(target error) bool { return target == ErrNotYet }

// NotYetWait は、err から待つ時間を取り出す（分からなければ1分）。少なくとも1秒は待つ。
func NotYetWait(err error) time.Duration {
	var e NotYetError
	if errors.As(err, &e) && e.Wait > 0 {
		return e.Wait + time.Second
	}
	return time.Minute
}

// RetryLater は、上限で待たされた job をあとでやり直すための待ち時間。
const RetryLater = 2 * time.Minute
