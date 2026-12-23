const SVG_NS = 'http://www.w3.org/2000/svg';

export interface ElOptions {
  className?: string;
  text?: string;
  attrs?: Record<string, string>;
}

export function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  options?: ElOptions,
  children?: ReadonlyArray<Node | null | undefined>,
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (options?.className) {
    node.className = options.className;
  }
  if (options?.text !== undefined) {
    node.textContent = options.text;
  }
  if (options?.attrs) {
    for (const [k, v] of Object.entries(options.attrs)) {
      node.setAttribute(k, v);
    }
  }
  if (children) {
    for (const child of children) {
      if (child) {
        node.appendChild(child);
      }
    }
  }
  return node;
}

export function svgEl(
  tag: string,
  attrs?: Record<string, string>,
  children?: ReadonlyArray<SVGElement>,
): SVGElement {
  const node = document.createElementNS(SVG_NS, tag);
  if (attrs) {
    for (const [k, v] of Object.entries(attrs)) {
      node.setAttribute(k, v);
    }
  }
  if (children) {
    for (const child of children) {
      node.appendChild(child);
    }
  }
  return node;
}

export function clearChildren(container: Element): void {
  while (container.firstChild) {
    container.removeChild(container.firstChild);
  }
}

export type IconName = 'refresh' | 'copy' | 'check' | 'theme' | 'arrow-up-right' | 'play' | 'alert';

export function createIcon(name: IconName): SVGElement {
  const paths: Record<IconName, ReadonlyArray<Record<string, string>>> = {
    refresh: [
      { d: 'M20 11A8.1 8.1 0 0 0 4.5 9M4 5v4h4' },
      { d: 'M4 13a8.1 8.1 0 0 0 15.5 2m.5 4v-4h-4' },
    ],
    copy: [
      { d: 'M8 8m0 2a2 2 0 0 1 2 -2h8a2 2 0 0 1 2 2v8a2 2 0 0 1 -2 2h-8a2 2 0 0 1 -2 -2z' },
      { d: 'M16 8v-2a2 2 0 0 0 -2 -2h-8a2 2 0 0 0 -2 2v8a2 2 0 0 0 2 2h2' },
    ],
    check: [
      { d: 'M5 12l5 5l10 -10' },
    ],
    theme: [
      { d: 'M12 12m-9 0a9 9 0 1 0 18 0a9 9 0 1 0 -18 0' },
      { d: 'M12 3v18' },
      { d: 'M12 9l4.65 -4.65' },
      { d: 'M12 14.3l7.37 -7.37' },
      { d: 'M12 19.6l8.85 -8.85' },
    ],
    'arrow-up-right': [
      { d: 'M17 7l-10 10' },
      { d: 'M8 7l9 0l0 9' },
    ],
    play: [
      { d: 'M7 4v16l13 -8z' },
    ],
    alert: [
      { d: 'M12 9v4' },
      { d: 'M10.363 3.591l-8.106 13.534a1.914 1.914 0 0 0 1.636 2.871h16.214a1.914 1.914 0 0 0 1.636 -2.87l-8.106 -13.536a1.914 1.914 0 0 0 -3.274 0z' },
      { d: 'M12 16h.01' },
    ],
  };

  const children = paths[name].map((p) =>
    svgEl('path', {
      ...p,
      fill: 'none',
      stroke: 'currentColor',
      'stroke-width': '2',
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round',
    }),
  );

  return svgEl(
    'svg',
    {
      viewBox: '0 0 24 24',
      class: 'icon-svg',
      'aria-hidden': 'true',
    },
    children,
  );
}

export async function copyWithFeedback(button: HTMLButtonElement, text: string, defaultLabel: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
    clearChildren(button);
    button.appendChild(createIcon('check'));
    button.appendChild(document.createTextNode('已复制'));
    window.setTimeout(() => {
      clearChildren(button);
      button.appendChild(createIcon('copy'));
      button.appendChild(document.createTextNode(defaultLabel));
    }, 1500);
  } catch {
    button.textContent = '复制失败';
    window.setTimeout(() => {
      clearChildren(button);
      button.appendChild(createIcon('copy'));
      button.appendChild(document.createTextNode(defaultLabel));
    }, 1500);
  }
}
