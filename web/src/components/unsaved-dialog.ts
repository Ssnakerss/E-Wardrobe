/**
 * Unsaved changes dialog — confirms navigation away with unsaved form data.
 */

import { element, on } from '../dom/element.js';
import { saveFocus, restoreFocus } from '../dom/focus.js';

interface UnsavedDialogOptions {
  onConfirm: () => void;
  onCancel: () => void;
}

export function createUnsavedDialog(opts: UnsavedDialogOptions): Promise<boolean> {
  return new Promise((resolve) => {
    saveFocus();

    const overlay = element({
      tag: 'div',
      className: 'dialog-overlay',
      attrs: {
        'aria-modal': 'true',
        role: 'dialog',
        'aria-label': 'Unsaved changes',
      },
    });

    const dialog = element({
      tag: 'dialog',
      className: 'dialog dialog--unsaved',
      children: [
        element({
          tag: 'h2',
          className: 'dialog__title',
          children: ['Unsaved changes'],
        }),
        element({
          tag: 'p',
          className: 'dialog__message',
          children: ['You have unsaved changes. Leave anyway?'],
        }),
        element({
          tag: 'div',
          className: 'dialog__actions',
          children: [
            element({
              tag: 'button',
              className: 'btn',
              attrs: { type: 'button', 'data-action': 'cancel' },
              children: ['Cancel'],
            }),
            element({
              tag: 'button',
              className: 'btn btn--danger',
              attrs: { type: 'button', 'data-action': 'confirm' },
              children: ['Leave'],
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

      if (action === 'confirm') {
        document.body.removeChild(overlay);
        restoreFocus();
        opts.onConfirm();
        resolve(true);
      } else if (action === 'cancel') {
        document.body.removeChild(overlay);
        restoreFocus();
        opts.onCancel();
        resolve(false);
      }
    };

    on(overlay, 'click', (e: Event) => {
      if ((e.target as HTMLElement) === overlay) {
        document.body.removeChild(overlay);
        restoreFocus();
        opts.onCancel();
        resolve(false);
      }
    });

    on(dialog, 'click', handler);
  });
}
