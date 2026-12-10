import type {
  RouteLocationNormalized,
  RouteLocationRaw,
  Router,
  RouteRecordRaw,
} from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { editionHas, loadEdition } from './edition';
import { mergeGuestCart } from './guest-cart';
import {
  getLoginMode,
  markSiteAuthed,
  readBack,
  readRedirect,
  setLoginModeForTab,
} from './mode';

/**
 * 访客选购：没登录的人也能看商品目录、配置商品、往购物车里放东西，结算那一步才要求登录。
 * 域名查询页、企业邮箱购买页也在其中：访客能查、能选，能加进购物车。
 * 从官网点商品进来的就是这条路——这几页对访客来说是官网的一部分，
 * 所以套官网的页头页脚（layouts/guest.vue），不显示控制台的侧栏和顶栏。
 *
 * 登录后的客户走的还是控制台里的那三条路由（router/routes/modules/console.ts），
 * 页面组件是同一份，只是外面的壳和版式不同。
 */
export const GUEST_SHOP = 'GuestShop';

/** 域名查询页：访客也能查、能加车，结算再登录 */
export const DOMAIN_SEARCH_PATH = '/domain/register';

/** 企业邮箱购买页：访客也能选版本、加车，结算再登录 */
export const MAIL_BUY_PATH = '/mail/buy';

export const isGuestPath = (path: string) =>
  path === '/buy' ||
  path === '/cart' ||
  // 域名、企业邮箱只进商业版：这一版没有时它们不是访客页（访客路由里也没挂，见 guestEntry）
  (path === DOMAIN_SEARCH_PATH && editionHas('domain')) ||
  (path === MAIL_BUY_PATH && editionHas('mail')) ||
  /^\/buy\/\d+$/.test(path);

/**
 * 访客路由。子路由的名字故意和客户端的那三条一样：
 * 同名路由后注册的会顶掉先注册的，访客和客户两套之间切换时不会同时存在两条 /buy。
 */
export const guestRoute: RouteRecordRaw = {
  children: [
    {
      component: () => import('#/views/shop/catalog.vue'),
      meta: { title: '选购产品' },
      name: 'Buy',
      path: '/buy',
    },
    {
      component: () => import('#/views/shop/guest-configure.vue'),
      meta: { title: '配置商品' },
      name: 'BuyConfigure',
      path: String.raw`/buy/:id(\d+)`,
    },
    {
      component: () => import('#/views/shop/cart.vue'),
      meta: { title: '购物车' },
      name: 'Cart',
      path: '/cart',
    },
    {
      component: () => import('#/views/domain/register.vue'),
      meta: { edition: 'domain', title: '注册域名' },
      // 和客户端菜单里「注册域名」那一条同名（console.ts 按「产品线:路径」起名）
      name: `domain:${DOMAIN_SEARCH_PATH}`,
      path: DOMAIN_SEARCH_PATH,
    },
    {
      component: () => import('#/views/mail/buy.vue'),
      meta: { edition: 'mail', title: '购买企业邮箱' },
      // 和客户端菜单里「购买邮箱」那一条同名
      name: `mail:${MAIL_BUY_PATH}`,
      path: MAIL_BUY_PATH,
    },
  ],
  component: () => import('#/layouts/guest.vue'),
  meta: { hideInMenu: true, hideInTab: true, title: '选购产品' },
  name: GUEST_SHOP,
  path: '/guest',
  redirect: '/buy',
};

/**
 * 这个标签页按访客对待。
 *
 * 「登录过没有」的标记存在 localStorage 里，同一个浏览器的所有标签页共用，
 * 而且分不出是客户还是管理员登录的。运营登录着后台、再从官网点进选购页是很常见的事：
 * 这时标记在，客户端的登录却没有。所以进选购页时先问一次后端「客户端登录着吗」，
 * 没有就把这个标签页记成访客，之后不再看那个共用的标记——也不去动它，
 * 否则后台那个标签页一刷新就被赶回登录页。
 */
const TAB_KEY = 'smart_guest_tab';

let guestTab = sessionStorage.getItem(TAB_KEY) === '1';

