import { fetchPingSample } from '../api';
import { clearChildren, createIcon, el, svgEl } from '../dom';

const SAMPLE_TARGET = 16;
const SAMPLE_INTERVAL_MS = 230;

export interface RTTProbeController {
  element: HTMLElement;
  startSeries: () => Promise<void>;
  stop: () => void;
}

interface RTTStats {
  latest: number;
  min: number;
  mean: number;
  jitter: number;
}

export function createRTTProbe(): RTTProbeController {
  let runAbort: AbortController | null = null;
  let running = false;
  const samples: number[] = [];

  const statusBadge = el('span', { className: 'badge', attrs: { hidden: 'true' } });
  const actionLabel = el('span', { text: '采样 16x' });
  const actionBtn = el(
    'button',
    {
      className: 'btn btn--sm',
      attrs: { type: 'button', 'aria-label': '启动 HTTP RTT 采样' },
    },
    [createIcon('play'), actionLabel],
  );

  const statLatest = el('div', { className: 'stat-num', text: '—' });
  const statMin = el('div', { className: 'stat-num', text: '—' });
  const statMean = el('div', { className: 'stat-num', text: '—' });
  const statJitter = el('div', { className: 'stat-num', text: '—' });

  const statsRow = el('div', { className: 'rtt-stats' }, [
    el('div', { className: 'stat-tile stat-tile--highlight' }, [
      el('div', { className: 'stat-label', text: '当前' }),
      statLatest,
    ]),
    el('div', { className: 'stat-tile' }, [
      el('div', { className: 'stat-label', text: 'Min' }),
      statMin,
    ]),
    el('div', { className: 'stat-tile' }, [
      el('div', { className: 'stat-label', text: 'Mean' }),
      statMean,
    ]),
    el('div', { className: 'stat-tile' }, [
      el('div', { className: 'stat-label', text: 'Jitter' }),
      statJitter,
    ]),
  ]);

  const chartHost = el('div', { className: 'chart-frame' });
  const errorBox = el('div', { className: 'state-msg state-msg--error', attrs: { hidden: 'true', role: 'alert' } });

  renderChart(chartHost, samples);

  const card = el('section', { className: 'bento-card bento-span-5', attrs: { 'aria-labelledby': 'heading-rtt' } }, [
    el('div', { className: 'card-strip' }, [
      el('div', { className: 'card-strip-left' }, [
        el('span', { className: 'swiss-tag swiss-tag--forest', text: 'RTT' }),
        el('h2', { className: 'card-heading', text: 'HTTP 延迟与抖动', attrs: { id: 'heading-rtt' } }),
      ]),
      el('div', { className: 'card-strip-right' }, [statusBadge, actionBtn]),
    ]),
    el('div', { className: 'card-body' }, [statsRow, chartHost, errorBox]),
  ]);

  function stop(): void {
    if (runAbort) {
      runAbort.abort();
      runAbort = null;
    }
    running = false;
    actionBtn.removeAttribute('disabled');
    actionLabel.textContent = '重测';
  }

  function updateStatsUI(): void {
    const computed = computeStats(samples);
    if (!computed) {
      statLatest.textContent = '—';
      statMin.textContent = '—';
      statMean.textContent = '—';
      statJitter.textContent = '—';
      return;
    }
    statLatest.textContent = `${computed.latest.toFixed(1)} ms`;
    statMin.textContent = `${computed.min.toFixed(1)} ms`;
    statMean.textContent = `${computed.mean.toFixed(1)} ms`;
    statJitter.textContent = `${computed.jitter.toFixed(1)} ms`;
  }

  async function startSeries(): Promise<void> {
    if (running) {
      stop();
    }
    const controller = new AbortController();
    runAbort = controller;
    running = true;
    samples.length = 0;
    errorBox.setAttribute('hidden', 'true');
    actionBtn.setAttribute('disabled', 'true');
    actionLabel.textContent = '采样中';
    statusBadge.removeAttribute('hidden');
    statusBadge.className = 'badge badge--info';
    updateStatsUI();
    renderChart(chartHost, samples);

    try {
      for (let i = 0; i < SAMPLE_TARGET; i += 1) {
        if (controller.signal.aborted) return;
        statusBadge.textContent = `${i + 1}/${SAMPLE_TARGET}`;

        const { rttMs } = await fetchPingSample(controller.signal);
        if (controller.signal.aborted) return;

        samples.push(rttMs);
        updateStatsUI();
        renderChart(chartHost, samples);

        if (i + 1 < SAMPLE_TARGET) {
          await sleepAbortable(SAMPLE_INTERVAL_MS, controller.signal);
        }
      }

      statusBadge.className = 'badge badge--ok';
      statusBadge.textContent = `${SAMPLE_TARGET}/${SAMPLE_TARGET}`;
    } catch (err: unknown) {
      if (controller.signal.aborted) return;
      statusBadge.className = 'badge badge--danger';
      statusBadge.textContent = '中断';
      errorBox.removeAttribute('hidden');
      errorBox.textContent = err instanceof Error ? err.message : '采样中断';
    } finally {
      if (runAbort === controller) {
        running = false;
        runAbort = null;
        actionBtn.removeAttribute('disabled');
        actionLabel.textContent = '重测';
      }
    }
  }

  actionBtn.addEventListener('click', () => {
    void startSeries();
  });

  return {
    element: card,
    startSeries,
    stop,
  };
}

