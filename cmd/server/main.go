// Command server は、バックエンドの HTTP サーバーを起動する。
// 依存の組み立て（DI）はこのファイルだけで行う。
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/config"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/domain"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/handler"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/firebase"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/gemini"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/mail"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/mysql"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/storage"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		logger.Error("startup failed: bad configuration", "error", err)
		os.Exit(1)
	}

	deps, closeDeps, err := build(context.Background(), cfg)
	if err != nil {
		logger.Error("startup failed", "error", err)
		os.Exit(1)
	}
	defer closeDeps()

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler.NewRouter(deps),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("server started", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped unexpectedly", "error", err)
			os.Exit(1)
		}
	}()

	// Cloud Run はインスタンスを止める前に SIGTERM を送る。処理中のリクエストを終えてから止める。
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
	logger.Info("server stopped")
}

// build は、設定から依存を組み立てる（DI）。
func build(ctx context.Context, cfg config.Config) (handler.Deps, func(), error) {
	dbOpts := mysql.Options{
		User:                   cfg.DBUser,
		Password:               cfg.DBPassword,
		Name:                   cfg.DBName,
		Host:                   cfg.DBHost,
		InstanceConnectionName: cfg.InstanceConnectionName,
	}
	if cfg.MigrateOnStart {
		if err := mysql.Migrate(dbOpts); err != nil {
			return handler.Deps{}, nil, err
		}
	}
	db, err := mysql.Open(dbOpts)
	if err != nil {
		return handler.Deps{}, nil, err
	}
	verifier, err := firebase.NewVerifier(ctx, cfg.FirebaseProjectID)
	if err != nil {
		db.Close()
		return handler.Deps{}, nil, err
	}
	// 写真の保存先。デモ用データの入れ直しでは、用意した写真があるかも確かめる
	var images interface {
		domain.ImageStorage
		usecase.SeedImages
	}
	localDir := ""
	if cfg.GCSBucket != "" {
		if images, err = storage.NewGCS(ctx, cfg.GCSBucket); err != nil {
			db.Close()
			return handler.Deps{}, nil, err
		}
	} else {
		localDir = cfg.LocalImagesDir
		images = &storage.Local{Dir: localDir, BaseURL: cfg.PublicBaseURL}
	}
	ai, err := gemini.New(ctx, gemini.Options{
		Project:        cfg.GeminiProject,
		Location:       cfg.GeminiLocation,
		Model:          cfg.GeminiModel,
		ModelLight:     cfg.GeminiModelLight,
		ThinkingLevel:  cfg.GeminiThinkingLevel,
		Temperature:    cfg.GeminiTemperature,
		Timeout:        cfg.GeminiTimeout,
		ResearchSearch: cfg.ResearchSearch,
		EmbedModel:     cfg.GeminiEmbedModel,
		EmbedDims:      cfg.GeminiEmbedDims,
	})
	if err != nil {
		db.Close()
		return handler.Deps{}, nil, err
	}
	imageRepo := mysql.NewItemImageRepository(db)
	jobRepo := mysql.NewJobRepository(db)
	matcher := usecase.NewMatchUsecase(mysql.NewMatchRepository(db), mysql.NewItemRepository(db), mysql.NewIntentRepository(db),
		mysql.NewCategoryRepository(db), jobRepo, ai, cfg.MatchCandidateLimit, cfg.MaxConcurrentNegotiations, cfg.NegotiationMaxRounds).
		WithLimits(domain.MatchLimits{PerIntent: cfg.IntentMaxParallel, PerItem: cfg.ItemMaxParallel})
	if cfg.GeminiEmbedModel != "" {
		matcher.WithRecommend(ai, mysql.NewEmbeddingRepository(db), cfg.MatchTopK, cfg.MatchMinScore, cfg.MatchJudgeParallel)
	} else {
		matcher.WithRecommend(nil, nil, cfg.MatchTopK, cfg.MatchMinScore, cfg.MatchJudgeParallel)
	}
	runner := worker.NewRunner(jobRepo, cfg.JobMaxAttempts).WithJobTimeout(cfg.JobTimeout)
	runner.Handle(domain.JobMatchItem, matcher.MatchItem)
	var researcher domain.ItemResearcher
	if cfg.ResearchEnabled {
		researcher = ai
	}
	research := usecase.NewResearchUsecase(mysql.NewItemRepository(db), mysql.NewItemRepository(db), mysql.NewCategoryRepository(db), jobRepo, researcher, time.Now)
	runner.Handle(domain.JobResearchItem, research.Research)
	runner.Handle(domain.JobResearchSeed, research.Research)
	runner.Handle(domain.JobMatchIntent, matcher.MatchIntent)
	terms := domain.TradeTerms{ShipWithin: cfg.ShipDeadline, AutoCompleteAfter: cfg.AutoCompleteAfter}.OrDefault()
	negotiator := usecase.NewNegotiationUsecase(mysql.NewNegotiationRepository(db), mysql.NewItemRepository(db), mysql.NewIntentRepository(db),
		mysql.NewCategoryRepository(db), ai, time.Now).
		WithReview(mysql.NewReviewRepository(db), mysql.NewUserRepository(db), cfg.DemoAutoApprove).
		WithTerms(terms)
	runner.Handle(domain.JobNegotiateTurn, negotiator.Turn)
	var mailer domain.Mailer = mail.Log{}
	if cfg.SMTPHost != "" {
		mailer = &mail.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Password: cfg.SMTPPassword, From: cfg.MailFrom}
	}
	seeder, err := usecase.NewSeedUsecase(seedUsers{mysql.NewUserRepository(db), mysql.NewTradeRepository(db)}, mysql.NewItemRepository(db), imageRepo, images, mysql.NewIntentRepository(db), mysql.NewCategoryRepository(db))
	if err != nil {
		db.Close()
		return handler.Deps{}, nil, err
	}
	home, err := usecase.NewHomeUsecase(mysql.NewDemandRepository(db), mysql.NewCategoryRepository(db), time.Now)
	if err != nil {
		db.Close()
		return handler.Deps{}, nil, err
	}
	itemsUC := usecase.NewItemUsecase(mysql.NewItemRepository(db), imageRepo, mysql.NewCategoryRepository(db), cfg.DailyPostLimit, time.Now)
	usage := mysql.NewAIUsageRepository(db)
	intentsUC := usecase.NewIntentUsecase(mysql.NewIntentRepository(db), mysql.NewCategoryRepository(db), ai, cfg.DailyPostLimit, time.Now).
		WithAIDailyLimit(usage, cfg.AIDailyLimit)
	imagesUC := usecase.NewImageUsecase(imageRepo, images)
	sampler, err := usecase.NewSampleUsecase(mysql.NewUserRepository(db), mysql.NewCategoryRepository(db), imagesUC, itemsUC, intentsUC, usecase.SamplePhotos)
	if err != nil {
		db.Close()
		return handler.Deps{}, nil, err
	}
	history, err := usecase.NewHistoryUsecase(mysql.NewUserRepository(db), mysql.NewCategoryRepository(db), mysql.NewHistoryRepository(db), time.Now)
	if err != nil {
		db.Close()
		return handler.Deps{}, nil, err
	}
	trades := usecase.NewTradeUsecase(mysql.NewTradeRepository(db), mysql.NewReviewRepository(db), mysql.NewUserRepository(db),
		negotiator.Profile, cfg.ShippingStep, time.Now).WithItems(mysql.NewItemRepository(db))
	runner.Handle(domain.JobAutoCompleteOrder, trades.AutoComplete)
	notifier := usecase.NewNotificationUsecase(mysql.NewNotificationRepository(db), mysql.NewUserRepository(db), mailer, cfg.AppBaseURL, cfg.EmailEnabled)
	runner.Handle(domain.JobSendEmail, notifier.SendEmail)
	deps := handler.Deps{
		AllowedOrigins: cfg.AllowedOrigins,
		Auth:           verifier,
		Users:          usecase.NewUserUsecase(mysql.NewUserRepository(db), cfg.DemoEmails),
		Images:         imagesUC,
		Analyze: usecase.NewAnalyzeUsecase(imageRepo, images, mysql.NewCategoryRepository(db), ai).
			WithDailyLimit(usage, cfg.AIDailyLimit, time.Now).
			WithItems(mysql.NewItemRepository(db)),
		Items:         itemsUC,
		Storage:       images,
		Negotiations:  negotiator,
		Notifications: notifier,
		Agent:         usecase.NewAgentUsecase(mysql.NewAgentRepository(db), mysql.NewItemRepository(db), mysql.NewIntentRepository(db), time.Now),
		Home:          home,
		Trades:        trades,
		Reports:       usecase.NewReportUsecase(mysql.NewReportRepository(db)),
		Likes:         usecase.NewLikeUsecase(mysql.NewLikeRepository(db)),
		Voice:         usecase.NewVoiceUsecase(ai).WithDailyLimit(usage, cfg.AIDailyLimit, time.Now),
		Help:          usecase.NewHelpUsecase(ai).WithDailyLimit(usage, cfg.AIDailyLimit, time.Now),
		Public: handler.PublicConfig{FeePercent: domain.FeePercent, ShipDeadlineDays: domain.Days(terms.ShipWithin), AutoCompleteDays: domain.Days(terms.AutoCompleteAfter),
			MinPrice: domain.MinPrice, MaxPrice: domain.MaxPrice},
		RequireEmailVerified: cfg.RequireEmailVerified,
		Conversations:        usecase.NewConversationUsecase(mysql.NewConversationRepository(db), mysql.NewUserRepository(db)).WithProfile(negotiator.Profile),
		Replies:              usecase.NewReplyUsecase(mysql.NewConversationRepository(db), ai).WithItems(mysql.NewItemRepository(db)).WithDailyLimit(usage, cfg.AIDailyLimit, time.Now),
		Intents:              intentsUC,
		Tick: handler.TickConfig{
			Runner: runner, Budget: cfg.TickTimeBudget, UserBudget: cfg.UserRunBudget,
			Audience: cfg.TickAudience, ServiceAccount: cfg.TickServiceAcct, AllowUnverified: cfg.AllowUnverifiedInternal(),
			Sweep: func(ctx context.Context) error {
				// ベクトルがまだない出品・探しもの（本番に出す前からあるもの・作るのに失敗したもの）を、少しずつ作る
				if n, err := matcher.EmbedMissing(ctx, embedPerTick); err != nil {
					slog.WarnContext(ctx, "embed missing failed", "error", err)
				} else if n > 0 {
					slog.InfoContext(ctx, "embedded", "count", n)
				}
				// 答えのないまま期限を過ぎた取引の取り消しの申請を、申請どおりに成立させる（取引がいつまでも終わらないのを防ぐ）
				if _, err := trades.SettleUnansweredCancels(ctx, cancelsPerTick); err != nil {
					slog.WarnContext(ctx, "settle unanswered cancels failed", "error", err)
				}
				return nil
			},
			Seed:    func(ctx context.Context) (any, error) { return seeder.Reset(ctx) },
			Sample:  func(ctx context.Context, email string) (any, error) { return sampler.Fill(ctx, email) },
			History: func(ctx context.Context, email string) (any, error) { return history.Fill(ctx, email) },
			MailTest: func(ctx context.Context) error {
				return mailer.Send(ctx, mail.Address(cfg.MailFrom), domain.Mail{Subject: "【wanted】メール送信の確認", Body: "wanted からのメール送信の確認です。このメールが届いていれば、通知メールを送れます。"})
			},
		},
		LocalImagesDir: localDir,
	}
	return deps, func() { db.Close() }, nil
}

// embedPerTick は、tick 1回の見回りで作るベクトルの数の上限（出品・探しもの、それぞれ）。
const embedPerTick = 100

// cancelsPerTick は、tick 1回の見回りで成立させる、答えのない取り消しの申請の数の上限。
const cancelsPerTick = 20

// seedUsers は、デモ用データの入れ直しで使う利用者まわり（会員と住所）をまとめる。
type seedUsers struct {
	*mysql.UserRepository
	*mysql.TradeRepository
}