export const isGuestTab = () => guestTab;

function markGuestTab() {
  guestTab = true;
  sessionStorage.setItem(TAB_KEY, '1');
}

/** 这个标签页登录了（客户或管理员都算，「以该客户登录」带进来的也算），不再是访客 */
export function leaveGuestTab() {
  guestTab = false;
  sessionStorage.removeItem(TAB_KEY);
}

/** 现在是不是访客：没有登录标记，或者这个标签页已经确认过客户端没登录 */
export const isGuest = () => guestTab || !useAccessStore().accessToken;

/** 去登录，登录后回到 back（默认当前页）。访客页上所有「登录」入口都走这里 */
export function loginLocation(
  back: string,
  register = false,
): RouteLocationRaw {
  return {
    path: register ? '/auth/register' : '/auth/login',
    // 原样交给路由器编码一次（读的一侧见 console/mode.ts 的 readRedirect）
    query: { redirect: back },
  };
}

/**
 * 路由守卫里调：要去的是不是访客选购页，是的话该怎么走。
 *  - undefined：不归这里管（不是选购页，或者是登录着的客户），守卫照常往下走
 *  - true：放行
 *  - 一个地址：访客路由刚注册上，按这个地址重新进一次
 *
 * probe 用来问后端客户端是不是登录着（成功返回 true）。只在整页刚加载、
 * 路由还没按身份生成的时候问；页面内跳转不问。
 */
export async function guestEntry(
  router: Router,
  to: RouteLocationNormalized,
  probe: () => Promise<boolean>,
): Promise<RouteLocationRaw | true | undefined> {
  // 先知道这一版有没有域名、邮箱（只问一次），isGuestPath 和下面挂的访客路由都按它
  await loadEdition();
  if (!isGuestPath(to.path)) return undefined;
  const accessStore = useAccessStore();
  if (accessStore.accessToken && !guestTab) {
    // 这个页面已经按某个身份生成过路由了：客户照常走；管理后台里没有选购页，落到 404
    if (accessStore.isAccessChecked) return undefined;
    // 整页刚加载：选购页只属于客户端，先把这个标签页切到客户端，再看客户端登录着没有
    if (getLoginMode() !== 'user') setLoginModeForTab('user');
    if (await probe()) return undefined;
    markGuestTab();
  } else if (getLoginMode() !== 'user') {
    // 上次用的是管理后台：访客页上的「登录」要去客户登录页，不是后台入口
    setLoginModeForTab('user');
  }
  if (to.matched[0]?.name === GUEST_SHOP) return true;
  // 域名、企业邮箱只进商业版：这一版没有时不挂这两页
  router.addRoute({
    ...guestRoute,
    children: (guestRoute.children ?? []).filter((r) =>
      editionHas(r.meta?.edition as string | undefined),
    ),
  });
  return { hash: to.hash, path: to.path, query: to.query, replace: true };
}

/**
 * 路由守卫里调：要去客户登录页、客户注册页时怎么走。
 *  - true：照常显示登录 / 注册页
 *  - 一个地址：客户已经登录着，直接去这里（登录页上的 redirect，没有就是客户端首页 home）
 *  - false：整页离开了——带着合格的 ?back=（官网页面）时交给 openSite 回官网，以它为准
 *    （先记上官网页头的 sf-authed，回到官网页头不闪）；或者交给 reenter 整页重新进来
 *
 * 「登录过」的标记分不出是客户还是管理员。以前标记在就当「登录着」送去首页，
 * 只登着管理员的浏览器从官网点「登录」就进了管理后台。这两页只管客户：
 *  - 没有标记：谁都没登录，照常显示；
 *  - 这个标签页已经按客户生成过路由：就是登录着的客户，不用再问，直接送走；
 *  - 其余的问一次后端客户端登录着没有（probe）：登录着就进客户端；
 *    没有就把这个标签页记成访客、照常显示（共用的标记不动，后台标签页照常用）。
 *    在登录、注册、找回密码几页之间来回切时已经问过了，不重复问。
 * 不管哪种，这个标签页都切到客户端（只改这个标签页）：这一页上登录、注册的是客户。
 *
 * 这个标签页的菜单和路由是按管理员生成的（在后台里页面内跳过来的）时，原地换身份会串——
 * 后台的外壳、路由都还挂着（同 impersonate.vue）。先切成客户端，再交给 reenter 整页重新进来。
 */
