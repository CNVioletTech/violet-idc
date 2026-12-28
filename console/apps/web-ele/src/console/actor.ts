/**
 * 「这个标签页以为自己是谁」。
 *
 * 登录态在 Cookie 里，整个浏览器共用一份。另一个标签页换了账号登录（或者管理员又代登录了另一个客户），
 * 先开着的标签页并不知道：页面上还是原来那个人，点下去的操作却会记到新登录的人头上。
 *
 * 做法：取到「我是谁」时记下（store/auth.ts 的 fetchUserInfo），两个请求层（api/request.ts、adm/utils/request.ts）
 * 每个请求带上 X-Smart-Actor: user:<用户编号> 或 admin:<管理员编号>。后端发现它和 Cookie 里的人不是同一个，
 * 回 HTTP 409 + 业务码 30078，什么都不执行；这里收到就整页重新进入，并在重进后说明一句。
 *
 * 几条规矩：
 *  - 只记在这个标签页的内存里：整页刷新、新开标签页都会重新问一次「我是谁」，那时本来就该按 Cookie 里的人来；
 *  - 登录、注册、退出这些请求不带（本来就是要换人），登录前先把记着的清掉；
 *  - 访客标签页不记、不带；取不到编号也不带。没带头的请求后端照旧放行。
 */
export const ACTOR_HEADER = 'X-Smart-Actor';
/** 后端 pkg/code.ActorMismatch：请求自报的身份和 Cookie 里登录着的人不是同一个（配 HTTP 409） */
export const ACTOR_MISMATCH = 30_078;
/** 被拒时响应上的标记：下载这类不按 JSON 读响应的请求靠它认 */
const MISMATCH_HEADER = 'x-smart-actor-mismatch';

export type ActorKind = 'admin' | 'user';

/** 形如 user:12；空串 = 还不知道，不带头 */
let actor = '';
/** 短时间里连着重进了几次还是对不上：这次页面不再带头，退回没有这道比对时的样子，免得卡在不停刷新里 */
let disabled = false;

/** 记下这个标签页现在是谁。编号不是正整数就当不知道 */
export function rememberActor(kind: ActorKind, id: unknown) {
  const n = Number(id);
  actor = Number.isInteger(n) && n > 0 ? `${kind}:${n}` : '';
}

/** 忘掉记着的身份：退出、发登录请求之前。接下来是谁由客户自己登录决定，「刚被换了账号」的记录也一起清掉 */
export function forgetActor() {
  actor = '';
  try {
    sessionStorage.removeItem(CHANGED_KEY);
  } catch {
    /* 忽略 */
  }
}

export const currentActor = () => (disabled ? '' : actor);

/**
 * 不带身份的请求：登录、验证码登录、注册、找回密码、退出（客户和管理员的）。
 * 这些请求本来就是要换人或者下线，带着旧身份会被自己拦住。
 */
const NO_ACTOR = /\/v1\/(?:auth\/|admin\/(?:login|logout)(?:$|[/?]))/;

/** 这个请求该带的头的值；空串 = 不带 */
export function actorHeaderFor(url?: string): string {
  if (!currentActor()) return '';
  return NO_ACTOR.test(String(url ?? '')) ? '' : currentActor();
}

/** 这次失败是不是「身份对不上」：看状态码 409 加业务码，响应不是 JSON（下载）时看响应头 */
export function isActorMismatch(
  status: unknown,
  code: unknown,
  headers?: unknown,
): boolean {
  if (Number(status) !== 409) return false;
  if (Number(code) === ACTOR_MISMATCH) return true;
  const h = headers as
    | undefined
    | { [key: string]: unknown; get?: (name: string) => unknown };
  const mark =
    typeof h?.get === 'function'
      ? h.get(MISMATCH_HEADER)
      : h?.[MISMATCH_HEADER];
  return String(mark ?? '') === '1';
}

