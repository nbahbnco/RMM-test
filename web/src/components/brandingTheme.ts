import type { UIBranding } from '../api/types';

export const DEFAULT_BRANDING: UIBranding = {
  light_primary: '#0f62fe',
  light_secondary: '#393939',
  dark_primary: '#78a9ff',
  dark_secondary: '#6f6f6f',
  has_icon: false,
  has_favicon: false,
};

function clampByte(n: number): number {
  return Math.max(0, Math.min(255, Math.round(n)));
}

function parseHex(hex: string): [number, number, number] | null {
  const m = hex.trim().match(/^#([0-9a-fA-F]{6})$/);
  if (!m) return null;
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function toHex(r: number, g: number, b: number): string {
  return (
    '#' +
    [r, g, b]
      .map((c) => clampByte(c).toString(16).padStart(2, '0'))
      .join('')
  );
}

/** Shifts a hex color brightness by pct (-1..1). */
export function shadeHex(hex: string, pct: number): string {
  const rgb = parseHex(hex);
  if (!rgb) return hex;
  const [r, g, b] = rgb;
  if (pct < 0) {
    const f = 1 + pct;
    return toHex(r * f, g * f, b * f);
  }
  return toHex(r + (255 - r) * pct, g + (255 - g) * pct, b + (255 - b) * pct);
}

export function isValidHex(hex: string): boolean {
  return /^#[0-9a-fA-F]{6}$/.test(hex.trim());
}

/** Picks readable text color (#ffffff or #161616) for a given button background hex. */
export function contrastText(hex: string): string {
  const rgb = parseHex(hex);
  if (!rgb) return '#ffffff';
  const [r, g, b] = rgb;
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  return lum > 0.58 ? '#161616' : '#ffffff';
}

export function applyBrandingToDOM(branding: UIBranding): void {
  const lp = isValidHex(branding.light_primary) ? branding.light_primary : DEFAULT_BRANDING.light_primary;
  const ls = isValidHex(branding.light_secondary) ? branding.light_secondary : DEFAULT_BRANDING.light_secondary;
  const dp = isValidHex(branding.dark_primary) ? branding.dark_primary : DEFAULT_BRANDING.dark_primary;
  const ds = isValidHex(branding.dark_secondary) ? branding.dark_secondary : DEFAULT_BRANDING.dark_secondary;

  const isDefault =
    lp.toLowerCase() === DEFAULT_BRANDING.light_primary &&
    ls.toLowerCase() === DEFAULT_BRANDING.light_secondary &&
    dp.toLowerCase() === DEFAULT_BRANDING.dark_primary &&
    ds.toLowerCase() === DEFAULT_BRANDING.dark_secondary;

  let styleEl = document.getElementById('rmm-branding-vars') as HTMLStyleElement | null;
  if (isDefault) {
    if (styleEl) styleEl.remove();
  } else {
    if (!styleEl) {
      styleEl = document.createElement('style');
      styleEl.id = 'rmm-branding-vars';
      document.head.appendChild(styleEl);
    }
    const lpHover = shadeHex(lp, -0.14);
    const lpActive = shadeHex(lp, -0.28);
    const lsHover = shadeHex(ls, -0.18);
    const lsActive = shadeHex(ls, -0.32);
    const lpText = contrastText(lp);
    const lsText = contrastText(ls);

    const dpHover = shadeHex(dp, -0.14);
    const dpActive = shadeHex(dp, -0.28);
    const dsHover = shadeHex(ds, 0.14);
    const dsActive = shadeHex(ds, -0.18);
    const dpText = contrastText(dp);
    const dsText = contrastText(ds);

    styleEl.textContent = `
[data-carbon-theme='g10'], .cds--g10 {
  --cds-interactive: ${lp};
  --cds-button-primary: ${lp};
  --cds-button-primary-hover: ${lpHover};
  --cds-button-primary-active: ${lpActive};
  --cds-text-on-color: ${lpText};
  --cds-link-primary: ${lp};
  --cds-link-primary-hover: ${lpHover};
  --cds-focus: ${lp};
  --cds-border-interactive: ${lp};
  --cds-button-secondary: ${ls};
  --cds-button-secondary-hover: ${lsHover};
  --cds-button-secondary-active: ${lsActive};
  --cds-text-on-color-disabled: ${lsText};
}
[data-carbon-theme='g100'], .cds--g100 {
  --cds-interactive: ${dp};
  --cds-button-primary: ${dp};
  --cds-button-primary-hover: ${dpHover};
  --cds-button-primary-active: ${dpActive};
  --cds-text-on-color: ${dpText};
  --cds-link-primary: ${dp};
  --cds-link-primary-hover: ${dpHover};
  --cds-focus: ${dp};
  --cds-border-interactive: ${dp};
  --cds-button-secondary: ${ds};
  --cds-button-secondary-hover: ${dsHover};
  --cds-button-secondary-active: ${dsActive};
  --cds-text-on-color-disabled: ${dsText};
}
`;
  }

  // Update <link rel="icon"> dynamically
  const href = branding.has_favicon && branding.favicon_url ? branding.favicon_url : '/favicon.svg';
  let link = document.querySelector('link[rel="icon"]') as HTMLLinkElement | null;
  if (!link) {
    link = document.createElement('link');
    link.rel = 'icon';
    document.head.appendChild(link);
  }
  if (link.getAttribute('href') !== href) {
    link.setAttribute('href', href);
    if (href === '/favicon.svg') {
      link.setAttribute('type', 'image/svg+xml');
    } else {
      link.removeAttribute('type');
    }
  }
}
