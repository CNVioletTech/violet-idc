import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  isImpersonating,
  markImpersonating,
  onActorMismatch,
  rememberActor,
  resetActorForTest,
  takeActorChanged,
} from '#/console/actor';

const setAccessToken = vi.fn();
vi.mock('@vben/stores', () => ({
  useAccessStore: () => ({ setAccessToken }),
}));
vi.mock('vue-router', () => ({
  useRoute: () => ({ query: { u: 'demo' } }),
}));
vi.mock('#/console/guest', () => ({ leaveGuestTab: vi.fn() }));
vi.mock('#/console/mode', () => ({
  markSiteAuthed: vi.fn(),
  setLoginModeForTab: vi.fn(),
}));
vi.mock('#/utils/app-url', () => ({ appUrl: (p: string) => p }));

const { default: ImpersonatePage } = await import('./impersonate.vue');

let unmount: (() => void) | undefined;

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  resetActorForTest();
  setAccessToken.mockClear();
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: {
      href: 'https://c.example/impersonate?u=demo',
      reload: vi.fn(),
      replace: vi.fn(),
    },
  });
});

afterEach(() => {
  unmount?.();
  unmount = undefined;
  markImpersonating('');
});

describe('代登录落地页（impersonate.vue）', () => {
  it('【回归】后台标签页 60 秒内切过管理员残留的 smart_actor_changed 必须清掉，避免新开代登录页误弹「账号已切换」', async () => {
    // 模拟来源后台标签页刚触发过一次管理员切换，新标签页通过 window.open 复制了 sessionStorage
    rememberActor('admin', 1);
    onActorMismatch(() => {});
    expect(sessionStorage.getItem('smart_actor_changed')).not.toBeNull();

    const el = document.createElement('div');
    document.body.append(el);
    const app = createApp({ render: () => h(ImpersonatePage) });
    app.mount(el);
    unmount = () => {
      app.unmount();
      el.remove();
    };
    await nextTick();

    // 落地页清掉了复制来的 smart_actor_changed，并记下代登录标记
    expect(sessionStorage.getItem('smart_actor_changed')).toBeNull();
    expect(isImpersonating('demo')).toBe(true);

    // 随后整页重进客户首页、记下客户身份：不应误判为切换账号
    rememberActor('user', 7);
    expect(takeActorChanged()).toBe(false);
  });
});
