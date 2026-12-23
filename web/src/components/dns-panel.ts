import {
  queryDNS,
  type DNSRecordType,
  type DNSResolverChoice,
  type DNSResponse,
} from '../api';
import { clearChildren, copyWithFeedback, createIcon, el } from '../dom';

const RECORD_TYPES: ReadonlyArray<DNSRecordType> = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'NS'];

const RESOLVER_OPTIONS: ReadonlyArray<{ value: DNSResolverChoice; label: string }> = [
  { value: 'system', label: '系统默认' },
  { value: '1.1.1.1', label: '1.1.1.1 (Cloudflare)' },
  { value: '8.8.8.8', label: '8.8.8.8 (Google)' },
];

const PRESET_DOMAINS: ReadonlyArray<string> = ['ignvex.cc', 'cloudflare.com', 'google.com'];

export function createDNSPanel(): HTMLElement {
  let activeAbort: AbortController | null = null;

  const latencyBadge = el('span', { className: 'badge', attrs: { hidden: 'true' } });

  const domainInput = el('input', {
    className: 'input-control',
    attrs: {
      id: 'dns-domain-input',
      type: 'text',
      name: 'domain',
      placeholder: 'net.ignvex.cc',
      maxlength: '253',
      autocomplete: 'off',
      spellcheck: 'false',
      required: 'true',
      value: 'ignvex.cc',
    },
  });

  const typeSelect = el(
    'select',
    { className: 'select-control', attrs: { id: 'dns-type-select', name: 'type' } },
    RECORD_TYPES.map((t) => el('option', { text: t, attrs: { value: t } })),
  );

  const resolverSelect = el(
    'select',
    { className: 'select-control', attrs: { id: 'dns-resolver-select', name: 'resolver' } },
    RESOLVER_OPTIONS.map((opt) => el('option', { text: opt.label, attrs: { value: opt.value } })),
  );

  const submitBtn = el(
    'button',
    { className: 'btn btn--primary', attrs: { type: 'submit' } },
    [document.createTextNode('查询')],
  );

  const form = el('form', { className: 'diag-form' }, [
    el('div', { className: 'field-group' }, [
      el('label', { className: 'field-label', text: '域名', attrs: { for: 'dns-domain-input' } }),
      domainInput,
    ]),
    el('div', { className: 'field-group field-group--compact' }, [
      el('label', { className: 'field-label', text: '类型', attrs: { for: 'dns-type-select' } }),
      typeSelect,
    ]),
    el('div', { className: 'field-group' }, [
      el('label', { className: 'field-label', text: 'Resolver', attrs: { for: 'dns-resolver-select' } }),
      resolverSelect,
    ]),
    el('div', { className: 'form-submit-wrap' }, [submitBtn]),
  ]);

  const presetChips = PRESET_DOMAINS.map((d) => {
    const btn = el('button', {
      className: 'chip',
      text: d,
      attrs: { type: 'button' },
    });
    btn.addEventListener('click', () => {
      domainInput.value = d;
      domainInput.focus();
    });
    return btn;
  });

  const presetBar = el('div', { className: 'preset-bar' }, presetChips);

  const outputHost = el('div', { attrs: { 'aria-live': 'polite' } }, [
    el('div', {
      className: 'state-msg',
      text: '输入域名查询解析记录',
    }),
  ]);

  function renderResult(data: DNSResponse): void {
    clearChildren(outputHost);

    latencyBadge.removeAttribute('hidden');
    latencyBadge.className = 'badge badge--ok';
    latencyBadge.textContent = `${data.duration_ms} ms`;

    const copyText = formatDNSCopyText(data);
    const copyBtn = el(
      'button',
      { className: 'btn btn--sm', attrs: { type: 'button' } },
      [createIcon('copy'), document.createTextNode('复制')],
    );
    copyBtn.addEventListener('click', () => {
      void copyWithFeedback(copyBtn, copyText, '复制');
    });

    const statusClass = data.records.length > 0 ? 'badge badge--ok' : 'badge badge--warn';
    const toolbar = el('div', { className: 'result-toolbar' }, [
      el('div', { className: 'preset-bar' }, [
        el('span', { className: statusClass, text: data.status }),
        el('span', { className: 'badge', text: data.resolver_label }),
        el('span', { className: 'badge', text: `${data.records.length}` }),
      ]),
      copyBtn,
    ]);

    if (data.records.length === 0) {
      outputHost.appendChild(
        el('div', { className: 'result-box' }, [
          toolbar,
          el('div', {
            className: 'state-msg',
            text: `无 ${data.record_type} 记录 (${data.status})`,
          }),
        ]),
      );
      return;
    }

    const listItems = data.records.map((rec) => {
      const valueStr = rec.priority !== undefined ? `[${rec.priority}] ${rec.value}` : rec.value;
      return el('li', { className: 'record-item' }, [
        el('span', { className: 'record-type-pill', text: rec.type }),
        el('span', { text: valueStr }),
      ]);
    });

    outputHost.appendChild(
      el('div', { className: 'result-box' }, [
        toolbar,
        el('ul', { className: 'record-list' }, listItems),
      ]),
    );
  }

  form.addEventListener('submit', async (ev: SubmitEvent) => {
    ev.preventDefault();
    const domain = domainInput.value.trim();
    if (!domain) {
      domainInput.focus();
      return;
    }

    if (activeAbort) {
      activeAbort.abort();
    }
    const controller = new AbortController();
    activeAbort = controller;

    submitBtn.setAttribute('disabled', 'true');
    submitBtn.textContent = '查询中';
    latencyBadge.removeAttribute('hidden');
    latencyBadge.className = 'badge badge--info';
    latencyBadge.textContent = '...';
    clearChildren(outputHost);
    outputHost.appendChild(el('div', { className: 'skeleton-block' }));

    try {
      const recordType = (typeSelect.value as DNSRecordType) || 'A';
      const resolver = (resolverSelect.value as DNSResolverChoice) || 'system';
      const res = await queryDNS({ domain, type: recordType, resolver }, controller.signal);
      if (controller.signal.aborted) return;
      renderResult(res);
    } catch (err: unknown) {
      if (controller.signal.aborted) return;
      latencyBadge.className = 'badge badge--danger';
      latencyBadge.textContent = 'ERR';
      clearChildren(outputHost);
      const msg = err instanceof Error ? err.message : '查询失败';
      outputHost.appendChild(
        el('div', { className: 'state-msg state-msg--error', text: msg, attrs: { role: 'alert' } }),
      );
    } finally {
      if (activeAbort === controller) {
        submitBtn.removeAttribute('disabled');
        submitBtn.textContent = '查询';
        activeAbort = null;
      }
    }
  });

  return el('section', { className: 'bento-card bento-span-6', attrs: { 'aria-labelledby': 'heading-dns' } }, [
    el('div', { className: 'card-strip' }, [
      el('div', { className: 'card-strip-left' }, [
        el('span', { className: 'swiss-tag swiss-tag--amber', text: 'DNS' }),
        el('h2', { className: 'card-heading', text: 'DNS 查询', attrs: { id: 'heading-dns' } }),
      ]),
      el('div', { className: 'card-strip-right' }, [latencyBadge]),
    ]),
    el('div', { className: 'card-body' }, [form, presetBar, outputHost]),
  ]);
}

function formatDNSCopyText(data: DNSResponse): string {
  const lines = [
    `; ${data.domain} (${data.record_type}) @ ${data.resolver_label} — ${data.status} (${data.duration_ms} ms)`,
  ];
  for (const r of data.records) {
    const prio = r.priority !== undefined ? `${r.priority} ` : '';
    lines.push(`${data.domain}.\tIN\t${r.type}\t${prio}${r.value}`);
  }
  return lines.join('\n');
}
