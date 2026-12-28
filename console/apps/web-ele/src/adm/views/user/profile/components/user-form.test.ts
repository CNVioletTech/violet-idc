import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 个人中心「基本资料」里管理员那一半（#124 weba2-05 h）。
 *
 * 以前：表单照外面传进来的资料填。完整资料没取到时（取数失败被悄悄吞掉）只有登录时的昵称，
 * 邮箱、手机、备注是空的，点保存就把这三项清掉（保存接口是整份覆盖）。
 * 现在：表单自己取一次完整资料，没取到就写明、保存点不了、不发请求；取到了一项没改也不发请求。
 *
 * 组件用真的（Element Plus 也是真的），取资料和保存的接口用假的。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => {
  const tt = (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
  return { KitMessage: kit, t: tt, useI18n: () => ({ t: tt }) };
});
vi.mock('@/utils/login-mode', () => ({ getLoginMode: () => 'admin' }));
vi.mock('@/api/smart/market', () => ({
  getMyTenant: vi.fn(),
  sendTenantContactCode: vi.fn(),
  updateMyTenant: vi.fn()
}));
const api = vi.hoisted(() => ({ updateAdminProfile: vi.fn() }));
vi.mock('@/api/smart/admin-entry', () => api);
const store = vi.hoisted(() => ({
  fetchUserInfo: vi.fn(),
  info: null,
  setInfo: vi.fn()
}));
vi.mock('@/store/modules/user', () => ({ useUserStore: () => store }));

// 复现旧行为时换成没改过的那份组件（USER_FORM 指过去），平时就是现在的组件
const { default: UserForm } = await import(
  /* @vite-ignore */ process.env.USER_FORM || './user-form.vue'
);

/** 库里这位管理员的完整资料 */
const FULL = {
  email: 'ops@example.com',
  nickname: '运营小王',
  notes: '夜班',
  phone: '13800000000',
  username: 'ops'
};
/** 登录时外壳里已有的那几项：没有邮箱、手机、备注 */
const FROM_SHELL = { nickname: '运营小王', username: 'ops' };

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
async function mountForm() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(UserForm as any, { data: FROM_SHELL }) });
  app.use(ElementPlus);
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const field = (label: string) =>
  [...document.body.querySelectorAll('.el-form-item')]
    .find((i) => text(i.querySelector('.el-form-item__label')) === label)!
    .querySelector('input, textarea') as HTMLInputElement;
const saveButton = () =>
  [...document.body.querySelectorAll('button')].find(
    (b) => text(b) === '保存'
  ) as HTMLButtonElement;
async function type(label: string, value: string) {
  const input = field(label);
  input.value = value;
  input.dispatchEvent(new Event('input'));
  await tick();
}

beforeEach(() => {
  document.body.innerHTML = '';
  for (const m of Object.values(kit)) m.mockClear();
  api.updateAdminProfile.mockReset();
  api.updateAdminProfile.mockResolvedValue(undefined);
  store.fetchUserInfo.mockReset();
  store.fetchUserInfo.mockResolvedValue({ ...FULL });
});

describe('个人中心 · 管理员基本资料：没取到不能保存', () => {
  it('完整资料没取到：写明没取到和原因，保存点不了，不把空的邮箱、手机、备注交上去', async () => {
    store.fetchUserInfo.mockRejectedValue(new Error('取不到管理员信息'));
    const unmount = await mountForm();
    expect(text()).toContain('数据没取到，不能保存');
    expect(text()).toContain('取不到管理员信息');
    const save = saveButton();
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(api.updateAdminProfile).not.toHaveBeenCalled();
    unmount();
  });

  it('点「重试」取到了：表单里是完整资料，可以保存', async () => {
    store.fetchUserInfo.mockRejectedValueOnce(new Error('取不到管理员信息'));
    const unmount = await mountForm();
    const retry = [...document.body.querySelectorAll('button')].find(
      (b) => text(b) === '重试'
    ) as HTMLButtonElement;
    retry.click();
    await tick();
    expect(text()).not.toContain('数据没取到');
    expect(field('邮箱地址').value).toBe('ops@example.com');
    expect(saveButton().disabled).toBe(false);
    unmount();
  });

  it('对照：取到了，只改昵称：邮箱、手机、备注带的是原来的值（这个接口没带就是清空）', async () => {
    const unmount = await mountForm();
    expect(field('邮箱地址').value).toBe('ops@example.com');
    expect(field('手机号').value).toBe('13800000000');
    await type('昵称', '运营老王');
    saveButton().click();
    await tick();
    expect(api.updateAdminProfile).toHaveBeenCalledTimes(1);
    expect(api.updateAdminProfile.mock.calls[0]![0]).toEqual({
      email: 'ops@example.com',
      introduction: '夜班',
      nickname: '运营老王',
      phone: '13800000000'
    });
    unmount();
  });

  it('对照：取到了，什么都没改就点保存：不发请求', async () => {
    const unmount = await mountForm();
    saveButton().click();
    await tick();
    expect(api.updateAdminProfile).not.toHaveBeenCalled();
    expect(kit.info).toHaveBeenCalledWith('没有改动，不用保存');
    unmount();
  });
});
