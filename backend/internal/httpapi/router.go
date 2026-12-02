package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/storage"
	"github.com/Ssnakerss/E-Wardrobe/internal/sync"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// RouterConfig holds dependencies for the HTTP router.
type RouterConfig struct {
	Pool           *database.Pool
	Store          storage.PhotoStorage
	TmpDir         string
	Journal        *changejournal.Writer
	CatSvc         *categories.Service
	CatRepo        *categories.Repository
	ItemSvc        *items.Service
	PhotoSvc       *photos.Service
	PhotoRepo      *photos.Repository
	CookieSecure   bool
	SessionTTL     time.Duration
	TrustedProxies []string
}

// NewRouter creates and configures the HTTP router.
func NewRouter(cfg RouterConfig) http.Handler {
	r := chi.NewRouter()

	// Global middleware
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))

	// Auth endpoints. They resolve the session themselves when one is needed
	// (logout, csrf, me), so the auth middleware is not mounted for them.
	newAuthHandler(cfg).registerRoutes(r)

	// Create sync service. No journal writer is passed: the domain services are the
	// only writers of sync_changes, so a push cannot journal a change twice.
	syncRepo := sync.NewRepository(cfg.Pool)
	snapshotter := sync.NewPullSnapshotter(cfg.CatRepo, cfg.ItemSvc.Repo(), cfg.PhotoRepo)
	syncSvc := sync.NewService(cfg.Pool, syncRepo, cfg.CatSvc, cfg.ItemSvc, cfg.PhotoSvc, snapshotter)

	// Protected endpoints (require auth)
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return authMiddleware(cfg.Pool, next)
		})
		// Cookie sessions must prove they know the session-bound CSRF token on
		// unsafe methods; bearer clients pass through untouched.
		r.Use(csrfMiddleware(cfg.Pool))

		// Categories
		newCategoryHandler(cfg.CatSvc, cfg.Pool).registerRoutes(r)

		// Items. The photo service is there because an item detail response
		// carries its photos, which the web gallery reads from that response.
		itemHandler := newItemHandler(cfg.ItemSvc, cfg.PhotoSvc, cfg.Pool)
		itemHandler.registerRoutes(r)

		// Photos
		photoPipeline := photos.NewUploadPipeline(cfg.PhotoRepo, cfg.Store, cfg.Journal, cfg.Pool)
		photoHandler := newPhotoHandler(cfg.PhotoSvc, photoPipeline, cfg.Pool)
		photoHandler.registerPhotoRoutes(r)

		// Sync
		r.Post("/sync/push", syncPushHandler(syncSvc))
		r.Get("/sync/pull", syncPullHandler(syncSvc))
	})

	return r
}

// syncPushHandler returns an HTTP handler for sync push.
func syncPushHandler(svc *sync.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := GetUserIDFromContext(r)

		var req sync.PushRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			WriteError(w, BadRequest("invalid request body"))
			return
		}

		result, err := svc.Push(r.Context(), userID, req)
		if err != nil {
			WriteError(w, err)
			return
		}

		RespondJSON(w, http.StatusOK, result)
	}
}

// syncPullHandler returns an HTTP handler for sync pull.
func syncPullHandler(svc *sync.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := GetUserIDFromContext(r)

		sinceStr := r.URL.Query().Get("since")
		limitStr := r.URL.Query().Get("limit")

		since := int64(0)
		if sinceStr != "" {
			val, err := strconv.ParseInt(sinceStr, 10, 64)
			if err != nil {
				WriteError(w, BadRequest("invalid since parameter"))
				return
			}
			since = val
		}

		limit := int32(200)
		if limitStr != "" {
			val, err := strconv.ParseInt(limitStr, 10, 32)
			if err != nil {
				WriteError(w, BadRequest("invalid limit parameter"))
				return
			}
			limit = int32(val)
		}

		result, err := svc.Pull(r.Context(), userID, since, limit)
		if err != nil {
			WriteError(w, err)
			return
		}

		RespondJSON(w, http.StatusOK, result)
	}
}