function computeStats(values: ReadonlyArray<number>): RTTStats | null {
  const first = values[0];
  if (first === undefined) {
    return null;
  }
  let min = first;
  let sum = 0;
  let deltaSum = 0;

  for (let i = 0; i < values.length; i += 1) {
    const v = values[i] ?? first;
    if (v < min) min = v;
    sum += v;
    if (i > 0) {
      const prev = values[i - 1] ?? v;
      deltaSum += Math.abs(v - prev);
    }
  }

  const latest = values[values.length - 1] ?? first;
  const mean = sum / values.length;
  const jitter = values.length > 1 ? deltaSum / (values.length - 1) : 0;

  return { latest, min, mean, jitter };
}

function renderChart(container: HTMLElement, values: ReadonlyArray<number>): void {
  clearChildren(container);

  const width = 440;
  const height = 140;
  const padLeft = 38;
  const padRight = 10;
  const padTop = 12;
  const padBottom = 20;
  const plotW = width - padLeft - padRight;
  const plotH = height - padTop - padBottom;

  const maxVal = Math.max(20, ...values.map((v) => Math.ceil(v * 1.15)));
  const midVal = Math.round(maxVal / 2);

  const children: SVGElement[] = [
    svgEl('line', {
      x1: String(padLeft),
      y1: String(padTop),
      x2: String(width - padRight),
      y2: String(padTop),
      class: 'rtt-grid-line',
    }),
    svgEl('line', {
      x1: String(padLeft),
      y1: String(padTop + plotH / 2),
      x2: String(width - padRight),
      y2: String(padTop + plotH / 2),
      class: 'rtt-grid-line',
    }),
    svgEl('line', {
      x1: String(padLeft),
      y1: String(padTop + plotH),
      x2: String(width - padRight),
      y2: String(padTop + plotH),
      class: 'rtt-grid-line',
    }),
  ];

  const topLabel = svgEl('text', { x: '2', y: String(padTop + 4), class: 'rtt-axis-label' });
  topLabel.textContent = `${maxVal}ms`;
  const midLabel = svgEl('text', { x: '2', y: String(padTop + plotH / 2 + 3), class: 'rtt-axis-label' });
  midLabel.textContent = `${midVal}ms`;
  const botLabel = svgEl('text', { x: '2', y: String(padTop + plotH + 3), class: 'rtt-axis-label' });
  botLabel.textContent = '0ms';
  children.push(topLabel, midLabel, botLabel);

  const slotW = plotW / SAMPLE_TARGET;
  const barW = Math.max(6, slotW - 6);
  const points: string[] = [];
  const dots: SVGElement[] = [];

  for (let i = 0; i < values.length; i += 1) {
    const val = values[i] ?? 0;
    const ratio = Math.min(1, Math.max(0.02, val / maxVal));
    const barH = ratio * plotH;
    const x = padLeft + i * slotW + 3;
    const y = padTop + (plotH - barH);

    children.push(
      svgEl('rect', {
        x: x.toFixed(1),
        y: y.toFixed(1),
        width: barW.toFixed(1),
        height: barH.toFixed(1),
        rx: '2',
        class: i === values.length - 1 ? 'rtt-bar rtt-bar--latest' : 'rtt-bar',
      }),
    );

    const cx = x + barW / 2;
    const cy = y;
    points.push(`${cx.toFixed(1)},${cy.toFixed(1)}`);
    dots.push(
      svgEl('circle', {
        cx: cx.toFixed(1),
        cy: cy.toFixed(1),
        r: '2.8',
        class: 'rtt-dot',
      }),
    );
  }

  if (points.length >= 2) {
    children.push(
      svgEl('polyline', {
        points: points.join(' '),
        class: 'rtt-line',
      }),
    );
  }
  children.push(...dots);

  const svg = svgEl(
    'svg',
    {
      viewBox: `0 0 ${width} ${height}`,
      class: 'rtt-svg',
      role: 'img',
      'aria-label': `RTT 波形 (${values.length}/${SAMPLE_TARGET})`,
    },
    children,
  );

  container.appendChild(svg);
}

function sleepAbortable(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = window.setTimeout(() => {
      resolve();
    }, ms);
    signal.addEventListener(
      'abort',
      () => {
        window.clearTimeout(timer);
        reject(new DOMException('Aborted', 'AbortError'));
      },
      { once: true },
    );
  });
}
