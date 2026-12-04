/**
 * App header with navigation, user info, and theme toggle.
 */

import { element, on } from '../dom/element.js';
import { getAuthState, subscribeAuth } from '../app/auth-store.js';
import { navigate } from '../app/router.js';
import { getThemeMode, cycleThemeMode, subscribeTheme } from '../app/theme-store.js';
import type { ThemeMode } from '../app/theme-store.js';
import { createConfirmDialog } from './confirm-dialog.js';

export function createAppHeader(): HTMLElement {
  const header = element({
    tag: 'header',
    className: 'app-header',
  });

  render(header);

  // Re-render on auth state change so nav links update after login
  subscribeAuth(() => {
    render(header);
  });

  // Subscribe to theme changes to update the button icon
  subscribeTheme(() => {
    const themeBtn = header.querySelector('[data-action="theme"]');
    if (themeBtn) {
      renderThemeButton(themeBtn as HTMLElement);
    }
  });

  return header;
}

function render(header: HTMLElement): void {
  const authState = getAuthState();

  header.innerHTML = '';

  const nav = element({
    tag: 'nav',
    attrs: { 'aria-label': 'Main navigation' },
  });

  // Logo / brand
  const brand = element({
    tag: 'a',
    className: 'app-brand',
    attrs: {
      href: authState.status === 'authenticated' ? '/items' : '/',
    },
    children: [
      element({
        tag: 'h1',
        attrs: { class: 'app-brand-text' },
        children: ['E-Wardrobe'],
      }),
    ],
  });

  nav.appendChild(brand);

  // Navigation links
  const links = element({ tag: 'ul', className: 'nav-links' });

  if (authState.status === 'authenticated') {
    const itemsLink = element({
      tag: 'li',
      children: [
        element({
          tag: 'a',
          className: 'nav-link',
          attrs: { href: '/items' },
          children: ['Items'],
        }),
      ],
    });

    const categoriesLink = element({
      tag: 'li',
      children: [
        element({
          tag: 'a',
          className: 'nav-link',
          attrs: { href: '/categories' },
          children: ['Categories'],
        }),
      ],
    });

    const archiveLink = element({
      tag: 'li',
      children: [
        element({
          tag: 'a',
          className: 'nav-link',
          attrs: { href: '/archive' },
          children: ['Archive'],
        }),
      ],
    });

    const logoutBtn = element({
      tag: 'li',
      children: [
        element({
          tag: 'button',
          className: 'nav-link nav-link--danger',
          attrs: {
            type: 'button',
            'data-action': 'logout',
          },
          children: ['Logout'],
        }),
      ],
    });

    links.append(itemsLink, categoriesLink, archiveLink, logoutBtn);
  } else {
    const loginLink = element({
      tag: 'li',
      children: [
        element({
          tag: 'a',
          className: 'nav-link',
          attrs: { href: '/login' },
          children: ['Login'],
        }),
      ],
    });

    links.appendChild(loginLink);
  }

  nav.appendChild(links);
  header.appendChild(nav);

  // Theme toggle button
  const themeBtn = element({
    tag: 'button',
    className: 'nav-link theme-toggle',
    attrs: {
      type: 'button',
      'data-action': 'theme',
      'aria-label': 'Toggle theme',
    },
  });
  renderThemeButton(themeBtn as HTMLElement);
  nav.appendChild(themeBtn);

  // Logout handler
  if (authState.status === 'authenticated') {
    const logoutBtn = header.querySelector('[data-action="logout"]');
    if (logoutBtn) {
      logoutBtn.addEventListener('click', async () => {
        const confirmed = await createConfirmDialog({
          title: 'Log out',
          message: 'Are you sure you want to log out?',
          confirmLabel: 'Log out',
          cancelLabel: 'Cancel',
          confirmClass: 'btn--danger',
        });
        if (!confirmed) return;

        try {
          const { logout } = await import('../api/auth.js');
          const { clearAuth } = await import('../app/auth-store.js');
          await logout();
          clearAuth();
          navigate('/login');
        } catch {
          // On error, clear auth anyway
          const { clearAuth } = await import('../app/auth-store.js');
          clearAuth();
          navigate('/login');
        }
      });
    }
  }

  // Theme toggle handler
  const currentThemeBtn = header.querySelector('[data-action="theme"]');
  if (currentThemeBtn) {
    on(currentThemeBtn as HTMLElement, 'click', () => {
      cycleThemeMode();
    });
  }
}

/**
 * Render the theme button icon based on current mode.
 * Does NOT use innerHTML to preserve event listeners.
 */
function renderThemeButton(btn: HTMLElement): void {
  const mode = getThemeMode();
  // Icon mapping: auto = sun/moon, light = sun, dark = moon
  const iconMap: Record<ThemeMode, string> = {
    auto: '\u2600\uFE0F\u20E3', // ☀️️
    light: '\u2600\uFE0F',       // ☀️
    dark: '\uD83C\uDF19',        // 🌙
  };
  const labelMap: Record<ThemeMode, string> = {
    auto: 'Auto',
    light: 'Light',
    dark: 'Dark',
  };

  // Remove old child spans without destroying listeners on the button itself
  const oldIcon = btn.querySelector('.theme-toggle__icon');
  const oldLabel = btn.querySelector('.theme-toggle__label');
  if (oldIcon) oldIcon.remove();
  if (oldLabel) oldLabel.remove();

  btn.appendChild(
    element({
      tag: 'span',
      className: 'theme-toggle__icon',
      children: [iconMap[mode]],
    }),
  );
  btn.appendChild(
    element({
      tag: 'span',
      className: 'theme-toggle__label',
      children: [labelMap[mode]],
    }),
  );
}
