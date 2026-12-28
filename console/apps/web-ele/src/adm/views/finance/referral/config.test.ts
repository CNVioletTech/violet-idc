import { createApp, defineComponent, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台「推广返佣」页的「返佣配置」弹窗（#124 weba2-05 g）。
 *
 * 以前：取配置失败不提示（这个接口失败时不抛错，只是 code 不为 0），弹窗里是写死的 10% / 7 天 / 开启，
 * 点保存就把这套数整份交上去：原来关着的返佣被打开，之后每笔推荐订单按 10% 记佣金。
 * 现在：打开弹窗时现取，没取到就没有表单、保存点不了、也不发请求；取到了只交改过的那几项。
 *
 * 页面用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('@/utils/currency', () => ({ curSymbol: '¥', loadCurrencies: () => {} }));
vi.mock('#/admin/kit', () => {
  const tt = (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
  return { KitMessage: kit, t: tt, useI18n: () => ({ t: tt }) };
});
const request = vi.hoisted(() => ({
  delete: vi.fn(),
  get: vi.fn(),
  post: vi.fn(),
  put: vi.fn()
}));
vi.mock('@/utils/request', () => ({ default: request }));

// 复现旧行为时换成没改过的那份页面（REFERRAL_PAGE 指过去），平时就是现在的页面
const { default: Page } = await import(
  /* @vite-ignore */ process.env.REFERRAL_PAGE || './index.vue'
);

const ok = (data: unknown) => ({ data: { code: 0, data } });
const tick = async (ms = 30) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const Box = (_: unknown, { slots }: any) =>
  h('div', [slots.actions?.(), slots.default?.()]);
const KitModal = defineComponent({
  props: { modelValue: Boolean, title: String },
  emits: ['update:modelValue'],
  setup(props, { slots }) {
    return () =>
      props.modelValue
        ? h('div', { class: 'kit-modal' }, [
            h('h3', props.title),
            slots.default?.(),
            slots.footer?.()
          ])
        : null;
  }
});
async function mountPage() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(Page as any) });
  app.use(ElementPlus);
  app.component('KitPage', Box);
  app.component('KitCard', Box);
  app.component('KitText', Box);
  app.component('KitProTable', { render: () => null });
  app.component('KitStatusTabs', { render: () => null });
  app.component('KitModal', KitModal);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string, root: ParentNode = document.body) =>
  [...root.querySelectorAll('button')].find((b) => text(b) === label) as
    | HTMLButtonElement
    | undefined;
const modal = () => document.body.querySelector('.kit-modal');
/** 发出去的保存请求：[地址, 请求体] */
const puts = () => request.put.mock.calls.map((c) => [c[0], c[1]]);

/** 每条用例指定：取配置的接口回什么 */
let configReply: () => Promise<unknown>;

beforeEach(() => {
  document.body.innerHTML = '';
  for (const m of Object.values(kit)) m.mockClear();
  for (const m of [request.get, request.post, request.put, request.delete]) {
    m.mockReset();
    m.mockResolvedValue(ok({}));
  }
  // 库里真实的配置：返佣关着，比例 5%，延迟 15 天
  configReply = async () =>
    ok({ enabled: 'false', rate: '0.05', settle_delay_days: '15' });
  request.get.mockImplementation(async (url: string) =>
    url === '/v1/admin/referral/config' ? configReply() : ok({})
  );
});

describe('返佣配置：没取到不能保存，取到了只交改过的', () => {
  it('取配置时接口回的是失败（code 不为 0，不抛错）：没有表单，写明没取到，保存点不了，不发保存请求', async () => {
    configReply = async () => ({
      data: { code: 10_008, message: '请求过于频繁' }
    });
    const unmount = await mountPage();
    button('返佣配置')!.click();
    await tick();
    expect(modal(), '弹窗没打开').toBeTruthy();
    // 以前这里是写死的 10% / 7 天 / 开启
    expect(modal()!.querySelectorAll('input')).toHaveLength(0);
    expect(text(modal())).toContain('数据没取到，不能保存');
    expect(text(modal())).toContain('请求过于频繁');
    const save = button('保存', modal()!)!;
    expect(save.disabled).toBe(true);
    save.click();
    await tick();
    expect(puts()).toEqual([]);
    unmount();
  });

  it('取配置时网络断了（抛错）：同样不能保存', async () => {
    configReply = async () => {
      throw new Error('网络连接失败，请检查网络');
    };
    const unmount = await mountPage();
    button('返佣配置')!.click();
    await tick();
    expect(text(modal())).toContain('网络连接失败');
    button('保存', modal()!)!.click();
    await tick();
    expect(puts()).toEqual([]);
    unmount();
  });

  it('对照：取到了，表单里是库里的值；只把开关打开，保存只交 enabled', async () => {
    const unmount = await mountPage();
    button('返佣配置')!.click();
    await tick();
    const inputs = [...modal()!.querySelectorAll('input')].map(
      (i) => (i as HTMLInputElement).value
    );
    expect(inputs.slice(0, 2)).toEqual(['5.0', '15']);
    const sw = modal()!.querySelector('.el-switch') as HTMLElement;
    expect(sw.classList.contains('is-checked')).toBe(false);
    (sw.querySelector('input') as HTMLInputElement).click();
    await tick();
    button('保存', modal()!)!.click();
    await tick();
    expect(puts()).toEqual([
      ['/v1/admin/referral/config', { enabled: 'true' }]
    ]);
    unmount();
  });

  it('对照：取到了，什么都没改就点保存，不发请求', async () => {
    const unmount = await mountPage();
    button('返佣配置')!.click();
    await tick();
    button('保存', modal()!)!.click();
    await tick();
    expect(puts()).toEqual([]);
    expect(kit.info).toHaveBeenCalledWith('没有改动，不用保存');
    unmount();
  });

  it('从没保存过：后端回的是默认值，算取到了，能保存', async () => {
    configReply = async () =>
      ok({ enabled: 'true', rate: '0.10', settle_delay_days: '7' });
    const unmount = await mountPage();
    button('返佣配置')!.click();
    await tick();
    expect(button('保存', modal()!)!.disabled).toBe(false);
    unmount();
  });
});
