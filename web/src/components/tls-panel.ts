import { queryTLSCheck, type AllowedTLSPort, type TLSCheckResponse } from '../api';
import { clearChildren, copyWithFeedback, createIcon, el, svgEl } from '../dom';

const PORT_OPTIONS: ReadonlyArray<{ port: AllowedTLSPort; label: string }> = [
  { port: 443, label: '443 (HTTPS)' },
  { port: 8443, label: '8443 (HTTPS)' },
  { port: 853, label: '853 (DoT)' },
  { port: 465, label: '465 (SMTPS)' },
  { port: 993, label: '993 (IMAPS)' },
];

const PRESET_HOSTS: ReadonlyArray<{ host: string; port: AllowedTLSPort; label: string }> = [
  { host: 'cloudflare.com', port: 443, label: 'cloudflare.com:443' },
  { host: 'dns.google', port: 853, label: 'dns.google:853' },
  { host: 'one.one.one.one', port: 853, label: 'one.one.one.one:853' },
];

export function createTLSPanel(): HTMLElement {
  let activeAbort: AbortController | null = null;

  const latencyBadge = el('span', { className: 'badge', attrs: { hidden: 'true' } });

  const hostInput = el('input', {
    className: 'input-control',
    attrs: {
      id: 'tls-host-input',
      type: 'text',
      name: 'host',
      placeholder: 'net.ignvex.cc',
      maxlength: '253',
      autocomplete: 'off',
      spellcheck: 'false',
      required: 'true',
      value: 'cloudflare.com',
    },
  });

  const portSelect = el(
    'select',
    { className: 'select-control', attrs: { id: 'tls-port-select', name: 'port' } },
    PORT_OPTIONS.map((p) => el('option', { text: p.label, attrs: { value: String(p.port) } })),
  );

  const submitBtn = el(
    'button',
    { className: 'btn btn--primary', attrs: { type: 'submit' } },
    [document.createTextNode('检查')],
  );

  const form = el('form', { className: 'diag-form' }, [
    el('div', { className: 'field-group' }, [
      el('label', { className: 'field-label', text: '主机名', attrs: { for: 'tls-host-input' } }),
      hostInput,
    ]),
    el('div', { className: 'field-group field-group--compact' }, [
      el('label', { className: 'field-label', text: '端口', attrs: { for: 'tls-port-select' } }),
      portSelect,
    ]),
    el('div', { className: 'form-submit-wrap' }, [submitBtn]),
  ]);

  const presetChips = PRESET_HOSTS.map((item) => {
    const btn = el('button', {
      className: 'chip',
      text: item.label,
      attrs: { type: 'button' },
    });
    btn.addEventListener('click', () => {
      hostInput.value = item.host;
      portSelect.value = String(item.port);
      hostInput.focus();
    });
    return btn;
  });

  const presetBar = el('div', { className: 'preset-bar' }, presetChips);

  const outputHost = el('div', { attrs: { 'aria-live': 'polite' } }, [
    el('div', {
      className: 'state-msg',
      text: '输入主机名检查证书链与握手参数',
    }),
  ]);

  function renderTLSResult(data: TLSCheckResponse): void {
    clearChildren(outputHost);

    latencyBadge.removeAttribute('hidden');
    latencyBadge.className = 'badge badge--ok';
    latencyBadge.textContent = `${data.duration_ms} ms`;

    const verifyClass = data.verified ? 'badge badge--ok' : 'badge badge--danger';
    const verifyText = data.verified ? 'VALID' : 'INVALID';

    const copySummaryBtn = el(
      'button',
      { className: 'btn btn--sm', attrs: { type: 'button' } },
      [createIcon('copy'), document.createTextNode('复制')],
    );
    copySummaryBtn.addEventListener('click', () => {
      void copyWithFeedback(copySummaryBtn, formatTLSCopyText(data), '复制');
    });

    const toolbar = el('div', { className: 'result-toolbar' }, [
      el('div', { className: 'preset-bar' }, [
        el('span', { className: verifyClass, text: verifyText }),
        el('span', { className: 'badge', text: data.tls_version }),
        el('span', { className: 'badge', text: data.alpn ? `ALPN ${data.alpn}` : 'ALPN —' }),
      ]),
      copySummaryBtn,
    ]);

    const expiryBlock = buildExpiryBar(data.days_remaining, data.not_before, data.not_after);

    const specGrid = el('div', { className: 'kv-grid' }, [
      createSpec('Subject', data.subject_cn || data.subject),
      createSpec('Issuer', data.issuer_cn || data.issuer_org || data.issuer),
      createSpec('远端 IP', data.remote_addr || `${data.host}:${data.port}`),
      createSpec('Cipher', data.cipher_suite),
    ]);

    const copyFpBtn = el(
      'button',
      { className: 'btn btn--sm', attrs: { type: 'button' } },
      [createIcon('copy'), document.createTextNode('复制指纹')],
    );
    copyFpBtn.addEventListener('click', () => {
      void copyWithFeedback(copyFpBtn, data.fingerprint_sha256, '复制指纹');
    });

    const fpBox = el('div', { className: 'kv-cell' }, [
      el('div', { className: 'result-toolbar' }, [
        el('span', { className: 'kv-label', text: 'SHA-256' }),
        copyFpBtn,
      ]),
      el('span', { className: 'kv-value', text: data.fingerprint_sha256 }),
    ]);

    const sanPills = data.sans.map((s) => el('span', { className: 'san-pill', text: s }));
    const sanLabel =
      data.total_sans > data.sans.length
        ? `SAN (${data.sans.length}/${data.total_sans})`
        : `SAN (${data.total_sans})`;

    const sanBox = el('div', { className: 'kv-cell' }, [
      el('span', { className: 'kv-label', text: sanLabel }),
      el('div', { className: 'san-cloud' }, sanPills),
    ]);

    const chainNodes = data.chain.map((node, idx) =>
      el('div', { className: 'chain-node' }, [
        el('div', {
          className: 'chain-node-title',
          text: `#${idx + 1} ${node.is_ca ? '[CA] ' : '[Leaf] '}${node.subject}`,
        }),
        el('div', {
          className: 'chain-node-sub',
          text: `Issuer: ${node.issuer} · ${node.not_after.slice(0, 10)}`,
        }),
      ]),
    );

    const chainDrawer = el('details', { className: 'drawer' }, [
      el('summary', { className: 'drawer-summary', text: `证书链 (${data.chain.length})` }),
      el('div', { className: 'header-list' }, [el('div', { className: 'chain-list' }, chainNodes)]),
    ]);

    const boxChildren: HTMLElement[] = [toolbar];
    if (!data.verified && data.verify_note) {
      boxChildren.push(
        el('div', {
          className: 'state-msg state-msg--error',
          text: data.verify_note,
        }),
      );
    }
    boxChildren.push(expiryBlock, specGrid, fpBox, sanBox, chainDrawer);

    outputHost.appendChild(el('div', { className: 'result-box' }, boxChildren));
  }

  form.addEventListener('submit', async (ev: SubmitEvent) => {
    ev.preventDefault();
    const host = hostInput.value.trim();
    if (!host) {
      hostInput.focus();
      return;
    }

    if (activeAbort) {
      activeAbort.abort();
    }
    const controller = new AbortController();
    activeAbort = controller;

    submitBtn.setAttribute('disabled', 'true');
    submitBtn.textContent = '握手中';
    latencyBadge.removeAttribute('hidden');
    latencyBadge.className = 'badge badge--info';
    latencyBadge.textContent = '...';
    clearChildren(outputHost);
    outputHost.appendChild(el('div', { className: 'skeleton-block' }));

    try {
      const portNum = Number(portSelect.value) as AllowedTLSPort;
      const res = await queryTLSCheck({ host, port: portNum }, controller.signal);
      if (controller.signal.aborted) return;
      renderTLSResult(res);
    } catch (err: unknown) {
      if (controller.signal.aborted) return;
      latencyBadge.className = 'badge badge--danger';
      latencyBadge.textContent = 'ERR';
      clearChildren(outputHost);
      const msg = err instanceof Error ? err.message : '握手失败';
      outputHost.appendChild(
        el('div', { className: 'state-msg state-msg--error', text: msg, attrs: { role: 'alert' } }),
      );
    } finally {
      if (activeAbort === controller) {
        submitBtn.removeAttribute('disabled');
        submitBtn.textContent = '检查';
        activeAbort = null;
      }
    }
  });

  return el('section', { className: 'bento-card bento-span-6', attrs: { 'aria-labelledby': 'heading-tls' } }, [
    el('div', { className: 'card-strip' }, [
      el('div', { className: 'card-strip-left' }, [
        el('span', { className: 'swiss-tag swiss-tag--terracotta', text: 'TLS' }),
        el('h2', { className: 'card-heading', text: 'TLS 证书链', attrs: { id: 'heading-tls' } }),
      ]),
      el('div', { className: 'card-strip-right' }, [latencyBadge]),
    ]),
    el('div', { className: 'card-body' }, [form, presetBar, outputHost]),
  ]);
}

