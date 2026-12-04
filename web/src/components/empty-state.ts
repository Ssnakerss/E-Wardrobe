/**
 * Empty state component — shown when there is no data to display.
 */

import { element } from '../dom/element.js';

export interface EmptyStateOptions {
  title: string;
  description?: string;
  actionLabel?: string;
  onAction?: () => void;
}

export function createEmptyState(opts: EmptyStateOptions): HTMLElement {
  const children: (Node | string)[] = [
    element({
      tag: 'h2',
      className: 'empty-state__title',
      children: [opts.title],
    }),
  ];

  if (opts.description) {
    children.push(
      element({
        tag: 'p',
        className: 'empty-state__description',
        children: [opts.description],
      }),
    );
  }

  if (opts.actionLabel && opts.onAction) {
    children.push(
      element({
        tag: 'button',
        className: 'btn btn--primary',
        attrs: {
          type: 'button',
        },
        children: [opts.actionLabel],
      }),
    );
  }

  return element({
    tag: 'div',
    className: 'empty-state',
    attrs: {
      role: 'status',
    },
    children,
  });
}
