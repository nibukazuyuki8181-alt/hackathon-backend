package usecase

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
)

// MatchUsecase はマッチング（X2）。出品・探しものが登録されたとき・枠が空いたときに、相手の候補を選んで採点し、交渉を始める。
// 交渉は、複数の相手と同時に進める（12/5 決定）: 1つの探しものに商品を limits.PerIntent 件まで並べ、
// 1つの出品は limits.PerItem 人までと同時に交渉する。
//
// 候補の選び方（12/6 決定。実装指示 L 章）:
//  1. 拾う: 出品と探しものを文章にしてベクトル（Embedding）にし、コサイン類似度の上位 topK 件を候補にする（分類はまたいでよい）。
//     ベクトルがまだない相手は、今までどおり分類の木の中から登録の早い順に補う
//  2. ふるい: 商品の状態・金額の重なりを Go で確かめる（自分のもの・相手役どうし・ブロック・枠・閉じた組み合わせは SQL で外す）
//  3. 採点: Gemini が 0〜100 の点数を付ける（並べて呼ぶ）
//  4. 交渉: 基準点（minScore）以上の相手だけ、RankCandidates の順（点数が先）に、枠が埋まるまで始める。
//     基準点に届かない組み合わせは「不一致」として保存し、条件・内容が変わるまで採点し直さない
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

	embedder   domain.Embedder // nil なら Embedding を使わない（今までどおり分類の木の中から選ぶ）
	embeddings domain.EmbeddingRepository
	topK       int
	minScore   int
	parallel   int
}

// 既定値（MATCH_TOP_K・MATCH_MIN_SCORE・MATCH_JUDGE_PARALLEL）。
const (
	DefaultMatchTopK          = 20
	DefaultMatchJudgeParallel = 5
)

// WithLimits は、同時に進める交渉の数の上限を決める（INTENT_MAX_PARALLEL・ITEM_MAX_PARALLEL）。決めなければ既定（3件・5人）。
func (u *MatchUsecase) WithLimits(l domain.MatchLimits) *MatchUsecase {
	u.limits = l
	return u
}

// WithRecommend は、Embedding で候補を拾う設定（MATCH_TOP_K・MATCH_MIN_SCORE・MATCH_JUDGE_PARALLEL）。0 なら既定値。
func (u *MatchUsecase) WithRecommend(e domain.Embedder, repo domain.EmbeddingRepository, topK, minScore, parallel int) *MatchUsecase {
	u.embedder, u.embeddings = e, repo
	if topK > 0 {
		u.topK = topK
	}
	if minScore > 0 {
		u.minScore = minScore
	}
	if parallel > 0 {
		u.parallel = parallel
	}
	return u
}

// NewMatchUsecase を作る。candidateLimit は、ベクトルがない相手を分類の木の中から補う数（MATCH_CANDIDATE_LIMIT）。
func NewMatchUsecase(matches domain.MatchRepository, items domain.ItemRepository, intents domain.IntentRepository,
	categories domain.CategoryRepository, jobs domain.JobRepository, ai domain.AIClient, candidateLimit, maxRunning, maxRounds int) *MatchUsecase {
	return &MatchUsecase{matches: matches, items: items, intents: intents, categories: categories, jobs: jobs, ai: ai,
		candidateLimit: candidateLimit, maxRunning: maxRunning, maxRounds: maxRounds,
		topK: DefaultMatchTopK, minScore: domain.DefaultMatchMinScore, parallel: DefaultMatchJudgeParallel}
}

// ErrBusy は、同時に進める交渉が上限に達しているとき。job はあとでやり直す。
var ErrBusy = errors.New("too many running negotiations")

// catalog は、分類の一覧（名前と、木の上下を引く）。
type catalog struct{ cats []domain.Category }

func (u *MatchUsecase) catalog(ctx context.Context) catalog {
	cats, err := u.categories.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "list categories failed", "error", err)
	}
	return catalog{cats: cats}
}

func (c catalog) name(id uint32) string {
	for _, x := range c.cats {
		if x.ID == id {
			return x.Name
		}
	}
	return ""
}

