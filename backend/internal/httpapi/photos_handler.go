package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Ssnakerss/E-Wardrobe/internal/photos"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// photoHandler holds dependencies for photo HTTP handlers.
type photoHandler struct {
	svc      *photos.Service
	pipeline *photos.UploadPipeline
	pool     *database.Pool
}

// newPhotoHandler creates a new photo HTTP handler.
func newPhotoHandler(svc *photos.Service, pipeline *photos.UploadPipeline, pool *database.Pool) *photoHandler {
	return &photoHandler{svc: svc, pipeline: pipeline, pool: pool}
}

// registerPhotoRoutes registers photo routes on the given router.
func (h *photoHandler) registerPhotoRoutes(r chi.Router) {
	r.Post("/items/{itemId}/photos", h.createPhoto)
	r.Put("/items/{itemId}/photos/{photoId}/content", h.uploadPhotoContent)
	r.Get("/photos/{photoId}/content", h.getPhotoContent)
	r.Delete("/photos/{photoId}", h.deletePhoto)
	r.Put("/items/{itemId}/photos/order", h.updatePhotoOrder)
}

// createPhoto handles POST /items/{itemId}/photos.
func (h *photoHandler) createPhoto(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	itemID, appErr := itemIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	// Read file with size limit
	r.Body = http.MaxBytesReader(w, r.Body, photos.MaxUploadSize+1024)
	if err := r.ParseMultipartForm(photos.MaxUploadSize + 1024); err != nil {
		WriteError(w, BadRequest("file too large"))
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		if err == http.ErrMissingFile {
			WriteError(w, BadRequest("missing file"))
			return
		}
		WriteError(w, BadRequest("failed to read file"))
		return
	}
	defer file.Close()

	// Validate content type
	contentType := header.Header.Get("Content-Type")
	if contentType != "image/jpeg" && contentType != "image/png" {
		WriteError(w, ValidationError("only JPEG and PNG images are supported"))
		return
	}

	// Get sort order from form or use last + 1
	sortOrder := int32(0)
	if sortOrderStr := r.FormValue("sort_order"); sortOrderStr != "" {
		v, err := strconv.ParseInt(sortOrderStr, 10, 32)
		if err != nil {
			WriteError(w, BadRequest("sort_order must be an integer"))
			return
		}
		if v < 0 {
			WriteError(w, ValidationError("sort_order must not be negative"))
			return
		}
		sortOrder = int32(v)
	}

	// The pipeline stores the bytes and then writes the row and its journal record in
	// one transaction of its own, so it takes no transaction here.
	photo, err := h.pipeline.UploadPhoto(r.Context(), userID, itemID, file, sortOrder)
	if err != nil {
		WriteError(w, mapPhotoError(err))
		return
	}

	RespondCreated(w, photoJSON(photo))
}

// uploadPhotoContent handles PUT /items/{itemId}/photos/{photoId}/content.
func (h *photoHandler) uploadPhotoContent(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	photoID, appErr := photoIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	// Read file with size limit
	r.Body = http.MaxBytesReader(w, r.Body, photos.MaxUploadSize+1024)
	file, err := io.ReadAll(io.LimitReader(r.Body, photos.MaxUploadSize+1))
	if err != nil {
		WriteError(w, BadRequest("file too large"))
		return
	}

	fileReader := bytes.NewReader(file)

	photo, err := h.pipeline.UploadContent(r.Context(), userID, photoID, fileReader)
	if err != nil {
		WriteError(w, mapPhotoError(err))
		return
	}

	RespondOK(w, photoJSON(photo))
}

// getPhotoContent handles GET /photos/{photoId}/content.
//
// The pool is passed explicitly. These calls used to receive a nil executor, which
// the repository happily accepted until it dereferenced it: the endpoint did not fail
// with an error, it took the process down.
func (h *photoHandler) getPhotoContent(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	photoID, appErr := photoIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	variant := r.URL.Query().Get("variant")
	if variant != "thumbnail" && variant != "original" && variant != "" {
		WriteError(w, BadRequest("invalid variant"))
		return
	}

	// The metadata comes first: it decides the content type and the cache validator,
	// and a missing or foreign photo is answered before any bytes are streamed.
	photo, err := h.svc.GetByID(r.Context(), h.pool, photoID, userID)
	if err != nil {
		WriteError(w, mapPhotoError(err))
		return
	}

	rc, err := h.svc.GetContent(r.Context(), h.pool, photoID, userID, variant)
	if err != nil {
		WriteError(w, mapPhotoError(err))
		return
	}
	defer rc.Close()

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private")
	w.Header().Set("X-Content-Type-Options", "nosniff")

	if photo.MimeType != nil {
		w.Header().Set("Content-Type", *photo.MimeType)
	}

	// No Content-Length here on purpose. The row records the size of the original,
	// while ?variant=thumbnail serves a different, smaller file; the length has to
	// come from the bytes being written, and servePhotoContent gets it from the
	// reader.
	//
	// The ETag names the exact bytes: the variant is part of it because one URL path
	// serves two different files, and the version is part of it because a re-upload
	// bumps the version. Last-Modified alone, at one second of granularity, would let
	// two uploads inside the same second look identical to a client's cache.
	w.Header().Set("ETag", photoContentETag(photoID, variant, photo.Version))

	servePhotoContent(w, r, photo.UpdatedAt, rc)
}

