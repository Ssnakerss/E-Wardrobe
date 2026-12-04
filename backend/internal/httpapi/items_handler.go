package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/items"
	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// minItemVersion mirrors the items_version_positive CHECK: a stored item always has
// a version of at least 1, so a caller that cannot name the version it read is not
// allowed to write.
const minItemVersion = 1

// itemHandler holds dependencies for item HTTP handlers.
type itemHandler struct {
	svc      *items.Service
	photoSvc *photos.Service
	pool     *database.Pool
}

// newItemHandler creates a new items HTTP handler.
func newItemHandler(svc *items.Service, photoSvc *photos.Service, pool *database.Pool) *itemHandler {
	return &itemHandler{svc: svc, photoSvc: photoSvc, pool: pool}
}

// registerRoutes registers item routes on the given router.
func (h *itemHandler) registerRoutes(r chi.Router) {
	r.Get("/storage-locations", h.getStorageLocations)
	r.Post("/items", h.createItem)
	r.Get("/items", h.listItems)
	r.Get("/items/{itemId}", h.getItem)
	r.Patch("/items/{itemId}", h.updateItem)
	r.Delete("/items/{itemId}", h.deleteItem)
	r.Post("/items/{itemId}/archive", h.archiveItem)
}

// createItem handles POST /items.
//
// The body is the flat ItemFields object docs/openapi.yaml describes. Every write
// goes through a transaction: the row, its version bump and its journal record have
// to be one unit, and with them on separate connections a failure between the two
// left a change that no device would ever pull.
func (h *itemHandler) createItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	var req itemFieldsPayload
	if appErr := decodeJSON(w, r, &req); appErr != nil {
		slog.Error("create item decode failed", "error", appErr, "user_id", userID)
		WriteError(w, appErr)
		return
	}

	input, appErr := req.toInput()
	if appErr != nil {
		slog.Error("create item validation failed", "error", appErr, "user_id", userID)
		WriteError(w, appErr)
		return
	}

	var created items.Item
	if appErr := h.inTransaction(r.Context(), func(ctx context.Context, tx database.Tx) error {
		item, err := h.svc.Create(ctx, tx, userID, input)
		if err != nil {
			return err
		}
		created = item
		return nil
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondCreated(w, itemJSON(created))
}

// listItems handles GET /items.
func (h *itemHandler) listItems(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	opts := items.ListOptions{
		UserID: userID,
		Limit:  50,
	}

	if categoryID := r.URL.Query().Get("category_id"); categoryID != "" {
		if id, err := uuid.Parse(categoryID); err == nil {
			opts.CategoryID = &id
		}
	}
	if query := r.URL.Query().Get("q"); query != "" {
		opts.Query = &query
	}
	if status := r.URL.Query().Get("status"); status != "" {
		opts.Status = &status
	}
	if season := r.URL.Query().Get("season"); season != "" {
		opts.Season = &season
	}
	if archived := r.URL.Query().Get("archived"); archived == "true" {
		opts.Archived = true
	}

	// Parse and validate cursor.
	if cursorStr := r.URL.Query().Get("cursor"); cursorStr != "" {
		cursor, err := items.DecodeCursor(cursorStr)
		if err != nil {
			WriteError(w, BadRequest(err.Error()))
			return
		}
		// Validate fingerprint: reject cursor created with different params.
		expectedFP := items.Fingerprint("", "", opts.Query, opts.Status, opts.Season)
		if cursor.Fingerprint != expectedFP {
			WriteError(w, BadRequest("cursor is invalid for the current filters"))
			return
		}
		opts.Cursor = cursor
	}

	itemsList, err := h.svc.List(r.Context(), h.pool, opts)
	if err != nil {
		slog.Error("list items failed", "error", err, "user_id", opts.UserID, "limit", opts.Limit)
		WriteError(w, mapItemError(err))
		return
	}

	// Attach photos to every listed item in one batch query instead of one per item.
	itemIDs := make([]uuid.UUID, 0, len(itemsList))
	for _, item := range itemsList {
		itemIDs = append(itemIDs, item.ID)
	}
	photoMap, err := h.photoSvc.ListByItems(r.Context(), h.pool, itemIDs, userID)
	if err != nil {
		slog.Error("list item photos failed", "error", err, "user_id", opts.UserID)
		WriteError(w, mapPhotoError(err))
		return
	}

	rendered := make([]map[string]any, 0, len(itemsList))
	for _, item := range itemsList {
		rendered = append(rendered, itemJSONWithPhotos(item, photoMap[item.ID]))
	}

	// Build next cursor from the last item.
	var nextCursor *string
	if len(itemsList) > 0 {
		fp := items.Fingerprint("", "", opts.Query, opts.Status, opts.Season)
		c := items.NewCursor(itemsList[len(itemsList)-1], fp)
		encoded := c.Encode()
		nextCursor = &encoded
	}

	RespondJSON(w, http.StatusOK, map[string]any{
		"items":       rendered,
		"next_cursor": nextCursor,
	})
}

// getItem handles GET /items/{itemId}.
//
// The detail response carries the photos array the contract describes, which is what
// the web item page renders its gallery from. The list endpoint leaves the key out:
// the schema does not require it there, and filling it per row would be one query
// per item.
func (h *itemHandler) getItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	itemID, appErr := itemIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	item, err := h.svc.GetByID(r.Context(), h.pool, itemID, userID)
	if err != nil {
		WriteError(w, mapItemError(err))
		return
	}

	photoList, err := h.photoSvc.ListByItem(r.Context(), h.pool, itemID, userID)
	if err != nil {
		WriteError(w, mapPhotoError(err))
		return
	}

	RespondOK(w, itemJSONWithPhotos(item, photoList))
}

