/**
 * Version conflict dialog — shows when a 409 conflict occurs.
 * Displays side-by-side comparison of server vs draft values.
 */

import { element, on } from '../dom/element.js';
import { saveFocus, restoreFocus } from '../dom/focus.js';
import type { Item, ItemFields } from '../api/items.js';

interface ConflictDialogOptions {
  original: Item;
  draft: Partial<ItemFields>;
  onUseServer: () => void;
  onKeepDraft: () => void;
  onManual: () => void;
}

/** Field labels for display */
const FIELD_LABELS: Record<string, string> = {
  category_id: 'Category',
  name: 'Name',
  brand: 'Brand',
  description: 'Description',
  purchase_year: 'Purchase Year',
  purchase_price: 'Price',
  price_currency: 'Currency',
  purchase_place: 'Purchase Place',
  condition_rating: 'Condition',
  preference_rating: 'Preference',
  last_worn_on: 'Last Worn',
  storage_location: 'Storage Location',
  season: 'Season',
  color: 'Color',
  size: 'Size',
  status: 'Status',
};

export function createConflictDialog(opts: ConflictDialogOptions): void {
  saveFocus();

  const overlay = element({
    tag: 'div',
    attrs: {
      className: 'dialog-overlay',
      'aria-modal': 'true',
      role: 'dialog',
      'aria-label': 'Version conflict',
    },
  });

  // Find changed fields
  const changedFields = Object.entries(opts.draft).filter(([key]) => {
    if (!(key in FIELD_LABELS)) return false;
    const originalValue = (opts.original as unknown as Record<string, unknown>)[key];
    const draftValue = opts.draft[key as keyof ItemFields];
    return originalValue !== draftValue;
  });

  // Build side-by-side comparison for changed fields
  const changesList = element({
    tag: 'div',
    className: 'conflict-dialog__changes',
  });

  if (changedFields.length === 0) {
    changesList.appendChild(
      element({
        tag: 'p',
        className: 'dialog__message',
        children: ['No changes detected — the item may have been modified by another user.'],
      }),
    );
  } else {
    for (const [key, draftValue] of changedFields) {
      const label =
        FIELD_LABELS[key] || key.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase());
      const originalValue = (opts.original as unknown as Record<string, unknown>)[key];

      const row = element({
        tag: 'div',
        className: 'conflict-dialog__change',
        children: [
          element({ tag: 'strong', children: [label] }),
          element({
            tag: 'div',
            className: 'conflict-dialog__comparison',
            children: [
              element({
                tag: 'div',
                className: 'conflict-dialog__value conflict-dialog__value--original',
                children: [`Server: ${originalValue ?? '—'}`],
              }),
              element({
                tag: 'div',
                className: 'conflict-dialog__value conflict-dialog__value--draft',
                children: [`Draft: ${draftValue ?? '—'}`],
              }),
            ],
          }),
        ],
      });
      changesList.appendChild(row);
    }
  }

  const dialog = element({
    tag: 'dialog',
    className: 'dialog dialog--conflict',
    children: [
      element({
        tag: 'h2',
        className: 'dialog__title',
        children: ['Version conflict detected'],
      }),
      element({
        tag: 'p',
        className: 'dialog__message',
        children: ['This item was modified by another user while you were editing it.'],
      }),
      changesList,
      element({
        tag: 'div',
        className: 'dialog__actions dialog__actions--column',
        children: [
          element({
            tag: 'button',
            className: 'btn',
            attrs: { type: 'button', 'data-action': 'server' },
            children: ['🔄 Load server version (discard changes)'],
          }),
          element({
            tag: 'button',
            className: 'btn btn--primary',
            attrs: { type: 'button', 'data-action': 'draft' },
            children: ['💾 Keep my changes'],
          }),
          element({
            tag: 'button',
            className: 'btn',
            attrs: { type: 'button', 'data-action': 'manual' },
            children: ['📝 Review changes manually'],
          }),
        ],
      }),
    ],
  }) as HTMLDialogElement;

  overlay.appendChild(dialog);
  document.body.appendChild(overlay);

  dialog.showModal();

  const handler = (e: Event) => {
    const target = e.target as HTMLElement;
    const action = target.getAttribute('data-action');

    if (action === 'server') {
      document.body.removeChild(overlay);
      restoreFocus();
      opts.onUseServer();
    } else if (action === 'draft') {
      document.body.removeChild(overlay);
      restoreFocus();
      opts.onKeepDraft();
    } else if (action === 'manual') {
      document.body.removeChild(overlay);
      restoreFocus();
      opts.onManual();
    }
  };

  on(overlay, 'click', (e: Event) => {
    if ((e.target as HTMLElement) === overlay) {
      document.body.removeChild(overlay);
      restoreFocus();
    }
  });

  on(dialog, 'click', handler);
}