// related は、出品なら自分とその上の分類、探しものなら自分とその下の分類（ベクトルのない相手を補うときに使う）。
func (c catalog) related(id uint32, up bool) map[uint32]bool {
	ids := domain.SelfAndDescendants(c.cats, id)
	if up {
		ids = domain.SelfAndAncestors(c.cats, id)
	}
	out := map[uint32]bool{}
	for _, x := range ids {
		out[x] = true
	}
	return out
}

// vector は、自分のベクトルを返す。文章（とモデル）が保存してあるものと同じなら作り直さない。
// Embedding を使わない設定なら nil。作れなかったとき（混雑以外）は、記録して nil（今までどおりの選び方で続ける）。
func (u *MatchUsecase) vector(ctx context.Context, kind domain.EmbedKind, id uint64, text string) ([]float32, error) {
	if u.embedder == nil || u.embeddings == nil {
		return nil, nil
	}
	hash := domain.EmbedHash(u.embedder.EmbedModel(), text)
	got, err := u.embeddings.Find(ctx, kind, []uint64{id})
	if err != nil {
		return nil, err
	}
	if e, ok := got[id]; ok && e.Hash == hash {
		return e.Vector, nil
	}
	vs, err := u.embedder.Embed(ctx, []domain.EmbedInput{{Kind: kind, Text: text}})
	if err != nil {
		if errors.Is(err, domain.ErrAIBusy) {
			return nil, err
		}
		slog.WarnContext(ctx, "embedding failed", "kind", kind, "id", id, "error", err)
		return nil, nil
	}
	if err := u.embeddings.Save(ctx, kind, domain.Embedding{RefID: id, Hash: hash, Vector: vs[0]}); err != nil {
		return nil, err
	}
	return vs[0], nil
}

// pair は、採点する組み合わせ1つ。registeredAt は相手（候補の側）が登録した日時。
type pair struct {
	item         domain.ItemDetail
	intent       domain.Intent
	registeredAt time.Time
	width        uint32
	similarity   float64
}

// judgeAll は、組み合わせを並べて採点し（前の判定が残っていれば、それを使う）、判定を保存する。
// 基準点以上の相手を、交渉の候補として返す。
// AI が混んでいた組み合わせがあれば、ほかの採点は保存したうえで domain.ErrAIBusy を返す（job をあとでやり直す。保存した分は採点し直さない）。
func (u *MatchUsecase) judgeAll(ctx context.Context, pairs []pair, cat catalog) ([]domain.Candidate, error) {
	type result struct {
		j   domain.MatchJudgement
		err error
	}
	results := make([]result, len(pairs))
	sem := make(chan struct{}, max(1, u.parallel))
	var wg sync.WaitGroup
	for i, p := range pairs {
		stored, found, err := u.matches.StoredJudgement(ctx, p.item.ID, p.intent.ID)
		if err != nil {
			return nil, err
		}
		if found {
			results[i] = result{j: stored}
			continue
		}
		wg.Add(1)
		go func(i int, p pair) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			in := domain.NewJudgeMatchInput(p.intent, cat.name(p.intent.Conditions.CategoryID), p.item, cat.name(p.item.CategoryID))
			j, err := u.ai.JudgeMatch(ctx, in)
			if err != nil {
				results[i] = result{err: err}
				return
			}
			j = domain.NormalizeJudgement(j, in, u.minScore)
			j.Similarity = p.similarity
			results[i] = result{j: j}
		}(i, p)
	}
	wg.Wait()
	var cands []domain.Candidate
	busy := false
	for i, p := range pairs {
		r := results[i]
		if r.err != nil {
			// 採点に失敗した組み合わせは保存せず、次の機会に採点し直す
			slog.WarnContext(ctx, "judge match failed", "item_id", p.item.ID, "intent_id", p.intent.ID, "error", r.err)
			busy = busy || errors.Is(r.err, domain.ErrAIBusy)
			continue
		}
		matchID, err := u.matches.SaveMatch(ctx, p.item.ID, p.intent.ID, r.j)
		if err != nil {
			return nil, err
		}
		if r.j.Status == domain.MatchYes || r.j.Status == domain.MatchPossible {
			cands = append(cands, domain.Candidate{MatchID: matchID, ItemID: p.item.ID, IntentID: p.intent.ID, Status: r.j.Status, Score: r.j.Score,
				OverlapWidth: p.width, PreferredHits: r.j.PreferredHits, RegisteredAt: p.registeredAt})
		}
	}
	if busy {
		return nil, domain.ErrAIBusy // 少し待ってこの job をやり直す
	}
	return cands, nil
}

