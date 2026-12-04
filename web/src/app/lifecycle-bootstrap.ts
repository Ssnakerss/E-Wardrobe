/**
 * Application lifecycle - bootstraps auth, sets up router, mounts app shell.
 */

import { bootstrapAuth, handleUnauthorized } from './auth-store.js';
import { startRouter } from './router.js';
import { registerRoutes } from './routes.js';
import { createAppHeader } from '../components/app-header.js';
import { createToastRegion } from '../components/toast.js';
import { initTheme } from './theme-store.js';

export async function bootstrap(): Promise<void> {
  const app = document.getElementById('app');
  if (!app) {
    throw new Error('#app element not found');
  }

  // Initialize theme before rendering (prevents flash of wrong theme)
  initTheme();

  // Determine auth state BEFORE creating the header so the nav renders correctly
  const authState = await bootstrapAuth();

  const header = createAppHeader();
  const toastRegion = createToastRegion();

  app.innerHTML = '';
  app.appendChild(header);
  app.appendChild(document.createElement('main'));
  app.appendChild(toastRegion);

  registerRoutes();

  window.addEventListener('auth:unauthorized', () => {
    handleUnauthorized();
  });

  // Only redirect on initial load (root path) — don't override user's navigation
  const currentPath = window.location.pathname;
  if (authState.status === 'authenticated' && currentPath === '/') {
    const returnUrl = getReturnUrlFromQuery();
    if (returnUrl && isSafeReturnUrl(returnUrl)) {
      history.replaceState(null, '', returnUrl);
    } else {
      history.replaceState(null, '', '/items');
    }
  }

  startRouter();
}

function getReturnUrlFromQuery(): string | null {
  const params = new URLSearchParams(window.location.search);
  return params.get('return_url');
}

function isSafeReturnUrl(url: string): boolean {
  try {
    const parsed = new URL(url, window.location.origin);
    return (
      parsed.origin === window.location.origin &&
      !url.startsWith('http://') &&
      !url.startsWith('https://')
    );
  } catch {
    return false;
  }
}