function buildExpiryBar(daysRemaining: number, notBefore: string, notAfter: string): HTMLElement {
  const totalWidth = 360;
  const ratio = daysRemaining <= 0 ? 1 : Math.min(1, Math.max(0.04, daysRemaining / 90));
  const fillWidth = Math.round(totalWidth * ratio);

  let fillClass = 'expiry-fill--ok';
  let badgeClass = 'badge badge--ok';
  let dayText = `剩余 ${daysRemaining} 天`;

  if (daysRemaining < 0) {
    fillClass = 'expiry-fill--danger';
    badgeClass = 'badge badge--danger';
    dayText = `已过期 ${Math.abs(daysRemaining)} 天`;
  } else if (daysRemaining <= 14) {
    fillClass = 'expiry-fill--danger';
    badgeClass = 'badge badge--danger';
  } else if (daysRemaining <= 30) {
    fillClass = 'expiry-fill--warn';
    badgeClass = 'badge badge--warn';
  }

  const barSvg = svgEl(
    'svg',
    {
      viewBox: `0 0 ${totalWidth} 10`,
      class: 'expiry-svg',
      role: 'img',
      'aria-label': dayText,
    },
    [
      svgEl('rect', { x: '0', y: '0', width: String(totalWidth), height: '10', rx: '3', class: 'expiry-track' }),
      svgEl('rect', { x: '0', y: '0', width: String(fillWidth), height: '10', rx: '3', class: fillClass }),
    ],
  );

  return el('div', { className: 'expiry-panel' }, [
    el('div', { className: 'expiry-header' }, [
      el('span', { className: 'kv-label', text: '有效期' }),
      el('span', { className: badgeClass, text: dayText }),
    ]),
    barSvg,
    el('div', {
      className: 'preset-caption mono',
      text: `${notBefore.slice(0, 10)} → ${notAfter.slice(0, 10)} UTC`,
    }),
  ]);
}

function createSpec(label: string, value: string): HTMLElement {
  return el('div', { className: 'kv-cell' }, [
    el('span', { className: 'kv-label', text: label }),
    el('span', { className: 'kv-value', text: value }),
  ]);
}

function formatTLSCopyText(data: TLSCheckResponse): string {
  return [
    `Host: ${data.host}:${data.port} (${data.remote_addr})`,
    `TLS: ${data.tls_version} | Cipher: ${data.cipher_suite} | ALPN: ${data.alpn || 'none'}`,
    `Verified: ${data.verified}${data.verify_note ? ` (${data.verify_note})` : ''}`,
    `Subject: ${data.subject}`,
    `Issuer: ${data.issuer}`,
    `Validity: ${data.not_before} -> ${data.not_after} (${data.days_remaining}d)`,
    `SHA-256: ${data.fingerprint_sha256}`,
  ].join('\n');
}
