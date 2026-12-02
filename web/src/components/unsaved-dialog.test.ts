/**
 * Unit tests for unsaved changes dialog.
 */

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { createUnsavedDialog } from '../components/unsaved-dialog.js';

describe('createUnsavedDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
  });

  it('creates dialog overlay and dialog element', () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    createUnsavedDialog({ onConfirm, onCancel });

    const overlay = document.querySelector('.dialog-overlay');
    expect(overlay).not.toBeNull();
    expect(overlay?.getAttribute('aria-modal')).toBe('true');
    expect(overlay?.getAttribute('role')).toBe('dialog');

    const dialog = document.querySelector('dialog');
    expect(dialog).not.toBeNull();
  });

  it('resolves true on confirm', async () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    const dialogPromise = createUnsavedDialog({ onConfirm, onCancel });
    await new Promise((r) => setTimeout(r, 0));

    const confirmBtn = document.querySelector('[data-action="confirm"]');
    expect(confirmBtn).not.toBeNull();
    confirmBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    const result = await dialogPromise;
    expect(result).toBe(true);
    expect(onConfirm).toHaveBeenCalled();
    expect(onCancel).not.toHaveBeenCalled();
  });

  it('resolves false on cancel', async () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    const dialogPromise = createUnsavedDialog({ onConfirm, onCancel });
    await new Promise((r) => setTimeout(r, 0));

    const cancelBtn = document.querySelector('[data-action="cancel"]');
    expect(cancelBtn).not.toBeNull();
    cancelBtn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    const result = await dialogPromise;
    expect(result).toBe(false);
    expect(onCancel).toHaveBeenCalled();
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it('resolves false on overlay click', async () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    const dialogPromise = createUnsavedDialog({ onConfirm, onCancel });
    await new Promise((r) => setTimeout(r, 0));

    const overlay = document.querySelector('.dialog-overlay');
    expect(overlay).not.toBeNull();
    overlay?.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    const result = await dialogPromise;
    expect(result).toBe(false);
    expect(onCancel).toHaveBeenCalled();
  });

  it('has correct dialog content', () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    createUnsavedDialog({ onConfirm, onCancel });

    const title = document.querySelector('.dialog__title');
    expect(title?.textContent).toBe('Unsaved changes');

    const message = document.querySelector('.dialog__message');
    expect(message?.textContent).toBe('You have unsaved changes. Leave anyway?');
  });

  it('has correct button classes', () => {
    const onConfirm = vi.fn();
    const onCancel = vi.fn();

    createUnsavedDialog({ onConfirm, onCancel });

    const buttons = document.querySelectorAll('button');
    expect(buttons.length).toBe(2);

    // Cancel button should have btn class
    const cancelBtn = buttons[0];
    expect(cancelBtn?.className).toBe('btn');

    // Confirm button should have btn btn--danger classes
    const confirmBtn = buttons[1];
    expect(confirmBtn?.className).toBe('btn btn--danger');
  });
});
