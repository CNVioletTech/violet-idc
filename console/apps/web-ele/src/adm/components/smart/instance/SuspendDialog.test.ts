import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import { createApp, defineComponent, h, nextTick, ref } from 'vue';

import ElementPlus from 'element-plus';
import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台暂停实例的弹窗（待办 #100；后端 48330ceb，对接说明 delivery-frontend-api.md 4.8）。
 * 两栏分开、各自标明客户看不看得到：
 *  - 内部备注 → reason（写进管理员备注、会覆盖原来的，客户看不到；不填不传）；
 *  - 给客户看的说明 → customer_reason（选填，最多 200 字；不填客户看到「管理员已暂停这台实例，请联系客服」）。
 * 弹窗和接口封装用真的（Element Plus 也是真的），只把请求层换成假的，看实际发出去的请求体。
 *
 * 同一个弹窗还管「修改说明」（mode = reason，后端 77906c01）：已暂停的实例只改给客户看的说明，
 * PUT …/suspend-reason {"customer_reason": "…"}，不操作机器、不动管理员备注；清空 = 恢复默认说明。
 */
const t = (s: string, p?: Record<string, any>) =>
  s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''));
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  info: vi.fn(),
  success: vi.fn(),
  warning: vi.fn()
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  useI18n: () => ({
    t: (s: string, p?: Record<string, any>) =>
      s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? ''))
  })
}));
const showSyncResult = vi.hoisted(() => vi.fn());
vi.mock('#/admin/sync-notice', () => ({ showSyncResult }));
const post = vi.hoisted(() => vi.fn());
const put = vi.hoisted(() => vi.fn());
vi.mock('@/utils/request', () => ({ default: { post, put } }));

const { default: SuspendDialog } = await import('./SuspendDialog.vue');

const tick = async (ms = 20) => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, ms));
};
/** 弹窗外框：开着的时候把标题、内容、底部按钮摆出来 */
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

const INSTANCE = { id: 7, name: 'web-01', remark: '' };
/** 页面那一侧：开关、要暂停的实例、暂停成功后的回调 */
const open = ref(false);
const instance = ref<any>({ ...INSTANCE });
/** suspend = 暂停（默认）；reason = 只改给客户看的说明 */
const mode = ref<'reason' | 'suspend' | undefined>(undefined);
const done = vi.fn();
async function mountDialog() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(SuspendDialog as any, {
        modelValue: open.value,
        'onUpdate:modelValue': (v: boolean) => (open.value = v),
        instance: instance.value,
        mode: mode.value,
        onDone: done
      })
  });
  app.use(ElementPlus);
  app.component('KitModal', KitModal);
  (app.config.globalProperties as any).$t = t;
  app.mount(el);
  open.value = true;
  await tick();
  return () => {
    app.unmount();
    el.remove();
  };
}
const text = (el: Element | null = document.body) =>
  (el?.textContent || '').replaceAll(/\s+/g, ' ').trim();
const item = (kind: 'customer' | 'note') =>
  document.body.querySelector(`.susp-item--${kind}`) as HTMLElement;
const area = (kind: 'customer' | 'note') =>
  item(kind).querySelector('textarea') as HTMLTextAreaElement;
async function type(kind: 'customer' | 'note', value: string) {
  const el = area(kind);
  el.value = value;
  el.dispatchEvent(new Event('input'));
  await tick();
}
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label
  ) as HTMLButtonElement;
async function confirm() {
  button('确认暂停').click();
  await tick();
}
const sent = () => post.mock.calls.map((c) => c[1]);

