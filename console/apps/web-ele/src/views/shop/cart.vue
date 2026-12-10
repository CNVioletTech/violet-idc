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
  l.unavailable ? cartLineWhy(l.unavailable_code) : '';
/**
 * 车行上的「地域 › 可用区 › 线路」：只有勾了线路的商品写（没勾的和原来一样不写）。
 * 后端 6524a75 起不能结算的车行也带 route_name / domain_name（线路停用、关了前台显示、甚至删了都给），
 * 直接用；名字确实为空时才写兜底的那句。
 */
const placeOf = (l: CartLine) => {
  if (!l.route_id) return '';
  return l.route_name ? placeText(l) : '所选线路已不在选购页上';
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
    ? (CYCLES.find((c) => c.value === l.billing_cycle)?.text ?? '')
    : l.billing_type === 3
      ? '一次性'
      : '按量';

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
  l.product_name || names.value.get(l.product_id) || `商品 #${l.product_id}`;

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
      .join('，');
  }
  return tpls
    .filter(
      (t) =>
        !hidden.has(t.code) &&
        specs[t.code] !== undefined &&
        specs[t.code] !== '',
    )
    .map((t) => {
      const v = specs[t.code];
      const label = t.options?.find(
        (o) => String(o.value) === String(v),
      )?.label;
      return label
        ? `${t.name} ${label}`
        : `${t.name} ${v}${t.unit ? ` ${t.unit}` : ''}`;
    })
    .join('，');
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
    mailDomainError.value = '域名格式不对，要写成 example.com 这样';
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
      '还没有审核通过的信息模板，域名暂时不能结算。可以先建模板，或者把域名移出购物车、先结算其他商品。',
    );
    return false;
  }
  if (!contactId.value) {
    showDomainError('请选择域名持有人');
    return false;
  }
  if (dnsMode.value === 'custom') {
    const problem = serversError(parseServers(nsText.value));
    if (problem) {
      showDomainError(problem);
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
          ? `加进来 ${n} 件，其余的商品已经不能购买`
          : '这些商品已经不能购买，没有加进来',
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
    ElMessage.warning('有商品已经不能购买，请先移出购物车');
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
      routeError.value = `${(error as ApiError).message}。下面标出了是哪一行：删掉它，或者点「换线路」重新选一条后再结算。`;
      load();
    } else if (code === CART_ZONE_GONE) {
      // 某一行记下的可用区已经不存在了（旧版本留下的车行）：重新取购物车，那一行会标出来
      routeError.value =
        '车里有一行记下的可用区已经不存在了，这次没有提交。下面标出了是哪一行：把它移出购物车，重新选购后再结算。';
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

onMounted(() => {
  load();
  loadFixedLines();
  if (!guest) getBalance().then((b) => (balance.value = b));
});
</script>

<template>
  <div class="ca" :class="{ 'ca--guest': guest }">
    <header class="ca-head">
      <h1>购物车</h1>
      <span class="sc-muted sc-small">
        车里的商品{{
          hasDomain && hasMail
            ? '、域名和企业邮箱'
            : hasDomain
              ? '和域名'
              : hasMail
                ? '和企业邮箱'
                : ''
        }}一起结算，生成一张订单
      </span>
    </header>

    <p v-if="leftover > 0" class="ca-left">
      <span>
        这台电脑上还有 {{ leftover }}
        件登录前选的商品，没有放进这个账号的购物车。
      </span>
      <button
        class="sc-link"
        :disabled="busy"
        type="button"
        @click="takeLeftover"
      >
        加进来
      </button>
      <button
        class="sc-link"
        :disabled="busy"
        type="button"
        @click="dropLeftover"
      >
        不要了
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
              <span>商品</span><span>时长</span><span>数量</span>
              <span class="r">小计</span><span></span>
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
                  <span v-if="l.unavailable" class="sc-hint sc-hint--expired"
                    >不能购买</span
                  >
                  <span
                    v-else-if="l.discount_name"
                    class="sc-hint sc-hint--auto"
                  >
                    {{ l.discount_name }}
                  </span>
                </h3>
                <div class="sc-muted sc-small">{{ specText(l) }}</div>
                <div v-if="placeOf(l)" class="sc-small ca-place">
                  线路：{{ placeOf(l) }}
                </div>
                <div v-if="l.addons?.length" class="sc-muted sc-small">
                  增值服务：{{ l.addons.map((a) => a.name).join('、') }}
                </div>
                <div v-if="whyOf(l)" class="sc-small ca-why">
                  {{ whyOf(l) }}
                </div>
                <div class="ca-act">
                  <RouterLink
                    v-if="!l.unavailable"
                    :to="`/buy/${l.product_id}?cart=${l.id}`"
                    >修改配置</RouterLink
                  >
                  <RouterLink
                    v-else-if="canSwitchRoute(l.unavailable_code)"
                    :to="`/buy/${l.product_id}?cart=${l.id}`"
                    >换线路</RouterLink
                  >
                </div>
              </div>
              <div>{{ cycleText(l) }}</div>
              <div>
                <span class="ca-stepper">
                  <button
                    :aria-label="`减少 ${nameOf(l)} 的数量`"
                    :disabled="pending.has(l.id) || l.quantity <= 1"
                    type="button"
                    @click="setQty(l, l.quantity - 1)"
                  >
                    −
                  </button>
                  <input
                    :aria-label="`${nameOf(l)} 的数量`"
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
                    :aria-label="`增加 ${nameOf(l)} 的数量`"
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
                  :aria-label="`把 ${nameOf(l)} 移出购物车`"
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
                    <span class="dm-kind">域名</span
                    >{{ d.payload.unicode_name || d.title }}
                  </span>
                  <span v-if="d.unavailable" class="sc-hint sc-hint--expired"
                    >不能购买</span
                  >
                  <span v-else-if="d.extra?.is_test" class="dm-test"
                    >测试后缀</span
                  >
                </h3>
                <div class="sc-muted sc-small">
                  <template v-if="d.unavailable">
                    {{ d.reason || '这个域名现在不能购买' }}，请移出购物车
                  </template>
                  <template v-else-if="d.payload.action === 'transfer'">
                    转入，含续费 1 年
                  </template>
                  <template v-else>
                    新注册<template v-if="d.extra?.prices"
                      >，续费 ¥{{ money(d.extra.prices.renew) }} 每年</template
                    >
                  </template>
                </div>
              </div>
              <div>
                <template v-if="d.payload.action === 'transfer'">1 年</template>
                <select
                  v-else
                  :aria-label="`${d.title} 的注册年限`"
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
                    {{ y }} 年
                  </option>
                </select>
              </div>
              <div><span class="sc-muted">1 个</span></div>
              <div class="r">
                <b>¥{{ money(d.amount) }}</b>
              </div>
              <div class="r">
                <button
                  :aria-label="`把 ${d.title} 移出购物车`"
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
                  <span><span class="dm-kind">邮箱</span>{{ m.title }}</span>
                  <span v-if="m.unavailable" class="sc-hint sc-hint--expired"
                    >不能购买</span
                  >
                  <span v-else-if="m.extra?.is_test" class="dm-test"
                    >测试版本</span
                  >
                  <span
                    v-if="!m.unavailable && m.extra?.notice?.no_refund"
                    class="sc-hint sc-hint--soon"
                    >开通后不退款</span
                  >
                </h3>
                <div class="sc-muted sc-small">
                  <template v-if="m.unavailable">
                    {{
                      m.reason || '这个邮箱现在不能购买'
                    }}，请改域名或移出购物车
                  </template>
                  <template v-else>
                    域名
                    {{
                      m.payload.unicode_domain ||
                      m.payload.domain ||
                      '还没填，买了以后再绑定'
                    }}<template v-if="m.extra?.prices"
                      >；首年 ¥{{ money(m.extra.prices.first_year) }} /
                      用户，续费 ¥{{ money(m.extra.prices.renew) }} / 用户 /
                      年</template
                    >
                  </template>
                </div>
                <div v-if="mailEditing === m.id" class="ca-mail-edit">
                  <input
                    v-model="mailDomainDraft"
                    :aria-label="`${m.title} 的域名`"
                    autocomplete="off"
                    placeholder="example.com，不填就以后再绑定"
                    spellcheck="false"
                    @keyup.enter="saveMailDomain(m)"
                  />
                  <button
                    class="sc-btn sc-btn--sm sc-btn--pri"
                    :disabled="pending.has(extKey(m))"
                    type="button"
                    @click="saveMailDomain(m)"
                  >
                    保存
                  </button>
                  <button
                    class="sc-btn sc-btn--sm"
                    type="button"
                    @click="mailEditing = 0"
                  >
                    取消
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
                    {{ m.payload.domain ? '改域名' : '填域名' }}
                  </button>
                  <button
                    v-if="m.payload.domain"
                    class="sc-link"
                    :disabled="pending.has(extKey(m))"
                    type="button"
                    @click="saveMailDomain(m, '')"
                  >
                    先不填域名
                  </button>
                </div>
              </div>
              <div>
                <select
                  :aria-label="`${m.title} 的年限`"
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
                    {{ y }} 年
                  </option>
                </select>
              </div>
              <div>
                <span class="ca-stepper">
                  <button
                    :aria-label="`减少 ${m.title} 的用户数`"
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
                    :aria-label="`${m.title} 的用户数`"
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
                    :aria-label="`增加 ${m.title} 的用户数`"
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
                <div class="sc-muted sc-small ca-unit">用户</div>
              </div>
              <div class="r">
                <b>¥{{ money(m.amount) }}</b>
              </div>
              <div class="r">
                <button
                  :aria-label="`把 ${m.title} 移出购物车`"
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
            <p>购物车是空的</p>
            <p class="sc-small">
              去选一款产品，配置好之后可以加入购物车一起结算。
            </p>
            <RouterLink class="sc-btn sc-btn--pri" to="/buy"
              >选购产品</RouterLink
            >
            <RouterLink
              v-if="lineOn('domain')"
              class="sc-btn ca-empty-2"
              to="/domain/register"
              >注册域名</RouterLink
            >
            <RouterLink
              v-if="lineOn('mail')"
              class="sc-btn ca-empty-2"
              to="/mail/buy"
              >购买企业邮箱</RouterLink
            >
          </div>
        </section>

        <!-- 域名设置：这一单的域名共用一份。访客登录后才选 -->
        <section
          v-if="hasDomain && !guest"
          ref="domainBox"
          class="sc-card ca-dom"
        >
          <h2 class="dm-h2">域名设置 <small>这一单的域名共用一份</small></h2>
          <div v-loading="contactsLoading" class="dm-pad">
            <div class="dm-label">域名持有人（信息模板）</div>
            <div
              v-if="!contactsLoading && usable.length === 0"
              class="dm-note dm-note--warn ca-dom-note"
            >
              还没有审核通过的信息模板，域名暂时不能结算，会留在购物车里。
              <RouterLink
                :to="
                  contacts.length > 0
                    ? '/domain/contacts'
                    : '/domain/contacts/new'
                "
              >
                {{ contacts.length > 0 ? '去看审核进度' : '去建信息模板' }}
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
                  <span class="sc-muted sc-small">
                    {{ CONTACT_TYPE[r.c.type] ?? r.c.type }}，{{
                      r.block || '实名已通过'
                    }}<template v-if="r.c.domain_count > 0"
                      >，已用于 {{ r.c.domain_count }} 个域名</template
                    >
                  </span>
                </span>
              </label>
            </div>
            <RouterLink class="sc-small ca-link" to="/domain/contacts/new">
              新建信息模板
            </RouterLink>

            <div class="dm-label">DNS 服务器</div>
            <div class="dm-radios">
              <label class="dm-radio" :class="{ on: dnsMode === 'default' }">
                <input
                  v-model="dnsMode"
                  name="ca-dns"
                  type="radio"
                  value="default"
                />
                <span>
                  <b>注册商默认 DNS</b><br />
                  <span class="sc-muted sc-small"
                    >注册后可在域名详情里修改</span
                  >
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
                  <b>自定义</b><br />
                  <span class="sc-muted sc-small"
                    >填 2 到 8 个 DNS 服务器地址</span
                  >
                </span>
              </label>
            </div>
            <textarea
              v-if="dnsMode === 'custom'"
              v-model="nsText"
              aria-label="DNS 服务器"
              class="dm-area ca-ns"
              placeholder="一行一个，如&#10;ns1.example.com&#10;ns2.example.com"
              rows="3"
              spellcheck="false"
            ></textarea>

            <label class="dm-check">
              <input v-model="autoRenew" type="checkbox" />
              到期前自动续费 1 年，从余额扣款
            </label>
            <p v-if="domainError" class="dm-note dm-note--bad ca-dom-err">
              {{ domainError }}
            </p>
          </div>
        </section>

        <!-- 企业邮箱设置：这一单的邮箱共用一份。「开通后不退款」在这里说清楚 -->
        <section v-if="hasMail" ref="mailBox" class="sc-card ca-dom">
          <h2 class="dm-h2">
            企业邮箱设置 <small>这一单的邮箱共用一份</small>
          </h2>
          <div class="dm-pad">
            <p v-if="mailNotice" class="dm-note dm-note--warn ca-dom-note">
              <b class="ca-strong">开通后不退款。</b>{{ mailNotice }}
            </p>
            <p class="sc-muted sc-small">
              填了域名的邮箱付款后马上开通；没填域名的付款后是「待绑定域名」，到邮箱列表里绑定域名后才开通，到期时间从开通那天算。
            </p>
            <label v-if="!guest" class="dm-check">
              <input v-model="mailAutoRenew" type="checkbox" />
              到期前自动续费 1 年，从余额扣款
            </label>
            <p v-if="mailError" class="dm-note dm-note--bad ca-dom-err">
              {{ mailError }}
            </p>
          </div>
        </section>
      </div>

      <aside class="sc-card ca-sum">
        <h2>结算</h2>
        <div class="ca-total">
          <div class="ca-kv">
            <span>商品合计</span><b>¥{{ money(total) }}</b>
          </div>
          <div
            v-if="hasDomain && (lines.length > 0 || hasMail)"
            class="ca-kv ca-sub"
          >
            <span>其中域名 {{ domains.length }} 个</span
            ><span>¥{{ money(domainTotal) }}</span>
          </div>
          <div
            v-if="hasMail && (lines.length > 0 || hasDomain)"
            class="ca-kv ca-sub"
          >
            <span>其中企业邮箱 {{ mails.length }} 个</span
            ><span>¥{{ money(mailTotal) }}</span>
          </div>
          <template v-if="guest">
            <p class="ca-hint">
              现在是访客价。登录后按{{
                editionHas('membership') ? '你的会员等级' : '你的账号'
              }}重新计价，有优惠券也在登录后填。
            </p>
            <p v-if="hasDomain" class="ca-hint">
              域名的持有人和 DNS 在登录后结算时选。
            </p>
            <button
              class="sc-btn sc-btn--pri ca-submit"
              :disabled="empty"
              type="button"
              @click="submit"
            >
              登录后结算
            </button>
            <p class="ca-hint">
              还没有账号？<RouterLink
                class="ca-reg"
                :to="loginLocation('/cart', true)"
                >注册一个</RouterLink
              >，车里的商品会保留。
            </p>
          </template>
          <template v-else>
            <label class="ca-coupon">
              <span>优惠券码</span>
              <input
                v-model="coupon"
                autocomplete="off"
                placeholder="有券码就填，没有留空"
              />
            </label>
            <p class="ca-hint">
              券的抵扣在提交订单时计算，应付金额以下一步为准。<template
                v-if="hasDomain"
                >优惠券一般不抵扣域名，除非券上写明适用于域名。</template
              ><template v-if="hasMail"
                >企业邮箱也一样，券上写明适用于企业邮箱才抵扣。</template
              >
            </p>
            <div class="ca-kv ca-pay">
              <span>应付（未用券）</span><b>¥{{ money(total) }}</b>
            </div>
            <label class="ca-agree">
              <input v-model="agree" type="checkbox" />
              <span>
                我已阅读并同意《服务协议》<template v-if="hasDomain"
                  >；域名注册成功后不可退款</template
                >
              </span>
            </label>
            <label v-if="hasMail" class="ca-agree ca-agree-2">
              <input v-model="agreeMail" type="checkbox" />
              <span>我已了解：企业邮箱开通后不退款</span>
            </label>
            <button
              class="sc-btn sc-btn--pri ca-submit"
              :disabled="busy || empty || !agree || (hasMail && !agreeMail)"
              type="button"
              @click="submit"
            >
              提交订单
            </button>
            <p class="ca-hint">
              余额 ¥{{ money(balance)
              }}<template v-if="balance < Number(total)"
                >，不够的部分下一步可以在线支付</template
              >。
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
  padding: 10px 14px;
  margin: 16px 16px 0;
  font-size: 13px;
  background: hsl(var(--primary) / 7%);
  border-radius: 6px;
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
  padding: 14px 16px;
  background: hsl(var(--card));
  border-bottom: 1px solid hsl(var(--border));
}

.ca-head h1 {
  font-size: 18px;
  font-weight: 600;
}

.ca-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  gap: 12px;
  align-items: start;
  min-height: 200px;
  padding: 16px;
}

