import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { createJobPoll } from './job-poll';

/**
 * 后台任务的轮询（批量导入的预览、导入任务用）。时间用假的，页面看不看得见也用假的：
 *  - 隔 1.5 秒取一次，上一次没回来不取下一次；任务结束就停；
 *  - 切到后台不取，切回来马上取一次；页签被换下去（pause）同样，换回来（resume）马上取；
 *  - 连续 5 次取不到就停；调用方说不用再查了（任务没了）马上停；
 *  - 重新开始以后，上一轮在途的请求回来不算数。
 */
type Job = { done: number; status: string };

function fakeDoc() {
  const listeners = new Set<() => void>();
  const doc = {
    addEventListener: (_: string, fn: any) => listeners.add(fn),
    removeEventListener: (_: string, fn: any) => listeners.delete(fn),
    visibilityState: 'visible' as DocumentVisibilityState,
  };
  return {
    doc: doc as any,
    listeners,
    show(visible: boolean) {
      doc.visibilityState = visible ? 'visible' : 'hidden';
      for (const fn of listeners) fn();
    },
  };
}

function setup(replies: Array<(() => Promise<Job>) | Error | Job>) {
  const page = fakeDoc();
  const seen: Job[] = [];
  const stops: string[] = [];
  const errors: unknown[] = [];
  let gone = false;
  const fetch = vi.fn(async (): Promise<Job> => {
    const r = replies.shift() ?? { done: 0, status: 'running' };
    if (typeof r === 'function') return r();
    if (r instanceof Error) throw r;
    return r;
  });
  const poll = createJobPoll<Job>({
    doc: page.doc,
    fetch,
    finished: (j) => j.status !== 'running',
    onError: (e) => {
      errors.push(e);
      return gone;
    },
    onStop: (why) => stops.push(why),
    onUpdate: (j) => seen.push(j),
  });
  return {
    errors,
    fetch,
    page,
    poll,
    seen,
    setGone: (v: boolean) => (gone = v),
    stops,
  };
}

const running = (done: number): Job => ({ done, status: 'running' });
/** 走过这么多毫秒，并让在途的请求回来 */
const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms);

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

