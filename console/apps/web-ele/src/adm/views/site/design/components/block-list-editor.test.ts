import { createApp, h, nextTick, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 首页装修 › 更多栏目的条目编辑器，在「官网固定文案」（home_copy，2.6.0.0）上的行为：
 * 留空 = 官网按出厂文字显示，所以没配过也直接把表单摆出来，没有「添加 / 删除内容」，只有「全部恢复出厂文字」。
 * 编辑器、字段定义、接口封装都是真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求体。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
  }),
}));
const post = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { post } }));

const { default: BlockListEditor } = await import('./block-list-editor.vue');
const { BLOCK_SCHEMAS } = await import('./block-schemas');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
const schemaOf = (key: string) => BLOCK_SCHEMAS.find((s) => s.key === key)!;
const block = ref<any>();
const saved = vi.fn();
let unmount: (() => void) | undefined;
async function mount(key: string, b?: any) {
  block.value = b;
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(BlockListEditor as any, {
        block: block.value,
        onSaved: saved,
        schema: schemaOf(key),
      }),
  });
  app.use(ElementPlus);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  await tick();
  unmount = () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label,
  ) as HTMLButtonElement | undefined;
/** 按字段名找到那一格 */
const cell = (label: string) =>
  [...document.body.querySelectorAll('.ble-field')].find(
    (f) => text(f.querySelector('label')) === label,
  ) as HTMLElement;
/** 同名的格子（「标题」「说明」两组里各有一个）按出现的顺序取 */
const cells = (label: string) =>
  [...document.body.querySelectorAll('.ble-field')].filter(
    (f) => text(f.querySelector('label')) === label,
  ) as HTMLElement[];
const control = (c: HTMLElement) =>
  c.querySelector('input:not([type=checkbox]), textarea') as
    | HTMLInputElement
    | HTMLTextAreaElement;
async function type(c: HTMLElement, value: string) {
  const el = control(c);
  el.value = value;
  el.dispatchEvent(new Event('input'));
  await tick();
}
async function click(label: string) {
  button(label)!.click();
  await tick();
}
const sent = () => post.mock.calls.at(-1)![1] as any;

const EMPTY = {
  console_desc: '',
  console_hidden: false,
  console_points: '',
  console_title: '',
  lead_placeholder: '',
  products_hero: '',
  products_sub: '',
  step1_desc: '',
  step1_title: '',
  step2_desc: '',
  step2_title: '',
  step3_desc: '',
  step3_title: '',
  step4_desc: '',
  step4_title: '',
  steps_desc: '',
  steps_hidden: false,
  steps_title: '',
};

beforeEach(() => {
  unmount?.();
  unmount = undefined;
  document.body.innerHTML = '';
  for (const f of Object.values(kit)) f.mockClear();
  saved.mockClear();
  post.mockReset();
  post.mockResolvedValue({ data: { code: 0, data: {} } });
});

