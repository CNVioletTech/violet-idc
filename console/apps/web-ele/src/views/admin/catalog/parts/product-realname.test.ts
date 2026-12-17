import { createApp, h, nextTick, reactive, ref } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 商品编辑弹窗里的「实名要求」一项（2.6.0.0 需求表 #12 第 2 条）。组件和接口封装用真的，
 * 请求客户端换成假的（信封照后端 handler/product/realname_policy_pro.go：成功 code 60100）。
 * 弹窗按商品管理页（adm/views/catalog/products/index.vue）的摆法搭：ElDialog 关掉不销毁内容，每次打开 openSeq 加一，
 * 商品保存成功后调组件的 save(商品编号)。
 *  - 打开已有商品取它现在的设置；新建的不取，默认「跟随全站」；
 *  - 没改过不发保存请求；改了才 PUT，新建的商品存到刚拿到的新编号上；
 *  - 保存失败把原因交回弹窗；取不到现在的设置时不让改，免得把别人设好的盖掉。
 */
const perms = vi.hoisted(() => ({ denied: new Set<string>() }));
vi.mock('#/admin/kit', () => ({
  hasPermission: (p: string) => !perms.denied.has(p),
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));

const sent: Array<{ data?: any; method: string; url: string }> = [];
let reply: (req: { data?: any; method: string; url: string }) => any;
vi.mock('#/adm/utils/request', () => ({
  default: {
    request: async (config: any) => {
      sent.push({ data: config.data, method: config.method, url: config.url });
      const body = reply(config);
      if (body.success === true) body.code = 0;
      return { data: body };
    },
  },
}));

// 照商品管理页的取法按 glob 取
const found = import.meta.glob('./product-realname.vue');
const ProductRealname = ((await found['./product-realname.vue']!()) as any)
  .default;
const { ElDialog, ElForm } = await import('element-plus');

const ok = (data: unknown) => ({
  code: 60_100,
  data,
  message: '操作成功',
  success: true,
});
/** 假后端：每个商品存着一个值 */
let store: Record<number, string> = {};
let globalRequired = false;
const backend = (req: { data?: any; method: string; url: string }) => {
  const id = Number(/products\/(\d+)\/realname-policy/.exec(req.url)?.[1]);
  if (req.method === 'put') store[id] = req.data.realname_policy;
  return ok({
    global_required: globalRequired,
    product_id: id,
    realname_policy: store[id] ?? 'inherit',
  });
};

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
/** 三个选项里现在选中的那个 */
const picked = () =>
  (
    document.body.querySelector('.el-radio-button.is-active')?.textContent || ''
  ).trim();
const disabled = () =>
  [...document.body.querySelectorAll('.el-radio-button')].every((b) =>
    b.classList.contains('is-disabled'),
  );
const pick = (label: string) =>
  (
    [...document.body.querySelectorAll('.el-radio-button')]
      .find((b) => (b.textContent || '').trim() === label)!
      .querySelector('input') as HTMLInputElement
  ).click();

const mounted: Array<() => void> = [];
/** 和商品管理页一样的弹窗；openEdit(id) 就是那一页的「打开编辑」，save(id) 是商品保存成功后调的那一下 */
async function mountDialog(productId: number) {
  const state = reactive({ open: true, openSeq: 1, productId });
  const part = ref<any>(null);
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(
        ElDialog,
        { appendToBody: true, destroyOnClose: false, modelValue: state.open },
        () =>
          h(ElForm, { labelWidth: '100px' }, () =>
            h(ProductRealname, {
              openSeq: state.openSeq,
              productId: state.productId,
              ref: part,
            }),
          ),
      ),
  });
  app.mount(el);
  mounted.push(() => {
    app.unmount();
    el.remove();
  });
  await tick();
  return {
    close: () => (state.open = false),
    async openEdit(id: number) {
      state.openSeq++;
      state.productId = id;
      state.open = true;
      await tick();
    },
    save: (id: number): Promise<string> => part.value.save(id),
    state,
  };
}
const puts = () => sent.filter((r) => r.method === 'put');

beforeEach(() => {
  for (const off of mounted.splice(0)) off();
  document.body.innerHTML = '';
  sent.length = 0;
  perms.denied.clear();
  store = {};
  globalRequired = false;
  reply = backend;
});

