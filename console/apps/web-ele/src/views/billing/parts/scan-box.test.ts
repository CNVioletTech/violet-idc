import type { ScanResult } from '#/console/pay-action';

import { createApp, h, nextTick } from 'vue';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { qrImage } from '#/utils/qr-image';

/**
 * 扫码框：码是不是按给的内容在本地画出来的；隔几秒查一次结果，办完了发 done，关了就停，
 * 查不到接着等，等太久停下来，客户自己点按钮、切回页面时马上查。
 */
const msgInfo = vi.fn();
vi.mock('element-plus', async (orig) => {
  const m: any = await orig();
  return { ...m, ElMessage: { ...m.ElMessage, info: msgInfo } };
});

const { default: ScanBox } = await import('./scan-box.vue');

const CODE = 'weixin://wxpay/bizpayurl?pr=AbCd123zz';

/** 让页面上的异步走完（定时器是假的，这里不推进时间） */
async function settle() {
  for (let i = 0; i < 6; i++) {
    await new Promise((r) => setImmediate(r));
    await nextTick();
  }
}

/** 等到条件成立：画码要压一张 PNG，不是几个节拍就完的 */
async function until(cond: () => boolean) {
  for (let i = 0; i < 2000 && !cond(); i++) await settle();
}

function mount(
  check: () => Promise<ScanResult>,
  content = CODE,
  more: Record<string, unknown> = {},
) {
  const el = document.createElement('div');
  document.body.append(el);
  const done = vi.fn();
  const closed = vi.fn();
  const app = createApp({
    render: () =>
      h(ScanBox as any, {
        check,
        content,
        lines: ['打开手机微信，用「扫一扫」扫上面的二维码完成付款。'],
        onClosed: closed,
        onDone: done,
        title: '微信扫码支付',
        ...more,
      }),
  });
  app.mount(el);
  return {
    button: () =>
      [...el.querySelectorAll('button')].find((b) =>
        /我已完成付款/.test(b.textContent || ''),
      ),
    closed,
    done,
    img: () => el.querySelector('img'),
    text: () => el.textContent || '',
    unmount: () => {
      app.unmount();
      el.remove();
    },
  };
}

describe('扫码框', () => {
  beforeEach(() => {
    // 只把 setTimeout 换成假的：画码（生成 PNG）用到的别的异步照常走
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
    msgInfo.mockClear();
    document.body.innerHTML = '';
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('码是按给的内容在本地画的图片，标题和说明写在旁边', async () => {
    const box = mount(async () => 'pending');
    await until(() => !!box.img());
    const src = box.img()?.getAttribute('src') ?? '';
    expect(src.startsWith('data:image/png;base64,')).toBe(true);
    expect(src).toBe(await qrImage(CODE));
    // 换一个内容画出来的不是同一张图：码里装的确实是这段内容
    expect(src).not.toBe(await qrImage(`${CODE}x`));
    expect(box.text()).toContain('微信扫码支付');
    expect(box.text()).toContain('用「扫一扫」扫上面的二维码');
    expect(box.text()).toContain('付款后本页会自动更新');
    box.unmount();
  });

  it('每 3 秒查一次；查到办完了发 done，不再查', async () => {
    const answers: ScanResult[] = ['pending', 'pending', 'done'];
    const check = vi.fn(async () => answers.shift() ?? 'pending');
    const box = mount(check);
    await settle();
    expect(check).toHaveBeenCalledTimes(0);
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(2);
    expect(box.done).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(3);
    expect(box.done).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(check).toHaveBeenCalledTimes(3);
    box.unmount();
  });

  it('查不到（接口出错）当成还没办完，接着等', async () => {
    let n = 0;
    const check = vi.fn(async (): Promise<ScanResult> => {
      n++;
      if (n === 1) throw new Error('network');
      return 'done';
    });
    const box = mount(check);
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    expect(box.done).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(3000);
    expect(box.done).toHaveBeenCalledTimes(1);
    box.unmount();
  });

  it('这笔已经关了：停下来写明，不再查，也不再给「我已完成付款」', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'closed');
    const box = mount(check);
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    await settle();
    expect(box.closed).toHaveBeenCalledTimes(1);
    expect(box.text()).toContain('这笔支付已经关闭');
    expect(box.button()).toBeUndefined();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(check).toHaveBeenCalledTimes(1);
    box.unmount();
  });

  it('客户点「我已完成付款」马上查一次；还没到就提示一句，接着自动查', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    box.button()!.click();
    await settle();
    expect(check).toHaveBeenCalledTimes(1);
    expect(msgInfo).toHaveBeenCalledTimes(1);
    expect(msgInfo.mock.calls[0]![0].message).toContain('还没有收到付款结果');
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(2);
    // 自动查的不提示
    expect(msgInfo).toHaveBeenCalledTimes(1);
    box.unmount();
  });

  it('切回这个页面（在手机上付完款回来）马上查一次', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'done');
    const box = mount(check);
    await settle();
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(check).toHaveBeenCalledTimes(1);
    expect(box.done).toHaveBeenCalledTimes(1);
    box.unmount();
  });

  it('等了 10 分钟还没结果：不再自动查，留着按钮让客户自己查', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    await vi.advanceTimersByTimeAsync(10 * 60 * 1000);
    await settle();
    expect(check).toHaveBeenCalledTimes(200);
    expect(box.text()).toContain('已经不再自动查询');
    await vi.advanceTimersByTimeAsync(60_000);
    expect(check).toHaveBeenCalledTimes(200);
    box.button()!.click();
    await settle();
    expect(check).toHaveBeenCalledTimes(201);
    box.unmount();
  });

  it('页面切到后台时不查；切回来马上查一次，再接着每 3 秒查', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(1);

    // 切到别的标签页 / 别的应用
    const vis = vi
      .spyOn(document, 'visibilityState', 'get')
      .mockReturnValue('hidden');
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(60_000);
    await settle();
    expect(check).toHaveBeenCalledTimes(1);

    // 切回来
    vis.mockReturnValue('visible');
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(check).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(3);
    vis.mockRestore();
    box.unmount();
  });

  it('多久查一次、最多查几次可以由页面定（实名核验 5 秒一次）', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check, CODE, { interval: 5000, maxPolls: 2 });
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(0);
    await vi.advanceTimersByTimeAsync(2000);
    expect(check).toHaveBeenCalledTimes(1);
    await vi.advanceTimersByTimeAsync(5000);
    expect(check).toHaveBeenCalledTimes(2);
    await vi.advanceTimersByTimeAsync(60_000);
    await settle();
    expect(check).toHaveBeenCalledTimes(2);
    expect(box.text()).toContain('已经不再自动查询');
    box.unmount();
  });

  it('离开页面后不再查', async () => {
    const check = vi.fn(async (): Promise<ScanResult> => 'pending');
    const box = mount(check);
    await settle();
    await vi.advanceTimersByTimeAsync(3000);
    expect(check).toHaveBeenCalledTimes(1);
    box.unmount();
    await vi.advanceTimersByTimeAsync(30_000);
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(check).toHaveBeenCalledTimes(1);
  });
});
