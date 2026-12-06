const BUTTON_TOKENS = [
  '--ds-interactive',
  '--ds-interactive-hovered',
  '--ds-interactive-pressed',
  '--ds-interactive-subtle',
  '--ds-background-brand-bold',
  '--ds-background-brand-bold-hovered',
  '--ds-background-brand-bold-pressed',
  '--ds-border-focused',
  '--color-primary-500',
  '--color-primary-600',
  '--color-primary-700',
  '--color-primary-800',
];

/**
 * @param {string} color
 */
export function applyButtonColor(color) {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  if (!color) {
    for (const token of BUTTON_TOKENS) root.style.removeProperty(token);
    return;
  }
  const hovered = `color-mix(in srgb, ${color} 88%, #000)`;
  const pressed = `color-mix(in srgb, ${color} 82%, #000)`;
  const subtle = `color-mix(in srgb, ${color} 12%, transparent)`;
  root.style.setProperty('--ds-interactive', color);
  root.style.setProperty('--ds-interactive-hovered', hovered);
  root.style.setProperty('--ds-interactive-pressed', pressed);
  root.style.setProperty('--ds-interactive-subtle', subtle);
  root.style.setProperty('--ds-background-brand-bold', color);
  root.style.setProperty('--ds-background-brand-bold-hovered', hovered);
  root.style.setProperty('--ds-background-brand-bold-pressed', pressed);
  root.style.setProperty('--ds-border-focused', color);
  root.style.setProperty('--color-primary-500', color);
  root.style.setProperty('--color-primary-600', color);
  root.style.setProperty('--color-primary-700', hovered);
  root.style.setProperty('--color-primary-800', pressed);
}

let originalIcons = null;
let brandIconActive = false;

/**
 * @param {string} url
 */
export function applyFavicon(url) {
  if (typeof document === 'undefined') return;
  if (originalIcons === null) {
    originalIcons = Array.from(
      document.querySelectorAll('link[rel="icon"], link[rel="shortcut icon"]')
    ).map((el) => el.cloneNode(true));
  }

  if (!url) {
    if (!brandIconActive) return;
    for (const el of document.querySelectorAll('link[data-ws-brand-icon]')) el.remove();
    for (const clone of originalIcons) document.head.appendChild(clone.cloneNode(true));
    brandIconActive = false;
    return;
  }

  for (const el of document.querySelectorAll(
    'link[rel="icon"], link[rel="shortcut icon"], link[data-ws-brand-icon]'
  )) {
    el.remove();
  }
  const link = document.createElement('link');
  link.rel = 'icon';
  link.setAttribute('data-ws-brand-icon', '1');
  if (/\.svg(\?|$)/i.test(url)) link.type = 'image/svg+xml';
  else if (/\.png(\?|$)/i.test(url)) link.type = 'image/png';
  link.href = url;
  document.head.appendChild(link);
  brandIconActive = true;
}

/**
 * @param {object} snapshot
 * @param {boolean} [isDark]
 */
export function applyBrandTheme(snapshot, isDark) {
  if (!snapshot) return;
  applyButtonColor(isDark ? snapshot.buttonColorDark : snapshot.buttonColorLight);
  applyFavicon(snapshot.faviconURL || snapshot.logoURL || '');
}
