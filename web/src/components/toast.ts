/**
 * Toast notification system.
 */

import { element, on, removeElement } from '../dom/element.js';
import { showToast, dismissToast, subscribeUi } from '../api/ui-store.js';
import type { ToastMessage } from '../api/ui-store.js';

const TOAST_DURATION = 5000;

export function createToastRegion(): HTMLElement {
  const region = element({
    tag: 'div',
    className: 'toast-region',
    attrs: {
      'aria-live': 'polite',
      'aria-atomic': 'true',
    },
  });

  // Listen for toast store changes
  subscribeUi((uiState) => {
    if (uiState.toast) {
      const toast = renderToast(uiState.toast);
      region.appendChild(toast);
      const toastId = uiState.toast.id;
      setTimeout(() => {
        dismissToast(toastId);
        removeToast(toast);
      }, TOAST_DURATION);
    } else if (region.children.length > 0) {
      removeElement(region.firstChild as HTMLElement);
    }
  });

  return region;
}

/**
 * Create and display a toast notification.
 * Delegates rendering to the toast region via the UI store subscription.
 */
export function createToast(message: Omit<ToastMessage, 'id'>): void {
  showToast(message);
}

function renderToast(msg: ToastMessage): HTMLElement {
  const children: (Node | string)[] = [
    element({
      tag: 'span',
      className: 'toast__message',
      children: [msg.message],
    }),
  ];

  // Add undo button if undo action is available
  if (msg.undoAction) {
    children.push(
      element({
        tag: 'button',
        className: 'toast__undo',
        attrs: {
          type: 'button',
          'aria-label': 'Undo',
          'data-toast-undo': msg.id,
        },
        children: ['Undo'],
      }),
    );
  }

  // Always add dismiss button
  children.push(
    element({
      tag: 'button',
      className: 'toast__dismiss',
      attrs: {
        type: 'button',
        'aria-label': 'Dismiss',
        'data-toast-id': msg.id,
      },
      children: ['\u00d7'],
    }),
  );

  const toast = element({
    tag: 'div',
    attrs: {
      className: `toast toast--${msg.type}`,
      role: 'alert',
    },
    children,
  });

  const dismissBtn = toast.querySelector('[data-toast-id]');
  if (dismissBtn) {
    on(dismissBtn as HTMLElement, 'click', () => {
      dismissToast(msg.id);
      removeToast(toast);
    });
  }

  const undoBtn = toast.querySelector('[data-toast-undo]');
  if (undoBtn) {
    on(undoBtn as HTMLElement, 'click', () => {
      dismissToast(msg.id);
      removeToast(toast);
      // Execute undo after a tick to let toast dismiss animation start
      if (msg.undoAction) {
        setTimeout(msg.undoAction, 0);
      }
    });
  }

  return toast;
}

function removeToast(toast: HTMLElement): void {
  const classList = toast.classList;
  classList.add('toast--exiting');
  setTimeout(() => removeElement(toast), 200);
}