// photoContentETag builds the strong validator for one variant of one photo version.
func photoContentETag(photoID uuid.UUID, variant string, version int64) string {
	if variant == "" {
		// The empty variant serves the original, so it must not share a validator
		// with the thumbnail.
		variant = "original"
	}

	return strconv.Quote(photoID.String() + "-" + variant + "-" + strconv.FormatInt(version, 10))
}

// servePhotoContent writes the photo bytes to the response.
//
// http.ServeContent asks the content how long it is before it writes a single byte,
// and it trusts the answer. Passing it a reader that only looks like an
// io.ReadSeeker used to make it compute a size of zero, overwrite Content-Length
// with "0" and copy nothing: the endpoint answered 200 with an empty body, and the
// gallery showed a broken image. The local storage hands back an *os.File, which
// seeks for real, so the type assertion below is what keeps the endpoint honest
// about the bytes it sends, and gives range requests their windows.
//
// A backend that cannot seek still gets its content out, streamed as it is read:
// no Content-Length and no range support, which is all the transport can promise
// when the length is unknown.
func servePhotoContent(w http.ResponseWriter, r *http.Request, modTime time.Time, rc io.Reader) {
	if rs, ok := rc.(io.ReadSeekCloser); ok {
		http.ServeContent(w, r, "", modTime, rs)
		return
	}

	w.Header().Set("Last-Modified", modTime.UTC().Format(http.TimeFormat))

	// ServeContent is not in play here, so conditional requests are answered by hand.
	if etag := w.Header().Get("ETag"); etag != "" {
		if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	w.WriteHeader(http.StatusOK)

	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, rc)
	}
}

// deletePhoto handles DELETE /photos/{photoId}.
//
// base_version comes from the query, as the contract states. Reading the version from
// the row immediately before deleting made the guard pass by construction, so a photo
// deleted on another device was deleted again here and the journal recorded a change
// nobody had asked for.
func (h *photoHandler) deletePhoto(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	photoID, appErr := photoIDFromURL(r)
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
		return h.svc.SoftDelete(ctx, tx, photoID, userID, baseVersion)
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	RespondNoContent(w)
}

// photoOrderEntry is one photo in a reorder request.
//
// docs/openapi.yaml requires id and sort_order; the web client sends id and version
// and lets the order of the array carry the position. Both shapes are accepted: a
// missing sort_order is filled from the position in the array, and a missing version
// is filled from the row inside the transaction.
type photoOrderEntry struct {
	ID        uuid.UUID `json:"id"`
	SortOrder *int32    `json:"sort_order"`
	Version   *int64    `json:"version"`
}

// updatePhotoOrderRequest is the body of the reorder endpoint.
type updatePhotoOrderRequest struct {
	Photos []photoOrderEntry `json:"photos"`
}

// toOrders turns the request entries into the reorder the service applies.
//
// An entry without sort_order takes its position in the array, which is how the web
// gallery expresses order. The version the entry carries is kept as the guard the
// service compares against the row, so a reorder cannot overwrite a change another
// device made after this list was read.
func (req updatePhotoOrderRequest) toOrders() ([]photos.PhotoOrder, *AppError) {
	if len(req.Photos) == 0 {
		return nil, ValidationError("photos must contain at least one photo")
	}

	orders := make([]photos.PhotoOrder, 0, len(req.Photos))
	for position, entry := range req.Photos {
		if entry.ID == uuid.Nil {
			return nil, ValidationError("each photo entry needs an id")
		}

		order := photos.PhotoOrder{ID: entry.ID, SortOrder: int32(position)}
		if entry.SortOrder != nil {
			order.SortOrder = *entry.SortOrder
		}
		if order.SortOrder < 0 {
			return nil, ValidationError("sort_order must not be negative")
		}
		if entry.Version != nil {
			order.Version = *entry.Version
		}

		orders = append(orders, order)
	}

	return orders, nil
}

