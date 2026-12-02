package items

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Ssnakerss/E-Wardrobe/internal/categories"
	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database/sqlc"
	"github.com/google/uuid"
)

// Field limits copied from the items table CHECK constraints. Validating them
// here turns a rejected write into a 422 with a useful message instead of a
// database-level 500. Keep the two lists in sync.
const (
	minItemNameChars = 1
	maxItemNameChars = 200
	minPurchaseYear  = 1800
	maxPurchaseYear  = 9999
)

// Service handles business logic for items.
type Service struct {
	repo    *Repository
	catRepo *categories.Repository
	journal *changejournal.Writer
}

// NewService creates a new items service.
func NewService(repo *Repository, catRepo *categories.Repository, journal *changejournal.Writer) *Service {
	return &Service{repo: repo, catRepo: catRepo, journal: journal}
}

// Repo returns the underlying repository for snapshot access.
func (s *Service) Repo() *Repository {
	return s.repo
}

// Create validates and creates a new item.
func (s *Service) Create(ctx context.Context, exec database.Executor, userID uuid.UUID, input ItemInput) (Item, error) {
	if _, err := s.catRepo.GetByID(ctx, exec, input.CategoryID, userID); err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Item{}, fmt.Errorf("category %s: %w", input.CategoryID, ErrInvalidCategory)
		}
		return Item{}, fmt.Errorf("check category: %w", err)
	}

	// The contract makes status optional and defaults it to in_use, so the
	// default is applied before validation: the journal payload must describe the
	// row that is actually stored, and an empty string would be rejected by
	// items_status_valid.
	if input.Status == "" {
		input.Status = "in_use"
	}
	// NULL is the only way to express "no season" in this schema, so an empty
	// string from a client form is normalized instead of reaching the CHECK.
	if input.Season != nil && *input.Season == "" {
		input.Season = nil
	}

	if err := s.validateCreateInput(input); err != nil {
		return Item{}, err
	}

	if input.StorageLocation != nil {
		n := normalizeStorageLocation(*input.StorageLocation)
		if n == "" {
			input.StorageLocation = nil
		} else {
			input.StorageLocation = &n
		}
	}

	// A synced create carries the identity the client generated for the mutation,
	// so the item keeps one id on every device and a replayed mutation lands on the
	// same row. A plain REST create has no id and gets a fresh server-side UUID.
	id := uuid.New()
	if input.ID != nil && *input.ID != uuid.Nil {
		id = *input.ID
	}

	item := Item{
		ID:               id,
		UserID:           userID,
		CategoryID:       input.CategoryID,
		Name:             strings.TrimSpace(input.Name),
		Brand:            input.Brand,
		Description:      input.Description,
		PurchaseYear:     input.PurchaseYear,
		PurchasePrice:    input.PurchasePrice,
		PriceCurrency:    input.PriceCurrency,
		PurchasePlace:    input.PurchasePlace,
		ConditionRating:  input.ConditionRating,
		PreferenceRating: input.PreferenceRating,
		LastWornOn:       input.LastWornOn,
		StorageLocation:  input.StorageLocation,
		Season:           input.Season,
		Color:            input.Color,
		Size:             input.Size,
		Status:           input.Status,
		Version:          1,
	}

	item, err := s.repo.Create(ctx, exec, item)
	if err != nil {
		return item, fmt.Errorf("create item: %w", err)
	}

	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "item",
		EntityID:      item.ID,
		Operation:     "upsert",
		EntityVersion: item.Version,
		Payload:       s.itemToPayload(item),
	})
	if err != nil {
		return item, fmt.Errorf("write journal: %w", err)
	}

	return item, nil
}

// GetByID returns an item by ID with ownership check.
func (s *Service) GetByID(ctx context.Context, exec database.Executor, id, userID uuid.UUID) (Item, error) {
	return s.repo.GetByID(ctx, exec, id, userID)
}

