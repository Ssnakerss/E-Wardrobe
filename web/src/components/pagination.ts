/**
 * Pagination component — "Load more" button with loading state.
 */

import { element, on } from '../dom/element.js';

export interface PaginationOptions {
  hasMore: boolean;
  isLoading: boolean;
  onLoadMore: () => void;
}

export interface PaginationElement extends HTMLElement {
  destroy: () => void;
}

export function createPagination(opts: PaginationOptions): PaginationElement {
  const btn = element({
    tag: 'button',
    attrs: {
      type: 'button',
      className: 'btn btn--sm',
      disabled: opts.isLoading,
      'data-action': 'load-more',
    },
    children: [opts.isLoading ? 'Loading...' : 'Load more'],
  }) as HTMLElement & { destroy?: () => void };

  const container = element({
    tag: 'div',
    className: 'pagination',
    attrs: { role: 'navigation', 'aria-label': 'Pagination' },
    children: [btn],
  }) as HTMLElement & { destroy?: () => void };

  // Use on() for proper cleanup
  on(container, 'click', (e: Event) => {
    const target = e.target as HTMLElement;
    if (target.getAttribute('data-action') === 'load-more' && !opts.isLoading) {
      opts.onLoadMore();
    }
  });

  container.destroy = () => {
    container.remove();
  };

  return container as PaginationElement;
}
