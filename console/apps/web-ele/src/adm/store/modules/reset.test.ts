import { nextTick } from 'vue';

import { useUserStore as useShellUserStore } from '@vben/stores';

import { createPinia, setActivePinia } from 'pinia';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 退出登录时外壳会把所有仓库挨个 $reset()（@vben/stores 的 resetAllStores）。
 * 管理后台这三个仓库是 setup 写法，pinia 不替它们生成 $reset：开发模式下一调就抛错，
 * 退出流程断在半路——登录标记和菜单清掉了，却没跳回登录页（v2.6.0.2 起就有）。
 * 所以它们必须自己带 $reset。
 */
const http = vi.hoisted(() => ({ get: vi.fn() }));
vi.mock('@/utils/request', () => ({ default: http }));

const { useThemeStore } = await import('./theme');
const { useUpdateStore } = await import('./update');
const { useUserStore } = await import('./user');

const SHELL_USER = {
  avatar: '',
  realName: '老王',
  roles: ['super_admin'],
  userId: '1',
  username: 'admin',
} as any;

const infoOf = (over: Record<string, unknown> = {}) => ({
  data: {
    code: 0,
    data: { nickname: '老王', userId: 1, username: 'admin', ...over },
  },
});

describe('管理后台的仓库：退出登录时能被清掉', () => {
  beforeEach(() => {
    setActivePinia(createPinia());
    vi.clearAllMocks();
    http.get.mockResolvedValue(infoOf());
  });

  it('三个仓库的 $reset() 都不抛错', () => {
    expect(() => useUserStore().$reset()).not.toThrow();
    expect(() => useUpdateStore().$reset()).not.toThrow();
    expect(() => useThemeStore().$reset()).not.toThrow();
  });

  it('当前管理员的资料：清掉后是空的，不留上一个人的', async () => {
    useShellUserStore().setUserInfo(SHELL_USER);
    const store = useUserStore();
    await vi.waitFor(() => expect(store.info?.username).toBe('admin'));
    store.$reset();
    expect(store.info).toBeNull();
  });

  it('退出后不刷新页面换一个管理员登录：资料重新取，是新的那个人', async () => {
    const shell = useShellUserStore();
    shell.setUserInfo(SHELL_USER);
    const store = useUserStore();
    await vi.waitFor(() => expect(store.info?.username).toBe('admin'));

    // 退出：外壳的用户信息和这里的资料都被清掉
    shell.$reset();
    store.$reset();
    await nextTick();
    expect(store.info).toBeNull();

    // 另一个管理员登录
    http.get.mockResolvedValue(
      infoOf({ nickname: '小李', userId: 2, username: 'li' }),
    );
    shell.setUserInfo({
      ...SHELL_USER,
      realName: '小李',
      userId: '2',
      username: 'li',
    });
    await vi.waitFor(() => expect(store.info?.username).toBe('li'));
    expect(store.info?.nickname).toBe('小李');
  });

  it('「升级后没刷新」的提示状态：清掉后回到初始值', () => {
    const store = useUpdateStore();
    store.stale = true;
    store.$reset();
    expect(store.stale).toBe(false);
  });
});
