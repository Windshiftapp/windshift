import { branding as brandingApi } from '../api/misc.js';
import { APP_NAME } from '../constants.js';
import { DEFAULT_CURRENCY } from '../utils/money.js';
import { surfaceError } from './toasts.svelte.js';

// Instance branding (site title + active theme logos + display currency),
// hydrated at boot from the public /branding endpoint so it is available
// before authentication.
let siteTitle = $state(APP_NAME);
let currency = $state(DEFAULT_CURRENCY);
let brandLayout = $state('mark_text');
let logoURL = $state('');
let logoURLDark = $state('');
let logoFullURL = $state('');
let logoFullURLDark = $state('');
let faviconURL = $state('');
let buttonColorLight = $state('');
let buttonColorDark = $state('');
let loaded = $state(false);
let loading = $state(false);
let loadPromise = null;
let loadGeneration = 0;

function hydrate(value) {
  if (!value) return;
  siteTitle = value.site_title || APP_NAME;
  currency = value.currency || DEFAULT_CURRENCY;
  brandLayout = value.brand_layout || 'mark_text';
  logoURL = value.logo_url || '';
  logoURLDark = value.logo_url_dark || '';
  logoFullURL = value.logo_full_url || '';
  logoFullURLDark = value.logo_full_url_dark || '';
  faviconURL = value.favicon_url || '';
  buttonColorLight = value.button_color_light || '';
  buttonColorDark = value.button_color_dark || '';
  loaded = true;
  loading = false;
}

async function load(options = {}) {
  if (loaded || loading) return loadPromise;
  return startLoad(options);
}

function startLoad(options) {
  loading = true;
  const generation = ++loadGeneration;
  loadPromise = loadBranding(options, generation);
  return loadPromise;
}

async function loadBranding(options, generation) {
  try {
    const value = await brandingApi.get(options);
    if (generation === loadGeneration) hydrate(value);
  } catch (error) {
    surfaceError(error, { silent: true, context: 'loadBranding' });
    // Keep the built-in defaults so the shell still renders.
    if (generation === loadGeneration) loaded = true;
  } finally {
    if (generation === loadGeneration) loading = false;
  }
}

async function reload(options = {}) {
  loaded = false;
  loading = false;
  return startLoad(options);
}

/**
 * Resolve which logo and whether to show the title for the sidebar lockup.
 * The collapsed sidebar always uses the mark; the expanded sidebar follows
 * brand_layout. `src` is null when no custom logo is set, so the caller can
 * fall back to the built-in mark.
 */
export function resolveBrandLockup(
  { isDark = false, expanded = true } = {},
  snapshot = { siteTitle, brandLayout, logoURL, logoURLDark, logoFullURL, logoFullURLDark }
) {
  const mark = (isDark && snapshot.logoURLDark) || snapshot.logoURL || null;
  const full = (isDark && snapshot.logoFullURLDark) || snapshot.logoFullURL || null;
  const text = snapshot.siteTitle || APP_NAME;

  if (!expanded) {
    return { src: mark, variant: 'mark', showText: false, text };
  }
  if (snapshot.brandLayout === 'full_logo') {
    return { src: full || mark, variant: full ? 'full' : 'mark', showText: false, text };
  }
  if (snapshot.brandLayout === 'mark_only') {
    return { src: mark, variant: 'mark', showText: false, text };
  }
  return { src: mark, variant: 'mark', showText: true, text };
}

/**
 * @param {boolean} [isDark]
 * @returns {string}
 */
export function resolveBrandMark(isDark = false) {
  return (isDark && logoURLDark) || logoURL || 'windshift-3.svg';
}

export const brandStore = {
  get siteTitle() {
    return siteTitle;
  },
  get currency() {
    return currency;
  },
  get brandLayout() {
    return brandLayout;
  },
  get logoURL() {
    return logoURL;
  },
  get logoURLDark() {
    return logoURLDark;
  },
  get logoFullURL() {
    return logoFullURL;
  },
  get logoFullURLDark() {
    return logoFullURLDark;
  },
  get faviconURL() {
    return faviconURL;
  },
  get buttonColorLight() {
    return buttonColorLight;
  },
  get buttonColorDark() {
    return buttonColorDark;
  },

  get loaded() {
    return loaded;
  },
  get loading() {
    return loading;
  },
  get snapshot() {
    return {
      siteTitle,
      brandLayout,
      logoURL,
      logoURLDark,
      logoFullURL,
      logoFullURLDark,
      faviconURL,
      buttonColorLight,
      buttonColorDark,
    };
  },
  hydrate,
  load,
  reload,
};
