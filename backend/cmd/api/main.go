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

	"github.com/RamaMajid/CUANIH/backend/internal/modules/analyst"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/backup"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/commerce"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/dataeng"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/decisions"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/finance"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/identity"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/mlbridge"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/config"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("cuanih api exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	verifier, err := auth.NewJWKSVerifier(ctx, auth.JWKSVerifierConfig{
		JWKSURL:         cfg.JWKSURL,
		Issuer:          cfg.JWTIssuer,
		Audience:        cfg.JWTAudience,
		RefreshInterval: cfg.JWKSRefreshInterval,
		HTTPClient:      &http.Client{Timeout: 5 * time.Second},
	})
	if err != nil {
		return err
	}

	handler := NewHandler(ServerDeps{
		Logger:           logger,
		DB:               pool,
		Verifier:         verifier,
		Identity:         identity.NewPostgresRepository(pool),
		Commerce:         commerce.NewPostgresRepository(pool),
		Finance:          finance.NewPostgresRepository(pool),
		DataEng:          dataeng.NewPostgresRepository(pool),
		Decisions:        decisions.NewPostgresRepository(pool),
		Analyst:          analyst.NewPostgresRepository(pool),
		AnalystLLM:       analyst.NewOllamaClient(cfg.OllamaBaseURL, cfg.OllamaModel),
		MLBridge:         mlbridge.NewHTTPClient(cfg.MLEngineURL, 10*time.Second).WithInternalToken(cfg.MLEngineInternalToken),
		Backup:           backup.NewPostgresRepository(pool),
		Auditor:          audit.NewPostgresWriter(pool),
		AllowedOrigins:   cfg.AllowedOrigins,
		RedisURL:         cfg.RedisURL,
		RateLimitGeneral: cfg.RateLimitGeneral,
		RateLimitHeavy:   cfg.RateLimitHeavy,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      75 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("cuanih api listening",
			slog.String("port", cfg.Port),
			slog.String("env", cfg.AppEnv),
		)
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		logger.Info("shutting down cuanih api")
		return srv.Shutdown(shutdownCtx)
	case serveErr := <-errCh:
		return serveErr
	}
}
