<script lang="ts" setup>
import type { OrderInstance, OrderRow } from '#/api/billing';
import type { SmartMe } from '#/api/core/user';
import type { Instance } from '#/api/instance';
import type { SpecTemplate } from '#/api/shop';

import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import { findOrderByNo, listOrderInstances } from '#/api/billing';
import { getDomainOrder } from '#/api/domain';
import { getMailOrder } from '#/api/mail';
import { requestClient } from '#/api/request';
import { getProduct, listPayMethods, money } from '#/api/shop';
import { t } from '#/console/i18n';
import {
  groupIconUrl,
  iconUrl,
  instancePath,
  isMachineKind,
  lineByKey,
  loadLines,
} from '#/console/lines';
import { paidViaTitle } from '#/console/pay-pending';
import { isOsSpec, osFamily } from '#/utils/os-family';
import OsIcon from '#/views/instance/parts/os-icon.vue';
import {
  CYCLE,
  fmtDate,
  specDetail,
  specSummary,
  STATE_TEXT,
  viewState,
} from '#/views/instance/parts/shared';

/**
 * 开通结果页（/pay/<订单号>/result）：付款成功以后看开通进度。照 2026-12-01 定下的开通结果页原型做。
 *
 * 独立的地址：按订单号取订单和它开出的实例，刷新不丢；在线支付付完也回跳到这里。
 * 上面是结果横幅和三步进度（已付款 → 开通中 → 已开通），每 3 秒刷新一次实例状态，
 * 3 分钟还没开好就不再自动刷新，换成「开通比平常慢」的提示。
 * 下面每台实例一张卡片（商品、配置、状态、开好后的 IP），按钮直接进这台实例；右边是「接下来」。
 * 域名、企业邮箱的部分沿用收银台原来的文案。
 */
const route = useRoute();
const router = useRouter();
const orderNo = computed(() => String(route.params.orderNo ?? ''));

const POLL_MS = 3000;
/** 3 分钟：超过就不再自动刷新 */
const POLL_MAX = 60;
/** 订单还没收到付款结果（在线支付刚跳回来，回调还没到）时最多等多久：1 分钟 */
const PAY_WAIT_MAX = 20;

const loading = ref(true);
const order = ref<null | OrderRow>(null);
const instances = ref<OrderInstance[]>([]);
const templates = ref<Map<number, SpecTemplate[]>>(new Map());
const payTitle = ref('');
const me = ref<SmartMe>({});
const helpPath = ref('');
/** 订单里的域名、企业邮箱 */
const domainCount = ref(0);
const mail = ref({ changes: 0, creates: 0, noDomain: 0 });
/** 已经刷新了几次；超过 POLL_MAX 算「开通较慢」 */
const polls = ref(0);
let timer: ReturnType<typeof setTimeout> | undefined;

/* ---------- 订单状态 ---------- */
/** 订单状态见 api/billing.ts 的 ORDER_STATUS：0 待支付 1 已支付 2 已取消 3 已退款 4 已关闭 */
const paid = computed(
  () => !!order.value && (order.value.status === 1 || !!order.value.paid_at),
);
const closed = computed(() => [2, 3, 4].includes(order.value?.status ?? -1));
const fulfillment = computed(() => order.value?.fulfillment ?? '');
const failed = computed(() => fulfillment.value === 'failed');
const suspended = computed(() => fulfillment.value === 'suspended');

const mailCount = computed(() => mail.value.creates + mail.value.changes);
const hasExt = computed(() => domainCount.value > 0 || mailCount.value > 0);

const pending = computed(() => instances.value.filter((i) => i.status === 0));
const ready = computed(() => instances.value.filter((i) => i.status !== 0));
/** 还在等：实例还没建出来，或者有实例还在开通中 */
const waiting = computed(() => {
  if (!paid.value || failed.value || suspended.value) return false;
  if (pending.value.length > 0) return true;
  // 还一台实例都没有：订单说还在开通（或者没说）而且不是只有域名、邮箱的订单，就再等等
  return (
    instances.value.length === 0 &&
    !hasExt.value &&
    (fulfillment.value === 'processing' || fulfillment.value === '')
  );
});
const slow = computed(() => waiting.value && polls.value >= POLL_MAX);

/** 横幅：哪种状态（决定配图、底色、标题） */
type Phase = 'closed' | 'done' | 'failed' | 'paying' | 'slow' | 'working';
const phase = computed<Phase>(() => {
  if (!order.value) return 'working';
  if (closed.value) return 'closed';
  if (!paid.value) return 'paying';
  if (failed.value || suspended.value) return 'failed';
  if (slow.value) return 'slow';
  if (waiting.value) return 'working';
  return 'done';
});

