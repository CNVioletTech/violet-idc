import type { ScanResult } from '#/console/pay-action';

import { onBeforeUnmount, onMounted, ref } from 'vue';

/**
 * 等付款（核验）结果：每隔几秒问一次「办完了没有」。扫码框和微信收银台框共用这一份。
 *
 * 怎么算办完由用它的页面给（check）：办完了叫 onDone，页面自己跳走或刷新；这笔已经关了就停下来。
 * 查不到（网络断了、接口出错）当成还没办完，接着等。
 *
 * 多久查一次照和后端的约定（reports/pay-bugs-2026-12/后端报告.md「前端要配合的」第 3 条）：每 3 秒一次，
 * 最多约 10 分钟，到点就不再自动查，留着按钮让客户自己再查一次；页面切到后台（别的标签页、别的应用）时不查，
 * 切回来马上查一次再接着查——在手机上付完款切回来的人不用等。
 *
 * 要在组件的 setup 里调：开始、停止跟着组件的挂载、卸载走。
 */
export function usePayPoll(o: {
  /** 查一次结果 */
  check: () => Promise<ScanResult>;
  /** 隔多久自动查一次（毫秒） */
  interval: () => number;
  /** 最多自动查几次，超过就停下来等客户自己点 */
  maxPolls: () => number;
  /** 这笔已经关了 */
  onClosed: () => void;
  /** 办完了 */
  onDone: () => void;
  /** 客户自己点按钮查、还没查到结果：页面回一句话 */
  onPending: () => void;
}) {
  /** waiting 自动查询中；stale 等太久停了；closed 这笔已经关了 */
  const state = ref<'closed' | 'stale' | 'waiting'>('waiting');
  const checking = ref(false);
  let polls = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;

  const hidden = () => document.visibilityState === 'hidden';

  function schedule() {
    clearTimeout(timer);
    if (!alive || state.value === 'closed') return;
    if (polls >= o.maxPolls()) {
      state.value = 'stale';
      return;
    }
    // 页面在后台时不排下一次：切回来由 onVisible 马上查一次，再接着排
    if (hidden()) return;
    timer = setTimeout(() => {
      polls++;
      query(false);
    }, o.interval());
  }

  /** 查一次；byHand 是客户自己点的按钮，没查到要回一句话 */
  async function query(byHand: boolean) {
    if (!alive || checking.value) return;
    clearTimeout(timer);
    checking.value = true;
    let r: ScanResult = 'pending';
    try {
      r = await o.check();
    } catch {
      /* 查不到就当还没办完 */
    }
    checking.value = false;
    if (!alive) return;
    if (r === 'done') {
      o.onDone();
      return;
    }
    if (r === 'closed') {
      state.value = 'closed';
      o.onClosed();
      return;
    }
    if (byHand) o.onPending();
    schedule();
  }

  /** 切到后台：停下不查。从别的应用、别的标签页切回来：马上查一次 */
  function onVisible() {
    if (hidden()) clearTimeout(timer);
    else if (state.value !== 'closed') query(false);
  }

  /** 换了一笔（重新发起）：从头开始等 */
  function restart() {
    polls = 0;
    state.value = 'waiting';
    schedule();
  }

  onMounted(() => {
    schedule();
    document.addEventListener('visibilitychange', onVisible);
  });

  onBeforeUnmount(() => {
    alive = false;
    clearTimeout(timer);
    document.removeEventListener('visibilitychange', onVisible);
  });

  return { checking, query, restart, state };
}