describe('后台暂停弹窗：内部备注和给客户看的说明分开', () => {
  beforeEach(() => {
    document.body.innerHTML = '';
    open.value = false;
    mode.value = undefined;
    instance.value = { ...INSTANCE };
    done.mockClear();
    showSyncResult.mockClear();
    kit.error.mockClear();
    kit.warning.mockClear();
    post.mockReset();
    post.mockResolvedValue({ data: { code: 0, data: {} } });
    put.mockReset();
  });

  it('两栏各有标题，写清楚哪一栏客户看得到、哪一栏看不到', async () => {
    const unmount = await mountDialog();
    expect(text(document.body.querySelector('h3'))).toBe('暂停实例 web-01');
    // 内部备注：客户看不到，会覆盖原来的管理员备注，不填就保留
    expect(text(item('note'))).toContain('内部备注');
    expect(text(item('note'))).toContain('客户看不到');
    expect(text(item('note'))).not.toContain('客户看得到');
    expect(text(item('note'))).toContain(
      '填了会覆盖这台实例原来的管理员备注；不填就保留原来的备注'
    );
    // 给客户看的说明：客户看得到，选填，最多 200 字，不填显示通用的那句
    expect(text(item('customer'))).toContain('给客户看的说明');
    expect(text(item('customer'))).toContain('客户看得到');
    expect(text(item('customer'))).not.toContain('客户看不到');
    expect(text(item('customer'))).toContain('选填，最多 200 字');
    expect(text(item('customer'))).toContain(
      '不填就显示：管理员已暂停这台实例，请联系客服'
    );
    expect(text(item('customer'))).toContain('内部情况别写在这里');
    unmount();
  });

  it('「给客户看的说明」输入框限 200 字，占位是不填时客户看到的那句；两栏一开始都是空的', async () => {
    const unmount = await mountDialog();
    expect(area('customer').getAttribute('maxlength')).toBe('200');
    expect(area('customer').getAttribute('placeholder')).toBe(
      '管理员已暂停这台实例，请联系客服'
    );
    expect(area('customer').value).toBe('');
    expect(area('note').value).toBe('');
    unmount();
  });

  it('两栏都不填直接确认：请求体是空的（没有固定的「管理员操作」），关掉弹窗、提示已暂停、通知页面刷新', async () => {
    const unmount = await mountDialog();
    await confirm();
    expect(post).toHaveBeenCalledTimes(1);
    expect(post.mock.calls[0]![0]).toBe('/v1/admin/service-instances/7/suspend');
    expect(sent()).toEqual([{}]);
    expect(open.value).toBe(false);
    expect(showSyncResult).toHaveBeenCalledWith(undefined, '已暂停');
    expect(done).toHaveBeenCalledTimes(1);
    unmount();
  });

  it('只填给客户看的说明：只带 customer_reason，不带 reason（原来的管理员备注不动）', async () => {
    const unmount = await mountDialog();
    await type('customer', ' 机房割接，预计 12 月 6 日恢复 ');
    await confirm();
    expect(sent()).toEqual([
      { customer_reason: '机房割接，预计 12 月 6 日恢复' }
    ]);
    unmount();
  });

  it('只填内部备注：只带 reason', async () => {
    const unmount = await mountDialog();
    await type('note', '涉嫌滥用，工单 #812');
    await confirm();
    expect(sent()).toEqual([{ reason: '涉嫌滥用，工单 #812' }]);
    unmount();
  });

  it('两栏都填：各进各的字段，不会串', async () => {
    const unmount = await mountDialog();
    await type('note', '涉嫌滥用，工单 #812');
    await type('customer', '请联系客服处理');
    await confirm();
    expect(sent()).toEqual([
      { customer_reason: '请联系客服处理', reason: '涉嫌滥用，工单 #812' }
    ]);
    unmount();
  });

  it('实例原来有管理员备注：弹窗里列出来，让管理员知道填了会覆盖掉什么', async () => {
    instance.value = { ...INSTANCE, remark: '大客户，暂停前先打电话' };
    const unmount = await mountDialog();
    expect(text(item('note'))).toContain(
      '现在的管理员备注：大客户，暂停前先打电话'
    );
    // 列出来只是给人看的，不会自动填进输入框、不会跟着请求发出去
    expect(area('note').value).toBe('');
    await confirm();
    expect(sent()).toEqual([{}]);
    unmount();
  });

  it('没有管理员备注：不显示「现在的管理员备注」', async () => {
    const unmount = await mountDialog();
    expect(text()).not.toContain('现在的管理员备注');
    unmount();
  });

  it('说明超过 200 字（输入法、粘贴绕过了输入框的限制）：不发请求，提示删短', async () => {
    const unmount = await mountDialog();
    await type('customer', '字'.repeat(201));
    await confirm();
    expect(post).not.toHaveBeenCalled();
    expect(kit.warning).toHaveBeenCalledWith(
      '「给客户看的说明」最多 200 字，现在是 201 字，请删短一些'
    );
    expect(open.value).toBe(true);
    unmount();
  });

  it('正好 200 字能提交', async () => {
    const unmount = await mountDialog();
    await type('customer', '字'.repeat(200));
    await confirm();
    expect(sent()).toEqual([{ customer_reason: '字'.repeat(200) }]);
    unmount();
  });

  it('后端回 10003（说明超长）：弹窗不关，提示里写明最多 200 字，填的话还在', async () => {
    post.mockResolvedValue({
      data: { code: 10_003, message: '请求参数错误', success: false }
    });
    const unmount = await mountDialog();
    await type('note', '内部说明');
    await type('customer', '给客户的话');
    await confirm();
    expect(kit.error).toHaveBeenCalledWith(
      '请求参数错误：「给客户看的说明」最多 200 字'
    );
    expect(open.value).toBe(true);
    expect(area('note').value).toBe('内部说明');
    expect(area('customer').value).toBe('给客户的话');
    expect(done).not.toHaveBeenCalled();
    expect(showSyncResult).not.toHaveBeenCalled();
    unmount();
  });

  it('别的失败（比如实例已经是暂停状态）：提示后端的原话，弹窗不关', async () => {
    post.mockResolvedValue({
      data: { code: 60_506, message: '服务实例已暂停', success: false }
    });
    const unmount = await mountDialog();
    await confirm();
    expect(kit.error).toHaveBeenCalledWith('服务实例已暂停');
    expect(open.value).toBe(true);
    expect(done).not.toHaveBeenCalled();
    unmount();
  });

  it('上游没当场同步上（回包带 notice）：照旧交给同步提示，不当成报错', async () => {
    const notice = {
      reason: '上游超时',
      remote_sync: 'retrying',
      task_id: 31,
      verb: 'suspend',
      verb_label: '暂停'
    };
    post.mockResolvedValue({ data: { code: 0, data: { notice } } });
    const unmount = await mountDialog();
    await confirm();
    expect(showSyncResult).toHaveBeenCalledWith(notice, '已暂停');
    expect(kit.error).not.toHaveBeenCalled();
    expect(done).toHaveBeenCalledTimes(1);
    unmount();
  });

  it('点取消：不发请求，关掉弹窗', async () => {
    const unmount = await mountDialog();
    await type('customer', '写了一半');
    button('取消').click();
    await tick();
    expect(post).not.toHaveBeenCalled();
    expect(open.value).toBe(false);
    unmount();
  });

  it('再打开（换一台实例）：上次填的两栏都清空，不会带到下一台', async () => {
    const unmount = await mountDialog();
    await type('note', '上一台的内部备注');
    await type('customer', '上一台给客户的话');
    button('取消').click();
    await tick();
    instance.value = { id: 8, name: 'web-02', remark: '' };
    open.value = true;
    await tick();
    expect(text(document.body.querySelector('h3'))).toBe('暂停实例 web-02');
    expect(area('note').value).toBe('');
    expect(area('customer').value).toBe('');
    await confirm();
    expect(post.mock.calls[0]![0]).toBe('/v1/admin/service-instances/8/suspend');
    expect(sent()).toEqual([{}]);
    unmount();
  });

  it('提交中再点确认：只发一次请求', async () => {
    let release: (v: unknown) => void = () => {};
    post.mockReturnValue(new Promise((r) => (release = r)));
    const unmount = await mountDialog();
    button('确认暂停').click();
    await tick();
    button('确认暂停').click();
    await tick();
    expect(post).toHaveBeenCalledTimes(1);
    release({ data: { code: 0, data: {} } });
    await tick();
    expect(open.value).toBe(false);
    unmount();
  });
});

