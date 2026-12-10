import { createApp, h, nextTick, reactive } from 'vue';

import { beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 「设置实名状态」弹窗（2.6.0.0 需求表 #12 第 1 条，两个版本都有）。弹窗和接口封装用真的，
 * 请求客户端换成假的：信封照后端——成功是 HTTP 200 + {code: 60010, success: true, data}，
 * 业务失败是 HTTP 200 + {code, success: false, message}；管理后台的请求客户端把成功的包统一成 code 0。
 *  - 只能设成已实名 / 未实名，默认选和当前相反的，当前已经是的那个不能选；
 *  - 原因必填，没填不发请求；
 *  - 设好了把结果交回页面并关窗；后端说「没有变化」（别人刚改过）也关窗，让页面重新取；别的失败留在弹窗里。
 *  - 待定单 #10：设置成功后后端会通知客户新的状态（站内信一定发，邮件 / 短信按通知模板和发送设置），
 *    通知里不带原因。弹窗要写明会通知、原因只在后台看得到，不能再写「不会通知客户」。
 */
const kit = vi.hoisted(() => ({
  error: vi.fn(),
  success: vi.fn(),
  warning: vi.fn(),
}));
vi.mock('#/admin/kit', () => ({
  KitMessage: kit,
  t: (s: string, p?: Record<string, any>) =>
    s.replaceAll(/\{(\w+)\}/g, (_, k) => String(p?.[k] ?? '')),
}));
/** 这一版有没有实名功能（社区版没有） */
const edition = vi.hoisted(() => ({ realname: true }));
vi.mock('#/console/edition', () => ({
  editionHas: (f?: string) => f !== 'realname' || edition.realname,
}));

const sent: Array<{ data?: any; method: string; params?: any; url: string }> =
  [];
let reply: (req: { data?: any; method: string; url: string }) => any;
vi.mock('#/adm/utils/request', () => ({
  default: {
    request: async (config: any) => {
      sent.push({
        data: config.data,
        method: config.method,
        params: config.params,
        url: config.url,
      });
      const body = reply(config);
      if (body.success === true) body.code = 0;
      return { data: body };
    },
  },
}));

const { default: Dialog } = await import('./realname-status-dialog.vue');

const ok = (data: unknown) => ({
  code: 60_010,
  data,
  message: '操作成功',
  success: true,
});
const fail = (code: number, message: string) => ({
  code,
  message,
  success: false,
});

const tick = async () => {
  for (let i = 0; i < 10; i++) await nextTick();
  await new Promise((r) => setTimeout(r, 30));
};
/** 表单项下面的红字晚 100 毫秒才出来（组件库自己做了防抖）：看它之前多等一会儿 */
const settle = async () => {
  await tick();
  await new Promise((r) => setTimeout(r, 150));
  await tick();
};
const text = () => (document.body.textContent || '').replaceAll(/\s+/g, ' ');
const button = (label: string) =>
  [...document.body.querySelectorAll('button')].find(
    (b) => (b.textContent || '').trim() === label,
  ) as HTMLButtonElement | undefined;
/** 两个选项现在的样子：选没选中、能不能选 */
const radios = () =>
  Object.fromEntries(
    [...document.body.querySelectorAll('.el-radio')].map((r) => [
      (r.textContent || '').trim(),
      {
        checked: r.classList.contains('is-checked'),
        disabled: r.classList.contains('is-disabled'),
      },
    ]),
  );
const choose = (label: string) =>
  (
    [...document.body.querySelectorAll('.el-radio')]
      .find((r) => (r.textContent || '').trim() === label)!
      .querySelector('input') as HTMLInputElement
  ).click();
function typeReason(value: string) {
  const area = document.body.querySelector('textarea') as HTMLTextAreaElement;
  area.value = value;
  area.dispatchEvent(new Event('input'));
}

const mounted: Array<() => void> = [];
async function open(tenant: {
  id: number;
  name?: string;
  real_name_status?: number;
}) {
  const state = reactive({ open: true, tenant });
  const done = vi.fn();
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({
    render: () =>
      h(Dialog, {
        modelValue: state.open,
        onDone: done,
        'onUpdate:modelValue': (v: boolean) => (state.open = v),
        tenant: state.tenant,
      }),
  });
  app.mount(el);
  mounted.push(() => {
    app.unmount();
    el.remove();
  });
  await tick();
  return { done, state };
}

beforeEach(() => {
  for (const off of mounted.splice(0)) off();
  document.body.innerHTML = '';
  sent.length = 0;
  edition.realname = true;
  for (const f of Object.values(kit)) f.mockClear();
  reply = () => ok({ from_status: 0, log_id: 34, tenant_id: 12, to_status: 1 });
});

describe('设置实名状态弹窗', () => {
  it('已实名的客户：默认选「未实名」，「已实名」不能选；写明是谁、现在是什么状态', async () => {
    await open({ id: 12, name: '示例科技', real_name_status: 1 });
    expect(text()).toContain('示例科技');
    expect(text()).toContain('#12');
    expect(text()).toMatch(/当前状态\s*已实名/);
    expect(radios()).toEqual({
      已实名: { checked: false, disabled: true },
      未实名: { checked: true, disabled: false },
    });
    expect(text()).toContain('已经买的不受影响');
  });

  it('写明设置后会通知客户、通知里不带原因；原因那一栏写明只在后台看得到', async () => {
    await open({ id: 12, name: '示例科技', real_name_status: 0 });
    const note = (
      document.body.querySelector('.rs-note')?.textContent || ''
    ).replaceAll(/\s+/g, ' ');
    expect(note).toContain('设置后会通知客户新的实名状态');
    expect(note).toContain('站内信');
    expect(note).toContain('通知里不带原因');
    // 照旧说明会留痕
    expect(note).toContain('记入操作日志和实名状态变更记录');
    expect(text()).not.toContain('不会通知客户');
    // 原因输入框下面的说明：管理员是按「写给后台看」填的
    const reasonHint = (
      document.body.querySelector('.rs-reason-hint')?.textContent || ''
    ).replaceAll(/\s+/g, ' ');
    expect(reasonHint).toContain('原因只在后台看得到');
    expect(reasonHint).toContain('不会发给客户');
    // 说明挂在原因这一项里，不是别处
    expect(
      document.body
        .querySelector('.rs-reason-hint')!
        .closest('.el-form-item')!
        .querySelector('textarea'),
    ).not.toBeNull();
  });

  it('审核中的客户：两个都能选，默认「已实名」并说明等于手工通过；提醒在线核验的结果还会覆盖', async () => {
    await open({ id: 7, name: '孙七', real_name_status: 2 });
    expect(radios()).toEqual({
      已实名: { checked: true, disabled: false },
      未实名: { checked: false, disabled: false },
    });
    expect(text()).toContain('等于手工通过');
    expect(text()).toContain('渠道之后回来的结果仍会覆盖这次设置');
    choose('未实名');
    await tick();
    expect(text()).toContain('从待审批里拿掉');
  });

  it('没填原因点确定：不发请求，提示「请填写原因」', async () => {
    const { done } = await open({ id: 12, real_name_status: 0 });
    // 没带名字的客户只写一次编号
    expect(text().match(/#12/g)).toHaveLength(1);
    button('确定')!.click();
    await settle();
    expect(sent).toEqual([]);
    expect(text()).toContain('请填写原因');
    expect(done).not.toHaveBeenCalled();
    // 只有空白也不行
    typeReason('   ');
    await tick();
    button('确定')!.click();
    await tick();
    expect(sent).toEqual([]);
  });

  it('填了原因：POST real-name-status（原因去掉首尾空白），提示、把结果交回页面、关窗', async () => {
    const { done, state } = await open({
      id: 12,
      name: '示例科技',
      real_name_status: 0,
    });
    typeReason('  线下核对过营业执照原件  ');
    await tick();
    button('确定')!.click();
    await tick();
    expect(sent).toEqual([
      {
        data: { reason: '线下核对过营业执照原件', status: 1 },
        method: 'post',
        params: undefined,
        url: '/v1/admin/tenants/12/real-name-status',
      },
    ]);
    expect(kit.success).toHaveBeenCalledWith('已设为已实名');
    expect(done).toHaveBeenCalledWith({
      from_status: 0,
      log_id: 34,
      tenant_id: 12,
      to_status: 1,
    });
    expect(state.open).toBe(false);
  });

  it('设成未实名：status 传 0', async () => {
    reply = () =>
      ok({ from_status: 1, log_id: 35, tenant_id: 12, to_status: 0 });
    const { done } = await open({ id: 12, real_name_status: 1 });
    typeReason('证件过期');
    await tick();
    button('确定')!.click();
    await tick();
    expect(sent[0]!.data).toEqual({ reason: '证件过期', status: 0 });
    expect(kit.success).toHaveBeenCalledWith('已设为未实名');
    expect(done.mock.calls[0]![0].to_status).toBe(0);
  });

  it('后端说没有变化（60055，别人刚改过）：提示、关窗，交回 null 让页面重新取', async () => {
    reply = () => fail(60_055, '实名状态没有变化');
    const { done, state } = await open({ id: 12, real_name_status: 0 });
    typeReason('线下核对过');
    await tick();
    button('确定')!.click();
    await tick();
    expect(kit.warning).toHaveBeenCalledWith('实名状态没有变化');
    expect(done).toHaveBeenCalledWith(null);
    expect(state.open).toBe(false);
    expect(kit.success).not.toHaveBeenCalled();
  });

  it('别的失败（写库失败、没权限）：留在弹窗里显示后端的原因，填的原因还在，可以再点', async () => {
    reply = () => fail(60_057, '设置实名状态失败，请稍后重试');
    const { done, state } = await open({ id: 12, real_name_status: 0 });
    typeReason('线下核对过');
    await tick();
    button('确定')!.click();
    await settle();
    expect(text()).toContain('设置实名状态失败，请稍后重试');
    expect(done).not.toHaveBeenCalled();
    expect(state.open).toBe(true);
    expect(
      (document.body.querySelector('textarea') as HTMLTextAreaElement).value,
    ).toBe('线下核对过');
    reply = () =>
      ok({ from_status: 0, log_id: 36, tenant_id: 12, to_status: 1 });
    button('确定')!.click();
    await tick();
    expect(sent).toHaveLength(2);
    expect(done).toHaveBeenCalledTimes(1);
    expect(state.open).toBe(false);
  });

  it('社区版：说明这个状态只作为记录，不提待审批和在线核验', async () => {
    edition.realname = false;
    await open({ id: 12, real_name_status: 2 });
    expect(text()).toContain('这一版下单不按实名拦，这个状态只作为记录。');
    expect(text()).not.toContain('待审批');
    expect(text()).not.toContain('在线核验');
  });

  it('关掉再打开：上次填的原因清空，默认项按现在的状态重新选', async () => {
    const { state } = await open({ id: 12, real_name_status: 0 });
    typeReason('没提交的原因');
    await tick();
    button('取消')!.click();
    await tick();
    expect(state.open).toBe(false);
    state.tenant = { id: 12, real_name_status: 1 };
    state.open = true;
    await tick();
    expect(
      (document.body.querySelector('textarea') as HTMLTextAreaElement).value,
    ).toBe('');
    expect(radios()['未实名']).toEqual({ checked: true, disabled: false });
    expect(sent).toEqual([]);
  });
});
