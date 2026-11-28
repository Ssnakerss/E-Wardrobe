package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	maxCategoryNameLen = 200
	minCategoryVersion = 1
)

// categoryHandler serves the category CRUD endpoints. Writes run inside a
// transaction so the row and its change-journal record stay consistent.
type categoryHandler struct {
	svc  *categories.Service
	pool *database.Pool
}

func newCategoryHandler(svc *categories.Service, pool *database.Pool) *categoryHandler {
	return &categoryHandler{svc: svc, pool: pool}
}

func (h *categoryHandler) registerRoutes(r chi.Router) {
	r.Get("/categories", h.list)
	r.Post("/categories", h.create)
	r.Patch("/categories/{categoryId}", h.update)
	r.Delete("/categories/{categoryId}", h.delete)
}

func (h *categoryHandler) list(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	cats, err := h.svc.List(r.Context(), h.pool, userID)
	if err != nil {
		WriteError(w, InternalError("failed to list categories"))
		return
	}

	out := make([]map[string]any, 0, len(cats))
	for _, c := range cats {
		out = append(out, categoryJSON(c))
	}

	RespondOK(w, map[string]any{"categories": out})
}

type createCategoryRequest struct {
	Name      string     `json:"name"`
	ParentID  *uuid.UUID `json:"parent_id"`
	SortOrder *int32     `json:"sort_order"`
}

func (h *categoryHandler) create(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	var req createCategoryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	name, appErr := normalizeCategoryName(req.Name)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	sortOrder := int32(0)
	if req.SortOrder != nil {
		if *req.SortOrder < 0 {
			WriteError(w, ValidationError("sort_order must not be negative"))
			return
		}
		sortOrder = *req.SortOrder
	}

	ctx := r.Context()

	if req.ParentID != nil {
		if appErr := h.ensureCategoryExists(ctx, *req.ParentID, userID); appErr != nil {
			WriteError(w, appErr)
			return
		}
	}

	var created categories.Category
	if appErr := h.inTransaction(ctx, func(txCtx context.Context, tx database.Tx) error {
		cat, err := h.svc.Create(txCtx, tx, userID, categories.CategoryInput{
			ParentID:  req.ParentID,
			Name:      name,
			SortOrder: sortOrder,
		})
		if err != nil {
			return err
		}
		created = cat
		return nil
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondCreated(w, categoryJSON(created))
}

type updateCategoryRequest struct {
	BaseVersion int64 `json:"base_version"`
	Fields      struct {
		ParentID  *uuid.UUID `json:"parent_id"`
		Name      *string    `json:"name"`
		SortOrder *int32     `json:"sort_order"`
	} `json:"fields"`
}

func (h *categoryHandler) update(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	id, appErr := categoryIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	var req updateCategoryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, err)
		return
	}

	if req.BaseVersion < minCategoryVersion {
		WriteError(w, BadRequest("base_version is required"))
		return
	}

	patch := categories.CategoryPatch{
		ID:          id,
		UserID:      userID,
		BaseVersion: req.BaseVersion,
		ParentID:    req.Fields.ParentID,
		SortOrder:   req.Fields.SortOrder,
	}

	if req.Fields.Name != nil {
		name, appErr := normalizeCategoryName(*req.Fields.Name)
		if appErr != nil {
			WriteError(w, appErr)
			return
		}
		patch.Name = &name
	}
	if req.Fields.SortOrder != nil && *req.Fields.SortOrder < 0 {
		WriteError(w, ValidationError("sort_order must not be negative"))
		return
	}

	ctx := r.Context()

	if patch.ParentID != nil {
		if *patch.ParentID == id {
			WriteError(w, Conflict("category cannot be its own parent"))
			return
		}
		if appErr := h.ensureCategoryExists(ctx, *patch.ParentID, userID); appErr != nil {
			WriteError(w, appErr)
			return
		}
	}

	var updated categories.Category
	if appErr := h.inTransaction(ctx, func(txCtx context.Context, tx database.Tx) error {
		cat, err := h.svc.Update(txCtx, tx, userID, patch)
		if err != nil {
			return err
		}
		updated = cat
		return nil
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondOK(w, categoryJSON(updated))
}

func (h *categoryHandler) delete(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	id, appErr := categoryIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	baseVersion, appErr := baseVersionFromQuery(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	ctx := r.Context()

	if appErr := h.inTransaction(ctx, func(txCtx context.Context, tx database.Tx) error {
		return h.svc.SoftDelete(txCtx, tx, id, userID, baseVersion)
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondNoContent(w)
}

// --- helpers ---

// ensureCategoryExists verifies the referenced parent belongs to this user and
// is not deleted, so a bad reference is a 422 instead of a foreign key 500.
func (h *categoryHandler) ensureCategoryExists(ctx context.Context, id, userID uuid.UUID) *AppError {
	if _, err := h.svc.GetByID(ctx, h.pool, id, userID); err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return ValidationError("parent category does not exist")
		}
		return InternalError("failed to validate category")
	}
	return nil
}

// inTransaction runs fn inside a transaction, handing it a database.Tx the
// domain layer understands, and returns the AppError the client should be
// shown, or nil on success. Domain errors keep their cause for server logs but
// only the mapped status reaches the client.
func (h *categoryHandler) inTransaction(ctx context.Context, fn func(context.Context, database.Tx) error) *AppError {
	err := database.WithTransaction(ctx, h.pool, func(txCtx context.Context, pgTxCtx pgx.Tx) error {
		return fn(txCtx, database.NewTxWrapper(pgTxCtx))
	})
	if err == nil {
		return nil
	}
	return mapCategoryError(err)
}

func categoryIDFromURL(r *http.Request) (uuid.UUID, *AppError) {
	raw := chi.URLParam(r, "categoryId")
	if raw == "" {
		return uuid.Nil, BadRequest("category id is required")
	}

	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, NotFound("category not found")
	}
	return id, nil
}

func baseVersionFromQuery(r *http.Request) (int64, *AppError) {
	raw := r.URL.Query().Get("base_version")
	if raw == "" {
		return 0, BadRequest("base_version is required")
	}

	version, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, BadRequest("base_version must be an integer")
	}
	if version < minCategoryVersion {
		return 0, ValidationError("base_version must be greater than zero")
	}
	return version, nil
}

func normalizeCategoryName(name string) (string, *AppError) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", ValidationError("name is required")
	}
	if utf8.RuneCountInString(trimmed) > maxCategoryNameLen {
		return "", ValidationError("name must be at most 200 characters")
	}
	return trimmed, nil
}