// Update applies a partial update under optimistic concurrency. base_version is
// mandatory: it says which version the caller read, and without it a blind write
// would silently overwrite a change made on another device.
func (s *Service) Update(ctx context.Context, exec database.Executor, userID uuid.UUID, patch ItemPatch) (Item, error) {
	if patch.BaseVersion < 1 {
		return Item{}, ValidationError("base_version is required and must be greater than or equal to 1")
	}

	existing, err := s.repo.GetByID(ctx, exec, patch.ID, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Item{}, fmt.Errorf("item %s: %w", patch.ID, ErrItemNotFound)
		}
		return Item{}, fmt.Errorf("get item: %w", err)
	}

	if patch.BaseVersion != existing.Version {
		return Item{}, fmt.Errorf("base_version %d, current version %d: %w", patch.BaseVersion, existing.Version, ErrVersionConflict)
	}

	if patch.CategoryID != nil && *patch.CategoryID != existing.CategoryID {
		if _, err := s.catRepo.GetByID(ctx, exec, *patch.CategoryID, userID); err != nil {
			if errors.Is(err, sqlc.ErrNotFound) {
				return Item{}, fmt.Errorf("category %s: %w", *patch.CategoryID, ErrInvalidCategory)
			}
			return Item{}, fmt.Errorf("check category: %w", err)
		}
	}

	if patch.Name != nil {
		n := strings.TrimSpace(*patch.Name)
		patch.Name = &n
	}

	// season and status cannot be cleared through this path: season accepts only the
	// named values or NULL, status is NOT NULL, and a guarded update treats an
	// absent field as "keep the stored value". An empty string from a client form
	// therefore means "leave it alone" and is dropped before validation instead of
	// reaching the CHECK as a 500. Explicit null clearing is a contract change and
	// stays a debt for PR 4 (fix_20261126.md §16).
	if patch.Season != nil && *patch.Season == "" {
		patch.Season = nil
	}
	if patch.Status != nil && *patch.Status == "" {
		patch.Status = nil
	}

	if err := s.validatePartialInput(existing, patch); err != nil {
		return Item{}, err
	}

	if patch.StorageLocation != nil {
		n := normalizeStorageLocation(*patch.StorageLocation)
		if n == "" {
			patch.StorageLocation = nil
		} else {
			patch.StorageLocation = &n
		}
	}

	updated, err := s.repo.Update(ctx, exec, userID, patch)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			// The version matched when it was checked above and did not match by the
			// time the guarded UPDATE ran, so another write won the race.
			return Item{}, fmt.Errorf("item %s changed while updating: %w", patch.ID, ErrVersionConflict)
		}
		return Item{}, fmt.Errorf("update item: %w", err)
	}

	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "item",
		EntityID:      updated.ID,
		Operation:     "upsert",
		EntityVersion: updated.Version,
		Payload:       s.itemToPayload(updated),
	})
	if err != nil {
		return updated, fmt.Errorf("write journal: %w", err)
	}

	return updated, nil
}

// SoftDelete marks an item as deleted. version is the version the caller read;
// the guarded update and the tombstone version are derived from it, so an
// out-of-date caller cannot delete a row it never saw.
func (s *Service) SoftDelete(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) error {
	if version < 1 {
		return ValidationError("version is required and must be greater than or equal to 1")
	}

	existing, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return fmt.Errorf("item %s: %w", id, ErrItemNotFound)
		}
		return fmt.Errorf("get item: %w", err)
	}

	if version != existing.Version {
		return fmt.Errorf("version %d, current version %d: %w", version, existing.Version, ErrVersionConflict)
	}

	if err := s.repo.SoftDelete(ctx, exec, id, userID, version); err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return fmt.Errorf("item %s changed while deleting: %w", id, ErrVersionConflict)
		}
		return fmt.Errorf("soft delete item: %w", err)
	}

	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "item",
		EntityID:      id,
		Operation:     "delete",
		EntityVersion: existing.Version + 1,
		Payload:       map[string]any{"tombstone": true},
	})
	if err != nil {
		return fmt.Errorf("write tombstone: %w", err)
	}

	return nil
}

// Archive marks an item as archived.
//
// The caller states a target state, and an accepted call is recorded as a change even when
// the item already held that state: the version bumps and the journal gets a record. What
// keeps a repeated request from becoming an endless chain of changes is the version guard,
// not a state comparison — a resend that still carries the version the item no longer has
// gets ErrVersionConflict, which is the same answer any other losing write gets. Comparing
// archived_at instead would swallow the change silently, tell the client nothing about
// whether the server stored anything, and let two devices that both toggled the flag
// overwrite each other's history. This is a settled project decision, pinned by
// TestIntegrationRESTArchiveTwiceIsChargedAsAChange and
// TestIntegrationArchiveTwiceIsAcceptedAsAChange.
func (s *Service) Archive(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) (Item, error) {
	if version < 1 {
		return Item{}, ValidationError("version is required and must be greater than or equal to 1")
	}

	existing, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Item{}, fmt.Errorf("item %s: %w", id, ErrItemNotFound)
		}
		return Item{}, fmt.Errorf("get item: %w", err)
	}

	if version != existing.Version {
		return Item{}, fmt.Errorf("version %d, current version %d: %w", version, existing.Version, ErrVersionConflict)
	}

	item, err := s.repo.Archive(ctx, exec, id, userID, version)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Item{}, fmt.Errorf("item %s changed while archiving: %w", id, ErrVersionConflict)
		}
		return Item{}, fmt.Errorf("archive item: %w", err)
	}

	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "item",
		EntityID:      item.ID,
		Operation:     "upsert",
		EntityVersion: item.Version,
		Payload:       s.itemToPayload(item),
	})
	if err != nil {
		return item, fmt.Errorf("write journal: %w", err)
	}

	return item, nil
}

