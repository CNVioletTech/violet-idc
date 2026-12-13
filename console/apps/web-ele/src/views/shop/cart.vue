<script lang="ts" setup>
import type { Contact } from '#/api/domain';
import type { MailCartLine } from '#/api/mail';
import type { CartExtLine, CartLine, SpecTemplate } from '#/api/shop';

import { computed, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import { listContacts } from '#/api/domain';
import { domainLooksOk, tidyDomain, updateMailLine } from '#/api/mail';
import { ApiError, requestClient } from '#/api/request';
import {
  checkout,
  CYCLES,
  getBalance,
  getCart,
  getPlacements,
  getProduct,
  money,
  removeCartLine,
  removeExtLine,
  setDomainYears,
  updateCartLine,
} from '#/api/shop';
import { editionHas } from '#/console/edition';
import { isGuest, loginLocation, mergeCartAfterLogin } from '#/console/guest';
import {
  cartEndpointOf,
  guestClear,
  guestLineCount,
} from '#/console/guest-cart';
import { t } from '#/console/i18n';
import { iconUrl, lineOn, loadFixedLines } from '#/console/lines';
import {
  canSwitchRoute,
  CART_ZONE_GONE,
  cartLineWhy,
  isRouteBlock,
  placeText,
} from '#/console/route-text';
import {
  CONTACT_TYPE,
  contactBlock,
  parseServers,
  serversError,
} from '#/views/domain/parts/shared';

import '#/views/domain/parts/domain.css';

/**
 * 购物车与结算。对应原型 reports/console-2026-11.prototype.html 的「购物车与结算」。
 * 整车结算成一张订单，然后去收银台付款。
 *
 * 车里除了商品行还有域名行：可以选注册年限（按后缀允许的范围），和商品一起结算。
 * 有域名时多一段「域名设置」（持有人模板、DNS 服务器、自动续费），这一单的域名共用一份；
 * 没有审核通过的模板就提示去建，不让提交，域名行留在车里。
 * 企业邮箱行：用户数、年限、域名都能在这里改（域名可以先不填，买了以后再绑定）；
 * 有邮箱时多一段「企业邮箱设置」（自动续费），并且要勾「开通后不退款」才能提交。
 * 改规格：点「修改配置」回到配置页，带着这一行原来的选择；保存后替换这一行。
 *
 * 访客（没登录）也能看这一页：车里是存在浏览器本地的那一份，价格是加车时的访客价；
 * 结算要先登录，登录后本地的会并进账号的购物车，再回到这里。
 *
 * 勾了线路的商品（第三步一期）：车行上写所选的「地域 › 可用区 › 线路」；线路后来停了新购等，
 * 这一行标「不能购买」并写原因，可以「换线路」（回配置页重选）或删掉；结算被线路拦下时在页面上说清楚。
 *
 * 后端 971cc1aa 起（对接说明 3.5）：
 *  - 勾了线路的车行，规格里带着线路注入的键（魔方 V10 的 line_id 等）：照选购页接口的 hidden_specs 不显示，
 *    线路已经单独写了一行，不再当成客户选的规格列一遍；
 *  - 线路被挪了可用区，车行照常能结算、可用区跟着变；商品回到老模式后车行的 route_id 变成 0。
 *    这些都按接口每次返回的显示，页面不自己记；
 *  - 车行记的可用区不存在了（unavailable_code = 60724）：标「不能购买」，提示删掉重加。
 */
const router = useRouter();
const guest = isGuest();
const loading = ref(true);
const lines = ref<CartLine[]>([]);
/** 非商品行：域名、企业邮箱 */
const ext = ref<CartExtLine[]>([]);
const total = ref('0.00');
const balance = ref(0);
const coupon = ref('');
const agree = ref(false);
const busy = ref(false);
const pending = ref<Set<number>>(new Set());
/** 结算被线路拦下时的说明（哪一行、为什么、怎么办） */
const routeError = ref('');
/** 车行不能买的原因（线路停了新购等、记下的可用区不存在了）；别的原因返回空串 */
const whyOf = (l: CartLine) =>
  l.unavailable ? t(cartLineWhy(l.unavailable_code)) : '';
/**
 * 车行上的「地域 › 可用区 › 线路」：只有勾了线路的商品写（没勾的和原来一样不写）。
 * 后端 6524a75 起不能结算的车行也带 route_name / domain_name（线路停用、关了前台显示、甚至删了都给），
 * 直接用；名字确实为空时才写兜底的那句。
 */
const placeOf = (l: CartLine) => {
  if (!l.route_id) return '';
  return l.route_name ? placeText(l) : t('所选线路已不在选购页上');
};

const blocked = computed(() => [
  ...lines.value.filter((l) => l.unavailable),
  ...ext.value.filter((l) => l.unavailable),
]);
const empty = computed(
  () => lines.value.length === 0 && ext.value.length === 0,
);
const cycleText = (l: CartLine) =>
  l.billing_type === 1
    ? t(CYCLES.find((c) => c.value === l.billing_cycle)?.text ?? '')
    : l.billing_type === 3
      ? t('一次性')
      : t('按量');

/**
 * 商品 id → 它的规格模板。购物车接口只给规格代码（cpu: 4），
 * 中文名、单位和选项文字要从商品的规格模板里查。
 */
const templates = ref<Map<number, SpecTemplate[]>>(new Map());

async function loadTemplates(list: CartLine[]) {
  const ids = [...new Set(list.map((l) => l.product_id))].filter(
    (id) => !templates.value.has(id),
  );
  if (ids.length === 0) return;
  const got = await Promise.allSettled(ids.map((id) => getProduct(id)));
  const next = new Map(templates.value);
  const nextNames = new Map(names.value);
  got.forEach((r, i) => {
    // 商品已下架取不到时放个空表，免得每次都重试
    next.set(ids[i]!, r.status === 'fulfilled' ? r.value.spec_templates : []);
    if (r.status === 'fulfilled' && r.value.name)
      nextNames.set(ids[i]!, r.value.name);
  });
  templates.value = next;
  names.value = nextNames;
}

/**
 * 商品 id → 由线路决定、车行上不列的规格 code（选购页接口的 hidden_specs，魔方 V10 的 line_id 等）。
 * 后端 971cc1aa 起加购时把线路注入的规格值一并存进车行（为了回滚到旧版本后车行里仍带着 line_id），
 * 所以列表返回的 specs 里有它们。只为车里有线路的商品取；取不到就先不藏（多列一项，不影响结算），
 * 下次重新取购物车时再试。没勾线路的商品不发这个请求，和原来一样。
 */
const hiddenSpecs = ref<Map<number, Set<string>>>(new Map());

async function loadHiddenSpecs(list: CartLine[]) {
  const ids = [
    ...new Set(list.filter((l) => l.route_id).map((l) => l.product_id)),
  ].filter((id) => !hiddenSpecs.value.has(id));
  if (ids.length === 0) return;
  const got = await Promise.allSettled(ids.map((id) => getPlacements(id)));
  const next = new Map(hiddenSpecs.value);
  got.forEach((r, i) => {
    if (r.status === 'fulfilled')
      next.set(ids[i]!, new Set(r.value.hidden_specs));
  });
  hiddenSpecs.value = next;
}

/** 这一行不列的规格：只有记着线路的车行才有（商品回到老模式后 route_id 是 0，这些规格又是客户自己选的了） */
const hiddenOf = (l: CartLine) =>
  (l.route_id ? hiddenSpecs.value.get(l.product_id) : undefined) ??
  new Set<string>();

/**
 * 商品 id → 商品名。访客购物车是存在本机的，早先的版本加车时没存下商品名，
 * 那些行从商品详情里补上；补不上的写「商品 #id」，不留空。
 */
const names = ref<Map<number, string>>(new Map());
const nameOf = (l: CartLine) =>
  l.product_name ||
  names.value.get(l.product_id) ||
  t('商品 #{id}', { id: l.product_id });

/**
 * 规格快照拼成一行。按规格模板显示成「CPU 4 核」；模板里没有的键
 * （系统镜像、主机名这类下单时填的内容）不在这里列，内部键和密码更不显示。
 * 车行的规格里不带下划线开头的内部键（线路、可用区用 route_name / domain_name；增值服务在 addons 字段里），
 * 过滤照旧留着。记着线路的车行，由线路决定的规格（hiddenOf）也不列。
 */
function specText(l: CartLine) {
  const tpls = templates.value.get(l.product_id);
  const specs = l.specs ?? {};
  const hidden = hiddenOf(l);
  if (!tpls || tpls.length === 0) {
    return Object.entries(specs)
      .filter(
        ([k, v]) =>
          !k.startsWith('_') &&
          !hidden.has(k) &&
          !/pass/i.test(k) &&
          v !== '' &&
          v !== null &&
          typeof v !== 'object',
      )
      .map(([k, v]) => `${k} ${v}`)
      .join(t('，'));
  }
  return tpls
    .filter(
      (sp) =>
        !hidden.has(sp.code) &&
        specs[sp.code] !== undefined &&
        specs[sp.code] !== '',
    )
    .map((sp) => {
      const v = specs[sp.code];
      const label = sp.options?.find(
        (o) => String(o.value) === String(v),
      )?.label;
      return label
        ? `${sp.name} ${label}`
        : `${sp.name} ${v}${sp.unit ? ` ${sp.unit}` : ''}`;
    })
    .join(t('，'));
}

async function load() {
  loading.value = true;
  try {
    const d = await getCart();
    lines.value = d.list;
    ext.value = d.ext;
    total.value = d.total;
    loadTemplates(d.list);
    loadHiddenSpecs(d.list);
  } catch {
    lines.value = [];
    ext.value = [];
  } finally {
    loading.value = false;
  }
}

async function withLine(id: number, fn: () => Promise<unknown>) {
  pending.value = new Set(pending.value).add(id);
  try {
    await fn();
    await load();
  } catch {
    /* 已提示 */
  } finally {
    const next = new Set(pending.value);
    next.delete(id);
    pending.value = next;
  }
}

function setQty(l: CartLine, q: number) {
  const next = Math.min(20, Math.max(1, Math.round(q) || 1));
  if (next !== l.quantity) withLine(l.id, () => updateCartLine(l.id, next));
}

function remove(l: CartLine) {
  withLine(l.id, () => removeCartLine(l.id));
}

/* ---------- 域名行 ---------- */
const domains = computed(() => ext.value.filter((l) => l.kind === 'domain'));
const hasDomain = computed(() => domains.value.length > 0);

/** 这一行能选的注册年限。转入固定续 1 年，不能选 */
function yearsOf(l: CartExtLine) {
  const lo = Math.max(1, l.extra?.min_years ?? 1);
  const hi = Math.max(lo, Math.min(10, l.extra?.max_years ?? 10));
  return Array.from({ length: hi - lo + 1 }, (_, i) => lo + i);
}

// 域名行的 id 和商品行的可能相同，「正在处理」的标记用负数区分开
const extKey = (l: { id: number }) => -Math.abs(l.id) - 1e9;

function setYears(l: CartExtLine, years: number) {
  if (years !== l.payload.years)
    withLine(extKey(l), () => setDomainYears(l, years));
}

function removeExt(l: { id: number }) {
  withLine(extKey(l), () => removeExtLine(l.id));
}

/* ---------- 企业邮箱行 ---------- */
// 邮箱行的 payload、extra 和域名行不一样（见 api/mail.ts），这里换成它自己的类型
const mails = computed(
  () => ext.value.filter((l) => l.kind === 'mail') as unknown as MailCartLine[],
);
const hasMail = computed(() => mails.value.length > 0);
/** 「开通后不退款」的提示文案：每个邮箱行都带着同一份，后台可以改 */
const mailNotice = computed(
  () =>
    mails.value.find((l) => l.extra?.notice?.text)?.extra?.notice?.text ?? '',
);
const sumOf = (list: Array<{ amount: string; unavailable?: boolean }>) =>
  list
    .filter((l) => !l.unavailable)
    .reduce((n, l) => n + (Number(l.amount) || 0), 0);
const domainTotal = computed(() => sumOf(domains.value));
const mailTotal = computed(() => sumOf(mails.value));

function mailYearsOf(l: MailCartLine) {
  const lo = Math.max(1, l.extra?.min_years ?? 1);
  const hi = Math.max(lo, l.extra?.max_years ?? Math.max(lo, l.payload.years));
  return Array.from({ length: hi - lo + 1 }, (_, i) => lo + i);
}

const minUsers = (l: MailCartLine) => Math.max(1, l.extra?.min_users ?? 1);
const maxUsers = (l: MailCartLine) =>
  Math.max(minUsers(l), l.extra?.max_users ?? l.payload.users);

function setMailUsers(l: MailCartLine, n: number) {
  const next = Math.min(
    maxUsers(l),
    Math.max(minUsers(l), Math.round(n) || minUsers(l)),
  );
  if (next === l.payload.users) {
    // 输入框里填了范围外的数：数没变，也要把显示的值改回去
    load();
    return;
  }
  withLine(extKey(l), () => updateMailLine(l, { users: next }));
}

function setMailYears(l: MailCartLine, years: number) {
  if (years !== l.payload.years)
    withLine(extKey(l), () => updateMailLine(l, { years }));
}

/** 正在改哪一行邮箱的域名（行 id，0 是没有在改） */
const mailEditing = ref(0);
const mailDomainDraft = ref('');
const mailDomainError = ref('');

function editMailDomain(l: MailCartLine) {
  mailEditing.value = l.id;
  mailDomainDraft.value = l.payload.unicode_domain || l.payload.domain || '';
  mailDomainError.value = '';
}

/** 保存域名；传空串是「先不填，买了以后再绑定」 */
async function saveMailDomain(l: MailCartLine, value = mailDomainDraft.value) {
  const d = tidyDomain(value);
  if (!domainLooksOk(d)) {
    mailDomainError.value = t('域名格式不对，要写成 example.com 这样');
    return;
  }
  const key = extKey(l);
  pending.value = new Set(pending.value).add(key);
  try {
    await updateMailLine(l, { domain: d });
    mailEditing.value = 0;
    mailError.value = '';
    await load();
  } catch (error) {
    // 域名已经绑了别的邮箱等原因（请求层已提示），留在这一行里看得见
    mailDomainError.value = error instanceof ApiError ? error.message : '';
  } finally {
    const next = new Set(pending.value);
    next.delete(key);
    pending.value = next;
  }
}

/* ---------- 企业邮箱设置：这一单的邮箱共用一份 ---------- */
const mailAutoRenew = ref(true);
/** 结算时后端指出的邮箱问题（域名不能开通、车里域名重复…） */
const mailError = ref('');
const mailBox = ref<HTMLElement>();
/** 「我已了解开通后不退款」 */
const agreeMail = ref(false);

function showMailError(message: string) {
  mailError.value = message;
  mailBox.value?.scrollIntoView({ behavior: 'smooth', block: 'center' });
}

/* ---------- 域名设置：这一单的域名共用一份 ---------- */
const contacts = ref<Contact[]>([]);
const contactsLoading = ref(false);
const contactId = ref(0);
const dnsMode = ref<'custom' | 'default'>('default');
const nsText = ref('');
const autoRenew = ref(true);
/** 域名设置里要人处理的问题（没选持有人、模板没通过、DNS 填得不对） */
const domainError = ref('');
const domainBox = ref<HTMLElement>();

/** 这一单的域名归哪几个注册商：持有人模板要在它们那里都审核通过 */
const registrars = computed(() => [
  ...new Set(
    domains.value
      .filter((l) => !l.unavailable)
      .map((l) => l.extra?.registrar)
      .filter((r): r is string => !!r),
  ),
]);

/** 每个模板能不能用在这一单上；不能用的带着原因，显示成灰的 */
const contactRows = computed(() =>
  contacts.value.map((c) => ({
    block: contactBlock(c, registrars.value),
    c,
  })),
);
const usable = computed(() => contactRows.value.filter((r) => !r.block));

async function loadContacts() {
  if (guest) return;
  contactsLoading.value = true;
  try {
    contacts.value = await listContacts(true);
  } catch {
    contacts.value = [];
  } finally {
    contactsLoading.value = false;
  }
}

// 车里出现域名时才去取模板；选中的那个不能用了就换成第一个能用的
watch(hasDomain, (v) => v && contacts.value.length === 0 && loadContacts(), {
  immediate: true,
});
watch(usable, (list) => {
  if (!list.some((r) => r.c.id === contactId.value))
    contactId.value = list[0]?.c.id ?? 0;
});

function showDomainError(message: string) {
  domainError.value = message;
  domainBox.value?.scrollIntoView({ behavior: 'smooth', block: 'center' });
}

/** 提交前自己先查一遍域名设置，查不过返回 false */
function domainReady() {
  domainError.value = '';
  if (!hasDomain.value) return true;
  if (usable.value.length === 0) {
    showDomainError(
      t(
        '还没有审核通过的信息模板，域名暂时不能结算。可以先建模板，或者把域名移出购物车、先结算其他商品。',
      ),
    );
    return false;
  }
  if (!contactId.value) {
    showDomainError(t('请选择域名持有人'));
    return false;
  }
  if (dnsMode.value === 'custom') {
    const problem = serversError(parseServers(nsText.value));
    if (problem) {
      // 这句是域名那边的小工具给的中文原文（views/domain/parts/shared.ts），显示时换语言
      showDomainError(t(problem));
      return false;
    }
  }
  return true;
}

/**
 * 登录着，但这台电脑上还留着没登录时放进购物车的东西
 * （在别的标签页登录的、或者管理员「以该客户登录」进来的，不会自动合并）。
 * 问一句要不要并进来，不替人做主。
 */
const leftover = ref(guest ? 0 : guestLineCount());

async function takeLeftover() {
  busy.value = true;
  try {
    const n = await mergeCartAfterLogin((line) =>
      requestClient.post(cartEndpointOf(line), line, { silent: true } as any),
    );
    if (n < leftover.value) {
      ElMessage.warning(
        n > 0
          ? t('加进来 {n} 件，其余的商品已经不能购买', { n })
          : t('这些商品已经不能购买，没有加进来'),
      );
    }
    leftover.value = 0;
    await load();
  } finally {
    busy.value = false;
  }
}

function dropLeftover() {
  guestClear();
  leftover.value = 0;
}

async function submit() {
  if (guest) {
    // 订单挂在账号下，结算要先登录。登录后本地购物车并到账号里，再回到这一页
    router.push(loginLocation('/cart'));
    return;
  }
  if (blocked.value.length > 0) {
    ElMessage.warning(t('有商品已经不能购买，请先移出购物车'));
    return;
  }
  if (!domainReady()) return;
  mailError.value = '';
  routeError.value = '';
  busy.value = true;
  try {
    const r = await checkout(
      coupon.value.trim() || undefined,
      hasDomain.value
        ? {
            auto_renew: autoRenew.value,
            contact_id: contactId.value,
            dns_mode: dnsMode.value,
            name_servers:
              dnsMode.value === 'custom' ? parseServers(nsText.value) : [],
          }
        : undefined,
      hasMail.value ? { auto_renew: mailAutoRenew.value } : undefined,
    );
    router.push(`/pay/${r.order_no}`);
  } catch (error) {
    // 失败原因已由请求层提示。和域名有关的再处理一下：
    const code = error instanceof ApiError ? error.code : 0;
    if (isRouteBlock(code)) {
      // 某一行的线路后来不能买了（停了新购、停用……）：重新取购物车，那一行会标出来
      routeError.value = t(
        '{message}。下面标出了是哪一行：删掉它，或者点「换线路」重新选一条后再结算。',
        { message: (error as ApiError).message },
      );
      load();
    } else if (code === CART_ZONE_GONE) {
      // 某一行记下的可用区已经不存在了（旧版本留下的车行）：重新取购物车，那一行会标出来
      routeError.value = t(
        '车里有一行记下的可用区已经不存在了，这次没有提交。下面标出了是哪一行：把它移出购物车，重新选购后再结算。',
      );
      load();
    } else if ([72_020, 72_021, 72_022, 72_028, 72_040].includes(code)) {
      // 模板或 DNS 的问题：在「域名设置」里标出来，模板状态可能变了，重新取
      showDomainError((error as ApiError).message);
      if (code !== 72_040) loadContacts();
    } else if (code >= 72_000 && code < 72_400) {
      // 域名被抢注、后缀停售等：重新取购物车，不能买的行会标出来
      load();
    } else if (code >= 72_400 && code < 72_600) {
      // 邮箱的域名不能开通、车里域名重复、版本停售等：标在「企业邮箱设置」里，
      // 行都还在车里，可以改域名或者先不填域名
      showMailError((error as ApiError).message);
      load();
    }
  } finally {
    busy.value = false;
  }
}

/** 页头那句「车里的 … 一起结算」：有没有域名、邮箱各写一整句 */
const headNote = computed(() => {
  if (hasDomain.value && hasMail.value)
    return t('车里的商品、域名和企业邮箱一起结算，生成一张订单');
  if (hasDomain.value) return t('车里的商品和域名一起结算，生成一张订单');
  if (hasMail.value) return t('车里的商品和企业邮箱一起结算，生成一张订单');
  return t('车里的商品一起结算，生成一张订单');
});

/** 信息模板下面那行小字：类型，能不能用，用在几个域名上 */
function contactNote(r: { block: string; c: Contact }) {
  return [
    t(CONTACT_TYPE[r.c.type] ?? r.c.type),
    r.block ? t(r.block) : t('实名已通过'),
    ...(r.c.domain_count > 0
      ? [t('已用于 {n} 个域名', { n: r.c.domain_count })]
      : []),
  ].join(t('，'));
}

/** 企业邮箱行下面那行小字：域名，价格 */
function mailNote(m: MailCartLine) {
  const domain =
    m.payload.unicode_domain || m.payload.domain || t('还没填，买了以后再绑定');
  return m.extra?.prices
    ? t('域名 {domain}；首年 ¥{first} / 用户，续费 ¥{renew} / 用户 / 年', {
        domain,
        first: money(m.extra.prices.first_year),
        renew: money(m.extra.prices.renew),
      })
    : t('域名 {domain}', { domain });
}

const nsPlaceholder = computed(
  () => `${t('一行一个，如')}\nns1.example.com\nns2.example.com`,
);

onMounted(() => {
  load();
  loadFixedLines();
  if (!guest) getBalance().then((b) => (balance.value = b));
});
</script>

<template>
  <div class="ca" :class="{ 'ca--guest': guest }">
    <header class="ca-head">
      <h1>{{ t('购物车') }}</h1>
      <span class="sc-muted sc-small">{{ headNote }}</span>
    </header>

    <p v-if="leftover > 0" class="ca-left">
      <span>
        {{
          t('这台电脑上还有 {n} 件登录前选的商品，没有放进这个账号的购物车。', {
            n: leftover,
          })
        }}
      </span>
      <button
        class="sc-link"
        :disabled="busy"
        type="button"
        @click="takeLeftover"
      >
        {{ t('加进来') }}
      </button>
      <button
        class="sc-link"
        :disabled="busy"
        type="button"
        @click="dropLeftover"
      >
        {{ t('不要了') }}
      </button>
    </p>

    <div v-loading="loading" class="ca-body">
      <div class="ca-main">
        <p
          v-if="routeError && blocked.length > 0"
          class="ca-route-err"
          role="alert"
        >
          {{ routeError }}
        </p>
        <section class="sc-card">
          <template v-if="!empty">
            <div class="ca-cols ca-th">
              <span>{{ t('商品') }}</span
              ><span>{{ t('时长') }}</span
              ><span>{{ t('数量') }}</span>
              <span class="r">{{ t('小计') }}</span
              ><span></span>
            </div>
            <div
              v-for="l in lines"
              :key="l.id"
              class="ca-cols ca-line"
              :class="{ off: l.unavailable }"
            >
              <div>
                <h3>
                  {{ nameOf(l) }}
                  <span v-if="l.unavailable" class="sc-hint sc-hint--expired">{{
                    t('不能购买')
                  }}</span>
                  <span
                    v-else-if="l.discount_name"
                    class="sc-hint sc-hint--auto"
                  >
                    {{ l.discount_name }}
                  </span>
                </h3>
                <div class="sc-muted sc-small">{{ specText(l) }}</div>
                <div v-if="placeOf(l)" class="sc-small ca-place">
                  {{ t('线路：{place}', { place: placeOf(l) }) }}
                </div>
                <div v-if="l.addons?.length" class="sc-muted sc-small">
                  {{
                    t('增值服务：{names}', {
                      names: l.addons.map((a) => a.name).join(t('、')),
                    })
                  }}
                </div>
                <div v-if="whyOf(l)" class="sc-small ca-why">
                  {{ whyOf(l) }}
                </div>
                <div class="ca-act">
                  <RouterLink
                    v-if="!l.unavailable"
                    :to="`/buy/${l.product_id}?cart=${l.id}`"
                    >{{ t('修改配置') }}</RouterLink
                  >
                  <RouterLink
                    v-else-if="canSwitchRoute(l.unavailable_code)"
                    :to="`/buy/${l.product_id}?cart=${l.id}`"
                    >{{ t('换线路') }}</RouterLink
                  >
                </div>
              </div>
              <div>{{ cycleText(l) }}</div>
              <div>
                <span class="ca-stepper">
                  <button
                    :aria-label="t('减少 {name} 的数量', { name: nameOf(l) })"
                    :disabled="pending.has(l.id) || l.quantity <= 1"
                    type="button"
                    @click="setQty(l, l.quantity - 1)"
                  >
                    −
                  </button>
                  <input
                    :aria-label="t('{name} 的数量', { name: nameOf(l) })"
                    :disabled="pending.has(l.id)"
                    inputmode="numeric"
                    :value="l.quantity"
                    @change="
                      setQty(
                        l,
                        Number(($event.target as HTMLInputElement).value),
                      )
                    "
                  />
                  <button
                    :aria-label="t('增加 {name} 的数量', { name: nameOf(l) })"
                    :disabled="pending.has(l.id) || l.quantity >= 20"
                    type="button"
                    @click="setQty(l, l.quantity + 1)"
                  >
                    +
                  </button>
                </span>
              </div>
              <div class="r">
                <b>¥{{ money(l.amount) }}</b>
              </div>
              <div class="r">
                <button
                  :aria-label="t('把 {name} 移出购物车', { name: nameOf(l) })"
                  class="ca-x"
                  :disabled="pending.has(l.id)"
                  type="button"
                  @click="remove(l)"
                >
                  ×
                </button>
              </div>
            </div>

            <!-- 域名行：年限在这里选；数量固定一个 -->
            <div
              v-for="d in domains"
              :key="`x${d.id}`"
              class="ca-cols ca-line ca-line--dom"
              :class="{ off: d.unavailable }"
            >
              <div>
                <h3>
                  <span>
                    <span class="dm-kind">{{ t('域名') }}</span
                    >{{ d.payload.unicode_name || d.title }}
                  </span>
                  <span v-if="d.unavailable" class="sc-hint sc-hint--expired">{{
                    t('不能购买')
                  }}</span>
                  <span v-else-if="d.extra?.is_test" class="dm-test">{{
                    t('测试后缀')
                  }}</span>
                </h3>
                <div class="sc-muted sc-small">
                  <template v-if="d.unavailable">
                    {{
                      t('{reason}，请移出购物车', {
                        reason: d.reason || t('这个域名现在不能购买'),
                      })
                    }}
                  </template>
                  <template v-else-if="d.payload.action === 'transfer'">
                    {{ t('转入，含续费 1 年') }}
                  </template>
                  <template v-else>
                    {{
                      d.extra?.prices
                        ? t('新注册，续费 ¥{price} 每年', {
                            price: money(d.extra.prices.renew),
                          })
                        : t('新注册')
                    }}
                  </template>
                </div>
              </div>
              <div>
                <template v-if="d.payload.action === 'transfer'">{{
                  t('{n} 年', { n: 1 })
                }}</template>
                <select
                  v-else
                  :aria-label="t('{name} 的注册年限', { name: d.title })"
                  class="dm-select"
                  :disabled="pending.has(extKey(d)) || d.unavailable"
                  :value="d.payload.years ?? 1"
                  @change="
                    setYears(
                      d,
                      Number(($event.target as HTMLSelectElement).value),
                    )
                  "
                >
                  <option v-for="y in yearsOf(d)" :key="y" :value="y">
                    {{ t('{n} 年', { n: y }) }}
                  </option>
                </select>
              </div>
              <div>
                <span class="sc-muted">{{ t('{n} 个', { n: 1 }) }}</span>
              </div>
              <div class="r">
                <b>¥{{ money(d.amount) }}</b>
              </div>
              <div class="r">
                <button
                  :aria-label="t('把 {name} 移出购物车', { name: d.title })"
                  class="ca-x"
                  :disabled="pending.has(extKey(d))"
                  type="button"
                  @click="removeExt(d)"
                >
                  ×
                </button>
              </div>
            </div>

            <!-- 企业邮箱行：用户数、年限、域名都在这里改 -->
            <div
              v-for="m in mails"
              :key="`m${m.id}`"
              class="ca-cols ca-line ca-line--mail"
              :class="{ off: m.unavailable }"
            >
              <div>
                <h3>
                  <span
                    ><span class="dm-kind">{{ t('邮箱') }}</span
                    >{{ m.title }}</span
                  >
                  <span v-if="m.unavailable" class="sc-hint sc-hint--expired">{{
                    t('不能购买')
                  }}</span>
                  <span v-else-if="m.extra?.is_test" class="dm-test">{{
                    t('测试版本')
                  }}</span>
                  <span
                    v-if="!m.unavailable && m.extra?.notice?.no_refund"
                    class="sc-hint sc-hint--soon"
                    >{{ t('开通后不退款') }}</span
                  >
                </h3>
                <div class="sc-muted sc-small">
                  {{
                    m.unavailable
                      ? t('{reason}，请改域名或移出购物车', {
                          reason: m.reason || t('这个邮箱现在不能购买'),
                        })
                      : mailNote(m)
                  }}
                </div>
                <div v-if="mailEditing === m.id" class="ca-mail-edit">
                  <input
                    v-model="mailDomainDraft"
                    :aria-label="t('{name} 的域名', { name: m.title })"
                    autocomplete="off"
                    :placeholder="t('example.com，不填就以后再绑定')"
                    spellcheck="false"
                    @keyup.enter="saveMailDomain(m)"
                  />
                  <button
                    class="sc-btn sc-btn--sm sc-btn--pri"
                    :disabled="pending.has(extKey(m))"
                    type="button"
                    @click="saveMailDomain(m)"
                  >
                    {{ t('保存') }}
                  </button>
                  <button
                    class="sc-btn sc-btn--sm"
                    type="button"
                    @click="mailEditing = 0"
                  >
                    {{ t('取消') }}
                  </button>
                  <p v-if="mailDomainError" class="fm-err">
                    {{ mailDomainError }}
                  </p>
                </div>
                <div v-else class="ca-act">
                  <button
                    class="sc-link"
                    type="button"
                    @click="editMailDomain(m)"
                  >
                    {{ m.payload.domain ? t('改域名') : t('填域名') }}
                  </button>
                  <button
                    v-if="m.payload.domain"
                    class="sc-link"
                    :disabled="pending.has(extKey(m))"
                    type="button"
                    @click="saveMailDomain(m, '')"
                  >
                    {{ t('先不填域名') }}
                  </button>
                </div>
              </div>
              <div>
                <select
                  :aria-label="t('{name} 的年限', { name: m.title })"
                  class="dm-select"
                  :disabled="pending.has(extKey(m)) || m.unavailable"
                  :value="m.payload.years"
                  @change="
                    setMailYears(
                      m,
                      Number(($event.target as HTMLSelectElement).value),
                    )
                  "
                >
                  <option v-for="y in mailYearsOf(m)" :key="y" :value="y">
                    {{ t('{n} 年', { n: y }) }}
                  </option>
                </select>
              </div>
              <div>
                <span class="ca-stepper">
                  <button
                    :aria-label="t('减少 {name} 的用户数', { name: m.title })"
                    :disabled="
                      pending.has(extKey(m)) ||
                      m.unavailable ||
                      m.payload.users <= minUsers(m)
                    "
                    type="button"
                    @click="setMailUsers(m, m.payload.users - 1)"
                  >
                    −
                  </button>
                  <input
                    :aria-label="t('{name} 的用户数', { name: m.title })"
                    :disabled="pending.has(extKey(m)) || m.unavailable"
                    inputmode="numeric"
                    :value="m.payload.users"
                    @change="
                      setMailUsers(
                        m,
                        Number(($event.target as HTMLInputElement).value),
                      )
                    "
                  />
                  <button
                    :aria-label="t('增加 {name} 的用户数', { name: m.title })"
                    :disabled="
                      pending.has(extKey(m)) ||
                      m.unavailable ||
                      m.payload.users >= maxUsers(m)
                    "
                    type="button"
                    @click="setMailUsers(m, m.payload.users + 1)"
                  >
                    +
                  </button>
                </span>
                <div class="sc-muted sc-small ca-unit">{{ t('用户') }}</div>
              </div>
              <div class="r">
                <b>¥{{ money(m.amount) }}</b>
              </div>
              <div class="r">
                <button
                  :aria-label="t('把 {name} 移出购物车', { name: m.title })"
                  class="ca-x"
                  :disabled="pending.has(extKey(m))"
                  type="button"
                  @click="removeExt(m)"
                >
                  ×
                </button>
              </div>
            </div>
          </template>

          <div v-else-if="!loading" class="ca-empty">
            <img :src="iconUrl('icons-promo-1')" alt="" />
            <p>{{ t('购物车是空的') }}</p>
            <p class="sc-small">
              {{ t('去选一款产品，配置好之后可以加入购物车一起结算。') }}
            </p>
            <RouterLink class="sc-btn sc-btn--pri" to="/buy">{{
              t('选购产品')
            }}</RouterLink>
            <RouterLink
              v-if="lineOn('domain')"
              class="sc-btn ca-empty-2"
              to="/domain/register"
              >{{ t('注册域名') }}</RouterLink
            >
            <RouterLink
              v-if="lineOn('mail')"
              class="sc-btn ca-empty-2"
              to="/mail/buy"
              >{{ t('购买企业邮箱') }}</RouterLink
            >
          </div>
        </section>

        <!-- 域名设置：这一单的域名共用一份。访客登录后才选 -->
        <section
          v-if="hasDomain && !guest"
          ref="domainBox"
          class="sc-card ca-dom"
        >
          <h2 class="dm-h2">
            {{ t('域名设置') }} <small>{{ t('这一单的域名共用一份') }}</small>
          </h2>
          <div v-loading="contactsLoading" class="dm-pad">
            <div class="dm-label">{{ t('域名持有人（信息模板）') }}</div>
            <div
              v-if="!contactsLoading && usable.length === 0"
              class="dm-note dm-note--warn ca-dom-note"
            >
              {{
                t(
                  '还没有审核通过的信息模板，域名暂时不能结算，会留在购物车里。',
                )
              }}
              <RouterLink
                :to="
                  contacts.length > 0
                    ? '/domain/contacts'
                    : '/domain/contacts/new'
                "
              >
                {{
                  contacts.length > 0 ? t('去看审核进度') : t('去建信息模板')
                }}
              </RouterLink>
            </div>
            <div v-if="contactRows.length > 0" class="dm-radios">
              <label
                v-for="r in contactRows"
                :key="r.c.id"
                class="dm-radio"
                :class="{ on: contactId === r.c.id, off: !!r.block }"
              >
                <input
                  v-model="contactId"
                  :disabled="!!r.block"
                  name="ca-contact"
                  type="radio"
                  :value="r.c.id"
                />
                <span>
                  <b>{{ r.c.owner }}</b>
                  <template v-if="r.c.alias">（{{ r.c.alias }}）</template>
                  <br />
                  <span class="sc-muted sc-small">{{ contactNote(r) }}</span>
                </span>
              </label>
            </div>
            <RouterLink class="sc-small ca-link" to="/domain/contacts/new">
              {{ t('新建信息模板') }}
            </RouterLink>

            <div class="dm-label">{{ t('DNS 服务器') }}</div>
            <div class="dm-radios">
              <label class="dm-radio" :class="{ on: dnsMode === 'default' }">
                <input
                  v-model="dnsMode"
                  name="ca-dns"
                  type="radio"
                  value="default"
                />
                <span>
                  <b>{{ t('注册商默认 DNS') }}</b
                  ><br />
                  <span class="sc-muted sc-small">{{
                    t('注册后可在域名详情里修改')
                  }}</span>
                </span>
              </label>
              <label class="dm-radio" :class="{ on: dnsMode === 'custom' }">
                <input
                  v-model="dnsMode"
                  name="ca-dns"
                  type="radio"
                  value="custom"
                />
                <span>
                  <b>{{ t('自定义') }}</b
                  ><br />
                  <span class="sc-muted sc-small">{{
                    t('填 2 到 8 个 DNS 服务器地址')
                  }}</span>
                </span>
              </label>
            </div>
            <textarea
              v-if="dnsMode === 'custom'"
              v-model="nsText"
              :aria-label="t('DNS 服务器')"
              class="dm-area ca-ns"
              :placeholder="nsPlaceholder"
              rows="3"
              spellcheck="false"
            ></textarea>

            <label class="dm-check">
              <input v-model="autoRenew" type="checkbox" />
              {{ t('到期前自动续费 1 年，从余额扣款') }}
            </label>
            <p v-if="domainError" class="dm-note dm-note--bad ca-dom-err">
              {{ domainError }}
            </p>
          </div>
        </section>

        <!-- 企业邮箱设置：这一单的邮箱共用一份。「开通后不退款」在这里说清楚 -->
        <section v-if="hasMail" ref="mailBox" class="sc-card ca-dom">
          <h2 class="dm-h2">
            {{ t('企业邮箱设置') }}
            <small>{{ t('这一单的邮箱共用一份') }}</small>
          </h2>
          <div class="dm-pad">
            <p v-if="mailNotice" class="dm-note dm-note--warn ca-dom-note">
              <b class="ca-strong">{{ t('开通后不退款。') }}</b
              >{{ mailNotice }}
            </p>
            <p class="sc-muted sc-small">
              {{
                t(
                  '填了域名的邮箱付款后马上开通；没填域名的付款后是「待绑定域名」，到邮箱列表里绑定域名后才开通，到期时间从开通那天算。',
                )
              }}
            </p>
            <label v-if="!guest" class="dm-check">
              <input v-model="mailAutoRenew" type="checkbox" />
              {{ t('到期前自动续费 1 年，从余额扣款') }}
            </label>
            <p v-if="mailError" class="dm-note dm-note--bad ca-dom-err">
              {{ mailError }}
            </p>
          </div>
        </section>
      </div>

      <aside class="sc-card ca-sum">
        <h2>{{ t('结算') }}</h2>
        <div class="ca-total">
          <div class="ca-kv">
            <span>{{ t('商品合计') }}</span
            ><b>¥{{ money(total) }}</b>
          </div>
          <div
            v-if="hasDomain && (lines.length > 0 || hasMail)"
            class="ca-kv ca-sub"
          >
            <span>{{ t('其中域名 {n} 个', { n: domains.length }) }}</span
            ><span>¥{{ money(domainTotal) }}</span>
          </div>
          <div
            v-if="hasMail && (lines.length > 0 || hasDomain)"
            class="ca-kv ca-sub"
          >
            <span>{{ t('其中企业邮箱 {n} 个', { n: mails.length }) }}</span
            ><span>¥{{ money(mailTotal) }}</span>
          </div>
          <template v-if="guest">
            <p class="ca-hint">
              {{
                editionHas('membership')
                  ? t(
                      '现在是访客价。登录后按你的会员等级重新计价，有优惠券也在登录后填。',
                    )
                  : t(
                      '现在是访客价。登录后按你的账号重新计价，有优惠券也在登录后填。',
                    )
              }}
            </p>
            <p v-if="hasDomain" class="ca-hint">
              {{ t('域名的持有人和 DNS 在登录后结算时选。') }}
            </p>
            <button
              class="sc-btn sc-btn--pri ca-submit"
              :disabled="empty"
              type="button"
              @click="submit"
            >
              {{ t('登录后结算') }}
            </button>
            <p class="ca-hint">
              {{ t('还没有账号？')
              }}<RouterLink class="ca-reg" :to="loginLocation('/cart', true)">{{
                t('注册一个')
              }}</RouterLink
              >{{ t('，车里的商品会保留。') }}
            </p>
          </template>
          <template v-else>
            <label class="ca-coupon">
              <span>{{ t('优惠券码') }}</span>
              <input
                v-model="coupon"
                autocomplete="off"
                :placeholder="t('有券码就填，没有留空')"
              />
            </label>
            <p class="ca-hint">
              {{ t('券的抵扣在提交订单时计算，应付金额以下一步为准。')
              }}<template v-if="hasDomain">{{
                t('优惠券一般不抵扣域名，除非券上写明适用于域名。')
              }}</template
              ><template v-if="hasMail">{{
                t('企业邮箱也一样，券上写明适用于企业邮箱才抵扣。')
              }}</template>
            </p>
            <div class="ca-kv ca-pay">
              <span>{{ t('应付（未用券）') }}</span
              ><b>¥{{ money(total) }}</b>
            </div>
            <label class="ca-agree">
              <input v-model="agree" type="checkbox" />
              <span>
                {{
                  hasDomain
                    ? t('我已阅读并同意《服务协议》；域名注册成功后不可退款')
                    : t('我已阅读并同意《服务协议》')
                }}
              </span>
            </label>
            <label v-if="hasMail" class="ca-agree ca-agree-2">
              <input v-model="agreeMail" type="checkbox" />
              <span>{{ t('我已了解：企业邮箱开通后不退款') }}</span>
            </label>
            <button
              class="sc-btn sc-btn--pri ca-submit"
              :disabled="busy || empty || !agree || (hasMail && !agreeMail)"
              type="button"
              @click="submit"
            >
              {{ t('提交订单') }}
            </button>
            <p class="ca-hint">
              {{
                balance < Number(total)
                  ? t('余额 ¥{balance}，不够的部分下一步可以在线支付。', {
                      balance: money(balance),
                    })
                  : t('余额 ¥{balance}。', { balance: money(balance) })
              }}
            </p>
          </template>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.ca {
  font-size: 14px;
}

.ca--guest {
  box-sizing: border-box;
  max-width: 1280px;
  padding: 8px clamp(0px, 4vw - 16px, 32px) 40px;
  margin: 0 auto;
}

.ca--guest .ca-head {
  background: none;
  border-bottom: 0;
}

.ca-left {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  align-items: center;
  padding: 8px 12px;
  margin: 16px 16px 0;
  line-height: 22px;
  background: hsl(var(--primary) / 6%);
  border: 1px solid hsl(var(--primary) / 30%);
  border-radius: var(--sc-radius, 2px);
}

.ca-left + .ca-body {
  padding-top: 12px;
}

.ca-reg {
  color: hsl(var(--primary));
}

.ca-head {
  display: flex;
  gap: 12px;
  align-items: baseline;
  padding: 14px 24px;
  background: hsl(var(--card));
  border-bottom: 1px solid var(--sc-split, hsl(var(--border)));
}

.ca-head h1 {
  font-size: 16px;
  font-weight: 600;
}

.ca-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  gap: 16px;
  align-items: start;
  min-height: 200px;
  padding: 16px;
}