/** 订单里只有域名、企业邮箱（没有实例）时横幅上的标题 */
function extTitle() {
  if (domainCount.value > 0 && mailCount.value > 0)
    return t('付款成功，域名和企业邮箱正在处理');
  if (domainCount.value > 0) return t('付款成功，域名正在提交注册商');
  return mail.value.creates > 0 && mail.value.noDomain === mail.value.creates
    ? t('付款成功，邮箱等你绑定域名')
    : t('付款成功，企业邮箱正在处理');
}

const title = computed(() => {
  switch (phase.value) {
    case 'closed': {
      return order.value?.status === 3
        ? t('这张订单已退款')
        : t('这张订单已关闭');
    }
    case 'failed': {
      return suspended.value
        ? t('付款成功，需要工作人员处理')
        : t('没有开通成功');
    }
    case 'paying': {
      return t('正在确认付款结果');
    }
    case 'slow': {
      return t('付款成功，开通比平常慢一些');
    }
    case 'working': {
      if (ready.value.length > 0 && pending.value.length > 0)
        return t('付款成功，已开好 {ready} 台，还有 {pending} 台在开通', {
          pending: pending.value.length,
          ready: ready.value.length,
        });
      if (hasExt.value && instances.value.length === 0) return extTitle();
      return t('付款成功，正在为你开通');
    }
    default: {
      if (instances.value.length === 0 && hasExt.value) return extTitle();
      return instances.value.length > 0
        ? t('开通完成，可以开始用了')
        : t('付款成功');
    }
  }
});

const heroImg = computed(() => {
  switch (phase.value) {
    case 'closed':
    case 'failed': {
      return iconUrl('icons-feature-4');
    }
    case 'paying':
    case 'slow': {
      return iconUrl('icons-promo-6');
    }
    default: {
      return iconUrl('icons-feature-1');
    }
  }
});

/** 实例都在哪条业务线：只有一条时提示里写「在 云服务器 › 实例 里能看到」 */
const onlyLine = computed(() => {
  const keys = new Set(
    instances.value.map((i) => lineByKey(i.product_line)?.key ?? ''),
  );
  if (keys.size !== 1) return undefined;
  return lineByKey([...keys][0]);
});
const listLink = computed(() =>
  onlyLine.value ? `/${onlyLine.value.key}/instances` : '/instances',
);
const listText = computed(() =>
  onlyLine.value
    ? `「${t(onlyLine.value.title)} › ${t(onlyLine.value.items.find((i) => i.page === 'instances')?.title ?? '实例')}」`
    : t('实例列表'),
);

/* ---------- 三步进度 ---------- */
const steps = computed(() => {
  const p = phase.value;
  const n = instances.value.length;
  const middle =
    p === 'slow'
      ? t('开通中（已等 3 分钟）')
      : p === 'working' && n > 1 && ready.value.length > 0
        ? t('开通中 {ready} / {n}', { n, ready: ready.value.length })
        : hasExt.value && n === 0
          ? t('处理中')
          : t('开通中');
  return [
    {
      state: p === 'paying' ? 'now' : 'done',
      text: p === 'paying' ? t('确认付款') : t('已付款'),
    },
    {
      state:
        p === 'done'
          ? 'done'
          : p === 'slow'
            ? 'late'
            : p === 'failed'
              ? 'bad'
              : p === 'paying'
                ? ''
                : 'now',
      text:
        p === 'failed'
          ? suspended.value
            ? t('待人工处理')
            : t('开通失败')
          : middle,
    },
    {
      state: p === 'done' ? 'done' : '',
      text: hasExt.value && n === 0 ? t('完成') : t('已开通'),
    },
  ];
});

/* ---------- 实例卡片 ---------- */
const CYCLE_TEXT = CYCLE;

/** 规格快照里的一个值翻成给人看的：下拉的取选项名（系统去掉重复的族名），数值带单位；翻不出返回空串 */
function chipValue(tpl: SpecTemplate, raw: unknown): string {
  if (tpl.options?.length) {
    const label = tpl.options.find(
      (o) => String(o.value) === String(raw),
    )?.label;
    if (!label) return '';
    return isOsSpec(tpl) ? osFamily(label).version : label;
  }
  if (typeof raw === 'number' || /^\d+(?:\.\d+)?$/.test(String(raw)))
    return `${String(raw)}${tpl.unit ? ` ${tpl.unit}` : ''}`;
  return '';
}

