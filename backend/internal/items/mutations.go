package items

import (
	"context"
	"fmt"
	"strings"

	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// The appliers in this file turn a synced mutation into a domain call. They do not
// touch the repository or the journal directly: the service is the only writer of a
// wardrobe row and of its journal record, so a synced change goes through exactly
// the same ownership check, validation, version guard and journal write as a REST
// request. Keeping that single path is what makes the journal trustworthy.
//
// Each applier returns the version the entity has after the change. The push handler
// reports that number to the client, which replays its outbox against it, so it has
// to be the version the row really ended on. Deriving it from base_version is wrong
// for an archive that was already in the requested state: no version bump happens
// there, and the client would anchor its next mutation on a version that does not
// exist.
//
// Payload values arrive as decoded JSON, so every read goes through the
// changejournal.Payload* helpers. A direct type assertion against uuid.UUID or
// int64 never matches a JSON value, and it fails quietly with the zero value.

// ApplyCreate applies a create mutation from the sync protocol.
func ApplyCreate(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	payload := mutation.Payload
	if payload == nil {
		return 0, fmt.Errorf("item create for %s: payload is required", mutation.EntityID)
	}

	// The client generates the identity of an offline create, and that id is the
	// entity_id of the mutation. Passing it to the service keeps one identity on
	// every device and makes a retried mutation land on the same row instead of
	// creating a second one.
	entityID, ok := changejournal.PayloadUUID(payload, "entity_id")
	if !ok {
		entityID = mutation.EntityID
	}
	if entityID == uuid.Nil {
		return 0, fmt.Errorf("item create: entity_id is required")
	}

	name, ok := changejournal.PayloadString(payload, "name")
	if !ok || strings.TrimSpace(name) == "" {
		return 0, fmt.Errorf("item create: name is required")
	}

	categoryID, ok := changejournal.PayloadUUID(payload, "category_id")
	if !ok {
		return 0, fmt.Errorf("item create: category_id refers to a category that was not found")
	}

	input := ItemInput{
		ID:         &entityID,
		CategoryID: categoryID,
		Name:       name,
	}

	if brand, ok := changejournal.PayloadString(payload, "brand"); ok && brand != "" {
		input.Brand = &brand
	}
	if description, ok := changejournal.PayloadString(payload, "description"); ok && description != "" {
		input.Description = &description
	}
	if purchaseYear, ok := changejournal.PayloadInt16(payload, "purchase_year"); ok {
		input.PurchaseYear = &purchaseYear
	}
	if purchasePrice, ok := changejournal.PayloadInt64(payload, "purchase_price"); ok {
		input.PurchasePrice = &purchasePrice
	}
	if priceCurrency, ok := changejournal.PayloadString(payload, "price_currency"); ok && priceCurrency != "" {
		input.PriceCurrency = &priceCurrency
	}
	if purchasePlace, ok := changejournal.PayloadString(payload, "purchase_place"); ok && purchasePlace != "" {
		input.PurchasePlace = &purchasePlace
	}
	if conditionRating, ok := changejournal.PayloadInt16(payload, "condition_rating"); ok {
		input.ConditionRating = &conditionRating
	}
	if preferenceRating, ok := changejournal.PayloadInt16(payload, "preference_rating"); ok {
		input.PreferenceRating = &preferenceRating
	}
	if lastWornOn, ok := changejournal.PayloadDate(payload, "last_worn_on"); ok {
		input.LastWornOn = &lastWornOn
	}
	if storageLocation, ok := changejournal.PayloadString(payload, "storage_location"); ok && storageLocation != "" {
		input.StorageLocation = &storageLocation
	}
	if season, ok := changejournal.PayloadString(payload, "season"); ok && season != "" {
		input.Season = &season
	}
	if color, ok := changejournal.PayloadString(payload, "color"); ok && color != "" {
		input.Color = &color
	}
	if size, ok := changejournal.PayloadString(payload, "size"); ok && size != "" {
		input.Size = &size
	}
	if status, ok := changejournal.PayloadString(payload, "status"); ok && status != "" {
		input.Status = status
	}

	created, err := svc.Create(ctx, tx, userID, input)
	if err != nil {
		return 0, fmt.Errorf("apply create: %w", err)
	}

	return created.Version, nil
}

// ApplyUpdate applies an update mutation from the sync protocol.
func ApplyUpdate(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	payload := mutation.Payload
	if payload == nil {
		return 0, fmt.Errorf("item update for %s: payload is required", mutation.EntityID)
	}

	entityID, ok := changejournal.PayloadUUID(payload, "entity_id")
	if !ok {
		entityID = mutation.EntityID
	}
	if entityID == uuid.Nil {
		return 0, fmt.Errorf("item update: entity_id is required")
	}

	var patch ItemPatch
	patch.ID = entityID
	patch.BaseVersion = changejournal.BaseVersion(payload, mutation.EntityVersion)

	if name, ok := changejournal.PayloadString(payload, "name"); ok {
		patch.Name = &name
	}
	if categoryID, ok := changejournal.PayloadUUID(payload, "category_id"); ok {
		patch.CategoryID = &categoryID
	}
	if brand, ok := changejournal.PayloadString(payload, "brand"); ok {
		patch.Brand = &brand
	}
	if description, ok := changejournal.PayloadString(payload, "description"); ok {
		patch.Description = &description
	}
	if purchaseYear, ok := changejournal.PayloadInt16(payload, "purchase_year"); ok {
		patch.PurchaseYear = &purchaseYear
	}
	if purchasePrice, ok := changejournal.PayloadInt64(payload, "purchase_price"); ok {
		patch.PurchasePrice = &purchasePrice
	}
	if priceCurrency, ok := changejournal.PayloadString(payload, "price_currency"); ok {
		patch.PriceCurrency = &priceCurrency
	}
	if purchasePlace, ok := changejournal.PayloadString(payload, "purchase_place"); ok {
		patch.PurchasePlace = &purchasePlace
	}
	if conditionRating, ok := changejournal.PayloadInt16(payload, "condition_rating"); ok {
		patch.ConditionRating = &conditionRating
	}
	if preferenceRating, ok := changejournal.PayloadInt16(payload, "preference_rating"); ok {
		patch.PreferenceRating = &preferenceRating
	}
	if lastWornOn, ok := changejournal.PayloadDate(payload, "last_worn_on"); ok {
		patch.LastWornOn = &lastWornOn
	}
	if season, ok := changejournal.PayloadString(payload, "season"); ok {
		patch.Season = &season
	}
	if color, ok := changejournal.PayloadString(payload, "color"); ok {
		patch.Color = &color
	}
	if size, ok := changejournal.PayloadString(payload, "size"); ok {
		patch.Size = &size
	}
	if status, ok := changejournal.PayloadString(payload, "status"); ok {
		patch.Status = &status
	}
	if storageLocation, ok := changejournal.PayloadString(payload, "storage_location"); ok {
		patch.StorageLocation = &storageLocation
	}

	updated, err := svc.Update(ctx, tx, userID, patch)
	if err != nil {
		return 0, fmt.Errorf("apply update: %w", err)
	}

	return updated.Version, nil
}

// ApplyDelete applies a delete mutation from the sync protocol.
//
// The version the delete is guarded on comes from base_version, never from
// EntityVersion: the sync layer sends EntityVersion = base_version + 1, so guarding
// on EntityVersion aimed at a version the row never had. The service reads the row
// itself, so the ownership check is not repeated here.
func ApplyDelete(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	version := changejournal.BaseVersion(mutation.Payload, mutation.EntityVersion)

	if err := svc.SoftDelete(ctx, tx, mutation.EntityID, userID, version); err != nil {
		return 0, fmt.Errorf("apply delete: %w", err)
	}

	// The guard matched the version that was stored, and the soft delete bumped it by
	// one, so the tombstone version follows from the guard the delete passed.
	return version + 1, nil
}

// ApplyArchive applies an archive mutation from the sync protocol.
func ApplyArchive(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	version := changejournal.BaseVersion(mutation.Payload, mutation.EntityVersion)

	item, err := svc.Archive(ctx, tx, mutation.EntityID, userID, version)
	if err != nil {
		return 0, fmt.Errorf("apply archive: %w", err)
	}

	return item.Version, nil
}

// ApplyUnarchive applies an unarchive mutation from the sync protocol.
func ApplyUnarchive(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change, svc *Service) (int64, error) {
	version := changejournal.BaseVersion(mutation.Payload, mutation.EntityVersion)

	item, err := svc.Unarchive(ctx, tx, mutation.EntityID, userID, version)
	if err != nil {
		return 0, fmt.Errorf("apply unarchive: %w", err)
	}

	return item.Version, nil
}

// SnapshotItem creates a full snapshot of an item for sync.
func SnapshotItem(item Item) map[string]any {
	payload := map[string]any{
		"entity_id":         item.ID,
		"category_id":       item.CategoryID,
		"name":              item.Name,
		"brand":             item.Brand,
		"description":       item.Description,
		"purchase_year":     item.PurchaseYear,
		"purchase_price":    item.PurchasePrice,
		"price_currency":    item.PriceCurrency,
		"purchase_place":    item.PurchasePlace,
		"condition_rating":  item.ConditionRating,
		"preference_rating": item.PreferenceRating,
		"storage_location":  item.StorageLocation,
		"season":            item.Season,
		"color":             item.Color,
		"size":              item.Size,
		"status":            item.Status,
		"version":           item.Version,
	}

	if item.LastWornOn != nil {
		payload["last_worn_on"] = item.LastWornOn.Format("2006-01-02")
	}

	return payload
}

// GetItemForSync retrieves an item with its version for sync operations.
func GetItemForSync(ctx context.Context, tx database.Tx, repo *Repository, id, userID uuid.UUID) (Item, error) {
	return repo.GetByID(ctx, tx, id, userID)
}

// CheckProcessedMutation reports whether a mutation was already applied.
//
// The push handler does this bookkeeping itself inside the mutation transaction;
// these two helpers exist for other transports that want the same idempotency
// record, and they must store the same request_hash the replay comparison reads.
func CheckProcessedMutation(ctx context.Context, tx database.Tx, mutationID uuid.UUID, userID uuid.UUID) (bool, error) {
	q := sqlc.NewFromTx(tx)

	_, err := q.GetProcessedMutation(ctx, sqlc.GetProcessedMutationParams{
		UserID:     userID,
		MutationID: mutationID,
	})
	if err != nil {
		if err == sqlc.ErrNotFound {
			return false, nil
		}
		return false, fmt.Errorf("check processed mutation: %w", err)
	}

	return true, nil
}

// RecordProcessedMutation marks a mutation as processed, together with the hash of
// the payload it was applied from. The hash is a parameter on purpose: a record
// written without it can never match a replay, and the retry would be reported as a
// reused mutation id instead of the stored result.
func RecordProcessedMutation(ctx context.Context, tx database.Tx, mutationID uuid.UUID, userID uuid.UUID, requestHash string, entity string, entityID uuid.UUID, result map[string]any) error {
	q := sqlc.NewFromTx(tx)

	err := q.CreateProcessedMutation(ctx, sqlc.CreateProcessedMutationParams{
		UserID:      userID,
		MutationID:  mutationID,
		RequestHash: requestHash,
		Entity:      entity,
		EntityID:    entityID,
		Result:      result,
	})
	if err != nil {
		return fmt.Errorf("record processed mutation: %w", err)
	}

	return nil
}
