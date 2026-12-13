import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { button, mountPage, pageText, settle } from '#/views/public/test-kit';

const api = {
  CONTRACT_STATUS: {
    0: { kind: 'soon', text: '待签署' },
    1: { kind: 'auto', text: '已签署' },
  },
  getContract: vi.fn(),
  listContracts: vi.fn(),
  signContract: vi.fn(),
};
vi.mock('#/api/account-extra', () => api);
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => true }),
}));
const success = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, success } };
});

const { default: Page } = await import('./contracts.vue');

const TODO = {
  contract_no: 'CT2026001',
  created_at: '2026-11-28T11:35:27+08:00',
  id: 3,
  status: 0,
  title: '云服务采购协议',
};
const DONE = {
  ...TODO,
  contract_no: 'CT2026000',
  id: 2,
  sign_ip: '203.0.113.9',
  signed_at: '2026-11-29T09:00:00+08:00',
  status: 1,
};

let page: Awaited<ReturnType<typeof mountPage>> | undefined;
beforeEach(() => {
  api.listContracts.mockResolvedValue({ count: 2, list: [TODO, DONE] });
  api.signContract.mockResolvedValue({});
});
afterEach(() => {
  page?.unmount();
  page = undefined;
  vi.clearAllMocks();
  document.body.innerHTML = '';
});

describe('我的合同', () => {
  it('列出合同；待签署的是「查看并签署」，签过的是「查看」', async () => {
    page = await mountPage(Page);
    const text = pageText();
    for (const s of ['CT2026001', '云服务采购协议', '待签署', '已签署'])
      expect(text).toContain(s);
    expect(button('查看并签署')).toBeTruthy();
    expect(button('查看')).toBeTruthy();
  });

  it('待签署的：看全文，点「同意并签署」后提示、关弹窗、重新取列表', async () => {
    api.getContract.mockResolvedValue({ ...TODO, content: '第一条 甲方……' });
    page = await mountPage(Page);
    button('查看并签署')!.click();
    await settle();
    expect(api.getContract).toHaveBeenCalledWith(3);
    expect(pageText()).toContain('第一条 甲方……');
    button('同意并签署')!.click();
    await settle();
    expect(api.signContract).toHaveBeenCalledWith(3);
    expect(success).toHaveBeenCalledWith('合同已签署');
    expect(api.listContracts).toHaveBeenCalledTimes(2);
  });

  it('签过的：写明什么时候、从哪个 IP 签的，没有签署按钮', async () => {
    api.getContract.mockResolvedValue({ ...DONE, content: '全文' });
    page = await mountPage(Page);
    button('查看')!.click();
    await settle();
    expect(pageText()).toMatch(
      /已于 2026-11-29 \d\d:00 签署（IP 203\.0\.113\.9）/,
    );
    expect(button('同意并签署')).toBeUndefined();
  });

  it('一份合同都没有', async () => {
    api.listContracts.mockResolvedValue({ count: 0, list: [] });
    page = await mountPage(Page);
    expect(pageText()).toContain('还没有合同');
  });
});