/** 一台的配置：按商品的规格模板把快照翻成「CPU 2 核」；翻不出的退回常见键名 */
function chipsOf(it: OrderInstance) {
  const specs = it.specs ?? {};
  const tpls = templates.value.get(it.product_id ?? 0) ?? [];
  const out: Array<{ k: string; v: string }> = [];
  for (const tpl of tpls) {
    const raw = specs[tpl.code];
    if (raw === undefined || raw === null || raw === '') continue;
    const v = chipValue(tpl, raw);
    if (v) out.push({ k: tpl.name, v });
  }
  if (out.length === 0) {
    const sum = specSummary(specs);
    const more = specDetail(specs);
    if (sum) out.push({ k: t('配置'), v: sum });
    if (more) out.push({ k: t('磁盘 / 带宽'), v: more });
  }
  if (it.route_name) {
    // 勾了线路的商品（第三步一期）：地域、可用区、线路排在最前面，不被规格挤掉
    const place = [
      ...(it.region_name ? [{ k: t('地域'), v: it.region_name }] : []),
      ...(it.domain_name && it.domain_name !== it.region_name
        ? [{ k: t('可用区'), v: it.domain_name }]
        : []),
      { k: t('线路'), v: it.route_name },
    ];
    return [...place, ...out].slice(0, 8);
  }
  if (it.domain_name) out.push({ k: t('地域'), v: it.domain_name });
  return out.slice(0, 8);
}

function metaOf(it: OrderInstance) {
  const parts: string[] = [];
  const line = lineByKey(it.product_line);
  if (line) parts.push(t(line.title));
  if (it.billing_cycle && CYCLE_TEXT[it.billing_cycle])
    parts.push(t(CYCLE_TEXT[it.billing_cycle]!));
  if (it.status !== 0 && it.expire_at)
    parts.push(t('到期 {date}', { date: fmtDate(it.expire_at) }));
  return parts.join(' · ');
}

/** 实例的状态标签：开好以后电源态不在这里查，正常就写运行中 */
const stateOf = (it: OrderInstance) =>
  viewState({ status: it.status } as Instance);
/** 有主机（有 IP、登录信息）的：云主机、物理机、裸金属；不知道业务线时看有没有 IP */
const machine = (it: OrderInstance) => {
  const line = lineByKey(it.product_line);
  return line ? isMachineKind(line.kind) : !!it.main_ip;
};
/** 没有系统名时卡片左边放业务线的图标 */
function lineIconOf(it: OrderInstance) {
  const line = lineByKey(it.product_line);
  return line ? groupIconUrl(line) : iconUrl('icons-product-1');
}
const openPath = (it: OrderInstance) => instancePath(it.id, it.product_line);
const loginPath = (it: OrderInstance) => `${openPath(it)}?login=1`;

function copy(text: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success(t('已复制 {text}', { text })))
    .catch(() => ElMessage.warning(t('复制失败，请手动选择复制')));
}

/* ---------- 取数 ---------- */
async function loadTemplates(list: OrderInstance[]) {
  const ids = [
    ...new Set(list.map((i) => i.product_id ?? 0).filter((x) => x > 0)),
  ].filter((id) => !templates.value.has(id));
  if (ids.length === 0) return;
  const got = await Promise.all(
    ids.map((id) =>
      getProduct(id)
        .then((p) => [id, p.spec_templates ?? []] as const)
        .catch(() => [id, []] as const),
    ),
  );
  const next = new Map(templates.value);
  for (const [id, t] of got) next.set(id, t as SpecTemplate[]);
  templates.value = next;
}

async function refresh() {
  const o = await findOrderByNo(orderNo.value);
  order.value = o;
  if (!o || !paid.value) return;
  const list = await listOrderInstances(o).catch(() => instances.value);
  instances.value = list;
  loadTemplates(list);
}

function schedule() {
  clearTimeout(timer);
  const keepWaiting = paid.value
    ? waiting.value && polls.value < POLL_MAX
    : !closed.value && !!order.value && polls.value < PAY_WAIT_MAX;
  if (!keepWaiting) return;
  timer = setTimeout(async () => {
    polls.value += 1;
    try {
      await refresh();
    } catch {
      /* 下一轮再看 */
    }
    schedule();
  }, POLL_MS);
}

/** 「再查一次」：慢了以后客户自己点，再给 3 分钟 */
function again() {
  polls.value = 0;
  refresh()
    .catch(() => {})
    .finally(schedule);
}

async function loadExtras(o: OrderRow) {
  const [d, m] = await Promise.all([getDomainOrder(o.id), getMailOrder(o.id)]);
  domainCount.value = d?.items.length ?? 0;
  const creates = (m?.items ?? []).filter((i) => i.action === 'create');
  mail.value = {
    changes: (m?.items.length ?? 0) - creates.length,
    creates: creates.length,
    noDomain: creates.filter((i) => !i.domain).length,
  };
}

async function load() {
  clearTimeout(timer);
  loading.value = true;
  polls.value = 0;
  instances.value = [];
  try {
    await Promise.all([loadLines(), refresh()]);
  } catch {
    order.value = null;
  }
  loading.value = false;
  if (order.value) loadExtras(order.value).catch(() => {});
  schedule();
}

