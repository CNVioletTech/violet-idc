import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * RV-07：数据导入部分成功后，表格缩减为剩余没导入的行，顶部预览总数横幅也同步刷新为剩余行数。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({ KitMessage: kit, t, useI18n: () => ({ t }) }));
vi.mock('@/utils/common', () => ({ download: vi.fn() }));
const api = vi.hoisted(() => ({
  createDataTemplate: vi.fn(),
  deleteDataTemplate: vi.fn(),
  exportDataFile: vi.fn(),
  importConfirm: vi.fn(),
  importPreview: vi.fn(),
  listDataTemplates: vi.fn(),
}));
vi.mock('@/api/smart/admin-system', () => api);

const { default: DataTransferPage } = await import('./index.vue');

const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
  for (let i = 0; i < 5; i++) await nextTick();
};
const text = (el: Element | null | undefined = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

let unmount: (() => void) | undefined;
async function mountPage() {
  const host = document.createElement('div');
  document.body.append(host);
  let onUploadChange: ((file: any) => void) | undefined;
  const app = createApp({ render: () => h(DataTransferPage as any) });
  app.use(ElementPlus);
  const Slot = (_: unknown, { slots }: any) => h('div', slots.default?.());
  const KitModal = (props: any, { slots }: any) =>
    props.modelValue
      ? h('div', { class: 'kit-modal' }, [
          slots.default?.(),
          h('div', { class: 'kit-modal-footer' }, slots.footer?.()),
        ])
      : null;
  KitModal.props = ['modelValue', 'title', 'width'];
  const ElUploadStub = {
    props: ['onChange'],
    setup(props: any, { slots }: any) {
      onUploadChange = props.onChange;
      return () => h('div', { class: 'upload-stub' }, slots.default?.());
    },
  };
  app.component('KitPage', Slot);
  app.component('KitCard', Slot);
  app.component('KitModal', KitModal);
  app.component('ElUpload', ElUploadStub);
  (app.config.globalProperties as any).$t = t;
  app.config.warnHandler = () => {};
  app.mount(host);
  unmount = () => {
    app.unmount();
    host.remove();
  };
  await tick();
  return {
    triggerFile: async () => {
      await onUploadChange?.({ raw: new File(['x'], 'demo.xlsx') });
      await tick();
    },
  };
}

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  vi.clearAllMocks();
  api.listDataTemplates.mockResolvedValue({
    list: [{ id: 1, name: '客户导入', table_name: 'tenants', type: 'import' }],
  });
});

describe('数据导入弹窗 · RV-07 部分成功后刷新顶部行数统计', () => {
  it('预览 3 行通过，导入后 2 行成功 1 行失败：不关窗，顶部横幅刷新为「共 1 行，0 行有错误」', async () => {
    api.importPreview.mockResolvedValue({
      error_count: 0,
      rows: [
        { data: { name: 'a' }, row_number: 2 },
        { data: { name: 'b' }, row_number: 3 },
        { data: { name: 'c' }, row_number: 4 },
      ],
      total: 3,
    });
    api.importConfirm.mockResolvedValue({
      errors: ['第 4 行: 数据重复'],
      fail_count: 1,
      success_count: 2,
    });

    const page = await mountPage();
    const importLink = [...document.body.querySelectorAll('a')].find(
      (a) => text(a) === '导入',
    ) as HTMLElement;
    importLink.click();
    await tick();

    await page.triggerFile();
    const modal = () => document.body.querySelector('.kit-modal')!;
    expect(text(modal())).toContain('共 3 行，0 行有错误');

    const confirmBtn = [...modal().querySelectorAll('button')].find(
      (b) => text(b) === '确认导入',
    ) as HTMLButtonElement;
    confirmBtn.click();
    await tick();

    expect(document.body.querySelector('.kit-modal')).not.toBeNull();
    expect(text(modal())).toContain('导入了 2 行，1 行没导入');
    expect(text(modal())).toContain('共 1 行，0 行有错误');
    expect(text(modal())).not.toContain('共 3 行');
  });
});