describe('后台「修改说明」：已暂停的实例只改给客户看的说明', () => {
  const BY_ADMIN = '管理员已暂停这台实例，请联系客服';
  const CUSTOM = '机房割接，预计今晚 22 点恢复';
  /** 管理员暂停时写过说明的实例 */
  const withCustom = () => ({
    ...INSTANCE,
    extra: { suspension: { at: '2026-12-05T03:00:00+08:00', code: 'admin', text: CUSTOM } },
    remark: '涉嫌滥用，工单 #812',
    status: 2,
    suspend_reason: CUSTOM
  });
  /** 管理员暂停时没写说明，客户看到的是默认的那句 */
  const withDefault = () => ({
    ...INSTANCE,
    extra: { suspension: { at: '2026-12-05T03:00:00+08:00', code: 'admin' } },
    status: 2,
    suspend_reason: BY_ADMIN
  });
  const save = async () => {
    button('保存说明').click();
    await tick();
  };
  const putSent = () => put.mock.calls.map((c) => [c[0], c[1]]);

  beforeEach(() => {
    document.body.innerHTML = '';
    open.value = false;
    mode.value = 'reason';
    instance.value = withCustom();
    done.mockClear();
    showSyncResult.mockClear();
    for (const m of Object.values(kit)) m.mockClear();
    post.mockReset();
    put.mockReset();
    put.mockImplementation(async (_url: string, body: any) => ({
      data: { code: 0, data: { suspend_reason: body.customer_reason || BY_ADMIN } }
    }));
  });

  it('标题是「修改给客户看的说明」，写明只改说明、不会操作机器；没有「内部备注」一栏，按钮是「保存说明」', async () => {
    const unmount = await mountDialog();
    expect(text(document.body.querySelector('h3'))).toBe(
      '修改给客户看的说明 web-01'
    );
    expect(text(document.body.querySelector('.susp-only-text'))).toContain(
      '只改给客户看的说明，不会操作机器'
    );
    expect(text(document.body.querySelector('.susp-only-text'))).toContain(
      '上游不会开机再停机，管理员备注也不动'
    );
    expect(item('note')).toBeNull();
    expect(text()).not.toContain('内部备注');
    expect(text()).not.toContain('暂停后会同步通知渠道停机');
    expect(text(item('customer'))).toContain('客户看得到');
    expect(area('customer').getAttribute('maxlength')).toBe('200');
    expect(button('保存说明')).toBeTruthy();
    expect(button('确认暂停')).toBeUndefined();
    unmount();
  });

  it('管理员写过说明：输入框预填那一段，上面写着客户现在看到的是什么', async () => {
    const unmount = await mountDialog();
    expect(area('customer').value).toBe(CUSTOM);
    expect(text(item('customer'))).toContain(`客户现在看到的：${CUSTOM}`);
    expect(text(item('customer'))).not.toContain('默认说明 ');
    expect(text(item('customer'))).toContain('清空再保存，就去掉自己写的说明，恢复默认的那句');
    unmount();
  });

  it('现在显示的是默认说明：不预填（免得原样保存把默认的那句存成自己写的），标出是默认说明，占位是那一句', async () => {
    instance.value = withDefault();
    const unmount = await mountDialog();
    expect(area('customer').value).toBe('');
    expect(area('customer').getAttribute('placeholder')).toBe(BY_ADMIN);
    expect(text(document.body.querySelector('.susp-now'))).toBe(
      `客户现在看到的：${BY_ADMIN} 默认说明`
    );
    unmount();
  });

  it('欠费暂停的实例（默认说明是欠费那句）：同样不预填，占位是欠费那句', async () => {
    const OVERDUE = '账单逾期未付，实例已暂停。付清欠费账单后会自动恢复';
    instance.value = {
      ...INSTANCE,
      extra: { suspension: { code: 'overdue' } },
      status: 2,
      suspend_reason: OVERDUE
    };
    const unmount = await mountDialog();
    expect(area('customer').value).toBe('');
    expect(area('customer').getAttribute('placeholder')).toBe(OVERDUE);
    unmount();
  });

  it('改了再保存：PUT 到 suspend-reason，请求体只有 customer_reason；不调暂停接口；提示客户现在看到的那句，带着它通知页面', async () => {
    const unmount = await mountDialog();
    await type('customer', ' 机房割接提前完成，今晚 20 点恢复 ');
    await save();
    expect(putSent()).toEqual([
      [
        '/v1/admin/service-instances/7/suspend-reason',
        { customer_reason: '机房割接提前完成，今晚 20 点恢复' }
      ]
    ]);
    expect(post).not.toHaveBeenCalled();
    expect(open.value).toBe(false);
    expect(kit.success).toHaveBeenCalledWith(
      '说明已修改，客户现在看到：机房割接提前完成，今晚 20 点恢复'
    );
    expect(done).toHaveBeenCalledTimes(1);
    expect(done).toHaveBeenCalledWith({
      suspend_reason: '机房割接提前完成，今晚 20 点恢复'
    });
    expect(showSyncResult).not.toHaveBeenCalled();
    unmount();
  });

  it('清空再保存：customer_reason 是空串（字段还在），提示已恢复默认说明和那一句', async () => {
    const unmount = await mountDialog();
    await type('customer', '');
    await save();
    expect(putSent()).toEqual([
      ['/v1/admin/service-instances/7/suspend-reason', { customer_reason: '' }]
    ]);
    expect(kit.success).toHaveBeenCalledWith(
      `已恢复默认说明，客户现在看到：${BY_ADMIN}`
    );
    expect(done).toHaveBeenCalledWith({ suspend_reason: BY_ADMIN });
    unmount();
  });

  it('现在是默认说明、填了一段再保存：按新写的发', async () => {
    instance.value = withDefault();
    const unmount = await mountDialog();
    await type('customer', '应你的要求暂停，需要恢复时请提工单');
    await save();
    expect(putSent()).toEqual([
      [
        '/v1/admin/service-instances/7/suspend-reason',
        { customer_reason: '应你的要求暂停，需要恢复时请提工单' }
      ]
    ]);
    unmount();
  });

  it('没改就点保存：不发请求（后端每改一次记一条操作日志），关掉弹窗，提示没有改动', async () => {
    const unmount = await mountDialog();
    await save();
    expect(put).not.toHaveBeenCalled();
    expect(open.value).toBe(false);
    expect(kit.info).toHaveBeenCalledWith('说明没有改动');
    expect(done).not.toHaveBeenCalled();
    unmount();

    // 现在是默认说明、输入框空着点保存，也是没改
    document.body.innerHTML = '';
    instance.value = withDefault();
    const again = await mountDialog();
    await save();
    expect(put).not.toHaveBeenCalled();
    expect(done).not.toHaveBeenCalled();
    again();
  });

  it('超过 200 字：不发请求，提示删短', async () => {
    const unmount = await mountDialog();
    await type('customer', '字'.repeat(201));
    await save();
    expect(put).not.toHaveBeenCalled();
    expect(kit.warning).toHaveBeenCalledWith(
      '「给客户看的说明」最多 200 字，现在是 201 字，请删短一些'
    );
    expect(open.value).toBe(true);
    unmount();
  });

  it('后端回 60524（实例已经不在暂停中，比如刚好被解除）：提示说明没改，关掉弹窗，通知页面刷新成现在的状态', async () => {
    put.mockResolvedValue({
      data: { code: 60_524, message: '服务实例未处于暂停状态' }
    });
    const unmount = await mountDialog();
    await type('customer', '改一下');
    await save();
    expect(kit.warning).toHaveBeenCalledWith(
      '服务实例未处于暂停状态，说明没有改。页面已按现在的状态刷新。'
    );
    expect(kit.error).not.toHaveBeenCalled();
    expect(open.value).toBe(false);
    expect(done).toHaveBeenCalledTimes(1);
    expect(done).toHaveBeenCalledWith();
    unmount();
  });

  it('后端回 60501（实例不存在）：同样提示、关掉、通知页面刷新', async () => {
    put.mockResolvedValue({ data: { code: 60_501, message: '服务实例不存在' } });
    const unmount = await mountDialog();
    await type('customer', '改一下');
    await save();
    expect(kit.warning).toHaveBeenCalledWith(
      '服务实例不存在，说明没有改。页面已按现在的状态刷新。'
    );
    expect(open.value).toBe(false);
    expect(done).toHaveBeenCalledWith();
    unmount();
  });

  it('后端回 10003（参数不对 / 超长）：弹窗不关，提示里写明最多 200 字，填的话还在', async () => {
    put.mockResolvedValue({ data: { code: 10_003, message: '请求参数错误' } });
    const unmount = await mountDialog();
    await type('customer', '改一下');
    await save();
    expect(kit.error).toHaveBeenCalledWith(
      '请求参数错误：「给客户看的说明」最多 200 字'
    );
    expect(open.value).toBe(true);
    expect(area('customer').value).toBe('改一下');
    expect(done).not.toHaveBeenCalled();
    unmount();
  });

  it('后端回 60503（写库失败）：提示后端的原话，弹窗不关，可以再点一次', async () => {
    put.mockResolvedValueOnce({
      data: { code: 60_503, message: '服务实例更新失败' }
    });
    const unmount = await mountDialog();
    await type('customer', '改一下');
    await save();
    expect(kit.error).toHaveBeenCalledWith('服务实例更新失败');
    expect(open.value).toBe(true);
    expect(done).not.toHaveBeenCalled();
    await save();
    expect(put).toHaveBeenCalledTimes(2);
    expect(open.value).toBe(false);
    expect(done).toHaveBeenCalledWith({ suspend_reason: '改一下' });
    unmount();
  });

  it('再打开（换一台实例）：预填的是那一台自己的说明，不是上一台改到一半的', async () => {
    const unmount = await mountDialog();
    await type('customer', '上一台改到一半');
    button('取消').click();
    await tick();
    expect(put).not.toHaveBeenCalled();
    instance.value = {
      ...withCustom(),
      extra: { suspension: { code: 'admin', text: '另一台的说明' } },
      id: 8,
      name: 'web-02',
      suspend_reason: '另一台的说明'
    };
    open.value = true;
    await tick();
    expect(area('customer').value).toBe('另一台的说明');
    unmount();
  });
});

describe('英文词表：弹窗里的话都有英文', () => {
  it('弹窗用 t() / $t() 写的每一句，英文词表里都有', async () => {
    const src = fs.readFileSync(
      path.join(
        path.dirname(fileURLToPath(import.meta.url)),
        'SuspendDialog.vue'
      ),
      'utf8'
    );
    const keys = [
      ...new Set(
        [...src.matchAll(/(?:\$t|\bt)\(\s*'((?:\\.|[^'\\])*)'/g)].map(
          (m) => m[1]!
        )
      )
    ];
    // 两栏的标题、看不看得到的标记、说明、按钮、几句提示；加上「修改说明」的十来句
    expect(keys.length).toBeGreaterThanOrEqual(30);
    expect(keys).toContain('保存说明');
    expect(keys).toContain('给客户看的说明');
    expect(keys).toContain('客户看得到');
    const { enBiz } = await import('@/i18n/lang/en-biz');
    const { enConsole } = await import('@/i18n/lang/en-console');
    const dict: Record<string, string> = { ...enBiz, ...enConsole };
    expect(keys.filter((k) => !dict[k])).toEqual([]);
  });
});
