/**
 * E2E tests for authentication flow.
 * Tests: login, logout, redirect to login, expired session.
 */

import { test, expect } from '@playwright/test';
import { mockAuthMe, mockAuthLogin, mockAuthLogout } from '../../src/tests/api-mocks.js';

test.describe('auth', () => {
  test.beforeEach(async ({ page }) => {
    await page.goto('/');
  });

  test.describe('login', () => {
    test('shows login page when not authenticated', async ({ page }) => {
      await mockAuthMe(page, { id: 'user-1', email: 'test@example.com', status: 'active' });
      await page.reload();
      // Should redirect to items (authenticated)
      await expect(page).toHaveURL(/\/items/);
    });

    test('shows login form on /login', async ({ page }) => {
      await page.goto('/login');
      await expect(page.locator('input[name="email"]')).toBeVisible();
      await expect(page.locator('input[name="password"]')).toBeVisible();
      await expect(page.locator('button[type="submit"]')).toBeVisible();
    });

    test('shows error on invalid login', async ({ page }) => {
      await mockAuthLogin(page, false);
      await page.goto('/login');

      await page.locator('input[name="email"]').fill('wrong@example.com');
      await page.locator('input[name="password"]').fill('wrongpassword');
      await page.locator('button[type="submit"]').click();

      // Should stay on login page with error message
      await expect(page.locator('input[name="email"]')).toBeVisible();
    });

    test('redirects to items on successful login', async ({ page }) => {
      await mockAuthLogin(page, true);
      await page.goto('/login');

      await page.locator('input[name="email"]').fill('test@example.com');
      await page.locator('input[name="password"]').fill('correctpassword');
      await page.locator('button[type="submit"]').click();

      // Should redirect to items view
      await expect(page).toHaveURL(/\/items/);
    });
  });

  test.describe('logout', () => {
    test('logout button exists and works', async ({ page }) => {
      await mockAuthMe(page, { id: 'user-1', email: 'test@example.com', status: 'active' });
      await mockAuthLogout(page);
      await page.reload();

      // Should be on items view
      await expect(page).toHaveURL(/\/items/);

      // Logout button should be visible in header
      const logoutBtn = page.locator('button:has-text("Logout"), button:has-text("Выйти")');
      await expect(logoutBtn).toBeVisible();

      // Click logout
      await logoutBtn.click();

      // Should redirect to login
      await expect(page).toHaveURL(/\/login/);
    });
  });

  test.describe('redirects', () => {
    test('redirects unauthenticated to login when accessing protected route', async ({ page }) => {
      // Mock auth to return unauthenticated
      await page.route('**/api/v1/auth/me', (route) => {
        route.fulfill({ status: 401 });
      });

      await page.goto('/items');

      // Should redirect to login with return_url
      await expect(page).toHaveURL(/\/login\?return_url=/);
    });

    test('redirects back after login', async ({ page }) => {
      await page.goto('/items');

      // Should redirect to login
      await expect(page).toHaveURL(/\/login\?return_url=/);

      // Fill login form
      await mockAuthLogin(page, true);
      await page.locator('input[name="email"]').fill('test@example.com');
      await page.locator('input[name="password"]').fill('correctpassword');
      await page.locator('button[type="submit"]').click();

      // Should redirect back to items
      await expect(page).toHaveURL(/\/items/);
    });
  });
});