/**
 * 支付方式的名字：地址里带了 ?via=（收银台跳过来时带上的）。付清时收银台带的是付款接口回包的 pay_method
 * （真正付清这单的方式，可能是组合支付「balance+渠道」、0 元订单 free），写法见 console/pay-pending.ts 的 paidViaTitle
 */
async function loadPayTitle() {
  const via = String(route.query.via ?? '');
  if (!via) return;
  const onlyBalance = via.split('+').every((p) => p.trim() === 'balance');
  try {
    const list = onlyBalance ? [] : await listPayMethods();
    payTitle.value = paidViaTitle(via, list, t('余额支付'));
  } catch {
    /* 不写支付方式 */
  }
}

/** 帮助文档这一页在不在（旧控制台搬来的那一页，可能被功能开关关掉） */
function findHelp() {
  const hit = router.resolve('/support/kb');
  helpPath.value =
    hit.matched.length > 0 && hit.name !== 'FallbackNotFound'
      ? '/support/kb'
      : '';
}

/** 订单付清了但还没开出实例时，横幅下面那一行的说明 */
const tip = computed(() => {
  switch (phase.value) {
    case 'closed': {
      return t('这张订单不会再开通。有疑问可以提交工单。');
    }
    case 'failed': {
      return suspended.value
        ? t('上游暂时开不出来，已经交给工作人员处理，我们会尽快联系你。')
        : t('没开通成功的部分款项会自动退回余额，可以在收支明细里查看。');
    }
    case 'paying': {
      return polls.value >= PAY_WAIT_MAX
        ? t(
            '还没收到支付渠道的付款结果。如果已经付过，稍等几分钟再刷新；没付的话可以回收银台继续付款。',
          )
        : t('支付渠道正在通知付款结果，一般几秒钟就好，这个页面会自己刷新。');
    }
    case 'slow': {
      return t(
        '不用一直等在这里：开好以后会发站内信通知你，在{list}里也能看到。超过 30 分钟还没开好，可以提交工单。',
        { list: listText.value },
      );
    }
    case 'working': {
      if (hasExt.value && instances.value.length === 0) return '';
      return t(
        '一般 1–3 分钟开好。这个页面会自己刷新，也可以先离开，开好以后在{list}里能看到。',
        { list: listText.value },
      );
    }
    default: {
      return instances.value.some((i) => machine(i))
        ? t(
            '登录用户名和密码在「查看登录信息」里；也可以直接进实例，用网页远程登录。',
          )
        : '';
    }
  }
});

onMounted(() => {
  load();
  loadPayTitle();
  findHelp();
  requestClient
    .get<SmartMe>('/v1/user/me', { silent: true } as any)
    .then((d) => (me.value = d ?? {}))
    .catch(() => {});
});
onBeforeUnmount(() => clearTimeout(timer));
watch(orderNo, (v, old) => {
  if (v && v !== old) load();
});
</script>

