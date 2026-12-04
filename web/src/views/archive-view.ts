/**
 * Archive view — lists archived items with cards, edit and delete actions.
 */

import { element, on } from '../dom/element.js';
import type { View } from '../app/lifecycle.js';
import { navigate } from '../app/router.js';
import { fetchItems, deleteItem, type Item, type ItemsQueryParams } from '../api/items.js';
import { createItemCard } from '../components/item-card.js';
import { createLoadingState } from '../components/loading-state.js';
import { createEmptyState } from '../components/empty-state.js';
import { createErrorState } from '../components/error-state.js';
import { createSkeletonCard } from '../components/skeleton-card.js';
import { createConfirmDialog } from '../components/confirm-dialog.js';
import { createToast } from '../components/toast.js';

export class ArchiveView implements View {
  private container: HTMLElement | null = null;
  private cleanup: (() => void)[] = [];
  private abortController: AbortController | null = null;
  private items: Item[] = [];
  private isLoading = false;
  private lastError: Error | null = null;

  async mount(container: HTMLElement): Promise<void> {
    this.container = container;
    document.title = 'Archive — E-Wardrobe';
    await this.loadItems();
  }

  destroy(): void {
    for (const fn of this.cleanup) {
      fn();
    }
    this.cleanup = [];
    if (this.abortController) {
      this.abortController.abort();
    }
    this.container = null;
  }

  private async loadItems(): Promise<void> {
    if (this.isLoading) return;
    this.isLoading = true;

    if (this.abortController) {
      this.abortController.abort();
    }
    this.abortController = new AbortController();

    this.render();

    try {
      const params: ItemsQueryParams = { archived: true, sort: 'updated_desc', limit: 50 };
      const data = await fetchItems(params);
      this.items = data.items;
      this.lastError = null;
    } catch (error: unknown) {
      if (error instanceof DOMException && error.name === 'AbortError') return;
      if (error != null && typeof error === 'object' && 'message' in error && 'kind' in error) {
        this.lastError = new Error(String((error as Record<string, unknown>).message));
      } else if (error instanceof Error) {
        this.lastError = error;
      } else {
        this.lastError = new Error(String(error));
      }
    } finally {
      this.isLoading = false;
    }

    if (this.abortController?.signal.aborted) return;
    this.render();
  }

  private render(): void {
    const container = this.container;
    if (!container) return;

    container.innerHTML = '';

    container.appendChild(
      element({
        tag: 'div',
        className: 'view-header',
        children: [
          element({
            tag: 'h1',
            attrs: { class: 'view-title' },
            children: ['Archive'],
          }),
          element({
            tag: 'button',
            className: 'btn btn--primary',
            attrs: { type: 'button', 'data-action': 'back' },
            children: ['Back to items'],
          }),
        ],
      }),
    );

    const mainContent = element({ tag: 'div', className: 'items-list' });

    if (this.isLoading && this.items.length === 0) {
      mainContent.appendChild(createSkeletonCard({ count: 6 }));
    } else if (this.isLoading) {
      mainContent.appendChild(createLoadingState('Loading archived items...'));
    } else if (this.lastError) {
      mainContent.appendChild(
        createErrorState({
          title: 'Error',
          message: this.lastError.message || 'Failed to load archived items',
          retryLabel: 'Retry',
          onRetry: () => void this.loadItems(),
        }),
      );
    } else if (this.items.length === 0) {
      mainContent.appendChild(
        createEmptyState({
          title: 'No archived items',
          description: 'Archive items from the items list to see them here.',
          actionLabel: 'Back to items',
          onAction: () => navigate('/items'),
        }),
      );
    } else {
      for (const item of this.items) {
        mainContent.appendChild(
          createItemCard({
            item,
            onEdit: (id) => navigate(`/items/${id}/edit`),
            onDelete: async () => {
              const confirmed = await createConfirmDialog({
                title: 'Delete item',
                message: 'Are you sure you want to delete this item? This action can be undone.',
                confirmLabel: 'Delete',
                cancelLabel: 'Cancel',
                confirmClass: 'btn--danger',
              });

              if (confirmed) {
                try {
                  await this.deleteItemById(item.id);
                  createToast({
                    type: 'success',
                    message: 'Item deleted',
                    undoAction: () => {
                      createToast({ type: 'info', message: 'Undo not yet implemented — item would be restored' });
                    },
                  });
                } catch {
                  createToast({ type: 'error', message: 'Failed to delete item' });
                }
              }
            },
            onItemClick: (id) => navigate(`/items/${id}`),
          }),
        );
      }
    }

    container.appendChild(mainContent);

    const backBtn = container.querySelector('[data-action="back"]');
    if (backBtn) {
      this.cleanup.push(on(backBtn, 'click', () => navigate('/items')));
    }
  }

  private async deleteItemById(itemId: string): Promise<void> {
    const item = this.items.find((i) => i.id === itemId);
    if (!item) return;

    try {
      await deleteItem(item.id, item.version);
      await this.loadItems();
    } catch {
      await this.loadItems();
    }
  }
}