// Unarchive removes the archive flag from an item. It follows the same rule as Archive:
// the guard is the version, and an accepted call bumps and journals even if the item was
// already unarchived.
func (s *Service) Unarchive(ctx context.Context, exec database.Executor, id, userID uuid.UUID, version int64) (Item, error) {
	if version < 1 {
		return Item{}, ValidationError("version is required and must be greater than or equal to 1")
	}

	existing, err := s.repo.GetByID(ctx, exec, id, userID)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Item{}, fmt.Errorf("item %s: %w", id, ErrItemNotFound)
		}
		return Item{}, fmt.Errorf("get item: %w", err)
	}

	if version != existing.Version {
		return Item{}, fmt.Errorf("version %d, current version %d: %w", version, existing.Version, ErrVersionConflict)
	}

	item, err := s.repo.Unarchive(ctx, exec, id, userID, version)
	if err != nil {
		if errors.Is(err, sqlc.ErrNotFound) {
			return Item{}, fmt.Errorf("item %s changed while unarchiving: %w", id, ErrVersionConflict)
		}
		return Item{}, fmt.Errorf("unarchive item: %w", err)
	}

	err = s.journal.WriteRecord(ctx, exec, changejournal.Change{
		UserID:        userID,
		Entity:        "item",
		EntityID:      item.ID,
		Operation:     "upsert",
		EntityVersion: item.Version,
		Payload:       s.itemToPayload(item),
	})
	if err != nil {
		return item, fmt.Errorf("write journal: %w", err)
	}

	return item, nil
}

// List returns items matching the options.
func (s *Service) List(ctx context.Context, exec database.Executor, opts ListOptions) ([]Item, error) {
	return s.repo.List(ctx, exec, opts)
}

// CountItems returns the count of items matching the options.
func (s *Service) CountItems(ctx context.Context, exec database.Executor, opts ListOptions) (int64, error) {
	return s.repo.CountItems(ctx, exec, opts)
}

// ListStorageLocationSuggestions returns distinct storage locations matching the query.
func (s *Service) ListStorageLocationSuggestions(ctx context.Context, exec database.Executor, userID uuid.UUID, query string, limit int32) ([]string, error) {
	return s.repo.ListStorageLocationSuggestions(ctx, exec, userID, query, limit)
}

// validateCreateInput validates the input for creating an item. The rules mirror
// the CHECK constraints on the items table so that a rejected write answers 422
// with a message that names the field, instead of a database-level 500.
func (s *Service) validateCreateInput(input ItemInput) *AppError {
	if err := validateItemName(input.Name); err != nil {
		return err
	}
	if err := validatePurchaseYear(input.PurchaseYear); err != nil {
		return err
	}
	if err := validatePricePair(input.PurchasePrice, input.PriceCurrency); err != nil {
		return err
	}
	if err := validateRatings(input.ConditionRating, input.PreferenceRating); err != nil {
		return err
	}
	switch input.Status {
	case "in_use", "stored", "needs_repair":
	default:
		return ValidationError("invalid status: must be in_use, stored, or needs_repair")
	}
	if input.Season != nil {
		switch *input.Season {
		case "winter", "spring", "summer", "autumn", "demi_season", "all_season":
		default:
			return ValidationError("invalid season: must be winter, spring, summer, autumn, demi_season or all_season")
		}
	}
	return nil
}