<template>
  <div v-loading="loading" class="rs">
    <template v-if="!loading && !order">
      <section class="sc-card rs-missing">
        <img :src="iconUrl('icons-promo-2')" alt="" />
        <h1>{{ t('没有找到这张订单') }}</h1>
        <p class="sc-muted">
          {{ t('订单号') }} <span class="sc-mono">{{ orderNo }}</span>
          {{ t('不在你的订单里，可能地址不完整。') }}
        </p>
        <div class="rs-acts">
          <RouterLink class="sc-btn sc-btn--pri" to="/billing/orders">
            {{ t('查看我的订单') }}
          </RouterLink>
        </div>
      </section>
    </template>

    <template v-else-if="order">
      <section class="rs-hero" :class="`is-${phase}`">
        <img :src="heroImg" alt="" />
        <div>
          <h1>{{ title }}</h1>
          <div class="rs-meta">
            <span
              >{{ paid ? t('已付') : t('应付') }}
              <b
                >¥{{
                  money(
                    Number(order.paid_amount) > 0
                      ? order.paid_amount
                      : order.payable_amount,
                  )
                }}</b
              ></span
            >
            <span v-if="payTitle">{{ payTitle }}</span>
            <span
              >{{ t('订单号') }}
              <span class="sc-mono">{{ order.order_no }}</span></span
            >
            <span v-if="order.paid_at || order.created_at">{{
              fmtDate(order.paid_at || order.created_at, true)
            }}</span>
          </div>
          <ol v-if="phase !== 'closed'" class="rs-steps">
            <template v-for="(s, i) in steps" :key="i">
              <li
                v-if="i > 0"
                aria-hidden="true"
                class="rs-bar"
                :class="{ done: steps[i - 1]!.state === 'done' }"
              ></li>
              <li class="rs-step" :class="s.state && `is-${s.state}`">
                <i class="rs-dot">{{
                  s.state === 'done'
                    ? '✓'
                    : s.state === 'bad'
                      ? '!'
                      : s.state
                        ? ''
                        : i + 1
                }}</i>
                <span>{{ s.text }}</span>
              </li>
            </template>
          </ol>
          <p
            v-if="tip"
            class="rs-tip"
            :class="{
              'is-warn': phase === 'slow',
              'is-bad': phase === 'failed',
            }"
          >
            {{ tip }}
          </p>
          <div v-if="phase === 'slow'" class="rs-acts">
            <RouterLink class="sc-btn sc-btn--pri" :to="listLink">{{
              t('去实例列表')
            }}</RouterLink>
            <RouterLink class="sc-btn" to="/support/tickets">{{
              t('提交工单')
            }}</RouterLink>
            <button class="sc-btn" type="button" @click="again">
              {{ t('再查一次') }}
            </button>
          </div>
          <div v-else-if="phase === 'failed'" class="rs-acts">
            <RouterLink class="sc-btn sc-btn--pri" to="/support/tickets">{{
              t('提交工单')
            }}</RouterLink>
            <RouterLink class="sc-btn" :to="`/billing/orders?id=${order.id}`">{{
              t('查看订单')
            }}</RouterLink>
          </div>
          <div
            v-else-if="phase === 'paying' && polls >= PAY_WAIT_MAX"
            class="rs-acts"
          >
            <RouterLink
              class="sc-btn sc-btn--pri"
              :to="`/pay/${order.order_no}`"
              >{{ t('回收银台') }}</RouterLink
            >
            <button class="sc-btn" type="button" @click="again">
              {{ t('再查一次') }}
            </button>
          </div>
          <div v-else-if="phase === 'closed'" class="rs-acts">
            <RouterLink
              class="sc-btn sc-btn--pri"
              :to="`/billing/orders?id=${order.id}`"
              >{{ t('查看订单') }}</RouterLink
            >
          </div>
        </div>
      </section>

      <div v-if="paid && !closed" class="rs-grid">
        <div class="rs-main">
          <section v-if="instances.length > 0" class="sc-card">
            <header class="rs-head">
              <h2>{{ t('这次开通的实例') }}</h2>
              <span class="sc-muted sc-small">{{
                t('{n} 台', { n: instances.length })
              }}</span>
            </header>
            <div class="rs-list">
              <article
                v-for="it in instances"
                :key="it.id"
                class="rs-inst"
                :class="{ 'is-ready': it.status === 1 }"
              >
                <span class="rs-os">
                  <OsIcon
                    v-if="it.os_name"
                    bare
                    :name="it.os_name"
                    :size="40"
                  />
                  <img v-else alt="" :src="lineIconOf(it)" />
                </span>
                <h3>{{ it.product_name || it.name || `#${it.id}` }}</h3>
                <span class="rs-st">
                  <span class="sc-tag" :class="`sc-tag--${stateOf(it)}`">{{
                    t(STATE_TEXT[stateOf(it)])
                  }}</span>
                </span>
                <div class="rs-im">{{ metaOf(it) }}</div>
                <div v-if="chipsOf(it).length > 0" class="rs-chips">
                  <span v-for="c in chipsOf(it)" :key="c.k" class="rs-chip"
                    ><b>{{ c.k }}</b
                    >{{ c.v }}</span
                  >
                </div>
                <footer class="rs-foot">
                  <div class="rs-ip">
                    <template v-if="machine(it)">
                      <span class="sc-muted">{{ t('IP 地址') }}</span>
                      <template v-if="it.main_ip">
                        <span class="sc-mono rs-ipv">{{ it.main_ip }}</span>
                        <button
                          class="sc-link sc-small"
                          type="button"
                          @click="copy(it.main_ip!)"
                        >
                          {{ t('复制') }}
                        </button>
                      </template>
                      <template v-else-if="it.status === 0">
                        <i class="rs-prog" aria-hidden="true"><i></i></i>
                        <span class="sc-muted sc-small">{{
                          t('开好后显示')
                        }}</span>
                      </template>
                      <span v-else class="sc-muted">{{ t('未分配') }}</span>
                    </template>
                    <span
                      v-else-if="it.status === 0"
                      class="sc-muted sc-small"
                      >{{ t('正在开通，开好后在实例里能看到详情') }}</span
                    >
                  </div>
                  <div class="rs-btns">
                    <RouterLink
                      v-if="machine(it)"
                      class="sc-btn sc-btn--sm"
                      :class="{ 'is-off': it.status !== 1 }"
                      :aria-disabled="it.status !== 1"
                      :tabindex="it.status !== 1 ? -1 : undefined"
                      :to="loginPath(it)"
                      >{{ t('查看登录信息') }}</RouterLink
                    >
                    <RouterLink
                      class="sc-btn sc-btn--sm sc-btn--pri"
                      :to="openPath(it)"
                      >{{ t('进入实例') }}</RouterLink
                    >
                  </div>
                </footer>
              </article>
            </div>
          </section>

          <section v-else-if="waiting" class="sc-card rs-empty">
            <i class="rs-prog" aria-hidden="true"><i></i></i>
            <p>{{ t('正在建实例，马上就好……') }}</p>
          </section>

          <section v-if="hasExt" class="sc-card">
            <header class="rs-head">
              <h2>{{ t('这张订单里的服务') }}</h2>
            </header>
            <div class="rs-ext">
              <div v-if="domainCount > 0" class="rs-box">
                <img :src="iconUrl('icons-product-3')" alt="" />
                <h3>{{ t('域名 · {n} 个', { n: domainCount }) }}</h3>
                <p>
                  {{
                    t(
                      '各自提交注册商，一般几分钟内出结果。个别没成功的只退那一个，退回余额。',
                    )
                  }}
                </p>
                <div class="rs-acts">
                  <RouterLink
                    class="sc-btn sc-btn--sm sc-btn--pri"
                    to="/domain/tasks"
                    >{{ t('看处理进度') }}</RouterLink
                  >
                  <RouterLink class="sc-btn sc-btn--sm" to="/domain/list">{{
                    t('我的域名')
                  }}</RouterLink>
                </div>
              </div>
              <div v-if="mailCount > 0" class="rs-box">
                <img :src="iconUrl('icons-product-mail')" alt="" />
                <h3>{{ t('企业邮箱 · {n} 个', { n: mailCount }) }}</h3>
                <p v-if="mail.creates > mail.noDomain">
                  {{
                    t(
                      '{n} 个企业邮箱正在向服务商开通，一般几分钟内完成。没开通成功的自动退回余额。',
                      { n: mail.creates - mail.noDomain },
                    )
                  }}
                </p>
                <p v-if="mail.noDomain > 0">
                  {{
                    t(
                      '{n} 个企业邮箱还没填域名：到邮箱列表里绑定域名后才开通，到期时间从开通那天算。',
                      { n: mail.noDomain },
                    )
                  }}
                </p>
                <p v-if="mail.changes > 0">
                  {{
                    t(
                      '企业邮箱的续费、加用户或升级正在提交服务商，没成功的自动退回余额。',
                    )
                  }}
                </p>
                <div class="rs-acts">
                  <RouterLink
                    v-if="mail.noDomain > 0"
                    class="sc-btn sc-btn--sm sc-btn--pri"
                    :to="{
                      path: '/mail/list',
                      query: { status: 'pending_domain' },
                    }"
                    >{{ t('去绑定域名') }}</RouterLink
                  >
                  <RouterLink
                    class="sc-btn sc-btn--sm"
                    :class="{ 'sc-btn--pri': mail.noDomain === 0 }"
                    to="/mail/tasks"
                    >{{ t('看处理进度') }}</RouterLink
                  >
                  <RouterLink class="sc-btn sc-btn--sm" to="/mail/list">{{
                    t('我的邮箱')
                  }}</RouterLink>
                </div>
              </div>
            </div>
          </section>
        </div>

        <aside class="sc-card rs-next">
          <header class="rs-head">
            <h2>{{ t('接下来') }}</h2>
          </header>
          <RouterLink
            v-if="instances.length > 0"
            class="rs-row"
            to="/billing/renewals"
          >
            <img :src="iconUrl('icons-promo-6')" alt="" />
            <div>
              <b>{{ t('开启自动续费') }}</b>
              <span class="sc-muted sc-small">{{
                t('到期前自动从余额扣款，不怕忘了续费')
              }}</span>
            </div>
            <span class="rs-go">{{ t('去开启') }}</span>
          </RouterLink>
          <RouterLink v-if="!me.phone" class="rs-row" to="/account/security">
            <img :src="iconUrl('icons-feature-6')" alt="" />
            <div>
              <b>{{ t('绑定手机号') }}</b>
              <span class="sc-muted sc-small">{{
                t('到期前用短信提醒你')
              }}</span>
            </div>
            <span class="rs-go">{{ t('去绑定') }}</span>
          </RouterLink>
          <RouterLink v-if="helpPath" class="rs-row" :to="helpPath">
            <img :src="iconUrl('icons-feature-4')" alt="" />
            <div>
              <b>{{ t('帮助文档') }}</b>
              <span class="sc-muted sc-small">{{
                instances.length > 0
                  ? t('怎么远程登录、重装系统、开防火墙')
                  : t('常见问题和使用说明')
              }}</span>
            </div>
            <span class="rs-go">{{ t('查看') }}</span>
          </RouterLink>
          <div class="rs-nfoot">
            <RouterLink class="sc-btn" to="/buy">{{
              t('继续选购')
            }}</RouterLink>
            <RouterLink class="sc-btn" :to="`/billing/orders?id=${order.id}`">{{
              t('查看订单')
            }}</RouterLink>
          </div>
        </aside>
      </div>
    </template>
  </div>