.ca-cols {
  display: grid;
  grid-template-columns: 1fr 110px 130px 120px 40px;
  gap: 12px;
  align-items: center;
  padding: 14px 16px;
}

.ca-th {
  padding-top: 8px;
  padding-bottom: 8px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  background: hsl(var(--muted) / 45%);
  border-bottom: 1px solid hsl(var(--border));
  border-radius: 8px 8px 0 0;
}

.ca-line {
  border-top: 1px solid hsl(var(--border) / 60%);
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
  font-size: 12px;
}

.ca-place {
  color: hsl(var(--foreground));
}

.ca-why {
  margin-top: 2px;
  color: #b4540a;
}

/* 不能买的行整体变淡，原因和「换线路」要看得清 */
.ca-line.off .ca-why,
.ca-line.off .ca-act {
  opacity: 1;
}

.ca-route-err {
  padding: 10px 14px;
  margin: 0 0 12px;
  font-size: 13px;
  color: #b4540a;
  background: #fdf0e1;
  border-radius: 6px;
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
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ca-stepper button {
  width: 30px;
  height: 30px;
  cursor: pointer;
  background: hsl(var(--muted) / 45%);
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
  border-right: 1px solid hsl(var(--border));
  border-left: 1px solid hsl(var(--border));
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
  color: #c62f2f;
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
  gap: 12px;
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
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ca-mail-edit input:focus {
  border-color: hsl(var(--primary));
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
  color: #b4540a;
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
  padding: 14px 16px 0;
  font-size: 14px;
  font-weight: 600;
}

.ca-total {
  padding: 6px 16px 16px;
}

.ca-kv {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 8px 0;
  font-size: 13px;
}

.ca-kv b {
  font-weight: 600;
}

.ca-pay {
  margin-top: 6px;
  border-top: 1px solid hsl(var(--border));
}

.ca-pay b {
  font-size: 22px;
  color: #c62f2f;
}

.ca-coupon {
  display: block;
  padding-top: 4px;
  font-size: 13px;
}

.ca-coupon span {
  display: block;
  margin-bottom: 4px;
  color: hsl(var(--muted-foreground));
}

.ca-coupon input {
  width: 100%;
  height: 32px;
  padding: 0 10px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ca-coupon input:focus {
  border-color: hsl(var(--primary));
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
</style>
