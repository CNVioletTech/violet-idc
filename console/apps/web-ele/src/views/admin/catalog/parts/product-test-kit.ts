import type { FunctionalComponent, VNode } from 'vue';

import { createApp, h, nextTick } from 'vue';

/**
 * 商品管理两个弹窗（已删除商品、批量操作结果）的单测共用的小工具：把组件挂到页面上、等它画完、按文字找按钮。
 * 两个版本都有（批量导入那几个单测用的 batch-test-kit.ts 只属于商业版，这里不引它）。
 */

/** 全局注册的 RouterLink 在单测里没有：换成一个普通链接，data-to 里是要去的地址 */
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
export const button = (label: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('button')].find(
    (b) =>
      !b.disabled &&
      (b.textContent || '').replaceAll(/\s+/g, ' ').trim() === label,
  ) as HTMLButtonElement | undefined;

/** 找不到就报错的点按钮 */
export async function click(label: string, root: ParentNode = document.body) {
  const b = button(label, root);
  if (!b) throw new Error(`没找到能点的按钮：${label}`);
  b.click();
  await tick();
}

/** 表格里含这段字的那一行 */
export const rowOf = (word: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('tr')].find((tr) =>
    (tr.textContent || '').includes(word),
  ) as HTMLTableRowElement | undefined;

/** 链接：[上面的字, 要去的地址] */
export const links = (root: ParentNode = document.body) =>
  [...root.querySelectorAll('a[data-to]')].map((a) => [
    text(a).trim(),
    (a as HTMLElement).dataset.to,
  ]);

/** #/admin/kit 的替身：弹窗开着才画内容和底部按钮，提示只记下来 */
export async function kitStub(message: Record<string, unknown>) {
  const { h: hh } = await import('vue');
  const KitModal = (p: any, { slots }: any) =>
    p.modelValue
      ? hh('section', { class: 'kit-modal' }, [
          hh('h2', p.title),
          slots.default?.(),
          hh('footer', slots.footer?.()),
        ])
      : null;
  KitModal.props = ['modelValue', 'title', 'width'];
  return {
    KitMessage: message,
    KitModal,
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  };
}
