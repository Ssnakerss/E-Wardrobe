/**
 * Unit tests for API client.
 */

import { describe, it, expect, vi, beforeEach } from 'vitest';
import { apiGet, apiPost, apiPatch, apiPut, apiDelete } from '../api/client.js';

// Mock fetch
(globalThis as any).fetch = vi.fn();

// Mock CSRF
vi.mock('../api/csrf.js', () => ({
  getCsrfToken: vi.fn(() => Promise.resolve('test-csrf-token')),
  refreshCsrfToken: vi.fn(),
}));

// Mock errors
vi.mock('../api/errors.js', () => ({
  normalizeApiError: vi.fn((_response: any, body: any, isNetwork: boolean) => {
    if (isNetwork) {
      return new Error('Network error') as Error & { kind: string };
    }
    return new Error(body?.message || 'API error') as Error & { kind: string };
  }),
}));

describe('apiFetch', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('sends credentials: same-origin', async () => {
    (fetch as any).mockResolvedValue({
      ok: true,
      status: 200,
      headers: { get: () => 'application/json' },
      json: () => Promise.resolve({ success: true }),
    });

    await apiGet('/test');

    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining('/test'),
      expect.objectContaining({ credentials: 'same-origin' }),
    );
  });

  it('adds CSRF token for unsafe methods', async () => {
    (fetch as any).mockResolvedValue({
      ok: true,
      status: 200,
      headers: { get: () => 'application/json' },
      json: () => Promise.resolve({ success: true }),
    });

    await apiPost('/test', { data: 'value' });

    expect(fetch).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({
        headers: expect.objectContaining({ 'X-CSRF-Token': 'test-csrf-token' }),
      }),
    );
  });

  it('handles 204 No Content', async () => {
    (fetch as any).mockResolvedValue({
      ok: true,
      status: 204,
      headers: { get: () => null },
    });

    const result = await apiDelete('/test');
    expect(result).toBeNull();
  });

  it('handles network error', async () => {
    (fetch as any).mockRejectedValue(new Error('Network failed'));

    await expect(apiGet('/test')).rejects.toThrow('Network error');
  });
});

describe('HTTP method shortcuts', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    (fetch as any).mockResolvedValue({
      ok: true,
      status: 200,
      headers: { get: () => 'application/json' },
      json: () => Promise.resolve({ success: true }),
    });
  });

  it('apiGet sends GET method', async () => {
    await apiGet('/test');
    expect(fetch).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({ method: 'GET' }),
    );
  });

  it('apiPost sends POST method', async () => {
    await apiPost('/test', { data: 'value' });
    expect(fetch).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('apiPatch sends PATCH method', async () => {
    await apiPatch('/test', { data: 'value' });
    expect(fetch).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({ method: 'PATCH' }),
    );
  });

  it('apiPut sends PUT method', async () => {
    await apiPut('/test', { data: 'value' });
    expect(fetch).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({ method: 'PUT' }),
    );
  });

  it('apiDelete sends DELETE method', async () => {
    await apiDelete('/test');
    expect(fetch).toHaveBeenCalledWith(
      expect.any(String),
      expect.objectContaining({ method: 'DELETE' }),
    );
  });
});
