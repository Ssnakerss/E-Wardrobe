package categories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Ssnakerss/E-Wardrobe/internal/changejournal"
	"github.com/Ssnakerss/E-Wardrobe/internal/platform/database"
	"github.com/google/uuid"
)

// maxCategoryNameLen mirrors the categories_name_valid CHECK, which bounds
// btrim(name) between 1 and 200 characters.
const maxCategoryNameLen = 200

// The category appliers used to write through the repository directly, so a synced
// change skipped the journal entirely: the category existed on the server but no
// device, including the one that sent the mutation, would ever pull it back. They
// now call the service, which owns the row and its journal record, applies the
// version guard, and keeps the tree rules (no cycles, no deleting a category that
// is still in use) in one place.
//
// Each applier returns the version the category ended on, which is the number the
// push response reports and the client anchors its next mutation on.
//
// Input rules that the database also enforces are checked here rather than in the
// httpapi layer, because for a synced mutation this is the entry point. The
// messages carry the words the sync error mapping looks for, so a bad payload is
// reported as a validation error instead of a server fault.

// ApplyCreate applies a create mutation from the sync protocol.
func (s *Service) ApplyCreate(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change) (int64, error) {
	payload := mutation.Payload
	if payload == nil {
		return 0, fmt.Errorf("category create for %s: payload is required", mutation.EntityID)
	}

	name, ok := changejournal.PayloadString(payload, "name")
	if !ok {
		return 0, fmt.Errorf("category create: name is required")
	}
	name, err := validateCategoryName(name)
	if err != nil {
		return 0, err
	}

	parentID, err := categoryParentID(payload)
	if err != nil {
		return 0, err
	}

	sortOrder, _ := changejournal.PayloadInt32(payload, "sort_order")
	if sortOrder < 0 {
		return 0, fmt.Errorf("category create: sort_order must not be negative")
	}

	// The id of an offline category is the one the client generated.
	entityID, ok := changejournal.PayloadUUID(payload, "entity_id")
	if !ok {
		entityID = mutation.EntityID
	}
	if entityID == uuid.Nil {
		return 0, fmt.Errorf("category create: entity_id is required")
	}

	input := CategoryInput{
		ID:        &entityID,
		ParentID:  parentID,
		Name:      name,
		SortOrder: sortOrder,
	}

	created, err := s.Create(ctx, tx, userID, input)
	if err != nil {
		return 0, fmt.Errorf("apply create: %w", err)
	}

	return created.Version, nil
}

// ApplyUpdate applies an update mutation from the sync protocol.
func (s *Service) ApplyUpdate(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change) (int64, error) {
	payload := mutation.Payload
	if payload == nil {
		return 0, fmt.Errorf("category update for %s: payload is required", mutation.EntityID)
	}

	entityID, ok := changejournal.PayloadUUID(payload, "entity_id")
	if !ok {
		entityID = mutation.EntityID
	}
	if entityID == uuid.Nil {
		return 0, fmt.Errorf("category update: entity_id is required")
	}

	patch := CategoryPatch{
		ID:          entityID,
		UserID:      userID,
		BaseVersion: changejournal.BaseVersion(payload, mutation.EntityVersion),
	}

	if _, present := payload["name"]; present {
		value, ok := changejournal.PayloadString(payload, "name")
		if !ok {
			return 0, fmt.Errorf("category update: name must be a string")
		}
		name, err := validateCategoryName(value)
		if err != nil {
			return 0, err
		}
		patch.Name = &name
	}

	parentID, err := categoryParentID(payload)
	if err != nil {
		return 0, err
	}
	if parentID != nil {
		patch.ParentID = parentID
	}

	if sortOrder, ok := changejournal.PayloadInt32(payload, "sort_order"); ok {
		if sortOrder < 0 {
			return 0, fmt.Errorf("category update: sort_order must not be negative")
		}
		patch.SortOrder = &sortOrder
	}

	updated, err := s.Update(ctx, tx, userID, patch)
	if err != nil {
		return 0, fmt.Errorf("apply update: %w", err)
	}

	return updated.Version, nil
}

// ApplyDelete applies a delete mutation from the sync protocol.
//
// The version comes from base_version. The old code read the row and deleted with
// whatever version it found, which silently overwrote a concurrent change.
func (s *Service) ApplyDelete(ctx context.Context, tx database.Tx, userID uuid.UUID, mutation changejournal.Change) (int64, error) {
	version := changejournal.BaseVersion(mutation.Payload, mutation.EntityVersion)

	if err := s.SoftDelete(ctx, tx, mutation.EntityID, userID, version); err != nil {
		if errors.Is(err, ErrCategoryInUse) {
			// Deleting a category that still holds items or children is an expected
			// outcome, not a server fault. The wording carries the words the sync
			// error mapping matches on; the honest fix is to map these sentinels with
			// errors.Is in the transport layer instead.
			return 0, fmt.Errorf("category is still in use: items or subcategories must be moved first: %w", err)
		}
		return 0, fmt.Errorf("apply delete: %w", err)
	}

	// The guard matched the stored version and the soft delete bumped it by one.
	return version + 1, nil
}

// validateCategoryName trims the name and checks it against the same bounds the
// categories_name_valid CHECK enforces, so a payload that would be rejected by the
// database is reported as a validation error first.
func validateCategoryName(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("category name is required")
	}
	if utf8.RuneCountInString(trimmed) > maxCategoryNameLen {
		return "", fmt.Errorf("category name must be at most %d characters", maxCategoryNameLen)
	}
	return trimmed, nil
}

// categoryParentID reads parent_id from a mutation payload.
//
// A null parent_id means a root category and is reported as no parent rather than
// as a change: CategoryPatch cannot tell "leave parent_id alone" apart from "set
// parent_id to null", and that distinction needs the null semantics planned as a
// separate change.
func categoryParentID(payload map[string]any) (*uuid.UUID, error) {
	if payload == nil {
		return nil, nil
	}

	raw, present := payload["parent_id"]
	if !present || raw == nil {
		return nil, nil
	}

	parentID, ok := changejournal.PayloadUUID(payload, "parent_id")
	if !ok || parentID == uuid.Nil {
		return nil, fmt.Errorf("category parent_id is invalid")
	}

	return &parentID, nil
}