// mapCategoryError translates domain and database constraint errors into the
// statuses the web client handles: 404 unknown category, 409 lost optimistic
// update or a cycle, 422 the category is still in use.
func mapCategoryError(err error) *AppError {
	switch {
	case errors.Is(err, categories.ErrCategoryNotFound):
		return NotFound("category not found")
	case errors.Is(err, categories.ErrVersionConflict):
		return Conflict("category was modified concurrently, reload it and try again")
	case errors.Is(err, categories.ErrCycleDetected):
		return Conflict("moving the category would create a cycle")
	case errors.Is(err, categories.ErrCategoryInUse):
		return ValidationError("category still has items or subcategories")
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // categories_(user_id,parent_id,sort_order,name)_unique_idx
			return Conflict("a category with the same name and position already exists")
		case "23503", "23514":
			return ValidationError("category reference is invalid")
		}
	}

	return InternalError("failed to process category")
}

func categoryJSON(c categories.Category) map[string]any {
	return map[string]any{
		"id":           c.ID,
		"name":         c.Name,
		"parent_id":    c.ParentID,
		"template_key": c.TemplateKey,
		"sort_order":   c.SortOrder,
		"version":      c.Version,
		"archived_at":  formatTimePtr(c.ArchivedAt),
		"created_at":   c.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":   c.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// formatTimePtr renders an optional timestamp the way the web client expects:
// RFC 3339 in UTC, or JSON null when the value is absent.
func formatTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}
