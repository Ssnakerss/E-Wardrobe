/**
 * Prompt dialog — asks user to enter text.
 */

import { element, on } from '../dom/element.js';
import { saveFocus, restoreFocus } from '../dom/focus.js';

interface PromptDialogOptions {
  title: string;
  message?: string;
  defaultValue?: string;
  confirmLabel?: string;
  cancelLabel?: string;
}

export function createPromptDialog(opts: PromptDialogOptions): Promise<string | null> {
  return new Promise((resolve) => {
    saveFocus();

    const overlay = element({
      tag: 'div',
      className: 'dialog-overlay',
      attrs: {
        'aria-modal': 'true',
        role: 'dialog',
        'aria-label': opts.title,
      },
    });

    const dialog = element({
      tag: 'dialog',
      className: 'dialog',
      children: [
        element({
          tag: 'h2',
          className: 'dialog__title',
          children: [opts.title],
        }),
        opts.message
          ? element({
              tag: 'p',
              className: 'dialog__message',
              children: [opts.message],
            })
          : null,
        element({
          tag: 'div',
          className: 'dialog__message form-group',
          children: [
            element({
              tag: 'input',
              attrs: {
                type: 'text',
                id: 'prompt-input',
                value: opts.defaultValue ?? '',
              },
            }),
          ],
        }),
        element({
          tag: 'div',
          className: 'dialog__actions',
          children: [
            element({
              tag: 'button',
              className: 'btn',
              attrs: { type: 'button', 'data-action': 'cancel' },
              children: [opts.cancelLabel ?? 'Cancel'],
            }),
            element({
              tag: 'button',
              className: 'btn btn--primary',
              attrs: { type: 'button', 'data-action': 'confirm' },
              children: [opts.confirmLabel ?? 'OK'],
            }),
          ],
        }),
      ].filter(Boolean),
    }) as HTMLDialogElement;

    overlay.appendChild(dialog);
    document.body.appendChild(overlay);

    dialog.showModal();

    const input = dialog.querySelector<HTMLInputElement>('#prompt-input');
    input?.focus();

    const cleanup = () => {
      document.body.removeChild(overlay);
      restoreFocus();
    };

    const resolveWith = (value: string | null) => {
      cleanup();
      resolve(value);
    };

    on(dialog, 'click', (e: Event) => {
      const target = e.target as HTMLElement;
      const action = target.getAttribute('data-action');
      if (action === 'confirm') {
        resolveWith(input?.value.trim() || null);
      } else if (action === 'cancel') {
        resolveWith(null);
      }
    });

    on(overlay, 'click', (e: Event) => {
      if ((e.target as HTMLElement) === overlay) {
        resolveWith(null);
      }
    });
  });
}
