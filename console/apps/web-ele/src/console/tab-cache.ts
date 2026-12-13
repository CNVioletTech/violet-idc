import type { Router } from 'vue-router';

import { onActivated } from 'vue';
import { useRoute } from 'vue-router';

import { useTabbarStore } from '@vben/stores';

/**
 * 多页签「切回来保持原样」（2026-12 样稿第三版）给页面用的两样东西。
 *
 * 页面被页签缓存以后（路由 meta.keepAlive，见 router/routes/modules/console.ts），切到别的页签时它不销毁，
 * 只是不显示。带来两件原来不用管的事：
 *
 *  1. 它还活着，照样看得到全局路由在变。页面里「地址变了就重新取数 / 清空筛选」的 watch，
 *     会在客户切到别的页签时被触发，把别的页面的参数当成自己的。所以这类 watch 要先问一句 isMine()。
 *  2. 切回来时不会重新挂载，onMounted 不再跑，数据停在离开时的样子。会变的页面（实例状态、待办数字）
 *     要在切回来时悄悄重新取一次：只换数据，筛选、页内页签、滚动位置都不动。传给 useTabPage 的 refresh 就是干这个的。
 *
 * 没开页签缓存的页面用不着这个文件；还没逐页看过的页面先不开缓存（切回去时照旧重新加载）。
 */
export function useTabPage(refresh?: () => void) {
  const route = useRoute();
  // 页签按路径分（fullPathKey: false），一个页面实例一辈子对应一条路径
  const ownPath = route.path;
  // 第一次显示时 onMounted 已经取过数，activated 也会跟着触发一次，跳过
  let shown = false;
  onActivated(() => {
    if (!shown) {
      shown = true;
      return;
    }
    refresh?.();
  });
  return {
    /** 现在的地址是不是这个页面自己的（不是的话，它正被缓存着、客户在看别的页签） */
    isMine: () => route.path === ownPath,
    /** 这个页面自己的路径 */
    ownPath,
  };
}

/**
 * 刷新浏览器后页签是从浏览器里恢复的，标题还是上次存下来的；这中间客户可能换过语言，
 * 管理员也可能改过产品线、菜单的名字。按现在的路由把标题对一遍（页面自己设的标题，比如实例名，不动）。
 * 外壳挂载时调一次（layouts/basic.vue，只在客户端）。
 */
export function retitleTabs(router: Router) {
  const store = useTabbarStore();
  let changed = false;
  store.tabs.forEach((tab, index) => {
    try {
      const now = router.resolve(tab.fullPath || tab.path).meta;
      const meta = { ...tab.meta };
      if (now?.title && meta.title !== now.title) meta.title = now.title;
      // 产品线里的页面，页签上带着线名（「云服务器 · 总览」），也要跟着换
      if (now?.newTabTitle && meta.newTabTitle !== now.newTabTitle)
        meta.newTabTitle = now.newTabTitle;
      if (
        meta.title === tab.meta?.title &&
        meta.newTabTitle === tab.meta?.newTabTitle
      )
        return;
      // 整个换掉而不是原地改字：页签栏只在页签列表变了时才重画，原地改要等客户点一下别的页签才看得到
      store.tabs.splice(index, 1, { ...tab, meta });
      changed = true;
    } catch {
      /* 这条路由现在没有了（功能关了、产品线下架）：标题不动，点进去会到 404 */
    }
  });
  if (changed) store.setUpdateTime();
}

/** 浏览器里存着的这排页签是哪个身份开的（按标签页记，和页签本身存在同一处：sessionStorage） */
const TABS_OWNER_KEY = 'smart_tabs_owner';

/**
 * 按某个身份生成菜单和路由之前调（router/guard.ts）：浏览器里存着的页签不是这个身份开的，就清掉。
 *
 * 页签栏存在这个标签页的 sessionStorage 里（刷新后还在）。同一个标签页换了身份——管理员点「以该客户登录」
 * （新标签页会把原标签页的 sessionStorage 整份带过去）、同一个标签页里先登管理员再登客户，或者反过来——
 * 上一个身份的页签还在里面：那些地址在现在的身份下没有，页签上显示成「404」，点开也是 404 页，
 * 其中钉住的那个（后台的工作台）还关不掉（走查问题 2）。
 *
 * 没记过是谁开的（升级前留下的）也清：分不出是谁的。只会少恢复这一次。
 * 返回有没有清。
 */
export function claimTabs(mode: 'admin' | 'user') {
  let owner: null | string;
  try {
    owner = sessionStorage.getItem(TABS_OWNER_KEY);
    sessionStorage.setItem(TABS_OWNER_KEY, mode);
  } catch {
    // 存储用不了（隐私模式等）：页签本来也存不下来，不用清
    return false;
  }
  if (owner === mode) return false;
  const store = useTabbarStore();
  if (store.tabs.length === 0) return false;
  store.$reset();
  return true;
}