// validatePartialInput validates the fields present in a patch. A nil field means
// "keep the stored value", so it is not validated again; the stored value already
// satisfied the constraints when it was written.
func (s *Service) validatePartialInput(existing Item, patch ItemPatch) *AppError {
	if patch.Name != nil {
		if err := validateItemName(*patch.Name); err != nil {
			return err
		}
	}
	if err := validatePurchaseYear(patch.PurchaseYear); err != nil {
		return err
	}
	// The price/currency pair constraint looks at the row after the update, so the
	// effective value of a field the patch does not mention is the stored one.
	price := patch.PurchasePrice
	if price == nil {
		price = existing.PurchasePrice
	}
	currency := patch.PriceCurrency
	if currency == nil {
		currency = existing.PriceCurrency
	}
	if err := validatePricePair(price, currency); err != nil {
		return err
	}
	if err := validateRatings(patch.ConditionRating, patch.PreferenceRating); err != nil {
		return err
	}
	if patch.Status != nil {
		switch *patch.Status {
		case "in_use", "stored", "needs_repair":
		default:
			return ValidationError("invalid status: must be in_use, stored, or needs_repair")
		}
	}
	if patch.Season != nil {
		// An empty season was already normalized away by the caller: NULL is the only
		// way to express "no season", and this update path cannot write NULL, so an
		// empty string cannot be honored here.
		switch *patch.Season {
		case "winter", "spring", "summer", "autumn", "demi_season", "all_season":
		default:
			return ValidationError("invalid season: must be winter, spring, summer, autumn, demi_season or all_season")
		}
	}
	return nil
}

// validateItemName mirrors items_name_valid: char_length(btrim(name)) BETWEEN 1
// AND 200. char_length counts characters, so the check runs on decoded runes;
// len(string) would reject a 200-character name written in Cyrillic.
func validateItemName(name string) *AppError {
	n := utf8.RuneCountInString(strings.TrimSpace(name))
	if n < minItemNameChars || n > maxItemNameChars {
		return ValidationError(fmt.Sprintf("name must be between %d and %d characters", minItemNameChars, maxItemNameChars))
	}
	return nil
}

// validatePurchaseYear mirrors items_purchase_year_valid.
func validatePurchaseYear(year *int16) *AppError {
	if year == nil {
		return nil
	}
	if *year < minPurchaseYear || *year > maxPurchaseYear {
		return ValidationError(fmt.Sprintf("purchase_year must be between %d and %d", minPurchaseYear, maxPurchaseYear))
	}
	return nil
}

// validatePricePair mirrors items_price_nonnegative, items_price_currency_pair
// and items_currency_format.
func validatePricePair(price *int64, currency *string) *AppError {
	if (price != nil) != (currency != nil) {
		return ValidationError("purchase_price and price_currency must be provided together")
	}
	if price != nil && *price < 0 {
		return ValidationError("purchase_price must be zero or greater")
	}
	if currency != nil && !validCurrencyCode(*currency) {
		return ValidationError("price_currency must be three uppercase letters, for example USD")
	}
	return nil
}

// validCurrencyCode matches the items_currency_format pattern ^[A-Z]{3}$.
func validCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := 0; i < len(code); i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}

// validateRatings mirrors items_condition_rating_valid and
// items_preference_rating_valid.
func validateRatings(condition, preference *int16) *AppError {
	if condition != nil && (*condition < 1 || *condition > 5) {
		return ValidationError("condition_rating must be between 1 and 5")
	}
	if preference != nil && (*preference < 1 || *preference > 5) {
		return ValidationError("preference_rating must be between 1 and 5")
	}
	return nil
}

// itemToPayload converts an item to a journal payload map.
func (s *Service) itemToPayload(item Item) map[string]any {
	return map[string]any{
		"name":              item.Name,
		"category_id":       item.CategoryID,
		"brand":             item.Brand,
		"description":       item.Description,
		"purchase_year":     item.PurchaseYear,
		"purchase_price":    item.PurchasePrice,
		"price_currency":    item.PriceCurrency,
		"purchase_place":    item.PurchasePlace,
		"condition_rating":  item.ConditionRating,
		"preference_rating": item.PreferenceRating,
		"last_worn_on":      item.LastWornOn,
		"storage_location":  item.StorageLocation,
		"season":            item.Season,
		"color":             item.Color,
		"size":              item.Size,
		"status":            item.Status,
	}
}

// normalizeStorageLocation trims whitespace and collapses multiple spaces.
func normalizeStorageLocation(s string) string {
	trimmed := strings.TrimSpace(s)
	var result []rune
	prevSpace := false
	for _, r := range trimmed {
		if r == ' ' {
			if !prevSpace {
				result = append(result, r)
			}
			prevSpace = true
		} else {
			prevSpace = false
			result = append(result, r)
		}
	}
	return string(result)
}
