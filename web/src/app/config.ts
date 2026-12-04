/**
 * Application configuration from environment variables.
 * No secrets here — only public settings.
 */

const VITE_API_BASE = import.meta.env.VITE_API_BASE;

/**
 * Returns the API base URL.
 * Lazily evaluated so window.location is not accessed at module load,
 * which keeps the module testable and SSR-safe.
 */
function getApiBase(): string {
  if (VITE_API_BASE) return VITE_API_BASE;
  // Fallback: use current origin + default path
  if (typeof window !== 'undefined') {
    return `${window.location.protocol}//${window.location.host}/api`;
  }
  return '/api';
}

export const config = {
  get apiBase(): string {
    return getApiBase();
  },
} as const;