// MatchItem は、出品に合う探しものを選んで採点し、点数の高い相手から順に、出品の枠が埋まるまで交渉を始める。
// 出品が作られた・変わった・下調べが終わったときに呼ばれるので、ここで出品のベクトルも作り直す。
func (u *MatchUsecase) MatchItem(ctx context.Context, itemID uint64) error {
	item, err := u.items.FindDetail(ctx, itemID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if item.Status != domain.ItemActive {
		return nil
	}
	cat := u.catalog(ctx)
	query, err := u.vector(ctx, domain.EmbedItem, item.ID, domain.ItemEmbedText(item, cat.name(item.CategoryID)))
	if err != nil {
		return err
	}
	if !item.AcceptOffers || item.MinPrice == nil {
		return nil // 金額が空欄の出品は、持ち主が金額を決めるまで相手を探さない
	}
	limits := u.limits.OrDefault()
	if item.OpenNegotiations() >= limits.PerItem {
		return nil // 枠が埋まっている。空いたときに、もう一度探す（交渉が終わると job が積まれる）
	}
	if err := u.checkCapacity(ctx); err != nil {
		return err
	}
	pool, err := u.matches.EligibleIntents(ctx, item.Item, limits.PerIntent)
	if err != nil {
		return err
	}
	related := cat.related(item.CategoryID, true)
	var entries []domain.PoolEntry
	widths := map[uint64]uint32{}
	for _, in := range pool {
		if !domain.MeetsCondition(item.Condition, in.DesiredCondition) {
			continue
		}
		ok, width := domain.PriceOverlap(*item.MinPrice, in.MaxPrice)
		if !ok {
			continue
		}
		if in.RuledOut {
			// もう候補にならないが、類似度の順位には数える（探し直すたびに、下の順位へ進まないように）
			entries = append(entries, domain.PoolEntry{ID: in.ID, Done: true})
			continue
		}
		widths[in.ID] = width
		entries = append(entries, domain.PoolEntry{ID: in.ID, InCategory: related[in.CategoryID], Judged: in.Judged})
	}
	vecs, err := u.findVectors(ctx, query, domain.EmbedIntent, entries)
	if err != nil {
		return err
	}
	var pairs []pair
	for _, p := range domain.PickCandidates(query, entries, vecs, u.topK, u.candidateLimit) {
		in, err := u.intents.Find(ctx, p.ID)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		pairs = append(pairs, pair{item: item, intent: in, registeredAt: in.CreatedAt, width: widths[p.ID], similarity: p.Similarity})
	}
	cands, err := u.judgeAll(ctx, pairs, cat)
	if err != nil {
		return err
	}
	return u.start(ctx, cands, true)
}

// MatchIntent は、探しものに合う出品を選んで採点し、点数の高い商品から順に、探しものの枠が埋まるまで交渉を始める。
// 探しものが作られた・変わったときに呼ばれるので、ここで探しもののベクトルも作り直す。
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
	cat := u.catalog(ctx)
	query, err := u.vector(ctx, domain.EmbedIntent, intent.ID, domain.IntentEmbedText(intent, cat.name(intent.Conditions.CategoryID)))
	if err != nil {
		return err
	}
	limits := u.limits.OrDefault()
	if len(intent.Candidates) >= limits.PerIntent {
		return nil // 枠が埋まっている。空いたときに、もう一度探す（交渉が終わると job が積まれる）
	}
	if err := u.checkCapacity(ctx); err != nil {
		return err
	}
	pool, err := u.matches.EligibleItems(ctx, intent, limits.PerItem)
	if err != nil {
		return err
	}
	related := cat.related(intent.Conditions.CategoryID, false)
	var entries []domain.PoolEntry
	widths := map[uint64]uint32{}
	for _, it := range pool {
		if !domain.MeetsCondition(it.Condition, intent.Conditions.DesiredCondition) {
			continue
		}
		ok, width := domain.PriceOverlap(it.MinPrice, intent.MaxPrice)
		if !ok {
			continue
		}
		if it.RuledOut {
			// もう候補にならないが、類似度の順位には数える（探し直すたびに、下の順位へ進まないように）
			entries = append(entries, domain.PoolEntry{ID: it.ID, Done: true})
			continue
		}
		widths[it.ID] = width
		entries = append(entries, domain.PoolEntry{ID: it.ID, InCategory: related[it.CategoryID], Judged: it.Judged})
	}
	vecs, err := u.findVectors(ctx, query, domain.EmbedItem, entries)
	if err != nil {
		return err
	}
	var pairs []pair
	for _, p := range domain.PickCandidates(query, entries, vecs, u.topK, u.candidateLimit) {
		item, err := u.items.FindDetail(ctx, p.ID)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		pairs = append(pairs, pair{item: item, intent: intent, registeredAt: item.CreatedAt, width: widths[p.ID], similarity: p.Similarity})
	}
	cands, err := u.judgeAll(ctx, pairs, cat)
	if err != nil {
		return err
	}
	return u.start(ctx, cands, false)
}

