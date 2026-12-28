import { describe, expect, it, vi } from 'vitest';

import {
  createLoadGate,
  legacyData,
  pickChanged,
  sameValue,
} from './load-gate';

/** 手里攥着的 promise：想什么时候回包就什么时候回 */
function deferred<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, reject, resolve };
}

describe('取到才能存的闸门', () => {
  it('没取过：不能保存，点保存会通知', () => {
    const onBlocked = vi.fn();
    const gate = createLoadGate<number>({ onBlocked });
    expect(gate.canSave.value).toBe(false);
    expect(gate.assertReady()).toBe(false);
    expect(onBlocked).toHaveBeenCalledTimes(1);
  });

  it('取到了：就绪，原值留着', async () => {
    const onBlocked = vi.fn();
    const gate = createLoadGate<{ rate: string }>({ onBlocked });
    const r = await gate.load(async () => ({ rate: '0.1' }));
    expect(r).toEqual({ data: { rate: '0.1' }, status: 'ok' });
    expect(gate.canSave.value).toBe(true);
    expect(gate.data.value).toEqual({ rate: '0.1' });
    expect(gate.assertReady()).toBe(true);
    expect(onBlocked).not.toHaveBeenCalled();
  });

  it('后端回的是空（从没保存过）也算取到', async () => {
    const gate = createLoadGate<null | { id: number }>();
    const r = await gate.load(async () => null);
    expect(r.status).toBe('ok');
    expect(gate.canSave.value).toBe(true);
  });

  it('取失败：不就绪，原因放出来，点保存被拦并带上原因', async () => {
    const onBlocked = vi.fn();
    const gate = createLoadGate<number>({ onBlocked });
    const r = await gate.load(async () => {
      throw new Error('请求过于频繁');
    });
    expect(r).toEqual({ message: '请求过于频繁', status: 'failed' });
    expect(gate.ready.value).toBe(false);
    expect(gate.failed.value).toBe(true);
    expect(gate.error.value).toBe('请求过于频繁');
    expect(gate.assertReady()).toBe(false);
    expect(onBlocked).toHaveBeenCalledWith('请求过于频繁');
  });

  it('取失败但 reject 空串、undefined 或空消息错误对象时仍置 failed=true 且给出非空兜底提示', async () => {
    const emptyErr = new Error('placeholder');
    emptyErr.message = '';
    for (const reason of ['', undefined, emptyErr]) {
      const onBlocked = vi.fn();
      const gate = createLoadGate<number>({ onBlocked });
      const d = deferred<number>();
      const p = gate.load(() => d.promise);
      d.reject(reason);
      const r = await p;
      expect(r.status).toBe('failed');
      expect(gate.canSave.value).toBe(false);
      expect(gate.failed.value).toBe(true);
      expect(gate.error.value.length).toBeGreaterThan(0);
      expect(gate.assertReady()).toBe(false);
      expect(onBlocked).toHaveBeenCalledWith(gate.error.value);
    }
  });

  it('上一次取到了、这一次失败：上一次的数据作废，不能保存', async () => {
    const gate = createLoadGate<string>();
    await gate.load(async () => '钻石等级的折扣');
    expect(gate.canSave.value).toBe(true);
    await gate.load(async () => {
      throw new Error('取不到');
    });
    expect(gate.data.value).toBeUndefined();
    expect(gate.canSave.value).toBe(false);
  });

  it('正在重新取的时候不能保存', async () => {
    const gate = createLoadGate<string>();
    await gate.load(async () => 'a');
    const d = deferred<string>();
    const p = gate.load(() => d.promise);
    expect(gate.loading.value).toBe(true);
    expect(gate.canSave.value).toBe(false);
    d.resolve('b');
    await p;
    expect(gate.canSave.value).toBe(true);
    expect(gate.data.value).toBe('b');
  });

  it('只认最后一次：先发的后到，不盖住后发的', async () => {
    const gate = createLoadGate<string>();
    const first = deferred<string>();
    const second = deferred<string>();
    const p1 = gate.load(() => first.promise);
    const p2 = gate.load(() => second.promise);
    second.resolve('角色乙的权限');
    const r2 = await p2;
    expect(r2.status).toBe('ok');
    first.resolve('角色甲的权限');
    const r1 = await p1;
    expect(r1.status).toBe('stale');
    expect(gate.data.value).toBe('角色乙的权限');
    expect(gate.canSave.value).toBe(true);
  });

  it('先发的后到、而且是失败：不把后发的成功改成失败', async () => {
    const gate = createLoadGate<string>();
    const first = deferred<string>();
    const p1 = gate.load(() => first.promise);
    await gate.load(async () => '新的');
    first.reject(new Error('旧请求超时'));
    const r1 = await p1;
    expect(r1.status).toBe('stale');
    expect(gate.error.value).toBe('');
    expect(gate.canSave.value).toBe(true);
  });

  it('reset：回到没取过；之前没回来的请求回来也不算', async () => {
    const gate = createLoadGate<string>();
    const d = deferred<string>();
    const p = gate.load(() => d.promise);
    gate.reset();
    d.resolve('晚到的');
    const r = await p;
    expect(r.status).toBe('stale');
    expect(gate.data.value).toBeUndefined();
    expect(gate.canSave.value).toBe(false);
    expect(gate.loading.value).toBe(false);
  });
});

describe('老请求写法包一层', () => {
  it('code 是 0：取出 data', async () => {
    await expect(
      legacyData(Promise.resolve({ data: { code: 0, data: { rate: '0.1' } } })),
    ).resolves.toEqual({ rate: '0.1' });
  });
  it('code 是 0、data 是空：算取到，返回 null', async () => {
    await expect(
      legacyData(Promise.resolve({ data: { code: 0, data: null as any } })),
    ).resolves.toBeNull();
  });
  it('code 不是 0：当失败抛出去，带上后端的话', async () => {
    await expect(
      legacyData(
        Promise.resolve({ data: { code: 10_008, message: '请求过于频繁' } }),
      ),
    ).rejects.toThrow('请求过于频繁');
  });
});

describe('只留改过的字段', () => {
  it('没动过的不交', () => {
    const original = { delay: 7, enabled: true, rate: '0.1000' };
    expect(pickChanged(original, { ...original })).toEqual({});
  });
  it('改成关、改成 0、清成空串都算改过', () => {
    const original = { days: 15, enabled: true, note: '不退款', rate: '20' };
    expect(
      pickChanged(original, { days: 0, enabled: false, note: '', rate: '20' }),
    ).toEqual({ days: 0, enabled: false, note: '' });
  });
  it('数组、对象按内容比', () => {
    const original = {
      ips: ['10.0.0.1', '10.0.0.2'],
      markup: { type: 'percent', value: '20' },
    };
    expect(
      pickChanged(original, {
        ips: ['10.0.0.1', '10.0.0.2'],
        markup: { type: 'percent', value: '20' },
      }),
    ).toEqual({});
    expect(
      pickChanged(original, {
        ips: ['10.0.0.1'],
        markup: { type: 'fixed', value: '20' },
      }),
    ).toEqual({ ips: ['10.0.0.1'], markup: { type: 'fixed', value: '20' } });
  });
  it('sameValue：null 和空串、0 和假不算一样', () => {
    expect(sameValue(null, '')).toBe(false);
    expect(sameValue(0, false)).toBe(false);
    expect(sameValue([], [])).toBe(true);
    expect(sameValue({ a: 1, b: 2 }, { a: 1, b: 2 })).toBe(true);
    expect(sameValue({ a: 1 }, { a: 1, b: undefined })).toBe(false);
  });
});