export async function customerAuthEntry(
  to: RouteLocationNormalized,
  from: RouteLocationNormalized,
  {
    home,
    openSite,
    probe,
    reenter,
  }: {
    home: string;
    openSite: (url: string) => false;
    probe: () => Promise<boolean>;
    reenter: (path: string) => false;
  },
): Promise<false | RouteLocationRaw | true> {
  const accessStore = useAccessStore();
  const wasAdmin = getLoginMode() === 'admin';
  if (wasAdmin) setLoginModeForTab('user');
  if (wasAdmin && accessStore.isAccessChecked) return reenter(to.fullPath);
  if (!accessStore.accessToken) return true;
  const back = readBack(to.query?.back);
  const go = () => {
    if (!back) return readRedirect(to.query?.redirect) || home;
    markSiteAuthed(true);
    return openSite(back);
  };
  if (!guestTab && accessStore.isAccessChecked) return go();
  const asked =
    guestTab && from.matched.some((r) => r.name === 'Authentication');
  if (asked) return true;
  if (await probe()) {
    leaveGuestTab();
    return go();
  }
  markGuestTab();
  return true;
}

/**
 * 只属于客户端、而且会被外面整页直接打开的页面：
 *  - 付款页、开通结果页（/pay/<订单号>、/pay/<订单号>/result）：在线支付付完，支付渠道跳回开通结果页；
 *  - 充值页：充值付完跳回这里；
 *  - 实名认证页：核验完跳回这里。
 * 管理后台没有这几个地址。有的浏览器、有的支付渠道是在新的标签页里打开回跳地址的。
 */
export const isCustomerReturnPath = (path: string) =>
  /^\/pay\/[^/]+(?:\/result)?$/.test(path) ||
  path === '/billing/recharge' ||
  path === '/account/realname';

/**
 * 路由守卫里调：整页刚打开的是客户端的回跳页（isCustomerReturnPath），而这个标签页按管理后台算。
 *
 * 新开的标签页没有自己的身份记录，沿用「最近用过的身份」（console/mode.ts 的 getLoginMode）：
 * 同一个浏览器里管理员最后登录过，付完款跳回来的标签页就按管理员生成路由，后台没有 /pay/…，
 * 客户看到的是 404。
 *
 * 做法和选购页一样（guestEntry）：把这个标签页切到客户端（只改这个标签页，后台的标签页照常用）；
 * 「登录过」的标记在的话问一次后端客户端登录着没有（probe）——没有就把这个标签页记成访客，
 * 共用的标记不动，守卫接下来会把人送去客户登录页，登录后回到这一页。
 *
 * 只管整页刚加载、路由还没按身份生成的时候；已经按管理员生成了路由的标签页里页面内跳转不管
 * （后台没有指向这几页的链接）。返回这个标签页是不是被切到了客户端。
 */
export async function customerReturnEntry(
  to: RouteLocationNormalized,
  probe: () => Promise<boolean>,
): Promise<boolean> {
  if (!isCustomerReturnPath(to.path)) return false;
  const accessStore = useAccessStore();
  if (accessStore.isAccessChecked || getLoginMode() === 'user') return false;
  setLoginModeForTab('user');
  if (accessStore.accessToken && !guestTab && !(await probe())) markGuestTab();
  return true;
}

/** 以客户身份生成路由之前调：访客那一套撤掉 */
export function dropGuestRoutes(router: Router) {
  if (router.hasRoute(GUEST_SHOP)) router.removeRoute(GUEST_SHOP);
}

/**
 * 客户登录成功后调：登录前放进本地购物车的东西并到服务端，返回并进去的行数。
 * 合并失败不影响登录。
 */
export async function mergeCartAfterLogin(
  add: (line: Record<string, unknown>) => Promise<unknown>,
) {
  try {
    return await mergeGuestCart(add);
  } catch {
    return 0;
  }
}