describe('商品编辑弹窗里的「实名要求」', () => {
  it('打开已有商品：取它现在的设置；跟随全站时写明全站开关现在开没开', async () => {
    store[5] = 'on';
    const d = await mountDialog(5);
    expect(sent).toEqual([
      {
        data: undefined,
        method: 'get',
        url: '/v1/admin/products/5/realname-policy',
      },
    ]);
    expect(text()).toContain('实名要求');
    expect(picked()).toBe('必须实名');
    expect(text()).toContain('客户没完成实名认证就不能买这个商品');
    expect(text()).toContain('代客下单不拦，只提示');

    globalRequired = true;
    await d.openEdit(6);
    expect(picked()).toBe('跟随全站');
    expect(text()).toContain('全站开关现在：下单必须实名。');
    globalRequired = false;
    await d.openEdit(7);
    expect(text()).toContain('全站开关现在：不要求实名。');
  });

  it('没改过：商品保存后不发保存请求', async () => {
    store[5] = 'off';
    const d = await mountDialog(5);
    expect(picked()).toBe('不需要');
    expect(await d.save(5)).toBe('');
    expect(puts()).toEqual([]);
  });

  it('改了：商品保存后 PUT 新的值；再保存一次（没再改）不重复发', async () => {
    const d = await mountDialog(5);
    pick('必须实名');
    await tick();
    expect(await d.save(5)).toBe('');
    expect(puts()).toEqual([
      {
        data: { realname_policy: 'on' },
        method: 'put',
        url: '/v1/admin/products/5/realname-policy',
      },
    ]);
    expect(await d.save(5)).toBe('');
    expect(puts()).toHaveLength(1);
    // 改回跟随全站也是一次改动
    pick('跟随全站');
    await tick();
    expect(await d.save(5)).toBe('');
    expect(puts()[1]!.data).toEqual({ realname_policy: 'inherit' });
  });

  it('新建商品：不取，默认跟随全站、不说全站开关；选了别的，存到刚拿到的新编号上', async () => {
    const d = await mountDialog(0);
    expect(sent).toEqual([]);
    expect(picked()).toBe('跟随全站');
    expect(text()).not.toContain('全站开关现在');
    // 没选别的：新商品本来就是跟随全站，不用存
    expect(await d.save(88)).toBe('');
    expect(puts()).toEqual([]);

    pick('不需要');
    await tick();
    expect(await d.save(88)).toBe('');
    expect(puts()).toEqual([
      {
        data: { realname_policy: 'off' },
        method: 'put',
        url: '/v1/admin/products/88/realname-policy',
      },
    ]);
  });

  it('新建商品选了别的、却没拿到新编号：不发请求，把原因交回弹窗', async () => {
    const d = await mountDialog(0);
    pick('必须实名');
    await tick();
    expect(await d.save(0)).toBe('没拿到商品编号，请重新打开这个商品再设置');
    expect(puts()).toEqual([]);
  });

  it('保存失败：把后端的原因交回弹窗；选的值还在，再保存会重发', async () => {
    const d = await mountDialog(5);
    pick('必须实名');
    await tick();
    reply = (req) =>
      req.method === 'put'
        ? { code: 60_102, message: '商品更新失败', success: false }
        : backend(req);
    expect(await d.save(5)).toBe('商品更新失败');
    expect(picked()).toBe('必须实名');
    reply = backend;
    expect(await d.save(5)).toBe('');
    expect(puts()).toHaveLength(2);
    expect(store[5]).toBe('on');
  });

  it('新建的商品存好以后编号从 0 变成新编号：选好的值不被冲掉，也不重新取', async () => {
    const d = await mountDialog(0);
    pick('必须实名');
    await tick();
    // 商品管理页在「商品存好了、实名要求没存上」时把弹窗转成编辑这个商品
    d.state.productId = 88;
    await tick();
    expect(picked()).toBe('必须实名');
    expect(sent).toEqual([]);
    expect(await d.save(88)).toBe('');
    expect(store[88]).toBe('on');
  });

  it('同一个弹窗再打开别的商品、或重新打开同一个商品：重新取，上次没保存的选择不留', async () => {
    store[5] = 'on';
    const d = await mountDialog(5);
    pick('不需要');
    await tick();
    d.close();
    await tick();
    await d.openEdit(6);
    expect(picked()).toBe('跟随全站');
    await d.openEdit(5);
    expect(picked()).toBe('必须实名');
    expect(sent.map((r) => r.url)).toEqual([
      '/v1/admin/products/5/realname-policy',
      '/v1/admin/products/6/realname-policy',
      '/v1/admin/products/5/realname-policy',
    ]);
    // 没保存的「不需要」没有留下来，也不会被存上去
    expect(await d.save(5)).toBe('');
    expect(puts()).toEqual([]);
  });

  it('现在的设置没取到：写明原因、不让改，保存时不发请求（不把别人设好的盖成跟随全站）；重试取到了再改', async () => {
    store[5] = 'on';
    reply = () => ({ code: 60_104, message: '商品不存在', success: false });
    const d = await mountDialog(5);
    expect(text()).toContain('现在的设置没取到：商品不存在');
    expect(disabled()).toBe(true);
    expect(await d.save(5)).toBe('');
    expect(puts()).toEqual([]);

    reply = backend;
    [...document.body.querySelectorAll('button')]
      .find((b) => (b.textContent || '').trim() === '重试')!
      .click();
    await tick();
    expect(picked()).toBe('必须实名');
    expect(disabled()).toBe(false);
  });

  it('没有「商品-详情」权限点的管理员打开已有商品：这一项不出现，也不发请求', async () => {
    perms.denied.add('admin:products::get');
    const d = await mountDialog(5);
    expect(text()).not.toContain('实名要求');
    expect(sent).toEqual([]);
    expect(await d.save(5)).toBe('');
    expect(sent).toEqual([]);
  });

  it('没有「商品-更新」权限点：只能看，写明原因；新建商品时这一项不出现', async () => {
    perms.denied.add('admin:products::put');
    store[5] = 'on';
    const d = await mountDialog(5);
    expect(picked()).toBe('必须实名');
    expect(disabled()).toBe(true);
    expect(text()).toContain('你没有修改商品的权限，这一项只能看。');
    expect(await d.save(5)).toBe('');
    expect(puts()).toEqual([]);
    await d.openEdit(0);
    expect(text()).not.toContain('实名要求');
  });
});