// updatePhotoOrder handles PUT /items/{itemId}/photos/order.
//
// The body used to be decoded as a bare array, which no client sent, and the answer
// was 204 where the contract promises 200.
func (h *photoHandler) updatePhotoOrder(w http.ResponseWriter, r *http.Request) {
	userID := GetUserIDFromContext(r)

	itemID, appErr := itemIDFromURL(r)
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	var req updatePhotoOrderRequest
	if appErr := decodeJSON(w, r, &req); appErr != nil {
		WriteError(w, appErr)
		return
	}

	orders, appErr := req.toOrders()
	if appErr != nil {
		WriteError(w, appErr)
		return
	}

	if appErr := h.inTransaction(r.Context(), func(ctx context.Context, tx database.Tx) error {
		return h.svc.UpdatePhotoOrderBatch(ctx, tx, userID, itemID, orders)
	}); appErr != nil {
		WriteError(w, appErr)
		return
	}

	// The contract answers this endpoint with 200 and no body.
	RespondJSON(w, http.StatusOK, nil)
}

// --- helpers ---

// inTransaction runs fn inside one transaction, so a reorder or a delete writes the
// row and its journal record together or not at all, and returns the AppError the
// client should be shown.
func (h *photoHandler) inTransaction(ctx context.Context, fn func(context.Context, database.Tx) error) *AppError {
	err := database.WithTransaction(ctx, h.pool, func(txCtx context.Context, pgTxCtx pgx.Tx) error {
		return fn(txCtx, database.NewTxWrapper(pgTxCtx))
	})
	if err == nil {
		return nil
	}
	return mapPhotoError(err)
}

func photoIDFromURL(r *http.Request) (uuid.UUID, *AppError) {
	raw := chi.URLParam(r, "photoId")
	if raw == "" {
		return uuid.Nil, BadRequest("photo id is required")
	}

	id, err := uuid.Parse(raw)
	if err != nil {
		// Unknown and not yours are the same answer, so the endpoint cannot be used
		// to test whether a photo exists in another account.
		return uuid.Nil, NotFound("photo not found")
	}
	return id, nil
}

// mapPhotoError translates the photos service errors into the statuses the contract
// promises.
func mapPhotoError(err error) *AppError {
	switch {
	case errors.Is(err, photos.ErrPhotoNotFound):
		return NotFound("photo not found")
	case errors.Is(err, photos.ErrItemNotFound):
		return NotFound("item not found")
	case errors.Is(err, photos.ErrVersionConflict):
		return Conflict("photo was modified concurrently, reload it and try again")
	}

	var domainErr *photos.AppError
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
		switch {
		case pgErr.Code == "23505": // item_photos_pkey: a retried create with the same identity
			return Conflict("a photo with this identity already exists")
		case pgErr.Code == "23503" && pgErr.ConstraintName == "item_photos_item_fk":
			// The foreign key is the only thing that can reject an item reference: it
			// references items(id, user_id), so an item of another user and an item
			// that does not exist fail identically, and both are answered as if the
			// client had asked for a resource that is not there.
			return NotFound("item not found")
		case pgErr.Code == "23503", pgErr.Code == "23514":
			return ValidationError("photo reference is invalid")
		}
	}

	return InternalError("failed to process photo")
}

// photoJSON renders a photo as the Photo schema of docs/openapi.yaml.
//
// The domain struct has no JSON tags, so marshalling it directly answered with Go
// field names and published user_id, object_key, thumbnail_key, content_hash and
// processing_error: the storage layout of another account's file, in a read-only
// response.
func photoJSON(photo photos.Photo) map[string]any {
	return map[string]any{
		"id":         photo.ID,
		"item_id":    photo.ItemID,
		"sort_order": photo.SortOrder,
		"status":     photo.Status,
		"mime_type":  optString(photo.MimeType),
		"size_bytes": optInt64(photo.SizeBytes),
		"width":      optInt32(photo.Width),
		"height":     optInt32(photo.Height),
		"version":    photo.Version,
	}
}

// photoListJSON renders the photos array of the item detail response. A photo that
// has not finished processing is left out of the list only by the repository query,
// not here, so the client sees the same rows the server considers current.
func photoListJSON(list []photos.Photo) []map[string]any {
	rendered := make([]map[string]any, 0, len(list))
	for _, photo := range list {
		rendered = append(rendered, photoJSON(photo))
	}
	return rendered
}