</template>

<style scoped>
.rs {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-height: 320px;
  padding: 16px;
}

/* ---------- 横幅 ---------- */
.rs-hero {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 28px;
  align-items: center;
  padding: 24px 32px;

  /* 2026-12 换样子：白卡片，不铺渐变底；是哪种结果看标题的颜色、进度和下面的提示条 */
  background: hsl(var(--card));
  border-radius: var(--sc-radius);
}

.rs-hero.is-done h1 {
  color: var(--sc-ok);
}

.rs-hero.is-failed h1 {
  color: var(--sc-err);
}

.rs-hero > img {
  width: 180px;
  height: 180px;
  object-fit: contain;
}

.rs-hero h1 {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.35;
}

.rs-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  margin-top: 6px;
  color: hsl(var(--muted-foreground));
}

.rs-meta b {
  font-weight: 600;
  color: hsl(var(--foreground));
}

.rs-tip {
  max-width: 760px;
  margin-top: 16px;
  line-height: 22px;
  color: var(--sc-text-2);
}

/* 慢了、没开成：Ant Design 的 Alert（浅底 + 同色边线，字用正文色） */
.rs-tip.is-warn {
  padding: 8px 12px;
  color: var(--sc-text);
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius);
}

.rs-tip.is-bad {
  padding: 8px 12px;
  color: var(--sc-text);
  background: var(--sc-err-bg);
  border: 1px solid var(--sc-err-bd);
  border-radius: var(--sc-radius);
}