describe('官网固定文案：留空 = 出厂文字', () => {
  it('没配过：表单直接摆出来，18 格分 4 组，灰字是出厂文字；没有「添加」「删除内容」', async () => {
    await mount('home_copy');
    expect(text()).not.toContain('还没有内容');
    expect(document.body.querySelectorAll('.ble-field')).toHaveLength(18);
    expect(
      [...document.body.querySelectorAll('.ble-group')].map((g) => text(g)),
    ).toEqual([
      '首页「热门产品」和产品列表页',
      '首页「控制台能力」区',
      '首页「上云步骤」区',
      '「关于我们」页',
    ]);
    expect(control(cell('留言框里的提示文字')).placeholder).toBe(
      '简单说说你的需求，比如产品类型、数量、配置要求和预算',
    );
    expect(control(cell('第 4 步标题')).placeholder).toBe('自动开通');
    expect(control(cell('打勾的要点')).placeholder.split('\n')).toHaveLength(
      8,
    );
    expect(control(cell('留言框里的提示文字')).value).toBe('');
    expect(button('添加')).toBeUndefined();
    expect(button('删除内容')).toBeUndefined();
    expect(button('全部恢复出厂文字')).toBeDefined();
  });

  it('什么都不填直接保存：存一个全空的对象（官网和以前一模一样）', async () => {
    await mount('home_copy');
    await click('保存');
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0]![0]).toBe('/v1/admin/site/blocks');
    expect(sent()).toEqual({
      block_key: 'home_copy',
      id: undefined,
      name: '官网固定文案',
      payload: EMPTY,
      scope: 'home',
      sort: 34,
      status: 1,
    });
    expect(saved).toHaveBeenCalledTimes(1);
  });

  it('托管业务改几处：填的照填的存，两头空白去掉，没填的还是空（官网上用出厂文字）', async () => {
    await mount('home_copy');
    await type(
      cell('「热门产品」标题下的一句'),
      '  服务器托管、增值业务，下单后专人对接 ',
    );
    await type(cell('第 4 步标题'), '人工开通');
    await type(cell('第 4 步说明'), '工作人员开通后短信通知你');
    await type(cells('标题')[1]!, '四步上架');
    await type(
      cell('留言框里的提示文字'),
      '比如：需要托管几台服务器、几 U、带宽多少',
    );
    // 关掉「控制台能力」区
    (
      cell('不显示「控制台能力」区').querySelector('.el-switch') as HTMLElement
    ).click();
    await tick();
    await click('保存');
    expect(sent().payload).toEqual({
      ...EMPTY,
      console_hidden: true,
      lead_placeholder: '比如：需要托管几台服务器、几 U、带宽多少',
      products_sub: '服务器托管、增值业务，下单后专人对接',
      step4_desc: '工作人员开通后短信通知你',
      step4_title: '人工开通',
      steps_title: '四步上架',
    });
  });

  it('配过的：读回来填进格子；「全部恢复出厂文字」把格子清空、开关关上，保存后才生效', async () => {
    await mount('home_copy', {
      block_key: 'home_copy',
      id: 9,
      name: '官网固定文案',
      payload: {
        ...EMPTY,
        console_hidden: true,
        console_points: '上架\n巡检',
        steps_title: '四步上架',
      },
      scope: 'home',
      sort: 34,
      status: 1,
    });
    expect(control(cells('标题')[1]!).value).toBe('四步上架');
    expect(control(cell('打勾的要点')).value).toBe('上架\n巡检');
    expect(
      cell('不显示「控制台能力」区')
        .querySelector('.el-switch')!
        .classList.contains('is-checked'),
    ).toBe(true);

    await click('全部恢复出厂文字');
    expect(post).not.toHaveBeenCalled();
    expect(kit.info).toHaveBeenCalledTimes(1);
    expect(control(cells('标题')[1]!).value).toBe('');
    expect(control(cell('打勾的要点')).value).toBe('');
    expect(
      cell('不显示「控制台能力」区')
        .querySelector('.el-switch')!
        .classList.contains('is-checked'),
    ).toBe(false);
    // 表单还在，没有变成「还没有内容」
    expect(document.body.querySelectorAll('.ble-field')).toHaveLength(18);

    await click('保存');
    expect(sent().id).toBe(9);
    expect(sent().payload).toEqual(EMPTY);
  });

  it('要点超过 8 行、或者某一行超过 20 个字：先说清楚，不发请求', async () => {
    await mount('home_copy');
    await type(cell('打勾的要点'), '1\n2\n3\n4\n5\n6\n7\n8\n9');
    await click('保存');
    expect(post).not.toHaveBeenCalled();
    expect(kit.error).toHaveBeenLastCalledWith('「打勾的要点」最多 8 行');

    await type(
      cell('打勾的要点'),
      '开机\n\n这一条要点写得太长了已经超过二十个字的上限了',
    );
    await click('保存');
    expect(post).not.toHaveBeenCalled();
    expect(kit.error).toHaveBeenLastCalledWith(
      '「打勾的要点」第 2 行超过 20 个字',
    );

    // 8 行以内、中间有空行：能存，空行由后端去掉
    await type(cell('打勾的要点'), '上架\n\n巡检');
    await click('保存');
    expect(sent().payload.console_points).toBe('上架\n\n巡检');
  });

  it('后端不收（如要点行数不对）：把后端的话提示出来', async () => {
    post.mockResolvedValue({
      data: { code: 1, message: '控制台能力要点最多 8 行' },
    });
    await mount('home_copy');
    await click('保存');
    expect(kit.error).toHaveBeenLastCalledWith('控制台能力要点最多 8 行');
    expect(saved).not.toHaveBeenCalled();
  });
});

describe('原来的栏目不受影响', () => {
  it('顶部公告条（单个对象、没配就不显示）：没配时是「还没有内容」和「添加」', async () => {
    await mount('notice');
    expect(text()).toContain('还没有内容，官网上这个栏目不会显示。');
    expect(document.body.querySelectorAll('.ble-field')).toHaveLength(0);
    expect(button('全部恢复出厂文字')).toBeUndefined();
    await click('添加');
    expect(document.body.querySelectorAll('.ble-field')).toHaveLength(3);
    expect(document.body.querySelectorAll('.ble-group')).toHaveLength(0);
    expect(button('删除内容')).toBeDefined();
    // 必填的没填：拦下
    await click('保存');
    expect(post).not.toHaveBeenCalled();
    expect(kit.error).toHaveBeenLastCalledWith('请填写「公告文案」');
  });

  it('常见问题（多条）：照旧是「第 N 条」、上移下移删除、添加一条', async () => {
    await mount('faqs', {
      block_key: 'faqs',
      id: 3,
      name: '常见问题',
      payload: [
        { a: '答一', q: '问一' },
        { a: '答二', q: '问二' },
      ],
      scope: 'home',
      sort: 28,
      status: 1,
    });
    expect(
      [...document.body.querySelectorAll('.ble-row-head b')].map((b) =>
        text(b),
      ),
    ).toEqual(['第 1 条', '第 2 条']);
    expect(button('添加一条（最多 12 条）')).toBeDefined();
    await click('保存');
    expect(sent().payload).toEqual([
      { a: '答一', q: '问一' },
      { a: '答二', q: '问二' },
    ]);
  });
});
