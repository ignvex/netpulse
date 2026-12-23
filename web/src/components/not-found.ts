import { el } from '../dom';

export function createNotFoundView(requestedPath: string): HTMLElement {
  return el('section', { className: 'notfound-card', attrs: { 'aria-labelledby': 'heading-404' } }, [
    el('div', { className: 'notfound-banner' }, [
      el('span', { className: 'notfound-code', text: '404' }),
      el('span', { className: 'notfound-tag', text: 'NOT FOUND' }),
    ]),
    el('div', { className: 'notfound-body' }, [
      el('h1', {
        className: 'notfound-title',
        text: '页面不存在',
        attrs: { id: 'heading-404' },
      }),
      el('div', { className: 'notfound-path', text: requestedPath }),
      el('div', { className: 'preset-bar' }, [
        el('a', {
          className: 'btn btn--primary',
          text: '返回首页',
          attrs: { href: '/', 'data-nav': 'true' },
        }),
      ]),
    ]),
  ]);
}
