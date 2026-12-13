import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { button, mountPage, pageText, settle } from '#/views/public/test-kit';

const api = {
  createFiling: vi.fn(),
  FILING_STATUS: {
    0: { kind: 'plain', text: '草稿' },
    1: { kind: 'plain', text: '已提交' },
    2: { kind: 'soon', text: '审核中' },
    3: { kind: 'auto', text: '已备案' },
    4: { kind: 'expired', text: '已驳回' },
  },
  listFilings: vi.fn(),
  submitFiling: vi.fn(),
  updateFiling: vi.fn(),
};
vi.mock('#/api/account-extra', () => api);
vi.mock('#/console/lines', () => ({ iconUrl: () => '' }));
vi.mock('#/console/tab-cache', () => ({
  useTabPage: () => ({ isMine: () => true }),
}));
const success = vi.fn();
const confirm = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return {
    ...m,
    ElMessage: { ...m.ElMessage, success },
    ElMessageBox: { ...m.ElMessageBox, confirm },
  };
});

const { default: Page } = await import('./icp.vue');

const row = (id: number, status: number, more = {}) => ({
  created_at: '2026-12-01T10:00:00+08:00',
  domain: `d${id}.example.com`,
  id,
  org_name: '张三',
  org_type: 1,
  status,
  ...more,
});

function fill(id: string, value: string) {
  const input = document.body.querySelector<HTMLInputElement>(`#${id}`)!;
  input.value = value;
  input.dispatchEvent(new Event('input'));
}

let page: Awaited<ReturnType<typeof mountPage>> | undefined;
beforeEach(() => {
  api.listFilings.mockResolvedValue({
    count: 3,
    list: [
      row(1, 0),
      row(2, 3, { filing_no: '京ICP备2026000001号', org_type: 2 }),
      row(3, 4, { remark: '主体名称与证件不符' }),
    ],
  });
  api.createFiling.mockResolvedValue({});
  api.updateFiling.mockResolvedValue({});
  api.submitFiling.mockResolvedValue({});
  confirm.mockResolvedValue('confirm');
});
afterEach(() => {
  page?.unmount();
  page = undefined;
  vi.clearAllMocks();
  document.body.innerHTML = '';
});

describe('备案申请', () => {
  it('列出申请；只有草稿和被驳回的能编辑、能提交', async () => {
    page = await mountPage(Page);
    const text = pageText();
    for (const s of [
      'd1.example.com',
      '张三（个人）',
      '张三（企业）',
      '草稿',
      '已备案',
      '已驳回',
      '京ICP备2026000001号',
      '主体名称与证件不符',
    ])
      expect(text).toContain(s);
    const edits = [...document.body.querySelectorAll('button')].filter(
      (b) => b.textContent?.trim() === '编辑',
    );
    expect(edits).toHaveLength(2);
  });

  it('新建：域名、主体名称必填；填好后存成草稿', async () => {
    page = await mountPage(Page);
    button('新建备案申请')!.click();
    await settle();
    button('保存')!.click();
    await settle();
    expect(pageText()).toContain('请输入域名');
    expect(pageText()).toContain('请输入主体名称');
    expect(api.createFiling).not.toHaveBeenCalled();

    fill('ic-domain', ' example.com ');
    fill('ic-org', '某某公司');
    button('企业')!.click();
    fill('ic-phone', '13800000000');
    button('保存')!.click();
    await settle();
    expect(api.createFiling).toHaveBeenCalledWith({
      contact_name: '',
      contact_phone: '13800000000',
      domain: 'example.com',
      org_name: '某某公司',
      org_type: 2,
    });
    expect(success).toHaveBeenCalledWith('已保存');
    expect(api.listFilings).toHaveBeenCalledTimes(2);
  });

  it('编辑：带出原来的内容，保存走修改接口', async () => {
    page = await mountPage(Page);
    button('编辑')!.click();
    await settle();
    expect(
      document.body.querySelector<HTMLInputElement>('#ic-domain')!.value,
    ).toBe('d1.example.com');
    fill('ic-org', '李四');
    button('保存')!.click();
    await settle();
    expect(api.updateFiling).toHaveBeenCalledWith(
      1,
      expect.objectContaining({ domain: 'd1.example.com', org_name: '李四' }),
    );
  });

  it('提交：先确认，确认了才提交；取消就不提交', async () => {
    page = await mountPage(Page);
    button('提交')!.click();
    await settle();
    expect(confirm).toHaveBeenCalled();
    expect(api.submitFiling).toHaveBeenCalledWith(1);
    expect(success).toHaveBeenCalledWith('已提交审核');

    vi.clearAllMocks();
    confirm.mockRejectedValue('cancel');
    button('提交')!.click();
    await settle();
    expect(api.submitFiling).not.toHaveBeenCalled();
  });

  it('一条申请都没有', async () => {
    api.listFilings.mockResolvedValue({ count: 0, list: [] });
    page = await mountPage(Page);
    expect(pageText()).toContain('还没有备案申请');
  });
});
