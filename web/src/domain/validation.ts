/**
 * Validation helpers for domain strings and dates.
 */

/** Validate email: basic RFC 5322 simplified check. */
export function validateEmail(email: string): string | null {
  const trimmed = email.trim().toLowerCase();
  if (!trimmed) {
    return 'Email is required';
  }
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmed)) {
    return 'Email is not valid';
  }
  return null;
}

/** Validate password: 12-128 characters. */
export function validatePassword(password: string): string | null {
  const len = password.length;
  if (len < 12) {
    return 'Password must be at least 12 characters';
  }
  if (len > 128) {
    return 'Password must be at most 128 characters';
  }
  return null;
}

/** Validate UUID v4 format. */
export function validateUUID(value: string): string | null {
  const trimmed = value.trim();
  if (!trimmed) {
    return 'Value is required';
  }
  if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(trimmed)) {
    return 'Value is not a valid UUID';
  }
  return null;
}

/** Validate positive integer (>= 0). */
export function validatePositiveInteger(value: number | null | undefined, fieldName: string): string | null {
  if (value === null || value === undefined) {
    return null;
  }
  if (!Number.isInteger(value) || value < 0) {
    return `${fieldName} must be a non-negative integer`;
  }
  return null;
}

/** Validate date in YYYY-MM-DD format. Returns normalized date or error. */
export function validateDate(value: string | null | undefined, fieldName: string): string | null {
  if (!value || value.trim() === '') {
    return null;
  }

  const trimmed = value.trim();
  // Must match YYYY-MM-DD
  if (!/^\d{4}-\d{2}-\d{2}$/.test(trimmed)) {
    return `${fieldName} must be in YYYY-MM-DD format`;
  }

  // Check it's a valid date
  const parts = trimmed.split('-');
  const year = Number(parts[0]);
  const month = Number(parts[1]);
  const day = Number(parts[2]);

  if (Number.isNaN(year) || Number.isNaN(month) || Number.isNaN(day)) {
    return `${fieldName} must be in YYYY-MM-DD format`;
  }

  const date = new Date(year, month - 1, day);
  if (
    date.getFullYear() !== year ||
    date.getMonth() !== month - 1 ||
    date.getDate() !== day
  ) {
    return `${fieldName} is not a valid date`;
  }

  return null;
}
