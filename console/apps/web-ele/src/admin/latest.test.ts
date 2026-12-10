import { describe, expect, it } from 'vitest';

import { latestByKey, latestOnly } from './latest';

/** 手动控制先后的假请求 */
function deferred<T>() {
  let resolve!: (v: T) => void;
  const promise = new Promise<T>((r) => (resolve = r));
  return { promise, resolve };
}

describe('latestOnly：先发的请求后回来，不盖掉后选的', () => {
  it('只有最后一次 begin 的那个算数', () => {
    const l = latestOnly();
    const a = l.begin();
    expect(a()).toBe(true);
    const b = l.begin();
    expect(a()).toBe(false);
    expect(b()).toBe(true);
  });

  it('cancel 以后在途的都不算数，再 begin 的照常', () => {
    const l = latestOnly();
    const a = l.begin();
    l.cancel();
    expect(a()).toBe(false);
    const b = l.begin();
    expect(b()).toBe(true);
  });

  it('关掉第一张马上开第二张：第一张的回包后到，显示的还是第二张', async () => {
    const l = latestOnly();
    const shown: string[] = [];
    const first = deferred<string>();
    const second = deferred<string>();
    async function open(req: Promise<string>) {
      const current = l.begin();
      const d = await req;
      if (current()) shown.push(d);
    }
    const p1 = open(first.promise);
    const p2 = open(second.promise);
    second.resolve('第二张');
    first.resolve('第一张');
    await Promise.all([p1, p2]);
    expect(shown).toEqual(['第二张']);
  });
});

describe('latestByKey：每个键各管各的，整组换了全部作废', () => {
  it('不同的键互不影响', () => {
    const l = latestByKey();
    const region = l.begin('region');
    const node = l.begin('node');
    expect(region()).toBe(true);
    expect(node()).toBe(true);
    const node2 = l.begin('node');
    expect(region()).toBe(true);
    expect(node()).toBe(false);
    expect(node2()).toBe(true);
  });

  it('cancelAll 以后之前的都不算数，同一个键重新开始的算数', () => {
    const l = latestByKey();
    const old = l.begin('node');
    l.cancelAll();
    expect(old()).toBe(false);
    const fresh = l.begin('node');
    // 换代后序号从头数，旧的那个不能因为序号又对上而「复活」
    expect(old()).toBe(false);
    expect(fresh()).toBe(true);
  });

  it('group：整组没换一直算数（各个键怎么重拉都不影响），cancelAll 以后不算数', () => {
    const l = latestByKey();
    const same = l.group();
    l.begin('region');
    l.begin('region');
    l.begin('node');
    expect(same()).toBe(true);
    l.cancelAll();
    expect(same()).toBe(false);
    // 换了以后新拿的那个算数，再换又不算
    const next = l.group();
    expect(next()).toBe(true);
    l.cancelAll();
    expect(next()).toBe(false);
  });

  it('一串按顺序发的请求，中途整组换了就不往下发', async () => {
    const l = latestByKey();
    const asked: string[] = [];
    const gate = deferred<null>();
    async function loadAll(keys: string[]) {
      const same = l.group();
      for (const k of keys) {
        asked.push(k);
        await gate.promise;
        if (!same()) return;
      }
    }
    const p = loadAll(['region', 'node', 'storage']);
    // 第一个还没回来就换了接入点
    l.cancelAll();
    gate.resolve(null);
    await p;
    expect(asked).toEqual(['region']);
  });
});
