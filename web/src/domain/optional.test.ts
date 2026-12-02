/**
 * Unit tests for optional helpers.
 */

import { describe, it, expect } from 'vitest';
import { isDefined, mapOptional, filterOptional } from '../domain/optional.js';

describe('isDefined', () => {
  it('returns true for non-null values', () => {
    expect(isDefined('hello')).toBe(true);
    expect(isDefined(0)).toBe(true);
    expect(isDefined(false)).toBe(true);
    expect(isDefined('')).toBe(true);
  });

  it('returns false for null', () => {
    expect(isDefined(null)).toBe(false);
  });

  it('returns false for undefined', () => {
    expect(isDefined(undefined)).toBe(false);
  });

  it('narrows type', () => {
    const val: string | null = 'test';
    if (isDefined(val)) {
      // Should compile — val is narrowed to string
      expect(typeof val).toBe('string');
    }
  });
});

describe('mapOptional', () => {
  it('maps defined value', () => {
    const result = mapOptional(5, (n) => n * 2);
    expect(result).toBe(10);
  });

  it('returns null for null input', () => {
    const result = mapOptional(null, (n: number) => n * 2);
    expect(result).toBeNull();
  });

  it('returns null for undefined input', () => {
    const result = mapOptional(undefined, (n: number) => n * 2);
    expect(result).toBeNull();
  });

  it('preserves string values', () => {
    const result = mapOptional('hello', (s) => s.toUpperCase());
    expect(result).toBe('HELLO');
  });
});

describe('filterOptional', () => {
  it('returns value when predicate passes', () => {
    const result = filterOptional(5, (n) => n > 3);
    expect(result).toBe(5);
  });

  it('returns null when predicate fails', () => {
    const result = filterOptional(2, (n) => n > 3);
    expect(result).toBeNull();
  });

  it('returns null for null input', () => {
    const result = filterOptional(null, (n: number) => n > 3);
    expect(result).toBeNull();
  });

  it('returns null for undefined input', () => {
    const result = filterOptional(undefined, (n: number) => n > 3);
    expect(result).toBeNull();
  });
});
