import { fetchEcho, type EchoResponse } from '../api';
import { clearChildren, copyWithFeedback, createIcon, el } from '../dom';

export interface EchoCardController {
  element: HTMLElement;
  refresh: () => Promise<void>;
}

export function createEchoCard(): EchoCardController {
  let activeAbort: AbortController | null = null;
  let latestIP = '';

  const copyBtn = el(
    'button',
    {
      className: 'btn btn--sm',
      attrs: { type: 'button', disabled: 'true', 'aria-label': '复制当前公网 IP' },
    },
    [createIcon('copy'), document.createTextNode('复制 IP')],
  );

  copyBtn.addEventListener('click', () => {
    if (latestIP) {
      void copyWithFeedback(copyBtn, latestIP, '复制 IP');
    }
  });

  const refreshBtn = el(
    'button',
    {
      className: 'btn btn--sm',
      attrs: { type: 'button', 'aria-label': '刷新连接指纹' },
    },
    [createIcon('refresh'), document.createTextNode('刷新')],
  );

  const body = el('div', { className: 'card-body', attrs: { 'aria-live': 'polite' } });

  const card = el('section', { className: 'bento-card bento-span-7', attrs: { 'aria-labelledby': 'heading-echo' } }, [
    el('div', { className: 'card-strip' }, [
      el('div', { className: 'card-strip-left' }, [
        el('span', { className: 'swiss-tag swiss-tag--klein', text: 'ECHO' }),
        el('h2', { className: 'card-heading', text: '连接指纹', attrs: { id: 'heading-echo' } }),
      ]),
      el('div', { className: 'card-strip-right' }, [copyBtn, refreshBtn]),
    ]),
    body,
  ]);

  function renderLoading(): void {
    clearChildren(body);
    body.appendChild(el('div', { className: 'skeleton-block' }));
    body.appendChild(el('div', { className: 'skeleton-block' }));
  }

  function renderError(message: string): void {
    clearChildren(body);
    body.appendChild(
      el('div', {
        className: 'state-msg state-msg--error',
        text: `读取失败：${message}`,
        attrs: { role: 'alert' },
      }),
    );
  }

  function formatPTRText(data: EchoResponse): string {
    if (data.ptr.length > 0) {
      return `PTR ${data.ptr.join(', ')} (${data.ptr_duration_ms} ms)`;
    }
    switch (data.ptr_status) {
      case 'skipped_non_public':
        return 'PTR —';
      case 'timeout':
        return 'PTR 超时';
      default:
        return `PTR 无记录 (${data.ptr_duration_ms} ms)`;
    }
  }

  function renderEcho(data: EchoResponse): void {
    latestIP = data.ip;
    copyBtn.removeAttribute('disabled');
    clearChildren(body);

    const hero = el('div', { className: 'ip-hero' }, [
      el('div', { className: 'ip-hero-top' }, [
        el('span', { className: 'ip-hero-label', text: 'CLIENT IP' }),
        el('span', { className: 'ip-hero-family', text: data.ip_family }),
      ]),
      el('div', { className: 'ip-hero-value', text: data.ip }),
      el('div', { className: 'ip-hero-ptr', text: formatPTRText(data) }),
    ]);

    const tlsDisplay = data.tls_version
      ? `${data.tls_version}${data.tls_cipher ? ` · ${data.tls_cipher}` : ''}`
      : '—';

    const kvGrid = el('div', { className: 'kv-grid' }, [
      createKVCell('端口', data.client_port || '—'),
      createKVCell('协议', data.http_proto || 'HTTP/1.1'),
      createKVCell('TLS', tlsDisplay),
      createKVCell('UTC', data.server_time_utc),
    ]);

    const uaCell = createKVCell('User-Agent', data.user_agent || '—');

    const headerRows = data.headers.map((entry) =>
      el('div', { className: 'header-row' }, [
        el('span', { className: 'header-key', text: entry.name }),
        el('span', { className: 'header-val', text: entry.value }),
      ]),
    );

    const drawer = el('details', { className: 'drawer' }, [
      el('summary', {
        className: 'drawer-summary',
        text: `Request Headers (${data.headers.length})`,
      }),
      el('div', { className: 'header-list' }, headerRows),
    ]);

    body.appendChild(hero);
    body.appendChild(kvGrid);
    body.appendChild(uaCell);
    body.appendChild(drawer);
  }

  async function refresh(): Promise<void> {
    if (activeAbort) {
      activeAbort.abort();
    }
    const controller = new AbortController();
    activeAbort = controller;
    refreshBtn.setAttribute('disabled', 'true');
    renderLoading();

    try {
      const data = await fetchEcho(controller.signal);
      if (controller.signal.aborted) return;
      renderEcho(data);
    } catch (err: unknown) {
      if (controller.signal.aborted) return;
      const msg = err instanceof Error ? err.message : '请求异常';
      renderError(msg);
    } finally {
      if (activeAbort === controller) {
        refreshBtn.removeAttribute('disabled');
        activeAbort = null;
      }
    }
  }

  refreshBtn.addEventListener('click', () => {
    void refresh();
  });

  return {
    element: card,
    refresh,
  };
}

function createKVCell(label: string, value: string): HTMLElement {
  return el('div', { className: 'kv-cell' }, [
    el('span', { className: 'kv-label', text: label }),
    el('span', { className: 'kv-value', text: value }),
  ]);
}
