/**
 * Typed API client for the Wardrobe backend.
 * Handles credentials, CSRF, abort signals, and error normalization.
 */

import { normalizeApiError } from './errors.js';
import { getCsrfToken, refreshCsrfToken } from './csrf.js';
import { config } from '../app/config.js';

function getApiBase(): string {
  return config.apiBase;
}

interface FetchOptions extends Omit<RequestInit, 'body'> {
  body?: unknown;
  params?: Record<string, string | number | boolean | null | undefined>;
}

/**
 * Build the full URL for an API path.
 */
function buildUrl(
  path: string,
  params?: Record<string, string | number | boolean | null | undefined>,
): string {
  const url = new URL(path, getApiBase());
  if (params) {
    for (const [key, value] of Object.entries(params)) {
      if (value === null || value === undefined) continue;
      url.searchParams.append(key, String(value));
    }
  }
  return url.toString();
}

/**
 * Serialize request body. Returns body and sets Content-Type if needed.
 */
function serializeBody(body: unknown): { body: BodyInit | undefined; contentType?: string } {
  if (body === null || body === undefined) {
    return { body: undefined };
  }

  if (body instanceof FormData) {
    return { body };
  }

  return { body: JSON.stringify(body), contentType: 'application/json' };
}

/**
 * Main fetch wrapper with CSRF, error handling, and abort support.
 * Builds the URL once from path + params.
 */
export async function apiFetch<T>(
  method: string,
  path: string,
  options: FetchOptions = {},
): Promise<T> {
  const { body: rawBody, headers: extraHeaders, params, ...restOptions } = options;

  // Serialize body
  const { body: serializedBody, contentType } = serializeBody(rawBody);

  // FormData is single-use; clone a fresh copy for each fetch attempt
  // so a CSRF retry (419) can resend the body.
  const getBody = (): BodyInit | undefined => {
    if (serializedBody instanceof FormData) {
      const clone = new FormData();
      for (const [key, value] of serializedBody.entries()) {
        clone.append(key, value);
      }
      return clone;
    }
    return serializedBody;
  };

  // Build headers
  const headers: Record<string, string> = {};
  if (contentType) {
    headers['Content-Type'] = contentType;
  }
  if (extraHeaders && typeof extraHeaders === 'object' && !Array.isArray(extraHeaders)) {
    for (const [key, value] of Object.entries(extraHeaders)) {
      if (typeof value === 'string') {
        headers[key] = value;
      }
    }
  }

  // Add CSRF for unsafe methods
  if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)) {
    const csrfToken = await getCsrfToken();
    if (csrfToken) {
      headers['X-CSRF-Token'] = csrfToken;
    }
  }

  // Build URL with params if present in path
  const url = buildUrl(path, params);

  // Create abort signal if not provided
  const controller = new AbortController();
  const signal = options.signal || controller.signal;

  // Step 1: fetch — only network errors land here
  let response: Response;
  try {
    response = await fetch(url, {
      method,
      credentials: 'same-origin',
      headers,
      body: getBody(),
      signal,
      ...restOptions,
    });
  } catch (error: unknown) {
    if (error instanceof DOMException && error.name === 'AbortError') {
      throw error;
    }
    // Only network-level failures from fetch()
    const networkError = normalizeApiError(null, null, true);
    throw networkError;
  }

  // Step 2: handle HTTP status codes
  if (response.status === 401) {
    handleUnauthorized();
    const error = normalizeApiError(response, null, false);
    throw error;
  }

  if (response.status === 419) {
    await refreshCsrfToken();
    const newCsrfToken = await getCsrfToken();
    if (newCsrfToken) {
      headers['X-CSRF-Token'] = newCsrfToken;
    }
    response = await fetch(url, {
      method,
      credentials: 'same-origin',
      headers,
      body: getBody(),
      signal,
      ...restOptions,
    });

    // Re-check 401 after retry
    if (response.status === 401) {
      handleUnauthorized();
      const error = normalizeApiError(response, null, false);
      throw error;
    }

    // If still 419, CSRF refresh didn't help — treat as server error
    if (response.status === 419) {
      const error = normalizeApiError(response, null, false);
      throw error;
    }
  }

  // Step 3: parse response body
  if (response.status === 204) {
    return null as T;
  }

  const responseContentType = response.headers.get('Content-Type') ?? '';
  if (!responseContentType.includes('application/json')) {
    const error = normalizeApiError(response, null, false);
    throw error;
  }

  let responseBody: unknown;
  try {
    responseBody = await response.json();
  } catch {
    // Invalid JSON body — treat as server error, not network error
    const error = normalizeApiError(response, null, false);
    throw error;
  }

  if (!response.ok) {
    const error = normalizeApiError(response, responseBody, false);
    throw error;
  }

  return responseBody as T;
}

/**
 * Unauthorized handler — triggers auth state clear and redirect.
 * Uses a module-level guard to prevent multiple redirects.
 */
let redirectPending = false;

function handleUnauthorized(): void {
  if (redirectPending) return;
  redirectPending = true;

  // Signal to auth store via custom event
  window.dispatchEvent(new CustomEvent('auth:unauthorized'));

  // Redirect after a tick to allow error handling
  setTimeout(() => {
    const currentPath = window.location.pathname + window.location.search;
    window.location.href = `/login?return_url=${encodeURIComponent(currentPath)}`;
    // Reset flag after navigation starts — if user somehow returns, next 401 works
    redirectPending = false;
  }, 0);
}

// HTTP method shortcuts
export const apiGet = <T>(
  path: string,
  params?: Record<string, string | number | boolean | null | undefined>,
  options?: RequestInit,
): Promise<T> => {
  return apiFetch<T>('GET', path, { ...options, params });
};

export const apiPost = <T>(path: string, body?: unknown, options?: RequestInit): Promise<T> =>
  apiFetch<T>('POST', path, { ...options, body });

export const apiPatch = <T>(path: string, body?: unknown, options?: RequestInit): Promise<T> =>
  apiFetch<T>('PATCH', path, { ...options, body });

export const apiPut = <T>(path: string, body?: unknown, options?: RequestInit): Promise<T> =>
  apiFetch<T>('PUT', path, { ...options, body });

export const apiDelete = <T>(path: string, options?: RequestInit): Promise<T> =>
  apiFetch<T>('DELETE', path, { ...options });
