package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/config"
	"github.com/Ssnakerss/E-Wardrobe/internal/httpapi"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/migration"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/storage"
	"github.com/Ssnakerss/E-Wardrobe/internal/webui"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// slogLogger wraps *slog.Logger and adds structured access logging.
type slogLogger struct {
	*slog.Logger
}

func (l *slogLogger) LogAccess(entry httpapi.AccessLogEntry) {
	l.Logger.LogAttrs(context.Background(), slog.LevelInfo, entry.Msg,
		slog.String("time", entry.Time),
		slog.String("method", entry.Method),
		slog.String("path", entry.Path),
		slog.Int("status", entry.StatusCode),
		slog.Float64("duration_ms", entry.DurationMs),
		slog.String("ip", entry.IP),
		slog.String("user_agent", entry.UserAgent),
		slog.String("request_id", entry.RequestID),
	)
}

// securityHeaders middleware adds security-related HTTP headers to every response.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	level := slog.LevelInfo
	switch cfg.LogLevel {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	baseLogger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
	}))

	// Wrap slog.Logger to implement the httpapi.slogLogger interface.
	logger := &slogLogger{Logger: baseLogger}

	slog.SetDefault(logger.Logger)

	pool, err := database.NewPool(context.Background(), cfg.DatabaseURL, logger.Logger)
	if err != nil {
		slog.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	// Apply embedded migrations
	if err := migration.Run(context.Background(), pool, logger.Logger); err != nil {
		slog.Error("failed to run migrations", "error", err)
		os.Exit(1)
	}

	// Initialize storage
	store, err := storage.NewLocalPhotoStorage(cfg.PhotoStorageDir)
	if err != nil {
		slog.Error("failed to create photo storage", "error", err)
		os.Exit(1)
	}

	// Initialize repositories
	catRepo := categories.NewRepository(pool)
	itemRepo := items.NewRepository(pool)
	photoRepo := photos.NewRepository(pool)

	// Initialize change journal
	journal := changejournal.NewWriter(pool)

	// Initialize services
	catSvc := categories.NewService(catRepo, journal)
	itemSvc := items.NewService(itemRepo, catRepo, journal)
	photoSvc := photos.NewService(photoRepo, store, journal, cfg.PhotoStorageDir)

	// Build router config
	routerCfg := httpapi.RouterConfig{
		Pool:           pool,
		Store:          store,
		TmpDir:         cfg.PhotoStorageDir,
		Journal:        journal,
		CatSvc:         catSvc,
		CatRepo:        catRepo,
		ItemSvc:        itemSvc,
		PhotoSvc:       photoSvc,
		PhotoRepo:      photoRepo,
		CookieSecure:   cfg.SessionCookieSecure,
		SessionTTL:     cfg.SessionTTL,
		TrustedProxies: cfg.TrustedProxies,
	}

	// Main router
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(httpapi.JsonAccessLog(logger))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(securityHeaders)

	// Health endpoints (no auth)
	r.Get("/health/live", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("OK"))
	})
	r.Get("/health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := pool.Ready(ctx); err != nil {
			slog.Error("ready check failed", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("Not Ready"))
			return
		}
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("Ready"))
	})

	// API router
	apiRouter := httpapi.NewRouter(routerCfg)
	r.Mount("/api/v1", apiRouter)

	// Static web files (SPA fallback) — must be after API routes
	r.Handle("/*", webui.StaticHandler())

	srv := &http.Server{
		Addr:         cfg.HTTPAddr,
		Handler:      r,
		ReadTimeout:  cfg.HTTPReadTimeout,
		WriteTimeout: cfg.HTTPWriteTimeout,
		IdleTimeout:  cfg.HTTPIdleTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("starting HTTP server", "addr", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("HTTP server error", "error", err)
			os.Exit(1)
		}
	}()

	// Start photo reconciliation background task.
	if cfg.ReconcileInterval > 0 {
		reconciler := storage.NewReconciler(pool, store)
		go reconcileLoop(ctx, reconciler, logger.Logger, cfg.ReconcileInterval)
	}

	<-ctx.Done()

	logger.Info("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("shutdown error", "error", err)
		os.Exit(1)
	}

	logger.Info("server stopped")
}

// reconcileLoop runs the photo storage reconciler on a fixed interval.
// It stops when the context is cancelled.
func reconcileLoop(ctx context.Context, reconciler *storage.Reconciler, logger *slog.Logger, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Info("reconciliation stopped")
			return
		case <-ticker.C:
			scanned, removed, errs := reconciler.Run(context.Background(), logger)
			if len(errs) > 0 {
				logger.Warn("reconciliation completed with errors", "scanned", scanned, "removed", removed, "errors", len(errs))
			} else {
				logger.Info("reconciliation completed", "scanned", scanned, "removed", removed)
			}
		}
	}
}
