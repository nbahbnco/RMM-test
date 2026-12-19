// Monospace font picker support. All candidate families are SIL OFL 1.1 and
// self-hosted (zero-CDN): Intel One Mono, Cascadia Mono (Microsoft),
// Inconsolata, IBM Plex Mono (npm @ibm/plex-mono) and JetBrains Mono.
// The choice persists in localStorage and is bridged into CSS through the
// --rmm-mono-font custom property (see styles/app.css).

const FALLBACK = 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace';

export interface MonoFontOption {
  id: string;
  label: string;
  stack: string;
}

export const MONO_FONTS: MonoFontOption[] = [
  { id: 'intel-one-mono', label: 'Intel One Mono', stack: `'Intel One Mono', ${FALLBACK}` },
  { id: 'cascadia-mono', label: 'Cascadia Mono', stack: `'Cascadia Mono', ${FALLBACK}` },
  { id: 'inconsolata', label: 'Inconsolata', stack: `'Inconsolata', ${FALLBACK}` },
  { id: 'ibm-plex-mono', label: 'IBM Plex Mono', stack: `'IBM Plex Mono', ${FALLBACK}` },
  { id: 'jetbrains-mono', label: 'JetBrains Mono', stack: `'JetBrains Mono', ${FALLBACK}` },
];

const STORAGE_KEY = 'rmm_mono_font';

export function getMonoFontId(): string {
  try {
    const stored = localStorage.getItem(STORAGE_KEY);
    if (stored && MONO_FONTS.some((f) => f.id === stored)) return stored;
  } catch {
    // storage unavailable (private mode etc.) — fall through to the default
  }
  return MONO_FONTS[0].id;
}

export function getMonoFontStack(id?: string): string {
  const font = MONO_FONTS.find((f) => f.id === (id ?? getMonoFontId()));
  return font?.stack ?? MONO_FONTS[0].stack;
}

export function applyMonoFont(id?: string): void {
  const resolved = id ?? getMonoFontId();
  document.documentElement.style.setProperty('--rmm-mono-font', getMonoFontStack(resolved));
}

export function setMonoFont(id: string): void {
  try {
    localStorage.setItem(STORAGE_KEY, id);
  } catch {
    // ignore persistence failure; the CSS variable is still applied
  }
  applyMonoFont(id);
}