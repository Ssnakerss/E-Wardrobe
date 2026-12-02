/**
 * Unit tests for pagination component.
 */

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { createPagination } from '../components/pagination.js';

describe('createPagination', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
  });

  it('creates navigation element with ARIA attributes', () => {
    const pagination = createPagination({
      hasMore: true,
      isLoading: false,
      onLoadMore: vi.fn(),
    });

    expect(pagination.getAttribute('role')).toBe('navigation');
    expect(pagination.getAttribute('aria-label')).toBe('Pagination');
    expect(pagination.className).toBe('pagination');
  });

  it('shows "Load more" button when not loading', () => {
    const pagination = createPagination({
      hasMore: true,
      isLoading: false,
      onLoadMore: vi.fn(),
    });

    const btn = pagination.querySelector('button');
    expect(btn).not.toBeNull();
    expect(btn?.textContent).toBe('Load more');
    expect(btn?.hasAttribute('disabled')).toBe(false);
  });

  it('shows "Loading..." and disabled button when loading', () => {
    const pagination = createPagination({
      hasMore: true,
      isLoading: true,
      onLoadMore: vi.fn(),
    });

    const btn = pagination.querySelector('button');
    expect(btn).not.toBeNull();
    expect(btn?.textContent).toBe('Loading...');
    expect(btn?.hasAttribute('disabled')).toBe(true);
  });

  it('calls onLoadMore when button is clicked', () => {
    const onLoadMore = vi.fn();
    const pagination = createPagination({
      hasMore: true,
      isLoading: false,
      onLoadMore,
    });

    const btn = pagination.querySelector('button');
    btn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    expect(onLoadMore).toHaveBeenCalledTimes(1);
  });

  it('does not call onLoadMore when loading', () => {
    const onLoadMore = vi.fn();
    const pagination = createPagination({
      hasMore: true,
      isLoading: true,
      onLoadMore,
    });

    const btn = pagination.querySelector('button');
    btn?.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    expect(onLoadMore).not.toHaveBeenCalled();
  });

  it('does not call onLoadMore on non-button clicks', () => {
    const onLoadMore = vi.fn();
    const pagination = createPagination({
      hasMore: true,
      isLoading: false,
      onLoadMore,
    });

    pagination.dispatchEvent(new MouseEvent('click', { bubbles: true }));

    expect(onLoadMore).not.toHaveBeenCalled();
  });
});
