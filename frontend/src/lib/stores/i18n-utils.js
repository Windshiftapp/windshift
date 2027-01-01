export const SUPPORTED_LOCALES = [
  { code: 'en', name: 'English', direction: 'ltr' },
  { code: 'en-AU', name: 'English (Australia)', direction: 'ltr' },
  { code: 'de', name: 'Deutsch', direction: 'ltr' },
  { code: 'es', name: 'Español', direction: 'ltr' },
  { code: 'ar', name: 'العربية', direction: 'rtl' },
  { code: 'fa', name: 'فارسی', direction: 'rtl' },
  { code: 'pt-BR', name: 'Português (Brasil)', direction: 'ltr' },
  { code: 'ru', name: 'Русский', direction: 'ltr' },
  { code: 'zh-CN', name: '简体中文', direction: 'ltr' },
  { code: 'fr', name: 'Français', direction: 'ltr' },
  { code: 'ko', name: '한국어', direction: 'ltr' },
  { code: 'it', name: 'Italiano', direction: 'ltr' },
  { code: 'pl', name: 'Polski', direction: 'ltr' },
  { code: 'nl', name: 'Nederlands', direction: 'ltr' },
  { code: 'uk', name: 'Українська', direction: 'ltr' },
  { code: 'ja', name: '日本語', direction: 'ltr' },
  { code: 'tr', name: 'Türkçe', direction: 'ltr' },
];

export function interpolate(str, params = {}) {
  if (!str || typeof str !== 'string') return str;

  return str.replace(/\{(\w+)\}/g, (match, key) => {
    return params[key] !== undefined ? String(params[key]) : match;
  });
}

/**
 * Select the CLDR plural category for a locale and count.
 * @param {string} localeCode
 * @param {number} count
 * @returns {Intl.LDMLPluralRule}
 */
export function getPluralCategory(localeCode, count) {
  return new Intl.PluralRules(localeCode).select(Number(count));
}

/**
 * Resolve a browser locale against the supported application locales.
 * Matching is case-insensitive, accepts underscore separators, and prefers
 * a region-specific match before falling back to the base language.
 * @param {string|undefined|null} browserLocale
 * @param {{ code: string }[]} supportedLocales
 * @param {string} defaultLocale
 * @returns {string}
 */
export function negotiateLocale(browserLocale, supportedLocales, defaultLocale) {
  if (!browserLocale) return defaultLocale;

  const normalized = browserLocale.replaceAll('_', '-').toLowerCase();
  const exact = supportedLocales.find((locale) => locale.code.toLowerCase() === normalized);
  if (exact) return exact.code;

  const language = normalized.split('-')[0];
  return (
    supportedLocales.find((locale) => locale.code.toLowerCase().split('-')[0] === language)?.code ??
    defaultLocale
  );
}