// findVectors は、相手のベクトルを読む（自分のベクトルがなければ読まない）。
func (u *MatchUsecase) findVectors(ctx context.Context, query []float32, kind domain.EmbedKind, entries []domain.PoolEntry) (map[uint64]domain.Embedding, error) {
	if query == nil || len(entries) == 0 {
		return nil, nil
	}
	ids := make([]uint64, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	return u.embeddings.Find(ctx, kind, ids)
}

// EmbedMissing は、ベクトルがまだない募集中の出品・探しものを、それぞれ最大 limit 件まとめて作る（tick ごとの見回り）。
// 本番に出した直後の、前からある出品・探しものも、これで数回の tick のうちに作られる。作った数を返す。
func (u *MatchUsecase) EmbedMissing(ctx context.Context, limit int) (int, error) {
	if u.embedder == nil || u.embeddings == nil {
		return 0, nil
	}
	cat := u.catalog(ctx)
	model := u.embedder.EmbedModel()
	type todo struct {
		kind domain.EmbedKind
		id   uint64
		text string
	}
	var list []todo
	ids, err := u.embeddings.Missing(ctx, domain.EmbedItem, limit)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		d, err := u.items.FindDetail(ctx, id)
		if err != nil {
			continue
		}
		list = append(list, todo{domain.EmbedItem, id, domain.ItemEmbedText(d, cat.name(d.CategoryID))})
	}
	if ids, err = u.embeddings.Missing(ctx, domain.EmbedIntent, limit); err != nil {
		return 0, err
	}
	for _, id := range ids {
		in, err := u.intents.Find(ctx, id)
		if err != nil {
			continue
		}
		list = append(list, todo{domain.EmbedIntent, id, domain.IntentEmbedText(in, cat.name(in.Conditions.CategoryID))})
	}
	if len(list) == 0 {
		return 0, nil
	}
	in := make([]domain.EmbedInput, len(list))
	for i, t := range list {
		in[i] = domain.EmbedInput{Kind: t.kind, Text: t.text}
	}
	vs, err := u.embedder.Embed(ctx, in)
	if err != nil {
		return 0, err
	}
	for i, t := range list {
		if err := u.embeddings.Save(ctx, t.kind, domain.Embedding{RefID: t.id, Hash: domain.EmbedHash(model, t.text), Vector: vs[i]}); err != nil {
			return i, err
		}
	}
	return len(list), nil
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
