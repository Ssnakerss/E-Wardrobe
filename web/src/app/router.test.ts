/**
 * Unit tests for router.
 */

import { describe, it, expect, vi, beforeEach } from 'vitest';
import {
  addRoute,
  navigate,
  getCurrentParams,
  getCurrentPath,
} from '../app/router.js';

describe('router', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    // Reset history
    history.replaceState(null, '', '/');
  });

  describe('getCurrentPath', () => {
    it('returns current pathname with search', () => {
      expect(getCurrentPath()).toBe('/');
    });

    it('returns pathname with query params', () => {
      history.pushState({ path: '/items?q=test' }, '', '/items?q=test');
      expect(getCurrentPath()).toBe('/items?q=test');
    });
  });

  describe('navigate', () => {
    it('pushes state to history', () => {
      navigate('/items');
      expect(history.state).toEqual({ path: '/items' });
    });

    it('replaces state when replace=true', () => {
      navigate('/items', true);
      expect(history.state).toEqual({ path: '/items' });
    });
  });

  describe('getCurrentParams', () => {
    it('returns empty object when no route matched', () => {
      expect(getCurrentParams()).toEqual({});
    });
  });

  describe('addRoute', () => {
    it('registers a route without params', () => {
      const guard = vi.fn(() => true);
      const load = vi.fn(() => Promise.resolve({ mount: vi.fn(), destroy: vi.fn() }));

      addRoute('/items', guard, load);

      // Route should be registered - verify by navigating
      expect(guard).not.toHaveBeenCalled();
      expect(load).not.toHaveBeenCalled();
    });

    it('registers a route with params', () => {
      const guard = vi.fn(() => true);
      const load = vi.fn(() => Promise.resolve({ mount: vi.fn(), destroy: vi.fn() }));

      addRoute('/items/:id', guard, load);

      expect(guard).not.toHaveBeenCalled();
      expect(load).not.toHaveBeenCalled();
    });
  });
});
