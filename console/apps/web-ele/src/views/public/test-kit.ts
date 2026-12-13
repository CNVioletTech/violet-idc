import type { Component } from 'vue';

import { createApp, h, nextTick } from 'vue';

/**
 * 第 3 批重写的几页的单测小工具：把页面挂到 body 上（弹窗、抽屉是挂在 body 下的，一起能查到）。
 */
export async function mountPage(page: Component) {
  const host = document.createElement('div');
  document.body.append(host);
  const app = createApp({ render: () => h(page) });
  // v-loading 在真页面里是全局注册的，这里给个空的
  app.directive('loading', {});
  app.mount(host);
  await settle();
  return {
    host,
    unmount: () => {
      app.unmount();
      host.remove();
    },
  };
}

/** 等接口返回、页面重画完 */
export async function settle() {
  for (let i = 0; i < 6; i++) {
    await Promise.resolve();
    await nextTick();
  }
}

/** 页面上（含 body 下的弹窗）现在的文字，空白压成一个空格 */
export const pageText = () =>
  (document.body.textContent ?? '').replaceAll(/\s+/g, ' ');

/** 按按钮上的字找按钮 */
export function button(text: string) {
  return [...document.body.querySelectorAll('button')].find(
    (b) => b.textContent?.trim() === text,
  );
}