/* ---------- 被拒以后：整页重进，重进后说明 ---------- */

/** 重进前留在这个标签页里的记录：之前是谁、什么时候、连着第几次 */
const CHANGED_KEY = 'smart_actor_changed';
/** 这么久以内的记录才算数（毫秒）：重进一般一两秒就完成 */
const FRESH_MS = 60_000;
/** 一分钟里重进到第几次就不再重进 */
const MAX_REENTER = 3;

interface ChangedNote {
  at: number;
  count: number;
  was: string;
}

function readNote(): ChangedNote | null {
  try {
    const d = JSON.parse(sessionStorage.getItem(CHANGED_KEY) || 'null');
    return d && typeof d.at === 'number' && Date.now() - d.at < FRESH_MS
      ? { at: d.at, count: Number(d.count) || 1, was: String(d.was ?? '') }
      : null;
  } catch {
    return null;
  }
}

let leaving = false;

/**
 * 后端说身份对不上了：整页重新进入首页（按现在 Cookie 里的人重新搭外壳）。
 * 同一批并发请求只处理一次。reenter 由调用方给（怎么整页跳由路由说了算，这个文件不引路由）。
 * 返回 false = 这次没有重进（已经在重进了，或者连着重进太多次改成不再带头）。
 */
export function onActorMismatch(reenter: () => void): boolean {
  if (leaving || disabled) return false;
  const last = readNote();
  if (last && last.count >= MAX_REENTER) {
    // 不该发生：重进以后问到的「我是谁」和 Cookie 一直对不上。不再带头，留在页面上
    disabled = true;
    return false;
  }
  leaving = true;
  try {
    sessionStorage.setItem(
      CHANGED_KEY,
      JSON.stringify({
        at: Date.now(),
        count: (last?.count ?? 0) + 1,
        was: actor,
      } satisfies ChangedNote),
    );
  } catch {
    /* 存不了就少一句说明，照样重进 */
  }
  reenter();
  return true;
}

/**
 * 重进以后、记下新身份时问一次：这个标签页是不是刚因为「换了账号」重进的。
 * 是（而且现在确实不是原来那个人了）返回 true，调用方弹说明；只问得到一次。
 */
export function takeActorChanged(): boolean {
  const last = readNote();
  if (!last) {
    try {
      sessionStorage.removeItem(CHANGED_KEY);
    } catch {
      /* 忽略 */
    }
    return false;
  }
  const changed = !!actor && actor !== last.was;
  try {
    // 身份确实换了：说明一次就清掉。还是原来的人（不该发生）：留着计数，给上面的「连着几次」用
    if (changed) sessionStorage.removeItem(CHANGED_KEY);
  } catch {
    /* 忽略 */
  }
  return changed;
}

/* ---------- 代登录：这个浏览器里的客户登录是管理员代登录来的 ---------- */

/**
 * 管理员「以该客户登录」后，记下代登录的是哪个客户账号。客户的登录 Cookie 整个浏览器共用，
 * 所以记在 localStorage：这个浏览器里所有以这个客户身份开着的标签页都挂横幅。
 * 客户自己登录、退出时清掉；只存账号名，不是凭据。
 */
const IMPERSONATE_KEY = 'smart_impersonating';

export function markImpersonating(username: string) {
  try {
    if (username) localStorage.setItem(IMPERSONATE_KEY, username);
    else localStorage.removeItem(IMPERSONATE_KEY);
  } catch {
    /* 存储用不了：少一条横幅，不影响使用 */
  }
}

/** 现在登录着的客户（username）是不是代登录来的 */
export function isImpersonating(username?: string): boolean {
  try {
    const name = localStorage.getItem(IMPERSONATE_KEY) || '';
    return !!name && name === (username ?? '');
  } catch {
    return false;
  }
}

/** 只给单测用：回到刚加载页面的状态 */
export function resetActorForTest() {
  actor = '';
  disabled = false;
  leaving = false;
}