.rs-acts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 16px;
}

/* ---------- 三步进度 ---------- */
.rs-steps {
  display: flex;
  align-items: center;
  max-width: 600px;
  padding: 0;
  margin: 18px 0 0;
  list-style: none;
}

.rs-step {
  display: flex;
  gap: 8px;
  align-items: center;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.rs-dot {
  display: grid;
  flex: none;
  place-items: center;
  width: 26px;
  height: 26px;
  font-size: 12px;
  font-style: normal;
  font-weight: 600;
  background: #fff;
  border: 2px solid var(--sc-line);
  border-radius: 50%;
}

.rs-step.is-done {
  color: hsl(var(--foreground));
}

.rs-step.is-done .rs-dot {
  color: #fff;
  background: #52c41a;
  border-color: #52c41a;
}

.rs-step.is-now {
  font-weight: 600;
  color: hsl(var(--primary));
}

.rs-step.is-now .rs-dot {
  border-color: hsl(var(--primary));
  border-top-color: transparent;
  animation: rs-spin 1s linear infinite;
}

.rs-step.is-late {
  font-weight: 600;
  color: var(--sc-warn);
}

.rs-step.is-late .rs-dot {
  border-color: var(--sc-warn);
  border-top-color: transparent;
  animation: rs-spin 1.6s linear infinite;
}

.rs-step.is-bad {
  font-weight: 600;
  color: var(--sc-err);
}

.rs-step.is-bad .rs-dot {
  color: #fff;
  background: #ff4d4f;
  border-color: #ff4d4f;
}

.rs-bar {
  flex: 1;
  min-width: 28px;
  height: 2px;
  margin: 0 10px;
  background: var(--sc-split);
}

.rs-bar.done {
  background: #52c41a;
}

@keyframes rs-spin {
  to {
    transform: rotate(360deg);
  }
}

/* ---------- 下半部分 ---------- */
.rs-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 340px;
  gap: 16px;
  align-items: start;
}

.rs-main {
  display: flex;
  flex-direction: column;
  gap: 16px;
  min-width: 0;
}

.rs-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 16px 24px 0;
}

.rs-head h2 {
  font-size: 16px;
  font-weight: 600;
}

.rs-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px 24px 24px;
}

