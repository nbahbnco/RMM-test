export class ApiError extends Error {
  status: number;
  loginRequired: boolean;

  constructor(message: string, status: number, loginRequired = false) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.loginRequired = loginRequired;
  }
}

let onAuthRequired: (() => void) | null = null;

export function registerAuthRequiredHandler(fn: (() => void) | null) {
  onAuthRequired = fn;
}

export async function apiJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers || {});
  if (init?.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const res = await fetch(url, {
    credentials: 'same-origin',
    ...init,
    headers,
  });

  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }

  if (!res.ok) {
    const obj = typeof data === 'object' && data !== null ? (data as Record<string, unknown>) : null;
    const msg =
      (obj && typeof obj.error === 'string' && obj.error) ||
      (typeof data === 'string' && data) ||
      `HTTP ${res.status}`;
    const loginRequired = res.status === 401 && Boolean(obj?.login_required);
    if (loginRequired && onAuthRequired) {
      onAuthRequired();
    }
    throw new ApiError(msg, res.status, loginRequired);
  }

  return data as T;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-';
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let v = bytes / 1024;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v >= 10 ? 1 : 2)} ${units[i]}`;
}

export function formatRelativeTime(iso?: string): string {
  if (!iso) return '-';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const diffSec = Math.floor((Date.now() - d.getTime()) / 1000);
  if (diffSec < 60) return `${Math.max(0, diffSec)}s ago`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return d.toLocaleDateString() + ' ' + d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}
