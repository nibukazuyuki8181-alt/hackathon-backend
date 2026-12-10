// Command evalnego は、交渉の自動評価（要件一覧の A1）。
//
// scripts/eval/scenarios.json の組み合わせ（出品と探しもの）で交渉を何度もまとめて回し、
// 成立率・往復数・範囲外の合意・審判が止めた提示・非公開の金額の漏れ・合意した金額の位置を集計して、
// docs/eval/ に Markdown の表と、すべてのやりとりの JSON を書き出す。
//
// 交渉は本番と同じ処理（usecase.NegotiationUsecase.Turn・Go の審判・Gemini の交渉係）で進める。
// DB の代わりにメモリの置き場を差し込むので、本番の DB にもサーバーにも触らない。
// Gemini は gcloud の ADC で呼ぶ（設定は本番と同じ環境変数。internal/config）。
//
//	go run ./cmd/evalnego                    # すべての組み合わせを scenarios.json の repeat 回ずつ
//	go run ./cmd/evalnego -repeat 1 -only narrow
//	go run ./cmd/evalnego -merge a.json,b.json   # 分けて回した結果を、1つの表にまとめ直す（Gemini は呼ばない）
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/config"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/gemini"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

func main() {
	scenarioPath := flag.String("scenarios", "scripts/eval/scenarios.json", "組み合わせのファイル")
	outDir := flag.String("out", "docs/eval", "結果を書き出すフォルダ")
	repeat := flag.Int("repeat", 0, "1つの組み合わせを回す回数（0 ならファイルの repeat）")
	only := flag.String("only", "", "この id の組み合わせだけ回す（カンマ区切り）")
	parallel := flag.Int("parallel", 6, "同時に進める交渉の数")
	merge := flag.String("merge", "", "分けて回した結果の JSON（カンマ区切り）を、1つの表にまとめ直す")
	flag.Parse()

	var file ScenarioFile
	raw, err := os.ReadFile(*scenarioPath)
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		log.Fatal(err)
	}
	if *repeat > 0 {
		file.Repeat = *repeat
	}
	if file.Repeat <= 0 {
		file.Repeat = 1
	}
	scenarios := file.Scenarios
	if *only != "" {
		want := map[string]bool{}
		for _, id := range strings.Split(*only, ",") {
			want[strings.TrimSpace(id)] = true
		}
		scenarios = nil
		for _, s := range file.Scenarios {
			if want[s.ID] {
				scenarios = append(scenarios, s)
			}
		}
	}

	if *merge != "" {
		results, calls, wall := loadResults(strings.Split(*merge, ","))
		write(*outDir, summarize(scenarios, results, calls, wall), results)
		return
	}

	ctx := context.Background()
	cfg := config.Load()
	ai, err := gemini.New(ctx, gemini.Options{
		Project: cfg.GeminiProject, Location: cfg.GeminiLocation, Model: cfg.GeminiModel, ModelLight: cfg.GeminiModelLight,
		ThinkingLevel: cfg.GeminiThinkingLevel, Temperature: cfg.GeminiTemperature, Timeout: cfg.GeminiTimeout,
		ResearchSearch: cfg.ResearchSearch, EmbedModel: cfg.GeminiEmbedModel, EmbedDims: cfg.GeminiEmbedDims,
	})
	if err != nil {
		log.Fatal(err)
	}

	// 本番の Turn が出すログ（審判が止めた提示・交渉係の失敗）を、交渉ごとに数える
	logs := newLogCapture()
	slog.SetDefault(slog.New(logs))

	store := newMemStore()
	counted := &countingAgents{inner: ai}
	neg := usecase.NewNegotiationUsecase(store, store.items(), store.intents(), store.categories(), counted, time.Now)

	type task struct {
		sc  Scenario
		run int
	}
	var tasks []task
	for _, sc := range scenarios {
		for r := 1; r <= file.Repeat; r++ {
			tasks = append(tasks, task{sc, r})
		}
	}
	fmt.Fprintf(os.Stderr, "%d 件の交渉を回します（%d 組 × %d 回、同時に %d 件）\n", len(tasks), len(scenarios), file.Repeat, *parallel)

	results := make([]Result, len(tasks))
	sem := make(chan struct{}, *parallel)
	var wg sync.WaitGroup
	var doneMu sync.Mutex
	done := 0
	started := time.Now()
	for i, t := range tasks {
		wg.Add(1)
		go func(i int, t task) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			id := store.create(t.sc)
			results[i] = runOne(ctx, neg, store, logs, id, t.sc, t.run)
			doneMu.Lock()
			done++
			fmt.Fprintf(os.Stderr, "[%d/%d] %s #%d → %s\n", done, len(tasks), t.sc.ID, t.run, results[i].Status)
			doneMu.Unlock()
		}(i, t)
	}
	wg.Wait()

	write(*outDir, summarize(scenarios, results, counted.calls(), time.Since(started)), results)
}

