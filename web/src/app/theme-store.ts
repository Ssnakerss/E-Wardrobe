/**
 * Theme store — manages light/dark/auto theme preference.
 */

export type ThemeMode = 'auto' | 'light' | 'dark';

export type ThemeVariant = 'light' | 'dark';

let state: { mode: ThemeMode; variant: ThemeVariant } = {
  mode: loadThemeMode() || 'light',
  variant: 'light',
};

const listeners: Set<(mode: ThemeMode, variant: ThemeVariant) => void> = new Set();

function loadThemeMode(): ThemeMode {
  try {
    const stored = localStorage.getItem('wardrobe:theme_mode');
    if (stored === 'light' || stored === 'dark' || stored === 'auto') {
      return stored;
    }
  } catch {
    // Storage unavailable
  }
  return 'auto';
}

function saveThemeMode(mode: ThemeMode): void {
  try {
    localStorage.setItem('wardrobe:theme_mode', mode);
  } catch {
    // Storage unavailable
  }
}

/**
 * Determine the effective theme variant based on mode and system preference.
 */
function resolveVariant(mode: ThemeMode): ThemeVariant {
  if (mode === 'auto') {
    try {
      return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
    } catch {
      return 'light';
    }
  }
  return mode === 'dark' ? 'dark' : 'light';
}

export function getThemeMode(): ThemeMode {
  return state.mode;
}

export function getThemeVariant(): ThemeVariant {
  return state.variant;
}

export function subscribeTheme(
  listener: (mode: ThemeMode, variant: ThemeVariant) => void,
): () => void {
  listeners.add(listener);
  listener(state.mode, state.variant);
  return () => listeners.delete(listener);
}

function setState(patch: Partial<typeof state>): void {
  state = { ...state, ...patch };
  for (const listener of listeners) {
    listener(state.mode, state.variant);
  }
}

/**
 * Set the theme mode (auto/light/dark).
 */
export function setThemeMode(mode: ThemeMode): void {
  saveThemeMode(mode);
  const variant = resolveVariant(mode);
  applyVariant(variant);
  setState({ mode, variant });
}

/**
 * Cycle through theme modes: auto → dark → light → auto.
 */
export function cycleThemeMode(): void {
  const next: Record<ThemeMode, ThemeMode> = {
    auto: 'dark',
    dark: 'light',
    light: 'auto',
  };
  setThemeMode(next[state.mode]);
}

/**
 * Apply the theme variant to the document.
 */
function applyVariant(variant: ThemeVariant): void {
  const html = document.documentElement;
  if (variant === 'dark') {
    html.setAttribute('data-theme', 'dark');
  } else {
    html.setAttribute('data-theme', 'light');
  }
}

/**
 * Initialize theme on boot — apply current mode and listen for system changes.
 */
export function initTheme(): void {
  const variant = resolveVariant(state.mode);
  applyVariant(variant);

  // Listen for system preference changes when in auto mode
  try {
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
      if (state.mode === 'auto') {
        const newVariant = resolveVariant('auto');
        applyVariant(newVariant);
        setState({ variant: newVariant });
      }
    });
  } catch {
    // matchMedia not supported
  }
}
