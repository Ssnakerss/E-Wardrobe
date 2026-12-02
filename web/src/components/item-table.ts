/**
 * Item table component — renders items in a table view.
 */

import { element } from '../dom/element.js';
import type { Item } from '../api/items.js';
import { formatPrice } from '../domain/money.js';

interface ItemTableOptions {
  items: Item[];
  categories: { id: string; name: string }[];
  onEdit: (itemId: string) => void;
  onDelete: (itemId: string) => void;
  onRowClick: (itemId: string) => void;
}

export function createItemTable(opts: ItemTableOptions): HTMLElement {
  const { items, categories, onEdit, onDelete, onRowClick } = opts;

  const table = element({
    tag: 'table',
    className: 'items-table',
    attrs: { role: 'grid', 'aria-label': 'Items list' },
    children: [
      element({
        tag: 'thead',
        children: [
          element({
            tag: 'tr',
            children: [
              element({
                tag: 'th',
                attrs: { scope: 'col', 'aria-column': 'Name' },
                children: ['Name'],
              }),
              element({
                tag: 'th',
                attrs: { scope: 'col', 'aria-column': 'Category' },
                children: ['Category'],
              }),
              element({
                tag: 'th',
                attrs: { scope: 'col', 'aria-column': 'Brand' },
                children: ['Brand'],
              }),
              element({
                tag: 'th',
                attrs: { scope: 'col', 'aria-column': 'Price' },
                children: ['Price'],
              }),
              element({
                tag: 'th',
                attrs: { scope: 'col', 'aria-column': 'Status' },
                children: ['Status'],
              }),
              element({
                tag: 'th',
                attrs: { scope: 'col', 'aria-column': 'Actions' },
                children: ['Actions'],
              }),
            ],
          }),
        ],
      }),
      element({
        tag: 'tbody',
        children:
          items.length > 0
            ? items.map((item) => createTableRow(item, categories, onEdit, onDelete, onRowClick))
            : [
                element({
                  tag: 'tr',
                  children: [
                    element({ tag: 'td', attrs: { colspan: '6' }, children: ['No items'] }),
                  ],
                }),
              ],
      }),
    ],
  });

  return table;
}

function createTableRow(
  item: Item,
  categories: { id: string; name: string }[],
  onEdit: (itemId: string) => void,
  onDelete: (itemId: string) => void,
  onRowClick: (itemId: string) => void,
): HTMLElement {
  const category = categories.find((c) => c.id === item.category_id);

  const row = element({
    tag: 'tr',
    attrs: { 'data-item-id': item.id, role: 'row', tabindex: '0' },
    children: [
      element({ tag: 'td', children: [item.name] }),
      element({ tag: 'td', children: [category?.name || '—'] }),
      element({ tag: 'td', children: [item.brand || '—'] }),
      element({ tag: 'td', children: [formatPrice(item.purchase_price, item.price_currency)] }),
      element({ tag: 'td', children: [item.status] }),
      element({
        tag: 'td',
        children: [
          element({
            tag: 'button',
            attrs: {
              type: 'button',
              className: 'btn btn--icon',
              'data-action': 'edit',
              'data-item-id': item.id,
            },
            children: ['Edit'],
          }),
          element({
            tag: 'button',
            attrs: {
              type: 'button',
              className: 'btn btn--icon btn--icon--danger',
              'data-action': 'delete',
              'data-item-id': item.id,
            },
            children: ['Delete'],
          }),
        ],
      }),
    ],
  });

  // Row click navigates to item details
  row.addEventListener('click', (e: Event) => {
    const target = e.target as HTMLElement;
    if (target.closest('[data-action="edit"]') || target.closest('[data-action="delete"]')) {
      return; // Let button handlers deal with it
    }
    onRowClick(item.id);
  });

  // Keyboard accessibility
  row.addEventListener('keydown', (e: KeyboardEvent) => {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onRowClick(item.id);
    }
  });

  // Edit button
  const editBtn = row.querySelector('[data-action="edit"]');
  if (editBtn) {
    editBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      onEdit(item.id);
    });
  }

  // Delete button
  const deleteBtn = row.querySelector('[data-action="delete"]');
  if (deleteBtn) {
    deleteBtn.addEventListener('click', (e) => {
      e.stopPropagation();
      onDelete(item.id);
    });
  }

  return row;
}
