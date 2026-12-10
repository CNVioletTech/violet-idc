/**
 * 后台任务的轮询：提交后接口立刻回任务 id，页面隔一会儿取一次进度，直到任务结束。
 * （从上游批量导入的预览、导入任务用；不依赖哪个页面，别的后台任务也能用。）
 *
 *  - 一次取完才排下一次，请求不会叠在一起；
 *  - 页面切到后台（浏览器标签页不可见）就不取了，切回来马上取一次；
 *  - 多页签栏里这一页被换下去（keep-alive 失活）时由页面调 pause()，换回来调 resume()，同样马上取一次；
 *  - 任务结束就停；取不到进度时连续失败到上限也停（断网、权限被收回），由页面提示并给「再试」；
 *  - 调用方说「这个任务不用再查了」（任务已经不存在）时马上停，不重试。
 */
export interface JobPollOptions<T> {
  /** 页面看不看得见，默认看 document；单测里换成假的 */
  doc?: Pick<
    Document,
    'addEventListener' | 'removeEventListener' | 'visibilityState'
  >;
  /** 取一次进度 */
  fetch: () => Promise<T>;
  /** 任务结束了吗；结束就停 */
  finished: (value: T) => boolean;
  /** 两次之间隔多久（毫秒），默认 1500 */
  interval?: number;
  /** 连续取不到多少次就停，默认 5 */
  maxFails?: number;
  /** 这一次没取到。返回 true = 这个任务不用再查了，马上停；返回 false 接着试 */
  onError?: (error: unknown) => boolean;
  /** 停下来了：done 任务结束 / gone 不用再查了 / failed 连续取不到 */
  onStop?: (why: 'done' | 'failed' | 'gone') => void;
  /** 每取到一次进度（包括最后一次） */
  onUpdate: (value: T) => void;
}

export interface JobPoll {
  /** 还在轮询（没结束、没停） */
  readonly active: boolean;
  /** 这一页被换下去了：先不取 */
  pause: () => void;
  /** 这一页换回来了：接着取，漏掉的马上补一次 */
  resume: () => void;
  /** 开始轮询（上一轮作废）。now 为真马上取一次，否则等一个间隔 */
  start: (now?: boolean) => void;
  stop: () => void;
}

export function createJobPoll<T>(options: JobPollOptions<T>): JobPoll {
  const interval = options.interval ?? 1500;
  const maxFails = options.maxFails ?? 5;
  const doc = options.doc ?? document;

  let timer: ReturnType<typeof setTimeout> | undefined;
  let active = false;
  let paused = false;
  /** 第几轮：start 一次加一，上一轮在途的请求回来时对不上就丢掉 */
  let round = 0;
  /** 哪一轮有请求在途 */
  let flying = -1;
  let fails = 0;
  /** 该取的时候没取（页面在后台、这一页被换下去了），回来要马上补 */
  let missed = false;

  const hidden = () => doc.visibilityState === 'hidden';
  const clear = () => {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  };

  function halt(why?: 'done' | 'failed' | 'gone') {
    active = false;
    clear();
    doc.removeEventListener('visibilitychange', onVisibility);
    if (why) options.onStop?.(why);
  }

  function schedule() {
    clear();
    if (!active) return;
    if (paused || hidden()) {
      missed = true;
      return;
    }
    timer = setTimeout(tick, interval);
  }

  async function tick() {
    clear();
    if (!active || flying === round) return;
    if (paused || hidden()) {
      missed = true;
      return;
    }
    missed = false;
    const mine = round;
    flying = mine;
    let value: T;
    try {
      value = await options.fetch();
    } catch (error) {
      if (flying === mine) flying = -1;
      if (!active || mine !== round) return;
      if (options.onError?.(error) === true) {
        halt('gone');
        return;
      }
      fails += 1;
      if (fails >= maxFails) {
        halt('failed');
        return;
      }
      schedule();
      return;
    }
    if (flying === mine) flying = -1;
    if (!active || mine !== round) return;
    fails = 0;
    options.onUpdate(value);
    if (options.finished(value)) {
      halt('done');
      return;
    }
    schedule();
  }

  function onVisibility() {
    if (!active) return;
    if (hidden()) {
      // 切到后台：排好的那一次也不取了
      clear();
      missed = true;
      return;
    }
    if (missed && !paused) void tick();
  }

  return {
    get active() {
      return active;
    },
    pause() {
      paused = true;
      if (active) {
        clear();
        missed = true;
      }
    },
    resume() {
      if (!paused) return;
      paused = false;
      if (active && missed) void tick();
    },
    start(now = false) {
      halt();
      round += 1;
      fails = 0;
      missed = false;
      active = true;
      doc.addEventListener('visibilitychange', onVisibility);
      if (now) void tick();
      else schedule();
    },
    stop() {
      halt();
    },
  };
}
