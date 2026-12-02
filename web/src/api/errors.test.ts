/**
 * Unit tests for API error normalization.
 */

import { describe, it, expect } from 'vitest';
import { normalizeApiError, validateResponse } from '../api/errors.js';

describe('normalizeApiError', () => {
  const createResponse = (
    status: number,
    statusText = 'OK',
    headers: Record<string, string> = {},
  ): Response =>
    ({
      ok: false,
      status,
      statusText,
      headers: {
        get: (name: string) => headers[name.toLowerCase()] ?? null,
      },
    }) as Response;

  const createResponseWithHeaders = (
    status: number,
    statusText = 'OK',
    rawHeaders: Record<string, string> = {},
  ): Response => {
    const lowerHeaders: Record<string, string> = {};
    for (const [k, v] of Object.entries(rawHeaders)) {
      lowerHeaders[k.toLowerCase()] = v;
    }
    return {
      ok: false,
      status,
      statusText,
      headers: {
        get: (name: string) => lowerHeaders[name.toLowerCase()] ?? null,
      },
    } as Response;
  };

  describe('network errors', () => {
    it('returns network kind when no response and networkError', () => {
      const error = normalizeApiError(null, null, true);
      expect(error.kind).toBe('network');
      expect(error.httpStatus).toBe(0);
      expect(error.message).toBe('Network error. Check your connection.');
    });

    it('returns network kind for Firefox status 8', () => {
      const error = normalizeApiError(createResponse(8), null, false);
      expect(error.kind).toBe('network');
    });

    it('returns server kind when no response but not networkError', () => {
      const error = normalizeApiError(null, null, false);
      expect(error.kind).toBe('server');
    });
  });

  describe('HTTP status mappings', () => {
    it('maps 401 to unauthorized', () => {
      const error = normalizeApiError(createResponse(401, 'Unauthorized'), null, false);
      expect(error.kind).toBe('unauthorized');
    });

    it('maps 403 to forbidden', () => {
      const error = normalizeApiError(createResponse(403, 'Forbidden'), null, false);
      expect(error.kind).toBe('forbidden');
    });

    it('maps 404 to not_found', () => {
      const error = normalizeApiError(createResponse(404, 'Not Found'), null, false);
      expect(error.kind).toBe('not_found');
    });

    it('maps 409 to version_conflict', () => {
      const error = normalizeApiError(createResponse(409), null, false);
      expect(error.kind).toBe('version_conflict');
    });

    it('extracts current_version from 409 response', () => {
      const body = { current_version: 42 };
      const error = normalizeApiError(createResponse(409), body, false);
      expect(error.kind).toBe('version_conflict');
      expect(error.currentVersion).toBe(42);
    });

    it('maps 410 to gone', () => {
      const error = normalizeApiError(createResponse(410, 'Gone'), null, false);
      expect(error.kind).toBe('gone');
    });

    it('maps 413 to payload_too_large', () => {
      const error = normalizeApiError(createResponse(413, 'Payload Too Large'), null, false);
      expect(error.kind).toBe('payload_too_large');
    });

    it('maps 422 to validation', () => {
      const error = normalizeApiError(createResponse(422, 'Unprocessable Entity'), null, false);
      expect(error.kind).toBe('validation');
    });

    it('maps 429 to rate_limited', () => {
      const error = normalizeApiError(createResponse(429, 'Too Many Requests'), null, false);
      expect(error.kind).toBe('rate_limited');
    });

    it('maps 500+ to server', () => {
      const error = normalizeApiError(createResponse(500, 'Internal Server Error'), null, false);
      expect(error.kind).toBe('server');
    });

    it('maps 502 to server', () => {
      const error = normalizeApiError(createResponse(502, 'Bad Gateway'), null, false);
      expect(error.kind).toBe('server');
    });

    it('maps 503 to server', () => {
      const error = normalizeApiError(createResponse(503, 'Service Unavailable'), null, false);
      expect(error.kind).toBe('server');
    });

    it('maps 400 to validation (default branch)', () => {
      const error = normalizeApiError(createResponse(400, 'Bad Request'), null, false);
      expect(error.kind).toBe('validation');
    });
  });

  describe('Retry-After header', () => {
    it('parses Retry-After header to milliseconds', () => {
      const error = normalizeApiError(
        createResponseWithHeaders(429, 'Too Many Requests', { 'retry-after': '30' }),
        null,
        false,
      );
      expect(error.retryAfter).toBe(30000);
    });

    it('returns null when no Retry-After header', () => {
      const error = normalizeApiError(createResponse(429), null, false);
      expect(error.retryAfter).toBeNull();
    });
  });

  describe('error body parsing', () => {
    it('extracts code and message from error object', () => {
      const body = {
        error: {
          code: 'validation',
          message: 'Invalid input',
          details: { name: ['too short'] },
        },
      };
      const error = normalizeApiError(createResponse(422), body, false);
      expect(error.code).toBe('validation');
      expect(error.message).toBe('Invalid input');
      expect(error.details).toEqual({ name: ['too short'] });
    });

    it('handles error as string', () => {
      const body = { error: 'Something went wrong' };
      const error = normalizeApiError(createResponse(422), body, false);
      expect(error.message).toBe('Something went wrong');
    });

    it('uses statusText when no error body', () => {
      const error = normalizeApiError(createResponse(422, 'Bad Request'), null, false);
      expect(error.message).toBe('Bad Request');
    });

    it('handles missing code field', () => {
      const body = { error: { message: 'Oops' } };
      const error = normalizeApiError(createResponse(422), body, false);
      expect(error.code).toBe('');
      expect(error.message).toBe('Oops');
    });

    it('handles detail arrays in error body', () => {
      const body = {
        error: {
          code: 'validation',
          message: 'Validation failed',
          details: {
            email: ['invalid', 'required'],
            password: ['too short'],
          },
        },
      };
      const error = normalizeApiError(createResponse(422), body, false);
      expect(error.details).toEqual({
        email: ['invalid', 'required'],
        password: ['too short'],
      });
    });

    it('wraps scalar detail values in arrays', () => {
      const body = {
        error: {
          code: 'validation',
          details: { name: 'required' },
        },
      };
      const error = normalizeApiError(createResponse(422), body, false);
      expect(error.details).toEqual({ name: ['required'] });
    });
  });
});

describe('validateResponse', () => {
  const createResponse = (
    status: number,
    contentType: string,
  ): Response =>
    ({
      ok: true,
      status,
      headers: {
        get: (name: string) => (name.toLowerCase() === 'content-type' ? contentType : null),
      },
    }) as Response;

  it('returns null for empty type', () => {
    const error = validateResponse(createResponse(204, ''), 'empty');
    expect(error).toBeNull();
  });

  it('returns null for valid JSON content type', () => {
    const error = validateResponse(
      createResponse(200, 'application/json; charset=utf-8'),
      'object',
    );
    expect(error).toBeNull();
  });

  it('returns invalid_response for non-JSON content type', () => {
    const error = validateResponse(
      createResponse(200, 'text/html'),
      'object',
    );
    expect(error).not.toBeNull();
    expect(error!.kind).toBe('invalid_response');
    expect(error!.code).toBe('invalid_response');
  });
});
