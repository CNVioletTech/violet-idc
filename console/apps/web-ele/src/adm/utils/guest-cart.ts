/**
 * 游客购物车：未登录时把选购的商品存在浏览器本地。
 *
 * 为什么要有它：官网点进来的访客要能先挑商品、加购物车，到结算那一步再登录。
 * 服务端购物车是挂在租户下的，没登录就没有租户，只能先放本地。
 * 登录后由 mergeGuestCart() 一次性推到服务端并清空本地。
 *
 * 只存展示与下单需要的字段（商品、规格、数量、周期、增值服务、加购时的单价），
 * 价格以结算时服务端算的为准——本地这份只是给人看的。
 */
import type { CartLine } from '@/api/smart/market';

const KEY = 'smart_guest_cart';

export interface GuestLine {
  /** 本地行号：负数，避免与服务端自增 id 混淆 */
  id: number;
  product_id: number;
  product_name: string;
  specs: Record<string, unknown>;
  quantity: number;
  billing_type: number;
  billing_cycle: number;
  addon_ids: number[];
  unit_price: string;
  amount: string;
}

function read(): GuestLine[] {
  try {
    const raw = localStorage.getItem(KEY);
    const list = raw ? JSON.parse(raw) : [];
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

function write(list: GuestLine[]) {
  try {
    localStorage.setItem(KEY, JSON.stringify(list));
  } catch {
    /* 隐私模式或空间满：购物车丢了不影响别的功能 */
  }
}

/** 转成购物车页认识的行结构；缺的金额字段按加购时的快照补齐 */
export function guestLines(): CartLine[] {
  return read().map(
    (l) =>
      ({
        ...l,
        addons: [],
        addon_amount: '0.00',
        goods_amount: l.amount,
        discount_name: '',
        product_code: '',
        cycle_text: ''
      }) as unknown as CartLine
  );
}

export function guestCount(): number {
  return read().reduce((n, l) => n + (Number(l.quantity) || 1), 0);
}

export function guestTotal(): string {
  const sum = read().reduce((n, l) => n + Number(l.amount || 0), 0);
  return sum.toFixed(2);
}

export function guestAdd(line: Omit<GuestLine, 'id'>) {
  const list = read();
  const nextId = -(list.length + 1) - Math.floor(Math.random() * 1000);
  list.push({ ...line, id: nextId });
  write(list);
}

export function guestUpdate(id: number, data: { quantity?: number }) {
  const list = read();
  const hit = list.find((l) => l.id === id);
  if (hit && data.quantity && data.quantity > 0) {
    const unit = Number(hit.unit_price || 0);
    hit.quantity = data.quantity;
    hit.amount = (unit * data.quantity).toFixed(2);
  }
  write(list);
}

export function guestRemove(id: number) {
  write(read().filter((l) => l.id !== id));
}

export function guestClear() {
  write([]);
}

export function hasGuestCart(): boolean {
  return read().length > 0;
}

/**
 * 登录后把本地购物车推到服务端。
 *
 * 逐条推：某一条失败（商品下架、规格变了）不该拖累其它条；
 * 全部处理完就清本地，避免重复合并。
 */
export async function mergeGuestCart(
  add: (data: {
    product_id: number;
    specs?: Record<string, unknown>;
    quantity?: number;
    billing_type?: number;
    billing_cycle?: number;
    addon_ids?: number[];
  }) => Promise<unknown>
): Promise<number> {
  const list = read();
  if (!list.length) return 0;
  let ok = 0;
  for (const l of list) {
    try {
      await add({
        product_id: l.product_id,
        specs: l.specs,
        quantity: l.quantity,
        billing_type: l.billing_type,
        billing_cycle: l.billing_cycle,
        addon_ids: l.addon_ids
      });
      ok++;
    } catch {
      /* 单条失败跳过，不阻断其它条 */
    }
  }
  guestClear();
  return ok;
}
