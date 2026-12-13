/**
 * 弹窗打开时顶栏不往右挪（走查问题 12）。
 *
 * 只在滚动条占位置的系统上有（Windows，或 Mac 设成始终显示滚动条）：Element Plus 的弹窗、确认框打开时锁住页面滚动，
 * 滚动条没了，它把 body 收窄一个滚动条的宽度，正文就不动。可顶栏那一条是贴着窗口定位的（position: fixed），
 * 不跟 body 走，窗口宽了 15px 它就往右挪 15px，右上角的用户名能看出来。
 * Vben 自己的弹窗锁滚动时会给这一条补上右边距（@vben-core/composables 的 useScrollLock），Element Plus 的不知道有它。
 * 这里盯着 body：Element Plus 锁上时照样给它补右边距，解锁时去掉。
 *
 * 客户端、管理后台用的是同一个外壳（layouts/basic.vue），两边都开。顶栏不是固定定位时（后台外观里关了「固定顶栏」）
 * 它跟着 body 走、本来就不挪，这时不补。
 */

/** 贴着窗口定位的那一条的类名（Vben 外壳定的，见 @vben-core/composables 的 SCROLL_FIXED_CLASS） */
const FIXED = '._scroll__fixed_';
/** Element Plus 锁滚动时加在 body 上的类：el-popup-parent--hidden、el-message-box-parent--hidden */
const LOCKED = /(?:^|\s)el-[\w-]+-parent--hidden(?:\s|$)/;

/** body 被收窄了多少（就是滚动条的宽度）；没锁、或页面本来没有滚动条时是 0 */
export function lockGap(body: HTMLElement, viewport: number) {
  if (!LOCKED.test(body.className)) return 0;
  const gap = Math.round(viewport - body.getBoundingClientRect().width);
  // 滚动条没有超过 40px 的；再大就不是它（比如 body 本来就比窗口窄），不动
  return gap > 0 && gap <= 40 ? gap : 0;
}

function apply(gap: number) {
  document.querySelectorAll<HTMLElement>(FIXED).forEach((node) => {
    if (gap > 0) {
      // 已经有右边距的（Vben 自己的弹窗正锁着）不碰；不是贴着窗口定位的（没开固定顶栏）跟着 body 走，也不碰
      if (node.style.paddingRight) return;
      if (getComputedStyle(node).position !== 'fixed') return;
      node.dataset.lockGap = '1';
      // 这一条带着过渡动画，不关掉的话右边距是「滑」过去的，照样看得出晃一下
      node.dataset.lockTransition = node.style.transition;
      node.style.transition = 'none';
      node.style.paddingRight = `${gap}px`;
    } else if (node.dataset.lockGap) {
      delete node.dataset.lockGap;
      node.style.paddingRight = '';
      const old = node.dataset.lockTransition ?? '';
      delete node.dataset.lockTransition;
      requestAnimationFrame(() => {
        node.style.transition = old;
      });
    }
  });
}

/** 外壳挂载时调一次。返回的函数停止盯着（外壳卸载时调） */
export function keepHeaderOnDialog() {
  const body = document.body;
  let last = -1;
  const sync = () => {
    const gap = lockGap(body, window.innerWidth);
    if (gap === last) return;
    last = gap;
    apply(gap);
  };
  const observer = new MutationObserver(sync);
  observer.observe(body, {
    attributeFilter: ['class', 'style'],
    attributes: true,
  });
  sync();
  return () => {
    observer.disconnect();
    apply(0);
  };
}
