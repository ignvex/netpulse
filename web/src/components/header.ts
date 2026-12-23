import { createIcon, el } from '../dom';
import type { RouteKey } from '../router';

export type ThemeMode = 'system' | 'light' | 'dark';

const THEME_STORAGE_KEY = 'netpulse-theme';

export function loadSavedTheme(): ThemeMode {
  try {
    const v = window.localStorage.getItem(THEME_STORAGE_KEY);
    if (v === 'light' || v === 'dark' || v === 'system') {
      return v;
    }
  } catch {
    // Storage restricted in private contexts
  }
  return 'system';
}

export function applyTheme(mode: ThemeMode): void {
  const root = document.documentElement;
  if (mode === 'system') {
    root.removeAttribute('data-theme');
  } else {
    root.setAttribute('data-theme', mode);
  }
  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, mode);
  } catch {
    // Ignore storage write errors
  }
}

function themeLabel(mode: ThemeMode): string {
  switch (mode) {
    case 'light':
      return '暖纸浅色';
    case 'dark':
      return '炭纸深色';
    default:
      return '跟随系统';
  }
}

function nextTheme(current: ThemeMode): ThemeMode {
  if (current === 'system') return 'light';
  if (current === 'light') return 'dark';
  return 'system';
}

export interface HeaderController {
  element: HTMLElement;
  setActiveRoute: (key: RouteKey) => void;
}

export function createHeader(initialTheme: ThemeMode): HeaderController {
  let currentTheme: ThemeMode = initialTheme;

  const brand = el('a', { className: 'brand', attrs: { href: '/', 'data-nav': 'true' } }, [
    el('span', { className: 'brand-mark', attrs: { 'aria-hidden': 'true' } }, [
      el('span', { className: 'brand-cell--blue' }),
      el('span', { className: 'brand-cell--paper' }),
      el('span', { className: 'brand-cell--terra' }),
      el('span', { className: 'brand-cell--green' }),
    ]),
    el('span', { className: 'brand-text' }, [
      el('span', { className: 'brand-title', text: 'NetPulse' }),
      el('span', { className: 'brand-domain', text: 'net.ignvex.cc' }),
    ]),
  ]);

  const tabSpecs: ReadonlyArray<{ key: RouteKey; href: string; label: string }> = [
    { key: 'overview', href: '/', label: '总览台' },
    { key: 'dns', href: '/dns', label: 'DNS 诊断' },
    { key: 'tls', href: '/tls', label: 'TLS 证书链' },
    { key: 'ping', href: '/ping', label: 'RTT 探针' },
  ];

  const tabMap = new Map<RouteKey, HTMLAnchorElement>();
  const tabLinks = tabSpecs.map((spec) => {
    const link = el('a', {
      className: 'nav-tab',
      text: spec.label,
      attrs: { href: spec.href, 'data-nav': 'true' },
    });
    tabMap.set(spec.key, link);
    return link;
  });

  const nav = el(
    'nav',
    { className: 'nav-tabs', attrs: { 'aria-label': '诊断模块导航' } },
    tabLinks,
  );

  const themeText = el('span', { text: themeLabel(currentTheme) });
  const themeBtn = el(
    'button',
    {
      className: 'btn btn--sm',
      attrs: {
        type: 'button',
        'aria-label': '切换纸质深浅主题',
        title: '切换主题：跟随系统 / 暖纸浅色 / 炭纸深色',
      },
    },
    [createIcon('theme'), themeText],
  );

  themeBtn.addEventListener('click', () => {
    currentTheme = nextTheme(currentTheme);
    applyTheme(currentTheme);
    themeText.textContent = themeLabel(currentTheme);
  });

  const workbenchLink = el(
    'a',
    {
      className: 'btn btn--sm btn--workbench',
      text: 'Workbench ->',
      attrs: {
        href: 'https://www.ignvex.cc',
        target: '_blank',
        rel: 'noopener noreferrer',
      },
    },
  );

  const headerEl = el('header', { className: 'topbar' }, [
    el('div', { className: 'topbar-inner' }, [
      brand,
      nav,
      el('div', { className: 'topbar-actions' }, [themeBtn, workbenchLink]),
    ]),
  ]);

  return {
    element: headerEl,
    setActiveRoute(key: RouteKey): void {
      for (const [tabKey, link] of tabMap.entries()) {
        if (tabKey === key) {
          link.classList.add('nav-tab--active');
          link.setAttribute('aria-current', 'page');
        } else {
          link.classList.remove('nav-tab--active');
          link.removeAttribute('aria-current');
        }
      }
    },
  };
}
