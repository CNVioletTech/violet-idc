import type { FunctionalComponent, VNode } from 'vue';

import { createApp, h, nextTick } from 'vue';

/**
 * 批量导入几个单测共用的小工具：把组件挂到页面上、等它画完、按文字找按钮。
 * 只给这个目录下的单测用。
 */

/** 全局注册的 RouterLink 在单测里没有：换成一个普通链接，data-to 里是要去的地址，别的属性（target）照带 */
const RouterLinkStub: FunctionalComponent<{ to?: object | string }> = (
  props,
  { attrs, slots },
) =>
  h(
    'a',
    {
      ...attrs,
      'data-to':
        typeof props.to === 'string' ? props.to : JSON.stringify(props.to),
    },
    slots.default?.(),
  );
RouterLinkStub.props = ['to'];

/** 挂一个组件（render 里读响应式数据，数据变了会重画） */
export function mount(render: () => VNode) {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render });
  // v-loading 是全局指令（bootstrap.ts 注册的）
  app.directive('loading', {});
  app.component('RouterLink', RouterLinkStub);
  app.mount(el);
  return {
    el,
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
}

export const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};

export const text = (root: ParentNode = document.body) =>
  (root.textContent || '').replaceAll(/\s+/g, ' ');

/** 按上面的字找按钮（不可用的不算） */
export const button = (
  label: RegExp | string,
  root: ParentNode = document.body,
) =>
  [...root.querySelectorAll('button')].find((b) => {
    const s = (b.textContent || '').replaceAll(/\s+/g, ' ').trim();
    return (
      !b.disabled && (typeof label === 'string' ? s === label : label.test(s))
    );
  }) as HTMLButtonElement | undefined;

/** 找不到就报错的点按钮 */
export async function click(
  label: RegExp | string,
  root: ParentNode = document.body,
) {
  const b = button(label, root);
  if (!b) throw new Error(`没找到能点的按钮：${String(label)}`);
  b.click();
  await tick();
}

/** 表格里含这段字的那一行 */
export const rowOf = (word: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('tr')].find((tr) =>
    (tr.textContent || '').includes(word),
  ) as HTMLTableRowElement | undefined;

/** 勾选框（Element Plus 的勾选框里那个原生 input） */
export const checkboxIn = (root: ParentNode | undefined) =>
  root?.querySelector('input[type="checkbox"]') as HTMLInputElement | null;

/** 给输入框填字 */
export async function fill(input: Element | null | undefined, value: string) {
  if (!input) throw new Error('没找到输入框');
  (input as HTMLInputElement).value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  await tick();
}
