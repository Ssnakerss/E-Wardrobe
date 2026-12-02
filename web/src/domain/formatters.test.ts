/**
 * Unit tests for formatters.
 */

import { describe, it, expect } from 'vitest';
import { formatCategoryPath, formatStorageLocation, formatRating } from '../domain/formatters.js';
import type { CategoryNode } from '../domain/category-tree.js';

describe('formatCategoryPath', () => {
  const tree: CategoryNode[] = [
    {
      id: 'root-1',
      name: 'Clothes',
      parent_id: null,
      sort_order: 0,
      version: 1,
      archived_at: null,
      created_at: '2024-01-01T00:00:00Z',
      updated_at: '2024-01-01T00:00:00Z',
      children: [
        {
          id: 'cat-2',
          name: 'Winter',
          parent_id: 'root-1',
          sort_order: 0,
          version: 1,
          archived_at: null,
          created_at: '2024-01-01T00:00:00Z',
          updated_at: '2024-01-01T00:00:00Z',
          children: [
            {
              id: 'cat-3',
              name: 'Jackets',
              parent_id: 'cat-2',
              sort_order: 0,
              version: 1,
              archived_at: null,
              created_at: '2024-01-01T00:00:00Z',
              updated_at: '2024-01-01T00:00:00Z',
              children: [],
            },
          ],
        },
      ],
    },
  ];

  it('returns full path for nested category', () => {
    const result = formatCategoryPath(tree, 'cat-3');
    expect(result).toBe('Clothes > Winter > Jackets');
  });

  it('returns single name for root category', () => {
    const result = formatCategoryPath(tree, 'root-1');
    expect(result).toBe('Clothes');
  });

  it('returns dash for unknown category', () => {
    const result = formatCategoryPath(tree, 'unknown-id');
    expect(result).toBe('—');
  });

  it('returns empty string for empty tree', () => {
    const result = formatCategoryPath([], 'any-id');
    expect(result).toBe('—');
  });
});

describe('formatStorageLocation', () => {
  it('capitalizes first letter', () => {
    expect(formatStorageLocation('bedroom')).toBe('Bedroom');
  });

  it('handles already capitalized', () => {
    expect(formatStorageLocation('Closet')).toBe('Closet');
  });

  it('returns dash for null', () => {
    expect(formatStorageLocation(null)).toBe('—');
  });

  it('returns dash for empty string', () => {
    expect(formatStorageLocation('')).toBe('—');
  });
});

describe('formatRating', () => {
  it('formats valid rating', () => {
    expect(formatRating(3)).toBe('3/5');
  });

  it('formats edge ratings', () => {
    expect(formatRating(1)).toBe('1/5');
    expect(formatRating(5)).toBe('5/5');
  });

  it('returns raw number for out-of-range', () => {
    expect(formatRating(6)).toBe('6');
    expect(formatRating(-1)).toBe('-1');
  });

  it('returns dash for null', () => {
    expect(formatRating(null)).toBe('—');
  });

  it('returns dash for undefined', () => {
    expect(formatRating(undefined)).toBe('—');
  });
});