.rs-inst {
  display: grid;
  grid-template-columns: 44px minmax(0, 1fr) auto;
  gap: 4px 14px;
  padding: 16px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

/* 开好了的：只换边线的颜色，不铺底色 */
.rs-inst.is-ready {
  border-color: var(--sc-ok-bd);
}

.rs-os {
  display: grid;
  grid-row: span 2;
  place-items: center;
  width: 44px;
  height: 44px;
}

.rs-os img {
  width: 40px;
  height: 40px;
  object-fit: contain;
}

.rs-inst h3 {
  min-width: 0;
  font-size: 16px;
  font-weight: 600;
  overflow-wrap: anywhere;
}

.rs-st {
  grid-row: 1;
  grid-column: 3;
  justify-self: end;
}

.rs-im {
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.rs-chips {
  display: flex;
  flex-wrap: wrap;
  grid-column: 2 / 4;
  gap: 6px;
  margin-top: 8px;
}

.rs-chip {
  padding: 0 8px;
  font-size: 13px;
  line-height: 22px;
  color: var(--sc-text);
  background: var(--sc-fill);
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.rs-chip b {
  margin-right: 6px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.rs-foot {
  display: flex;
  flex-wrap: wrap;
  grid-column: 2 / 4;
  gap: 10px;
  align-items: center;
  justify-content: space-between;
  padding-top: 10px;
  margin-top: 10px;
  border-top: 1px dashed var(--sc-split);
}

.rs-ip {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.rs-ipv {
  font-size: 15px;
  font-weight: 600;
}

.rs-btns {
  display: flex;
  gap: 8px;
}

.rs-btns .is-off {
  pointer-events: none;
  opacity: 0.45;
}

.rs-prog {
  display: inline-block;
  width: 140px;
  height: 4px;
  overflow: hidden;
  background: var(--sc-split);
  border-radius: 2px;
}

.rs-prog > i {
  display: block;
  width: 40%;
  height: 100%;
  background: hsl(var(--primary));
  border-radius: 2px;
  animation: rs-slide 1.6s ease-in-out infinite;
}

@keyframes rs-slide {
  from {
    margin-left: -40%;
  }

  to {
    margin-left: 100%;
  }
}

.rs-empty {
  display: flex;
  flex-direction: column;
  gap: 10px;
  align-items: center;
  padding: 32px 16px;
  color: hsl(var(--muted-foreground));
}

.rs-ext {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  padding: 16px 24px 24px;
}

.rs-box {
  display: grid;
  grid-template-columns: 48px minmax(0, 1fr);
  gap: 4px 14px;
  align-content: start;
  padding: 16px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.rs-box > img {
  grid-row: span 6;
  width: 48px;
  height: 48px;
  object-fit: contain;
}

.rs-box h3 {
  font-size: 15px;
  font-weight: 600;
}

.rs-box p {
  font-size: 14px;
  line-height: 22px;
  color: var(--sc-text-2);
}

.rs-box .rs-acts {
  margin-top: 8px;
}

/* ---------- 接下来 ---------- */
.rs-next {
  padding-bottom: 8px;
}

.rs-row {
  display: grid;
  grid-template-columns: 40px minmax(0, 1fr) auto;
  gap: 10px;
  align-items: center;
  padding: 12px 24px;
  color: inherit;
}

.rs-row:hover {
  text-decoration: none;
  background: var(--sc-fill);
}

.rs-row img {
  width: 40px;
  height: 40px;
  object-fit: contain;
}

.rs-row b {
  display: block;
  font-weight: 500;
}

.rs-go {
  font-size: 14px;
  color: hsl(var(--primary));
}

.rs-nfoot {
  display: flex;
  gap: 8px;
  padding: 16px 24px 8px;
  margin-top: 8px;
  border-top: 1px solid var(--sc-split);
}

.rs-nfoot .sc-btn {
  flex: 1;
  justify-content: center;
}

.rs-missing {
  display: flex;
  flex-direction: column;
  gap: 8px;
  align-items: center;
  padding: 48px 24px;
  text-align: center;
}

.rs-missing img {
  width: 120px;
  height: 120px;
  object-fit: contain;
}

.rs-missing h1 {
  font-size: 20px;
  font-weight: 600;
}

@media (prefers-reduced-motion: reduce) {
  .rs-step .rs-dot,
  .rs-prog > i {
    animation: none !important;
  }
}

@media (width <= 900px) {
  .rs {
    gap: 8px;
    padding: 8px;
  }

  .rs-grid,
  .rs-main {
    gap: 8px;
  }

  .rs-head {
    padding: 16px 16px 0;
  }

  .rs-list,
  .rs-ext {
    padding: 12px 16px 16px;
  }

  .rs-row {
    padding: 12px 16px;
  }

  .rs-nfoot {
    padding: 16px 16px 8px;
  }

  .rs-acts,
  .rs-nfoot,
  .rs-btns {
    flex-wrap: wrap;
  }

  .rs-grid,
  .rs-ext {
    grid-template-columns: minmax(0, 1fr);
  }

  .rs-hero {
    grid-template-columns: minmax(0, 1fr);
    gap: 8px;
    padding: 20px;
  }

  .rs-hero > img {
    justify-self: center;
    width: 120px;
    height: 120px;
  }

  .rs-hero h1 {
    font-size: 20px;
    text-align: center;
  }

  .rs-meta {
    justify-content: center;
  }

  .rs-steps {
    justify-content: center;
    max-width: none;
  }

  .rs-step span {
    display: none;
  }

  .rs-inst {
    grid-template-columns: 36px minmax(0, 1fr);
  }

  .rs-os {
    grid-row: auto;
    width: 36px;
    height: 36px;
  }

  .rs-st {
    grid-row: auto;
    grid-column: 2;
    justify-self: start;
  }

  .rs-im,
  .rs-chips,
  .rs-foot {
    grid-column: 1 / 3;
  }
}
</style>