// updateItemRequest is the ItemPatch object of the contract: the version the caller
// read, plus the map of fields to change. The handler used to accept a flat body and
// an optional base_version, which let a write through without a version guard.
type updateItemRequest struct {
	BaseVersion int64             `json:"base_version"`
	Fields      itemFieldsPayload `json:"fields"`
}

// updateItem handles PATCH /items/{itemId}.
func (h *itemHandler) updateItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	itemID, appErr := itemIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	var req updateItemRequest
	if appErr := decodeJSON(w, r, &req); appErr != nil {
		WriteError(w, appErr)
		return
	}

	if req.BaseVersion < minItemVersion {
		WriteError(w, BadRequest("base_version is required"))
		return
	}

	patch, appErr := req.Fields.toPatch(itemID, req.BaseVersion)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	var updated items.Item
	if appErr := h.inTransaction(r.Context(), func(ctx context.Context, tx database.Tx) error {
		item, err := h.svc.Update(ctx, tx, userID, patch)
		if err != nil {
			return err
		}
		updated = item
		return nil
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondOK(w, itemJSON(updated))
}

// deleteItem handles DELETE /items/{itemId}.
//
// The version comes from the query, not from a fresh read of the row: reading the
// version immediately before deleting always matches, so the guard could never fail
// and a change made on another device was silently discarded.
func (h *itemHandler) deleteItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	itemID, appErr := itemIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	baseVersion, appErr := baseVersionFromQuery(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	if appErr := h.inTransaction(r.Context(), func(ctx context.Context, tx database.Tx) error {
		return h.svc.SoftDelete(ctx, tx, itemID, userID, baseVersion)
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondNoContent(w)
}

// archiveItemRequest is the {base_version, archived} body the contract and the web
// client send.
//
// The old handler ignored the body and flipped the state itself, which made the
// endpoint a toggle rather than the set the contract describes: a repeated request
// undid the first one, and two devices that both archived the same item drove it back
// and forth instead of converging.
type archiveItemRequest struct {
	BaseVersion int64 `json:"base_version"`
	Archived    bool  `json:"archived"`
}

// archiveItem handles POST /items/{itemId}/archive.
//
// The body states a target state, so the handler picks Archive or Unarchive rather than
// flipping a flag, and a client may send the same state twice. An accepted request is
// charged as a change either way — see Service.Archive for why the version, and not the
// archived_at column, is what decides whether this request is allowed to write.
func (h *itemHandler) archiveItem(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	itemID, appErr := itemIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	var req archiveItemRequest
	if appErr := decodeJSON(w, r, &req); appErr != nil {
		WriteError(w, appErr)
		return
	}

	if req.BaseVersion < minItemVersion {
		WriteError(w, BadRequest("base_version is required"))
		return
	}

	var updated items.Item
	if appErr := h.inTransaction(r.Context(), func(ctx context.Context, tx database.Tx) error {
		var item items.Item
		var err error
		if req.Archived {
			item, err = h.svc.Archive(ctx, tx, itemID, userID, req.BaseVersion)
		} else {
			item, err = h.svc.Unarchive(ctx, tx, itemID, userID, req.BaseVersion)
		}
		if err != nil {
			return err
		}
		updated = item
		return nil
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondOK(w, itemJSON(updated))
}

// getStorageLocations handles GET /storage-locations.
func (h *itemHandler) getStorageLocations(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	query := r.URL.Query().Get("q")
	limit := int32(20)
	if l := r.URL.Query().Get("limit"); l != "" {
		if v, err := strconv.ParseInt(l, 10, 32); err == nil {
			limit = int32(v)
		}
	}

	suggestions, err := h.svc.ListStorageLocationSuggestions(r.Context(), h.pool, userID, query, limit)
	if err != nil {
		WriteError(w, mapItemError(err))
		return
	}

	RespondJSON(w, http.StatusOK, map[string]any{
		"suggestions": suggestions,
	})
}

// --- request payloads ---

// itemFieldsPayload mirrors the ItemFields schema of docs/openapi.yaml.
//
// Only purchase_price is a string, and that is what the contract says: an amount is
// kept as digits so a browser parsing the body into a float64 cannot round it. The
// year and the two ratings are integers in the schema and the web client sends them
// as JSON numbers; they used to be declared as strings here and parsed with strconv,
// so a create or a patch from the web failed to decode before the service saw it.
type itemFieldsPayload struct {
	CategoryID       *string `json:"category_id"`
	Name             *string `json:"name"`
	Brand            *string `json:"brand"`
	Description      *string `json:"description"`
	PurchaseYear     *int16  `json:"purchase_year"`
	PurchasePrice    *string `json:"purchase_price"`
	PriceCurrency    *string `json:"price_currency"`
	PurchasePlace    *string `json:"purchase_place"`
	ConditionRating  *int16  `json:"condition_rating"`
	PreferenceRating *int16  `json:"preference_rating"`
	LastWornOn       *string `json:"last_worn_on"`
	StorageLocation  *string `json:"storage_location"`
	Season           *string `json:"season"`
	Color            *string `json:"color"`
	Size             *string `json:"size"`
	Status           *string `json:"status"`
}

// toInput builds the create input. The value rules themselves live in the service,
// because they mirror the schema CHECKs and the sync path needs them too; this only
// decodes the body and rejects a reference that cannot be a UUID.
func (p itemFieldsPayload) toInput() (items.ItemInput, *AppError) {
	if p.CategoryID == nil || strings.TrimSpace(*p.CategoryID) == "" {
		return items.ItemInput{}, ValidationError("category_id is required")
	}
	categoryID, err := uuid.Parse(strings.TrimSpace(*p.CategoryID))
	if err != nil {
		return items.ItemInput{}, ValidationError("category_id is not a valid UUID")
	}
	if p.Name == nil || strings.TrimSpace(*p.Name) == "" {
		return items.ItemInput{}, ValidationError("name is required")
	}

	price, appErr := parseMoney("purchase_price", p.PurchasePrice)
	if appErr != nil {
		return items.ItemInput{}, appErr
	}
	lastWornOn, appErr := parseDate("last_worn_on", p.LastWornOn)
	if appErr != nil {
		return items.ItemInput{}, appErr
	}

	input := items.ItemInput{
		CategoryID:       categoryID,
		Name:             *p.Name,
		Brand:            p.Brand,
		Description:      p.Description,
		PurchaseYear:     p.PurchaseYear,
		PurchasePrice:    price,
		PriceCurrency:    p.PriceCurrency,
		PurchasePlace:    p.PurchasePlace,
		ConditionRating:  p.ConditionRating,
		PreferenceRating: p.PreferenceRating,
		LastWornOn:       lastWornOn,
		StorageLocation:  p.StorageLocation,
		Season:           p.Season,
		Color:            p.Color,
		Size:             p.Size,
	}
	if p.Status != nil {
		input.Status = *p.Status
	}

	return input, nil
}

// toPatch builds the domain patch from the fields map.
//
// A JSON null in the fields map means "leave the field alone" here, not "set it to
// null": the domain patch cannot tell the two apart yet, and the explicit null
// semantics is planned as a separate change (fix_20261126.md, PR 4).
func (p itemFieldsPayload) toPatch(itemID uuid.UUID, baseVersion int64) (items.ItemPatch, *AppError) {
	patch := items.ItemPatch{
		ID:               itemID,
		BaseVersion:      baseVersion,
		Brand:            p.Brand,
		Description:      p.Description,
		PurchaseYear:     p.PurchaseYear,
		PriceCurrency:    p.PriceCurrency,
		PurchasePlace:    p.PurchasePlace,
		ConditionRating:  p.ConditionRating,
		PreferenceRating: p.PreferenceRating,
		StorageLocation:  p.StorageLocation,
		Season:           p.Season,
		Color:            p.Color,
		Size:             p.Size,
		Status:           p.Status,
	}

	if p.CategoryID != nil {
		categoryID, err := uuid.Parse(strings.TrimSpace(*p.CategoryID))
		if err != nil {
			return items.ItemPatch{}, ValidationError("category_id is not a valid UUID")
		}
		patch.CategoryID = &categoryID
	}

	price, appErr := parseMoney("purchase_price", p.PurchasePrice)
	if appErr != nil {
		return items.ItemPatch{}, appErr
	}
	patch.PurchasePrice = price

	lastWornOn, appErr := parseDate("last_worn_on", p.LastWornOn)
	if appErr != nil {
		return items.ItemPatch{}, appErr
	}
	patch.LastWornOn = lastWornOn

	return patch, nil
}

// parseMoney reads the amount the contract describes: digits only, an integer number
// of major currency units, which is also what the items_purchase_price_valid CHECK
// accepts.
func parseMoney(field string, value *string) (*int64, *AppError) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}

	amount, err := strconv.ParseInt(strings.TrimSpace(*value), 10, 64)
	if err != nil {
		return nil, ValidationError(field + " must be an integer number of major currency units")
	}
	return &amount, nil
}

// parseDate reads a date column. The contract says YYYY-MM-DD and the web form sends
// exactly that, but a full RFC 3339 stamp is accepted as well: a client that posts
// back a value it had read from the server should not be rejected for keeping the
// format it was given.
func parseDate(field string, value *string) (*time.Time, *AppError) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}

	raw := strings.TrimSpace(*value)
	if day, err := time.Parse("2006-01-02", raw); err == nil {
		return &day, nil
	}
	if stamp, err := time.Parse(time.RFC3339, raw); err == nil {
		day := time.Date(stamp.Year(), stamp.Month(), stamp.Day(), 0, 0, 0, 0, time.UTC)
		return &day, nil
	}

	return nil, ValidationError(field + " must be a date in the YYYY-MM-DD form")
}

// --- helpers ---

// inTransaction runs fn inside one transaction and hands it a database.Tx the domain
// layer understands. It returns the AppError the client should be shown, or nil on
// success, so the item write, its version bump and its journal record either all
// happened or none of them did.
func (h *itemHandler) inTransaction(ctx context.Context, fn func(context.Context, database.Tx) error) *AppError {
	err := database.WithTransaction(ctx, h.pool, func(txCtx context.Context, pgTxCtx pgx.Tx) error {
		return fn(txCtx, database.NewTxWrapper(pgTxCtx))
	})
	if err == nil {
		return nil
	}
	return mapItemError(err)
}

func itemIDFromURL(r *http.Request) (uuid.UUID, *AppError) {
	raw := chi.URLParam(r, "itemId")
	if raw == "" {
		return uuid.Nil, BadRequest("item id is required")
	}

	id, err := uuid.Parse(raw)
	if err != nil {
		// A malformed id in the path is answered as not found on purpose: the same
		// answer for "does not exist" and "does not exist for you" keeps the endpoint
		// from probing other accounts.
		return uuid.Nil, NotFound("item not found")
	}
	return id, nil
}

// mapItemError translates the items service errors into the statuses the contract
// promises. The service reports every expected outcome as a sentinel, so the client
// is told what to do without the handler reading the text of an error or guessing at
// a database constraint.
func mapItemError(err error) *AppError {
	switch {
	case errors.Is(err, items.ErrItemNotFound):
		return NotFound("item not found")
	case errors.Is(err, items.ErrVersionConflict):
		return Conflict("item was modified concurrently, reload it and try again")
	case errors.Is(err, items.ErrInvalidCategory):
		return ValidationError("category_id refers to a category that was not found")
	}

	// The service raises its own validation and conflict errors, which already carry
	// the code and status the response needs.
	var domainErr *items.AppError
	if errors.As(err, &domainErr) {
		return &AppError{
			Code:    domainErr.Code,
			Message: domainErr.Message,
			Status:  domainErr.Status,
			Details: domainErr.Details,
		}
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // items_pkey: a synced create retried after its first attempt
			return Conflict("an item with this identity already exists")
		case "23503", "23514":
			return ValidationError("item reference is invalid")
		}
	}

	return InternalError("failed to process item")
}

