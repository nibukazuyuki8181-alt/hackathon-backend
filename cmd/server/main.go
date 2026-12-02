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
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/handler"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/firebase"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/repository/mysql"
	"github.com/nibukazuyuki8181-alt/hackathon-backend/internal/usecase"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	cfg := config.Load()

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
	deps := handler.Deps{
		AllowedOrigins: cfg.AllowedOrigins,
		Auth:           verifier,
		Users:          usecase.NewUserUsecase(mysql.NewUserRepository(db), cfg.DemoEmails),
	}
	return deps, func() { db.Close() }, nil
}
