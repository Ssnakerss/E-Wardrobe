/**
 * Unit tests for validation helpers.
 */

import { describe, it, expect } from 'vitest';
import {
  validateEmail,
  validatePassword,
  validateUUID,
  validatePositiveInteger,
  validateDate,
} from '../domain/validation.js';

describe('validateEmail', () => {
  it('returns null for valid email', () => {
    expect(validateEmail('user@example.com')).toBeNull();
  });

  it('returns error for empty email', () => {
    expect(validateEmail('')).toBe('Email is required');
  });

  it('returns error for whitespace-only email', () => {
    expect(validateEmail('   ')).toBe('Email is required');
  });

  it('returns error for email without domain', () => {
    expect(validateEmail('user@')).toBe('Email is not valid');
  });

  it('returns error for email without TLD', () => {
    expect(validateEmail('user@example')).toBe('Email is not valid');
  });

  it('returns error for email without @', () => {
    expect(validateEmail('userexample.com')).toBe('Email is not valid');
  });

  it('trims and lowercases before validating', () => {
    expect(validateEmail('  User@Example.COM  ')).toBeNull();
  });
});

describe('validatePassword', () => {
  it('returns null for valid password', () => {
    expect(validatePassword('abcdefghij12')).toBeNull();
  });

  it('returns error for too short password', () => {
    expect(validatePassword('short')).toBe('Password must be at least 12 characters');
  });

  it('returns error for too long password', () => {
    expect(validatePassword('a'.repeat(129))).toBe('Password must be at most 128 characters');
  });

  it('accepts exactly 12 characters', () => {
    expect(validatePassword('123456789012')).toBeNull();
  });

  it('accepts exactly 128 characters', () => {
    expect(validatePassword('a'.repeat(128))).toBeNull();
  });
});

describe('validateUUID', () => {
  it('returns null for valid UUID v4', () => {
    expect(validateUUID('550e8400-e29b-41d4-a716-446655440000')).toBeNull();
  });

  it('accepts uppercase hex', () => {
    expect(validateUUID('550E8400-E29B-41D4-A716-446655440000')).toBeNull();
  });

  it('returns error for empty string', () => {
    expect(validateUUID('')).toBe('Value is required');
  });

  it('returns error for malformed UUID', () => {
    expect(validateUUID('not-a-uuid')).toBe('Value is not a valid UUID');
  });

  it('returns error for UUID with wrong segment lengths', () => {
    expect(validateUUID('550e8400-e29b-41d4-a716-44665544000')).toBe('Value is not a valid UUID');
  });
});

describe('validatePositiveInteger', () => {
  it('returns null for valid non-negative integer', () => {
    expect(validatePositiveInteger(0, 'Count')).toBeNull();
    expect(validatePositiveInteger(42, 'Count')).toBeNull();
  });

  it('returns error for negative integer', () => {
    expect(validatePositiveInteger(-1, 'Count')).toBe('Count must be a non-negative integer');
  });

  it('returns error for float', () => {
    expect(validatePositiveInteger(3.14, 'Count')).toBe('Count must be a non-negative integer');
  });

  it('returns null for null', () => {
    expect(validatePositiveInteger(null, 'Count')).toBeNull();
  });

  it('returns null for undefined', () => {
    expect(validatePositiveInteger(undefined, 'Count')).toBeNull();
  });
});

describe('validateDate', () => {
  it('returns null for valid date', () => {
    expect(validateDate('2024-01-15', 'DOB')).toBeNull();
  });

  it('returns null for null/empty', () => {
    expect(validateDate(null, 'DOB')).toBeNull();
    expect(validateDate('', 'DOB')).toBeNull();
  });

  it('returns error for wrong format', () => {
    expect(validateDate('15-01-2024', 'DOB')).toBe('DOB must be in YYYY-MM-DD format');
  });

  it('returns error for invalid date', () => {
    expect(validateDate('2024-13-01', 'DOB')).toBe('DOB is not a valid date');
  });

  it('returns error for Feb 30', () => {
    expect(validateDate('2024-02-30', 'DOB')).toBe('DOB is not a valid date');
  });

  it('accepts valid leap year date', () => {
    expect(validateDate('2024-02-29', 'DOB')).toBeNull();
  });

  it('rejects invalid non-leap year', () => {
    expect(validateDate('2023-02-29', 'DOB')).toBe('DOB is not a valid date');
  });

  it('trims input before validating', () => {
    expect(validateDate('  2024-01-15 ', 'DOB')).toBeNull();
  });
});
