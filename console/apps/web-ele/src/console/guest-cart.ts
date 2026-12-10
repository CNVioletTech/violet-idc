import { ref } from 'vue';

/**
 * 访客购物车：没登录时把选好的商品存在浏览器本地。
 *
 * 为什么要有它：服务端的购物车挂在租户下，没登录就没有租户（接口直接回「用户身份缺失」）。
 * 从官网点进来的访客要能先挑商品、加购物车，到结算那一步再登录；
 * 登录后由 mergeGuestCart() 一条条推到服务端，本地这份清空。
 *
 * 价格以结算时服务端算的为准，本地存的单价和小计只是加车那一刻的访客价，给人看的。
 *
 * 密码这类内容不进 localStorage：它会一直留在这台电脑上。
 * 单独放在 sessionStorage（关掉标签页就没了），合并进服务端购物车时再拼回去；
 * 拼不回来的（换了标签页）那一行照样合并，只是少了密码，结算前在购物车里点「修改配置」补上。
 *
 * 键名和旧控制台一致，两套并行期间互相认得。
 *
 * 车里除了商品行还有「非商品行」（现在只有域名）。它们另放一个键：
 * 旧控制台不认识这种行，混在一起它合并时会把这些行丢掉。
 * 角标、清空、登录后合并都把两种行一起算。
 */
const KEY = 'smart_guest_cart';
const SECRET_KEY = 'smart_guest_cart_secret';
const EXT_KEY = 'smart_guest_cart_ext';

export interface GuestLine {
  addon_ids: number[];
  /** 加车时选中的增值服务，只用来显示 */
  addons?: Array<{ id: number; name: string; price: string }>;
  amount: string;
  billing_cycle: number;
  billing_type: number;
  domain_id?: number;
  /** 选了线路时的可用区名（只用来显示） */
  domain_name?: string;
  /** 本地行号：负数，不会和服务端的自增 id 撞上 */
  id: number;
  product_id: number;
  product_name: string;
  quantity: number;
  /** 选了线路时的地域名（只用来显示） */
  region_name?: string;
  /** 商品勾了线路时选的线路（第三步一期）；登录后随这一行推给服务端 */
  route_id?: number;
  route_name?: string;
  specs: Record<string, unknown>;
  unit_price: string;
}

/**
 * 非商品行。形状和服务端购物车接口里 ext_list 的一项相同，购物车页两边用同一套显示。
 * payload 是登录后要推给服务端的内容（POST /v1/cart/ext），extra 是只给页面看的（单价、年限范围）。
 */
export interface GuestExtLine {
  amount: string;
  extra?: Record<string, any>;
  /** 本地行号：负数 */
  id: number;
  kind: string;
  payload: Record<string, any>;
  subtitle?: string;
  title: string;
}

type Secrets = Record<string, Record<string, unknown>>;

function read(): GuestLine[] {
  try {
    const list = JSON.parse(localStorage.getItem(KEY) || '[]');
    return Array.isArray(list)
      ? list.filter((l) => l && Number(l.product_id) > 0)
      : [];
  } catch {
    return [];
  }
}

function readExt(): GuestExtLine[] {
  try {
    const list = JSON.parse(localStorage.getItem(EXT_KEY) || '[]');
    return Array.isArray(list)
      ? list.filter((l) => l && l.kind && l.payload && Number(l.id) < 0)
      : [];
  } catch {
    return [];
  }
}

function readSecrets(): Secrets {
  try {
    const v = JSON.parse(sessionStorage.getItem(SECRET_KEY) || '{}');
    return v && typeof v === 'object' ? v : {};
  } catch {
    return {};
  }
}

/** 车里的件数（各行数量之和，非商品行一行算一件）。访客外壳上的角标用它，加车、删行后自动变 */
export const guestCartCount = ref(0);

const countOf = (list: GuestLine[]) =>
  list.reduce((n, l) => n + (Number(l.quantity) || 1), 0) + readExt().length;

function write(list: GuestLine[], secrets?: Secrets) {
  try {
    localStorage.setItem(KEY, JSON.stringify(list));
    if (secrets) {
      // 只留还在车里的行
      const keep = Object.fromEntries(
        Object.entries(secrets).filter(([id]) =>
          list.some((l) => String(l.id) === id),
        ),
      );
      sessionStorage.setItem(SECRET_KEY, JSON.stringify(keep));
    }
  } catch {
    /* 隐私模式或空间满：购物车存不下不影响别的功能 */
  }
  guestCartCount.value = countOf(list);
}

/** 重新数一遍（别的标签页改了本地购物车、回到这个标签页时用） */
export function recountGuestCart() {
  guestCartCount.value = countOf(read());
  return guestCartCount.value;
}

export const guestLines = () => read();

export const guestExtLines = () => readExt();

/** 本地购物车里一共几行（商品行加非商品行） */
export const guestLineCount = () => read().length + readExt().length;

export const hasGuestCart = () => guestLineCount() > 0;