.ca-cols {
  display: grid;
  grid-template-columns: 1fr 110px 130px 120px 40px;
  gap: 12px;
  align-items: center;
  padding: 16px 24px;
}

.ca-th {
  padding-top: 12px;
  padding-bottom: 12px;
  font-weight: 600;
  color: var(--sc-text, inherit);
  background: var(--sc-fill, #fafafa);
  border-bottom: 1px solid var(--sc-split, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px) var(--sc-radius, 2px) 0 0;
}

.ca-line {
  border-top: 1px solid var(--sc-split, hsl(var(--border)));
}

.ca-th + .ca-line {
  border-top: 0;
}

.ca-line.off h3,
.ca-line.off b {
  color: hsl(var(--muted-foreground));
}

.ca-line h3 {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  font-size: 14px;
  font-weight: 600;
}

.ca-act {
  margin-top: 4px;
  font-size: 13px;
}

.ca-place {
  color: hsl(var(--foreground));
}

.ca-why {
  margin-top: 2px;
  color: var(--sc-warn, #d46b08);
}

/* 不能买的行整体变淡，原因和「换线路」要看得清 */
.ca-line.off .ca-why,
.ca-line.off .ca-act {
  opacity: 1;
}

.ca-route-err {
  padding: 8px 12px;
  margin: 0;
  line-height: 22px;
  color: var(--sc-text, inherit);
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius, 2px);
}

.ca-act a {
  color: hsl(var(--primary));
}

.r {
  text-align: right;
}

.ca-stepper {
  display: inline-flex;
  overflow: hidden;
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.ca-stepper button {
  width: 30px;
  height: 30px;
  cursor: pointer;
  background: var(--sc-fill, #fafafa);
  border: 0;
}

.ca-stepper button:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

.ca-stepper input {
  width: 42px;
  height: 30px;
  color: inherit;
  text-align: center;
  outline: 0;
  background: hsl(var(--card));
  border: 0;
  border-right: 1px solid var(--sc-line, hsl(var(--border)));
  border-left: 1px solid var(--sc-line, hsl(var(--border)));
}

.ca-x {
  padding: 4px 8px;
  font-size: 20px;
  line-height: 1;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
}

.ca-x:hover {
  color: var(--sc-err, #cf1322);
}

.ca-empty {
  padding: 56px 16px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.ca-empty img {
  display: block;
  width: 96px;
  height: 96px;
  margin: 0 auto 8px;
  object-fit: contain;
}

.ca-empty p:first-of-type {
  font-size: 15px;
  color: hsl(var(--foreground));
}

.ca-empty .sc-btn {
  margin-top: 14px;
}

.ca-empty-2 {
  margin-left: 8px;
}

/* 左边一列：商品清单，下面是域名设置 */
.ca-main {
  display: grid;
  gap: 16px;
  min-width: 0;
}

.ca-dom-note {
  margin-bottom: 10px;
}

.ca-dom-err {
  margin-top: 12px;
}

.ca-link {
  color: hsl(var(--primary));
}

.ca-ns {
  max-width: 420px;
}

/* 企业邮箱行里改域名的那一小条 */
.ca-mail-edit {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  margin-top: 6px;
}

.ca-mail-edit input {
  width: 240px;
  max-width: 100%;
  height: 28px;
  padding: 0 8px;
  font-size: 13px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.ca-mail-edit input:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.ca-mail-edit .fm-err {
  width: 100%;
  margin-top: 0;
}

.ca-act button + button {
  margin-left: 12px;
}

.ca-unit {
  margin-top: 2px;
}

.ca-strong {
  margin-right: 4px;
  font-weight: 600;
}

.ca-agree-2 {
  margin-top: -4px;
  color: var(--sc-warn, #d46b08);
}

.ca-sub {
  padding-top: 0;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ca-sum {
  position: sticky;
  top: 12px;
}

.ca-sum h2 {
  padding: 16px 24px 0;
  font-size: 16px;
  font-weight: 600;
}

.ca-total {
  padding: 8px 24px 24px;
}

.ca-kv {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 8px 0;
  font-size: 14px;
}

.ca-kv b {
  font-weight: 600;
}

.ca-pay {
  margin-top: 6px;
  border-top: 1px solid var(--sc-split, hsl(var(--border)));
}

.ca-pay b {
  font-size: 22px;
  color: var(--sc-err, #cf1322);
}

.ca-coupon {
  display: block;
  padding-top: 4px;
  font-size: 14px;
}

.ca-coupon span {
  display: block;
  margin-bottom: 4px;
  color: hsl(var(--muted-foreground));
}

.ca-coupon input {
  width: 100%;
  height: 32px;
  padding: 0 11px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.ca-coupon input:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.ca-hint {
  margin-top: 6px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ca-agree {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  margin: 14px 0 10px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ca-agree input {
  margin-top: 3px;
  accent-color: hsl(var(--primary));
}

.ca-submit {
  justify-content: center;
  width: 100%;
  height: 40px;
  font-size: 15px;
}

@media (width <= 980px) {
  .ca-body {
    grid-template-columns: 1fr;
  }

  .ca-sum {
    position: static;
  }

  .ca-cols {
    grid-template-columns: 1fr 110px 90px;
  }

  .ca-cols > :nth-child(2),
  .ca-th > :nth-child(5) {
    display: none;
  }

  .ca-line > :nth-child(5) {
    grid-column: 3;
  }

  /* 域名行：年限要能选，所以留着「时长」那一格，把固定的「1 个」收起来 */
  .ca-line--dom > :nth-child(2) {
    display: block;
  }

  .ca-line--dom > :nth-child(3) {
    display: none;
  }

  /* 邮箱行：年限和用户数都要能改，说明占一整行，下面一行放年限、用户数、小计和删除 */
  .ca-line--mail {
    grid-template-columns: auto auto 1fr auto;
  }

  .ca-line--mail > :nth-child(1) {
    grid-column: 1 / -1;
  }

  .ca-line--mail > :nth-child(2) {
    display: block;
  }

  .ca-line--mail > :nth-child(5) {
    grid-column: auto;
  }
}

@media (width <= 640px) {
  .ca-head {
    flex-wrap: wrap;
    gap: 2px 12px;
    padding: 12px 16px;
  }

  .ca-left {
    margin: 8px 8px 0;
  }

  .ca-body {
    gap: 12px;
    padding: 8px;
  }

  .ca-main {
    gap: 12px;
  }

  .ca-cols {
    grid-template-columns: minmax(0, 1fr) auto auto;
    gap: 8px 12px;
    padding: 12px 16px;
  }

  .ca-th {
    display: none;
  }

  /* 手机上每一行：说明占一整行，下面一行放时长 / 数量、小计和删除 */
  .ca-line > :nth-child(1) {
    grid-column: 1 / -1;
  }

  /* 时长在窄屏上原来是藏起来的：手机上单独占一行，看得到买的是多久 */
  .ca-line > :nth-child(2) {
    display: block;
    grid-column: 1 / -1;
    color: hsl(var(--muted-foreground));
  }

  .ca-line > :nth-child(3) {
    grid-column: 1;
  }

  .ca-line > :nth-child(4) {
    grid-column: 2;
  }

  .ca-line > :nth-child(5) {
    grid-column: 3;
  }

  .ca-line--dom > :nth-child(2) {
    grid-column: 1;
  }

  .ca-line--mail {
    grid-template-columns: auto auto minmax(0, 1fr) auto;
  }

  .ca-line--mail > :nth-child(2),
  .ca-line--mail > :nth-child(3),
  .ca-line--mail > :nth-child(4),
  .ca-line--mail > :nth-child(5) {
    grid-column: auto;
  }

  .ca-sum h2 {
    padding: 14px 16px 0;
  }

  .ca-total {
    padding: 6px 16px 16px;
  }

  .ca-empty .sc-btn {
    margin-right: 4px;
    margin-left: 4px;
  }
}
</style>
