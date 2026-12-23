import './styles/tokens.css';
import './styles/layout.css';
import './styles/components.css';

import { createDNSPanel } from './components/dns-panel';
import { createEchoCard } from './components/echo-card';
import { applyTheme, createHeader, loadSavedTheme } from './components/header';
import { createNotFoundView } from './components/not-found';
import { createRTTProbe } from './components/rtt-probe';
import { createTLSPanel } from './components/tls-panel';
import { clearChildren, el } from './dom';
import { LightweightRouter, type RouteMatch } from './router';

function bootstrap(): void {
  const initialTheme = loadSavedTheme();
  applyTheme(initialTheme);

  const root = document.getElementById('app');
  if (!root) {
    return;
  }

  const router = new LightweightRouter();
  const header = createHeader(initialTheme);

  const echoCard = createEchoCard();
  const rttProbe = createRTTProbe();
  const dnsPanel = createDNSPanel();
  const tlsPanel = createTLSPanel();

  let echoLoadedOnce = false;
  let rttStartedOnce = false;

  const mainContainer = el('main', { className: 'main-container', attrs: { id: 'main-content' } });

  const footer = el('footer', { className: 'footer' }, [
    el('div', { className: 'footer-inner' }, [
      el('span', { className: 'mono', text: '© 2026 - now ignvex' }),
      el('span', { className: 'mono', text: 'net.ignvex.cc' }),
    ]),
  ]);

  const shell = el('div', { className: 'shell' }, [header.element, mainContainer, footer]);
  clearChildren(root);
  root.appendChild(shell);

  function renderRoute(match: RouteMatch): void {
    header.setActiveRoute(match.key);
    clearChildren(mainContainer);

    if (match.key === 'not-found') {
      document.title = '404 — NetPulse';
      rttProbe.stop();
      mainContainer.appendChild(createNotFoundView(match.path));
      return;
    }

    const titles: Record<Exclude<RouteMatch['key'], 'not-found'>, string> = {
      overview: 'NetPulse',
      dns: 'DNS 查询 — NetPulse',
      tls: 'TLS 证书链 — NetPulse',
      ping: 'RTT 探针 — NetPulse',
    };

    const docTitle = titles[match.key];
    document.title = docTitle;
    mainContainer.appendChild(el('h1', { className: 'sr-only', text: docTitle }));

    if (match.key === 'overview') {
      echoCard.element.className = 'bento-card bento-span-7';
      rttProbe.element.className = 'bento-card bento-span-5';
      dnsPanel.className = 'bento-card bento-span-6';
      tlsPanel.className = 'bento-card bento-span-6';

      const grid = el('div', { className: 'bento-grid bento-grid--overview' }, [
        echoCard.element,
        rttProbe.element,
        dnsPanel,
        tlsPanel,
      ]);
      mainContainer.appendChild(grid);

      if (!echoLoadedOnce) {
        echoLoadedOnce = true;
        void echoCard.refresh();
      }
      if (!rttStartedOnce) {
        rttStartedOnce = true;
        void rttProbe.startSeries();
      }
      return;
    }

    const singleGrid = el('div', { className: 'bento-grid bento-grid--single' });
    if (match.key === 'dns') {
      dnsPanel.className = 'bento-card bento-span-12';
      singleGrid.appendChild(dnsPanel);
    } else if (match.key === 'tls') {
      tlsPanel.className = 'bento-card bento-span-12';
      singleGrid.appendChild(tlsPanel);
    } else if (match.key === 'ping') {
      rttProbe.element.className = 'bento-card bento-span-12';
      singleGrid.appendChild(rttProbe.element);
      if (!rttStartedOnce) {
        rttStartedOnce = true;
        void rttProbe.startSeries();
      }
    }
    mainContainer.appendChild(singleGrid);
  }

  router.subscribe(renderRoute);
  renderRoute(router.current());
}

bootstrap();
