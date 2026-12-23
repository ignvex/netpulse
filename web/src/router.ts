export type RouteKey = 'overview' | 'dns' | 'tls' | 'ping' | 'not-found';

export interface RouteMatch {
  key: RouteKey;
  path: string;
}

export type RouteListener = (match: RouteMatch) => void;

export function resolveRoute(pathname: string): RouteMatch {
  const normalized = normalizePathname(pathname);
  switch (normalized) {
    case '/':
      return { key: 'overview', path: '/' };
    case '/dns':
      return { key: 'dns', path: '/dns' };
    case '/tls':
      return { key: 'tls', path: '/tls' };
    case '/ping':
      return { key: 'ping', path: '/ping' };
    default:
      return { key: 'not-found', path: normalized };
  }
}

function normalizePathname(raw: string): string {
  if (!raw || raw === '/') {
    return '/';
  }
  return raw.endsWith('/') ? raw.slice(0, -1) : raw;
}

export class LightweightRouter {
  private readonly listeners: Set<RouteListener> = new Set();

  public constructor() {
    window.addEventListener('popstate', () => {
      this.notify();
    });

    document.addEventListener('click', (ev: MouseEvent) => {
      if (ev.defaultPrevented || ev.button !== 0 || ev.metaKey || ev.ctrlKey || ev.shiftKey || ev.altKey) {
        return;
      }
      const target = ev.target instanceof Element ? ev.target.closest('a[data-nav]') : null;
      if (!(target instanceof HTMLAnchorElement)) {
        return;
      }
      const href = target.getAttribute('href');
      if (!href || !href.startsWith('/')) {
        return;
      }
      ev.preventDefault();
      this.navigate(href);
    });
  }

  public current(): RouteMatch {
    return resolveRoute(window.location.pathname);
  }

  public navigate(path: string): void {
    const normalized = normalizePathname(path);
    if (normalizePathname(window.location.pathname) === normalized) {
      return;
    }
    window.history.pushState(null, '', normalized);
    this.notify();
  }

  public subscribe(fn: RouteListener): () => void {
    this.listeners.add(fn);
    return () => {
      this.listeners.delete(fn);
    };
  }

  private notify(): void {
    const match = this.current();
    for (const listener of this.listeners) {
      listener(match);
    }
  }
}
