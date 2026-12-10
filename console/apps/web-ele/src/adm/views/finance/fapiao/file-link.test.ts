import { createApp, defineComponent, h, nextTick, onMounted, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 老的开票管理页（财务 › 开票管理）：已开票的那一行「发票文件」只有 http:// / https:// 开头的地址才做成链接。
 * 现在后端写入发票文件地址时会校验协议，但库里历史的地址有别的写法（别的协议、相对路径、随手填的说明），
 * 以前一律塞进 href；现在那些只当文字显示（客户控制台的发票页早就是这样）。
 *
 * 页面用真的（Element Plus 也是真的），接口用假数据，表格换成只画「操作」一列的空壳。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
vi.mock('#/admin/kit', () => ({
  KitMessage: { error: vi.fn(), success: vi.fn() },
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
vi.mock('#/admin/approval-hint', () => ({ showApprovalHint: () => false }));
vi.mock('@/utils/currency', () => ({
  curSymbol: { value: '¥' },
  loadCurrencies: () => {}
}));
vi.mock('@/api/smart/finance', () => ({
  fmtMoney: (v: unknown) => String(v ?? ''),
  fmtTime: (v: unknown) => String(v ?? '')
}));
/** 每条用例指定：列表里的申请单 */
let rows: any[] = [];
vi.mock('@/api/smart/fapiao', () => ({
  adminIssueFapiao: vi.fn(),
  adminListFapiaoRequests: async () => ({ count: rows.length, list: rows }),
  adminRejectFapiao: vi.fn(),
  FAPIAO_STATUS: {
    1: { text: '待开票', type: 'warning' },
    2: { text: '已开票', type: 'success' },
    3: { text: '已驳回', type: 'danger' }
  },
  FAPIAO_TYPE: { 1: '电子普票', 2: '纸质专票' }
}));

const { default: FapiaoPage } = await import('./index.vue');

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 20));
};
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();

const Box = defineComponent({
  setup(_, { slots }) {
    return () => h('div', slots.default?.());
  }
});
/** 表格：取一次数，每一行只把「操作」那一格的插槽画出来 */
const KitProTable = defineComponent({
  props: { datasource: Function },
  setup(props, { expose, slots }) {
    const list = ref<any[]>([]);
    const load = async () => {
      list.value = (await (props.datasource as any)({ limit: 20, page: 1 })).list;
    };
    expose({ reload: load });
    onMounted(load);
    return () =>
      h(
        'table',
        list.value.map((row) =>
          h('tr', { 'data-id': row.id }, [h('td', slots.action?.({ row }))])
        )
      );
  }
});

async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(FapiaoPage as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitProTable', KitProTable);
  app.component('KitStatusTabs', { render: () => null });
  app.component('KitModal', { render: () => null });
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}

const request = (id: number, extra: any = {}) => ({
  amount: '100.00',
  created_at: '2026-12-01 10:00:00',
  express_company: '',
  express_no: '',
  fapiao_type: 1,
  file_url: '',
  id,
  invoice_no: `INV20261201000${id}`,
  request_no: `FP20261201000${id}`,
  status: 2,
  tenant_id: 7,
  tenant_name: '示例客户',
  title_snapshot: '{"title":"示例公司"}',
  ...extra
});
const cell = (id: number) =>
  document.body.querySelector(`tr[data-id="${id}"] td`) as HTMLElement;

describe('开票管理：发票文件只有 http(s) 地址才是链接', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    rows = [];
  });

  it('https、http 开头的地址：是链接，新窗口打开，带 noopener noreferrer', async () => {
    rows = [
      request(1, { file_url: 'https://files.example.com/fp/1.pdf' }),
      request(2, { file_url: ' HTTP://files.example.com/fp/2.pdf ' })
    ];
    const unmount = await mountPage();
    const a1 = cell(1).querySelector('a')!;
    expect(a1.getAttribute('href')).toBe('https://files.example.com/fp/1.pdf');
    expect(a1.getAttribute('target')).toBe('_blank');
    expect(a1.getAttribute('rel')).toBe('noopener noreferrer');
    expect(text(a1)).toBe('发票文件');
    // 前后的空白去掉；协议不分大小写
    expect(cell(2).querySelector('a')!.getAttribute('href')).toBe(
      'HTTP://files.example.com/fp/2.pdf'
    );
    unmount();
  });

  it('别的协议、相对路径、随手填的说明：只当文字显示，页面上没有带这个地址的链接', async () => {
    const bad = [
      'javascript:alert(1)',
      'data:text/html;base64,PHNjcmlwdD4=',
      'ftp://files.example.com/fp/3.pdf',
      '//files.example.com/fp/4.pdf',
      '/uploads/fp/5.pdf',
      '已发客户邮箱',
      'httpx://files.example.com/fp/7.pdf'
    ];
    rows = bad.map((file_url, i) => request(i + 1, { file_url }));
    const unmount = await mountPage();
    for (const [i, url] of bad.entries()) {
      const td = cell(i + 1);
      expect(td.querySelector('a'), url).toBeNull();
      expect(text(td), url).toBe(url);
    }
    expect(document.body.querySelector('a[href^="javascript"]')).toBeNull();
    unmount();
  });

  it('没有发票文件的纸质票：照旧显示寄送信息；什么都没有显示「-」', async () => {
    rows = [
      request(1, {
        express_company: '顺丰',
        express_no: 'SF123',
        fapiao_type: 2
      }),
      request(2, { fapiao_type: 2 })
    ];
    const unmount = await mountPage();
    expect(text(cell(1))).toBe('顺丰 SF123');
    expect(text(cell(2))).toBe('-');
    unmount();
  });

  it('待开票的照旧是「开票」「驳回」两个操作', async () => {
    rows = [request(1, { status: 1 })];
    const unmount = await mountPage();
    expect(text(cell(1))).toContain('开票');
    expect(text(cell(1))).toContain('驳回');
    unmount();
  });
});