// itemJSON renders an item as the Item schema of docs/openapi.yaml.
//
// The domain struct carries no JSON tags, so marshalling it directly answered with Go
// field names and published user_id, deleted_at and the rest of the storage layout.
// The renderer returns the fields the contract lists, in the shapes the web client
// reads: amounts as strings, dates as plain calendar dates, timestamps as RFC 3339.
func itemJSON(item items.Item) map[string]any {
	return map[string]any{
		"id":                item.ID,
		"category_id":       item.CategoryID,
		"category_name":     optString(item.CategoryName),
		"name":              item.Name,
		"brand":             optString(item.Brand),
		"description":       optString(item.Description),
		"purchase_year":     optInt16(item.PurchaseYear),
		"purchase_price":    optMoney(item.PurchasePrice),
		"price_currency":    optString(item.PriceCurrency),
		"purchase_place":    optString(item.PurchasePlace),
		"condition_rating":  optInt16(item.ConditionRating),
		"preference_rating": optInt16(item.PreferenceRating),
		"last_worn_on":      optDate(item.LastWornOn),
		"storage_location":  optString(item.StorageLocation),
		"season":            optString(item.Season),
		"color":             optString(item.Color),
		"size":              optString(item.Size),
		"status":            item.Status,
		"version":           item.Version,
		"archived_at":       formatTimePtr(item.ArchivedAt),
		"created_at":        item.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":        item.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// itemJSONWithPhotos renders the detail response, which is the only item response
// that carries the gallery.
func itemJSONWithPhotos(item items.Item, photoList []photos.Photo) map[string]any {
	body := itemJSON(item)
	body["photos"] = photoListJSON(photoList)
	return body
}

// optMoney renders an amount the way the contract states it: a string of digits for
// the major currency units, so a client never sees a money value pass through a
// float64.
func optMoney(v *int64) any {
	if v == nil {
		return nil
	}
	return strconv.FormatInt(*v, 10)
}
