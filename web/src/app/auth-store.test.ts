/**
 * Unit tests for auth store.
 */

import { describe, it, expect, vi, beforeEach } from 'vitest';
import {
  getAuthState,
  subscribeAuth,
  bootstrapAuth,
  setAuthenticated,
  clearAuth,
  handleUnauthorized,
  isAuthenticated,
  getCurrentUser,
  _resetForTesting,
} from '../app/auth-store.js';
import * as csrfModule from '../api/csrf.js';

// Mock CSRF
vi.mock('../api/csrf.js', () => ({
  clearCsrfState: vi.fn(),
}));

// Mock fetch
(globalThis as any).fetch = vi.fn();

describe('auth-store', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    _resetForTesting();
  });

  describe('getAuthState', () => {
    it('returns loading state initially', () => {
      const state = getAuthState();
      expect(state).toEqual({ status: 'loading' });
    });
  });

  describe('subscribeAuth', () => {
    it('notifies listener with current state', () => {
      const listener = vi.fn();
      const unsubscribe = subscribeAuth(listener);

      expect(listener).toHaveBeenCalledWith({ status: 'loading' });

      unsubscribe();
    });
  });

  describe('setAuthenticated', () => {
    it('sets authenticated state', () => {
      const user = { id: 'user-1', email: 'test@example.com', status: 'active' as const };
      setAuthenticated(user);

      expect(getAuthState()).toEqual({ status: 'authenticated', user });
    });
  });

  describe('clearAuth', () => {
    it('clears auth state', () => {
      const user = { id: 'user-1', email: 'test@example.com', status: 'active' as const };
      setAuthenticated(user);
      clearAuth();

      expect(getAuthState()).toEqual({ status: 'unauthenticated' });
      expect(csrfModule.clearCsrfState).toHaveBeenCalled();
    });
  });

  describe('handleUnauthorized', () => {
    it('clears auth and sets unauthenticated', () => {
      const user = { id: 'user-1', email: 'test@example.com', status: 'active' as const };
      setAuthenticated(user);
      handleUnauthorized();

      expect(getAuthState()).toEqual({ status: 'unauthenticated' });
    });
  });

  describe('isAuthenticated', () => {
    it('returns true when authenticated', () => {
      setAuthenticated({ id: 'user-1', email: 'test@example.com', status: 'active' as const });
      expect(isAuthenticated()).toBe(true);
    });

    it('returns false when not authenticated', () => {
      expect(isAuthenticated()).toBe(false);
    });
  });

  describe('getCurrentUser', () => {
    it('returns user when authenticated', () => {
      const user = { id: 'user-1', email: 'test@example.com', status: 'active' as const };
      setAuthenticated(user);
      expect(getCurrentUser()).toEqual(user);
    });

    it('returns null when not authenticated', () => {
      expect(getCurrentUser()).toBeNull();
    });
  });

  describe('bootstrapAuth', () => {
    it('returns authenticated state on success', async () => {
      (fetch as any).mockResolvedValue({
        ok: true,
        json: () => Promise.resolve({ id: 'user-1', email: 'test@example.com', status: 'active' }),
      });

      const result = await bootstrapAuth();
      expect(result.status).toBe('authenticated');
    });

    it('returns unauthenticated state on failure', async () => {
      (fetch as any).mockResolvedValue({
        ok: false,
        status: 401,
      });

      const result = await bootstrapAuth();
      expect(result.status).toBe('unauthenticated');
    });
  });
});
