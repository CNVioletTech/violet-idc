import type { ComputedRef, Ref, ShallowRef } from 'vue';

import { computed, ref, shallowRef } from 'vue';

import { t } from '#/admin/kit/i18n';

/**
 * 「先取到，才能存」的小闸门。
 *
 * 后台不少弹窗是「打开时取现有数据填进表单，点保存把表单交上去」。取数失败时如果页面不吭声、
 * 保存照样能点，交上去的就是表单里的空值或写死的默认值，现有数据被悄悄冲掉。
 * 这里把这件事收成一处，每个弹窗（或页面上的每一块）各建一个闸门：
 *
 *   const gate = createLoadGate<Settings>({ onBlocked: (why) => ElMessage.error(why || t('数据没取到，不能保存')) });
 *   打开时：const r = await gate.load(() => getSettings());   // 取到了 r.status === 'ok'，再把 r.data 填进表单
 *   按钮上：:disabled="!gate.canSave.value"
 *   保存时：if (!gate.assertReady()) return;                  // 第一行就问，没就绪不发请求
 *
 * 几条规矩：
 *   - 取数失败不吞：原因放在 error 里，由页面显示出来，并给「重试」；
 *   - 只认最后一次取数的回包：连着点开两条、前一条的回包后到，不会盖住后一条；
 *   - 每次重新取数（或 reset）先把上一次取到的东西作废，页面不会还摆着上一个对象的内容；
 *   - 按钮禁用是给人看的，assertReady() 才是保险，两样都要接。
 *
 * 「从没保存过」不算没取到：后端这时回的是默认值或空列表，取数本身是成功的。
 */
export type LoadResult<T> =
  | { data: T; status: 'ok' }
  | { message: string; status: 'failed' }
  /** 这次取数已经过时（后面又取了一次，或者中途 reset 了），调用方什么都不用做 */
  | { status: 'stale' };

export interface LoadGateOptions {
  /** 没就绪时点了保存：怎么告诉用户。reason 是取数失败的原因，可能是空串（还在取，或还没取过） */
  onBlocked?: (reason: string) => void;
}

export interface LoadGate<T> {
  /** 没就绪就返回 false 并通知 onBlocked；放在保存函数的第一行 */
  assertReady: () => boolean;
  /** 能不能点保存：取到了，并且没有正在重新取 */
  canSave: ComputedRef<boolean>;
  /** 最近一次成功取到的东西（原值）；没取到是 undefined */
  data: ShallowRef<T | undefined>;
  /** 最近一次取数失败的原因；没失败是空串 */
  error: Ref<string>;
  /** 取数失败了（用来显示「数据没取到」和重试） */
  failed: ComputedRef<boolean>;
  /** 取数。不抛错，结果看返回值的 status */
  load: (fetch: () => Promise<T>) => Promise<LoadResult<T>>;
  loading: Ref<boolean>;
  ready: Ref<boolean>;
  /** 回到「没取过」：关弹窗、换一个对象时调 */
  reset: () => void;
}

export function createLoadGate<T>(options: LoadGateOptions = {}): LoadGate<T> {
  const data = shallowRef<T>();
  const ready = ref(false);
  const loading = ref(false);
  const error = ref('');
  const hasFailed = ref(false);
  /** 第几次取数；回包时对不上就是过时的 */
  let seq = 0;

  async function load(fetch: () => Promise<T>): Promise<LoadResult<T>> {
    const mine = ++seq;
    loading.value = true;
    ready.value = false;
    error.value = '';
    hasFailed.value = false;
    data.value = undefined;
    try {
      const value = await fetch();
      if (mine !== seq) return { status: 'stale' };
      data.value = value;
      ready.value = true;
      loading.value = false;
      return { data: value, status: 'ok' };
    } catch (error_: any) {
      if (mine !== seq) return { status: 'stale' };
      const raw =
        error_ && typeof error_ === 'object' && 'message' in error_
          ? error_.message
          : error_;
      const message = String(raw ?? '').trim() || t('加载失败');
      error.value = message;
      hasFailed.value = true;
      loading.value = false;
      return { message, status: 'failed' };
    }
  }

  function reset() {
    seq++;
    data.value = undefined;
    ready.value = false;
    loading.value = false;
    error.value = '';
    hasFailed.value = false;
  }

  const canSave = computed(() => ready.value && !loading.value);
  const failed = computed(
    () => !ready.value && !loading.value && hasFailed.value,
  );

  function assertReady() {
    if (canSave.value) return true;
    options.onBlocked?.(error.value);
    return false;
  }

  return {
    assertReady,
    canSave,
    data,
    error,
    failed,
    load,
    loading,
    ready,
    reset,
  };
}

/**
 * 老的请求写法（request.get 返回 { data: { code, message, data } }，失败时不抛错、只是 code 不为 0）
 * 包一层：code 不为 0 当失败抛出去，这样才进得了闸门的「没取到」。
 * 成功但 data 是空（后端回 null：还没有这条记录）照样算取到，返回 null。
 */
export async function legacyData<T>(
  call: Promise<{ data?: { code?: number; data?: T; message?: string } }>,
): Promise<null | T> {
  const res = await call;
  const body = res?.data;
  if (body && body.code === 0) return (body.data ?? null) as null | T;
  throw new Error(body?.message || '');
}

/** 两个值算不算一样：数组、对象按内容比（键的先后不算），其余按值比 */
export function sameValue(a: unknown, b: unknown): boolean {
  if (a === b) return true;
  if (a === null || b === null || a === undefined || b === undefined) {
    return false;
  }
  if (typeof a !== 'object' || typeof b !== 'object') return false;
  if (Array.isArray(a) !== Array.isArray(b)) return false;
  if (Array.isArray(a) && Array.isArray(b)) {
    return a.length === b.length && a.every((v, i) => sameValue(v, b[i]));
  }
  const ka = Object.keys(a);
  const kb = Object.keys(b);
  return (
    ka.length === kb.length &&
    ka.every(
      (k) =>
        Object.prototype.hasOwnProperty.call(b, k) &&
        sameValue((a as any)[k], (b as any)[k]),
    )
  );
}

/**
 * 只留改过的字段：current 里和 original 不一样的那几项。
 *
 * 拿「打开时取回来的原值」比，不是「非空才交」：改成关、改成 0、清成空串都是改过，要交；
 * 没动过的不交，后端「没带就不改」，页面开着期间别人改的也就不会被这次保存冲回去。
 * original 和 current 要先整理成同一种形状（同样的键、同样的类型）再比。
 */
export function pickChanged<T extends Record<string, any>>(
  original: T,
  current: T,
): Partial<T> {
  const out: Partial<T> = {};
  for (const key of Object.keys(current) as Array<keyof T>) {
    if (!sameValue(original[key], current[key])) out[key] = current[key];
  }
  return out;
}
