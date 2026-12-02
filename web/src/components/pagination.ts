/**
 * Pagination component — "Load more" button with loading state.
 */

import { element } from '../dom/element.js';

export interface PaginationOptions {
  hasMore: boolean;
  isLoading: boolean;
  onLoadMore: () => void;
}

export function createPagination(opts: PaginationOptions): HTMLElement {
  const btn = element({
    tag: 'button',
    attrs: {
      type: 'button',
      className: 'btn btn--sm',
      disabled: opts.isLoading,
      'data-action': 'load-more',
    },
    children: [opts.isLoading ? 'Loading...' : 'Load more'],
  });

  const container = element({
    tag: 'div',
    className: 'pagination',
    attrs: { role: 'navigation', 'aria-label': 'Pagination' },
    children: [btn],
  });

  container.addEventListener('click', (e: Event) => {
    const target = e.target as HTMLElement;
    if (target.getAttribute('data-action') === 'load-more' && !opts.isLoading) {
      opts.onLoadMore();
    }
  });

  return container;
}