describe('后台任务的轮询', () => {
  it('隔 1.5 秒取一次，任务结束就停，不再取', async () => {
    const s = setup([running(1), running(2), { done: 3, status: 'done' }]);
    s.poll.start();
    expect(s.fetch).toHaveBeenCalledTimes(0);
    await pass(1499);
    expect(s.fetch).toHaveBeenCalledTimes(0);
    await pass(1);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    await pass(1500);
    await pass(1500);
    expect(s.seen.map((j) => j.done)).toEqual([1, 2, 3]);
    expect(s.stops).toEqual(['done']);
    expect(s.poll.active).toBe(false);
    await pass(10_000);
    expect(s.fetch).toHaveBeenCalledTimes(3);
    // 停了以后不再听页面的可见状态
    expect(s.page.listeners.size).toBe(0);
  });

  it('start(true) 马上取一次', async () => {
    const s = setup([running(1)]);
    s.poll.start(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    expect(s.seen).toHaveLength(1);
  });

  it('上一次没回来不取下一次', async () => {
    let release: (j: Job) => void = () => {};
    const s = setup([() => new Promise<Job>((r) => (release = r)), running(2)]);
    s.poll.start(true);
    await pass(6000);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    release(running(1));
    await pass(1499);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    await pass(1);
    expect(s.fetch).toHaveBeenCalledTimes(2);
  });

  it('切到后台不取，切回来马上取一次，然后照常', async () => {
    const s = setup([running(1), running(2), running(3)]);
    s.poll.start();
    await pass(1500);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    s.page.show(false);
    await pass(60_000);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    s.page.show(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(2);
    await pass(1500);
    expect(s.fetch).toHaveBeenCalledTimes(3);
  });

  it('请求在途时切到后台：这一次照收，但不排下一次；切回来马上取', async () => {
    let release: (j: Job) => void = () => {};
    const s = setup([() => new Promise<Job>((r) => (release = r)), running(2)]);
    s.poll.start(true);
    await pass(0);
    s.page.show(false);
    release(running(1));
    await pass(30_000);
    expect(s.seen.map((j) => j.done)).toEqual([1]);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    s.page.show(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(2);
  });

  it('只切走一小会儿（不到一个间隔）：切回来也马上取，不等原来排的那一次', async () => {
    const s = setup([running(1), running(2), running(3)]);
    s.poll.start();
    await pass(1500);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    s.page.show(false);
    await pass(200);
    s.page.show(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(2);
    // 之后从这一次起重新隔 1.5 秒
    await pass(1499);
    expect(s.fetch).toHaveBeenCalledTimes(2);
    await pass(1);
    expect(s.fetch).toHaveBeenCalledTimes(3);
  });

  it('请求在途时切走又切回来：不会同时发第二个请求', async () => {
    let release: (j: Job) => void = () => {};
    const s = setup([() => new Promise<Job>((r) => (release = r)), running(2)]);
    s.poll.start(true);
    await pass(0);
    s.page.show(false);
    s.page.show(true);
    await pass(5000);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    release(running(1));
    await pass(1500);
    expect(s.fetch).toHaveBeenCalledTimes(2);
    expect(s.seen.map((j) => j.done)).toEqual([1, 2]);
  });

  it('在后台时开始：先不取，切回来才取', async () => {
    const s = setup([running(1)]);
    s.page.show(false);
    s.poll.start(true);
    await pass(5000);
    expect(s.fetch).toHaveBeenCalledTimes(0);
    s.page.show(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(1);
  });

  it('页签被换下去（pause）不取，换回来（resume）马上取；没漏掉时 resume 不多取', async () => {
    const s = setup([running(1), running(2)]);
    s.poll.start();
    s.poll.resume();
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(0);
    await pass(1500);
    s.poll.pause();
    await pass(60_000);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    // 换下去的时候浏览器标签页切走又切回来：还是不取
    s.page.show(false);
    s.page.show(true);
    await pass(5000);
    expect(s.fetch).toHaveBeenCalledTimes(1);
    s.poll.resume();
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(2);
  });

  it('取不到：接着试，连续 5 次才停；中间取到一次就重新数', async () => {
    const boom = new Error('网络连接失败，请检查网络');
    const s = setup([
      boom,
      boom,
      boom,
      boom,
      running(1),
      boom,
      boom,
      boom,
      boom,
      boom,
    ]);
    s.poll.start(true);
    await pass(0);
    for (let i = 0; i < 4; i++) await pass(1500);
    expect(s.fetch).toHaveBeenCalledTimes(5);
    expect(s.stops).toEqual([]);
    for (let i = 0; i < 5; i++) await pass(1500);
    expect(s.fetch).toHaveBeenCalledTimes(10);
    expect(s.stops).toEqual(['failed']);
    expect(s.errors).toHaveLength(9);
    await pass(10_000);
    expect(s.fetch).toHaveBeenCalledTimes(10);
    // 「再试」：重新开始，失败次数从头数
    s.poll.start(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(11);
    expect(s.poll.active).toBe(true);
  });

  it('调用方说不用再查了（任务不存在）：马上停，不重试', async () => {
    const s = setup([new Error('任务不存在或已过期')]);
    s.setGone(true);
    s.poll.start(true);
    await pass(0);
    expect(s.stops).toEqual(['gone']);
    await pass(10_000);
    expect(s.fetch).toHaveBeenCalledTimes(1);
  });

  it('stop 以后在途的请求回来不算数，也不通知停了', async () => {
    let release: (j: Job) => void = () => {};
    const s = setup([() => new Promise<Job>((r) => (release = r))]);
    s.poll.start(true);
    await pass(0);
    s.poll.stop();
    release({ done: 9, status: 'done' });
    await pass(5000);
    expect(s.seen).toEqual([]);
    expect(s.stops).toEqual([]);
    expect(s.fetch).toHaveBeenCalledTimes(1);
  });

  it('重新开始（换了一个任务）：上一轮在途的请求回来丢掉，新一轮照常取', async () => {
    let release: (j: Job) => void = () => {};
    const s = setup([
      () => new Promise<Job>((r) => (release = r)),
      running(1),
      { done: 2, status: 'done' },
    ]);
    s.poll.start(true);
    await pass(0);
    s.poll.start(true);
    await pass(0);
    expect(s.fetch).toHaveBeenCalledTimes(2);
    release({ done: 99, status: 'done' });
    await pass(1500);
    expect(s.seen.map((j) => j.done)).toEqual([1, 2]);
    expect(s.stops).toEqual(['done']);
  });
});