const sum = (list: Array<{ amount: string }>) =>
  list.reduce((n, l) => n + (Number(l.amount) || 0), 0);

/** 商品行的合计 */
export const guestTotal = () => sum(read()).toFixed(2);

/** 非商品行的合计 */
export const guestExtTotal = () => sum(readExt()).toFixed(2);

function writeExt(list: GuestExtLine[]) {
  try {
    localStorage.setItem(EXT_KEY, JSON.stringify(list));
  } catch {
    /* 存不下不影响别的功能 */
  }
  recountGuestCart();
}

/**
 * 加一行非商品行。same 用来认「是不是同一样东西」（同一个域名）：
 * 是的话覆盖原来那一行，和服务端的规矩一样，不会出现两行。
 */
export function guestAddExt(
  line: Omit<GuestExtLine, 'id'>,
  same: (old: GuestExtLine) => boolean,
) {
  const list = readExt();
  const old = list.find((l) => l.kind === line.kind && same(l));
  if (old) {
    Object.assign(old, line);
  } else {
    const id = -(Date.now() % 1_000_000_000) - Math.floor(Math.random() * 1000);
    list.push({ ...line, id });
  }
  writeExt(list);
}

/** 改一行非商品行（域名改年限等）：change 直接改传进去的那一行 */
export function guestUpdateExt(
  id: number,
  change: (line: GuestExtLine) => void,
) {
  const list = readExt();
  const hit = list.find((l) => l.id === id);
  if (!hit) return;
  change(hit);
  writeExt(list);
}

export function guestRemoveExt(id: number) {
  writeExt(readExt().filter((l) => l.id !== id));
}

/**
 * 加一行。secretKeys 是规格里不该长期留在本机的键（密码类的客户自填字段）。
 */
export function guestAdd(
  line: Omit<GuestLine, 'id'>,
  secretKeys: string[] = [],
) {
  const list = read();
  const id = -(Date.now() % 1_000_000_000) - Math.floor(Math.random() * 1000);
  const specs = { ...line.specs };
  const hidden: Record<string, unknown> = {};
  for (const k of secretKeys) {
    if (specs[k] !== undefined) {
      hidden[k] = specs[k];
      Reflect.deleteProperty(specs, k);
    }
  }
  list.push({ ...line, id, specs });
  const secrets = readSecrets();
  if (Object.keys(hidden).length > 0) secrets[String(id)] = hidden;
  write(list, secrets);
}

export function guestSetQuantity(id: number, quantity: number) {
  const list = read();
  const hit = list.find((l) => l.id === id);
  if (hit && quantity > 0) {
    hit.quantity = quantity;
    hit.amount = ((Number(hit.unit_price) || 0) * quantity).toFixed(2);
    write(list);
  }
}

export function guestRemove(id: number) {
  write(
    read().filter((l) => l.id !== id),
    readSecrets(),
  );
}

export function guestClear() {
  try {
    localStorage.removeItem(EXT_KEY);
  } catch {
    /* 同上 */
  }
  write([], {});
}

/** 一行要提交给服务端的内容：把放在别处的密码拼回规格里 */
function payloadOf(l: GuestLine, secrets: Secrets) {
  return {
    addon_ids: l.addon_ids ?? [],
    billing_cycle: l.billing_cycle,
    billing_type: l.billing_type,
    ...(l.domain_id ? { domain_id: l.domain_id } : {}),
    product_id: l.product_id,
    ...(l.route_id ? { route_id: l.route_id } : {}),
    quantity: l.quantity,
    specs: { ...l.specs, ...secrets[String(l.id)] },
  };
}

/** 要推给服务端的一行：商品行，或者非商品行（带 kind） */
export type MergeLine =
  | ReturnType<typeof payloadOf>
  | { kind: string; payload: Record<string, any> };

/** 这一行该推到哪个接口：非商品行走 /v1/cart/ext，商品行走 /v1/cart */
export const cartEndpointOf = (line: Record<string, unknown>) =>
  'kind' in line ? '/v1/cart/ext' : '/v1/cart';

/**
 * 登录后把本地购物车推到服务端，返回成功的行数。
 * 逐条推：某一条失败（商品下架了、域名被别人注册了）不拖累别的；推完就清本地，免得重复合并。
 * add 按 cartEndpointOf(line) 决定发到哪个接口。
 */
export async function mergeGuestCart(
  add: (line: MergeLine) => Promise<unknown>,
): Promise<number> {
  const list = read();
  const ext = readExt();
  if (list.length + ext.length === 0) return 0;
  const secrets = readSecrets();
  // 先清再推：合并途中页面被刷新也不会把同一批商品推两遍
  guestClear();
  let ok = 0;
  const lines: MergeLine[] = [
    ...list.map((l) => payloadOf(l, secrets)),
    ...ext.map((l) => ({ kind: l.kind, payload: l.payload })),
  ];
  for (const line of lines) {
    try {
      await add(line);
      ok++;
    } catch {
      /* 这一条跳过 */
    }
  }
  return ok;
}

recountGuestCart();