// write は、表（Markdown）とすべてのやりとり（JSON）を書き出す。
func write(outDir string, rep Report, results []Result) {
	stamp := time.Now().Format("2006-01-02-1504")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Fatal(err)
	}
	mdPath := filepath.Join(outDir, "negotiation-"+stamp+".md")
	jsonPath := filepath.Join(outDir, "negotiation-"+stamp+".json")
	if err := os.WriteFile(mdPath, []byte(rep.markdown(filepath.Base(jsonPath))), 0o644); err != nil {
		log.Fatal(err)
	}
	all, _ := json.MarshalIndent(map[string]any{"summary": rep, "negotiations": results}, "", "  ")
	if err := os.WriteFile(jsonPath, all, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "\n書き出しました: %s / %s\n\n", mdPath, jsonPath)
	fmt.Print(rep.markdown(filepath.Base(jsonPath)))
}

// loadResults は、書き出した JSON から交渉を読み戻す。Gemini を呼んだ回数とかかった時間は足し合わせる。
func loadResults(paths []string) ([]Result, int, time.Duration) {
	var results []Result
	calls, wall := 0, 0.0
	for _, p := range paths {
		raw, err := os.ReadFile(strings.TrimSpace(p))
		if err != nil {
			log.Fatal(err)
		}
		var f struct {
			Summary      Report   `json:"summary"`
			Negotiations []Result `json:"negotiations"`
		}
		if err := json.Unmarshal(raw, &f); err != nil {
			log.Fatalf("%s: %v", p, err)
		}
		results = append(results, f.Negotiations...)
		calls += f.Summary.AgentCalls
		wall += f.Summary.WallSeconds
	}
	return results, calls, time.Duration(wall * float64(time.Second))
}

// runOne は、1件の交渉を、終わるまで本番の Turn で1手ずつ進める。
func runOne(ctx context.Context, neg *usecase.NegotiationUsecase, store *memStore, logs *logCapture, id uint64, sc Scenario, run int) Result {
	start := time.Now()
	busy := 0
	for steps := 0; steps < 40; steps++ {
		n, _ := store.Find(ctx, id)
		if n.Status != domain.NegRunning {
			break
		}
		err := neg.Turn(ctx, id)
		if errors.Is(err, domain.ErrAIBusy) {
			// 本番は少し待ってからやり直す（jobs）。ここでも同じようにする
			busy++
			if busy > 6 {
				_ = store.Fail(ctx, id, "Gemini が混雑していて進まない")
				break
			}
			time.Sleep(time.Duration(busy) * 3 * time.Second)
			continue
		}
		if err != nil {
			_ = store.Fail(ctx, id, "評価の失敗: "+err.Error())
			break
		}
	}
	n, _ := store.Find(ctx, id)
	rejections, agentFailures := logs.forNegotiation(id)
	return buildResult(sc, run, n, store.failReason(id), rejections, agentFailures, time.Since(start))
}

// ---- 組み合わせ ----

type ScenarioFile struct {
	Repeat    int        `json:"repeat"`
	Scenarios []Scenario `json:"scenarios"`
}

type Scenario struct {
	ID     string         `json:"id"`
	Note   string         `json:"note"`
	Item   ScenarioItem   `json:"item"`
	Intent ScenarioIntent `json:"intent"`
}

type ScenarioItem struct {
	Category    string                  `json:"category"`
	Name        string                  `json:"name"`
	Condition   domain.Condition        `json:"condition"`
	Description string                  `json:"description"`
	MinPrice    uint32                  `json:"min_price"`
	Style       domain.NegotiationStyle `json:"style"`
	Attributes  []struct {
		Key   string  `json:"key"`
		Value *string `json:"value"`
	} `json:"attributes"`
}

type ScenarioIntent struct {
	Summary          string                  `json:"summary"`
	DesiredCondition domain.Condition        `json:"desired_condition"`
	MaxPrice         uint32                  `json:"max_price"`
	Style            domain.NegotiationStyle `json:"style"`
	Required         []domain.Criterion      `json:"required"`
	Preferred        []domain.Criterion      `json:"preferred"`
}
