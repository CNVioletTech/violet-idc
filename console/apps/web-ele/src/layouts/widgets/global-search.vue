<script lang="ts" setup>
import type { MenuRecordRaw } from '@vben/types';

import type { SearchGroup, SearchItem } from '#/api/search';

import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { useAccessStore } from '@vben/stores';

import { t } from '#/admin/kit/i18n';
import { globalSearch } from '#/api/search';
import {
  groupIconUrl,
  iconUrl,
  instancePath,
  lineByKey,
  lineOn,
} from '#/console/lines';
import { clientGroups } from '#/console/menu-custom';

/**
 * 顶栏的全局搜索。位置和样子对应原型 reports/console-2026-11.prototype.html 的顶栏。
 *
 * 输入后在下拉里按类型分组列出结果：后端搜出来的（实例、域名、企业邮箱、订单、账单、工单、帮助文档；
 * 管理端是客户、实例、订单、工单），前面再加一组本地匹配的页面（续费管理、发票……），
 * 所以原来「搜服务」的用法还在。
 *
 * 键盘：Ctrl+K / ⌘K 或 / 唤起，上下键选，回车打开，Esc 关闭。
 *
 * 类型是可以加的：后端以后多出一类，这里不认识也照样显示——
 * 组名用后端给的标题（没给标题就显示类型本身），图标用通用的；只是不知道该跳到哪，点了不动。
 * 要让它能跳，在下面的 CLIENT_TYPES / ADMIN_TYPES 里加一项。
 */
const props = defineProps<{ admin?: boolean }>();
const emit = defineEmits<{ switcher: [] }>();

const router = useRouter();
const route = useRoute();
const accessStore = useAccessStore();

interface TypeDef {
  icon: string;
  /**
   * 这类结果属于哪条固定产品线（域名、企业邮箱）。那条线现在不可用（lineOn 为假）时，
   * 菜单里没有它、页面也进不去，这一组就不列出来，免得摆一排点了不动的结果。
   */
  line?: string;
  /** 这条结果该去哪个页面；不给或返回空就是没有可去的页面 */
  to?: (item: SearchItem) => string | undefined;
}

const num = (v: unknown) => Number(v) || 0;
const str = (v: unknown) => (typeof v === 'string' ? v : '');
/** 这个地址在当前的路由表里才返回它（域名、邮箱的页面可能这一版没有） */
function ifRoute(path: string) {
  const hit = router.resolve(path);
  return hit.matched.length > 0 && hit.name !== 'FallbackNotFound'
    ? path
    : undefined;
}

const CLIENT_TYPES: Record<string, TypeDef> = {
  domain: {
    icon: 'icons-product-4',
    line: 'domain',
    to: (it) => ifRoute(`/domain/list/${num(it.extra?.domain_id) || it.id}`),
  },
  instance: {
    icon: 'icons-product-1',
    to: (it) =>
      instancePath(
        num(it.extra?.instance_id) || it.id,
        str(it.extra?.product_line),
      ),
  },
  invoice: {
    icon: 'icons-promo-6',
    to: (it) => `/billing/bills?id=${num(it.extra?.invoice_id) || it.id}`,
  },
  kb: {
    icon: 'icons-feature-1',
    to: (it) => {
      const base = ifRoute('/support/kb');
      return base && `${base}?id=${num(it.extra?.article_id) || it.id}`;
    },
  },
  // 详情页的页签写在 ?tab= 里、切页签不重新挂载（路由 meta.fullPathKey: false），
  // 已经开着同一个详情页时带 ?tab= 跳过去页签不会跟着变，所以域名、邮箱都只跳到详情页本身
  mail: {
    icon: 'icons-product-mail',
    line: 'mail',
    to: (it) => ifRoute(`/mail/list/${num(it.extra?.mailbox_id) || it.id}`),
  },
  order: {
    icon: 'icons-promo-2',
    to: (it) => `/billing/orders?id=${num(it.extra?.order_id) || it.id}`,
  },
  ticket: {
    icon: 'icons-feature-4',
    to: (it) => `/support/tickets/${num(it.extra?.ticket_id) || it.id}`,
  },
};

const ADMIN_TYPES: Record<string, TypeDef> = {
  customer: {
    icon: 'icons-feature-6',
    to: (it) => {
      const id = num(it.extra?.tenant_id) || it.id;
      return ifRoute(`/customer/tenants/${id}`);
    },
  },
  instance: {
    icon: 'icons-product-2',
    to: (it) =>
      ifRoute(`/res/instances/${num(it.extra?.instance_id) || it.id}`),
  },
  order: {
    icon: 'icons-promo-2',
    to: (it) => {
      const no = str(it.extra?.order_no) || it.title;
      const base = ifRoute('/finance/orders');
      return base && `${base}?order_no=${encodeURIComponent(no)}`;
    },
  },
  ticket: {
    icon: 'icons-feature-4',
    to: (it) =>
      ifRoute(`/support/tickets/${num(it.extra?.ticket_id) || it.id}`),
  },
};

const TYPES = props.admin ? ADMIN_TYPES : CLIENT_TYPES;
const FALLBACK_ICON = 'icons-feature-3';

/**
 * 图标跟业务线走（管理员给业务线换了图标的话）：实例看它所在的那条线，
 * 域名、邮箱这类和固定线同名的类型看那条固定线。
 */
function iconOf(item: SearchItem) {
  if (!props.admin) {
    const line =
      item.type === 'instance' ? str(item.extra?.product_line) : item.type;
    // 实例的 product_line 是业务线的 key；2.5 的后端给的是旧 key rt-<id>，lineByKey 两种都认
    const g = lineByKey(line);
    if (g) return groupIconUrl(g);
  }
  return iconUrl(TYPES[item.type]?.icon ?? FALLBACK_ICON);
}

interface Row {
  /** 外部链接（菜单定制里运营加的） */
  href?: string;
  icon: string;
  key: string;
  subtitle: string;
  title: string;
  to?: string;
}
interface Section {
  key: string;
  label: string;
  rows: Row[];
}

const box = ref<HTMLElement>();
const pop = ref<HTMLElement>();
const input = ref<HTMLInputElement>();
const keyword = ref('');
const open = ref(false);
const loading = ref(false);
const failed = ref(false);
const remote = ref<SearchGroup[]>([]);
/** 高亮的是第几条（所有组连起来数） */
const active = ref(0);
/** 结果对应的是哪个关键词：输入变了、结果还没回来时不显示旧结果 */
const answered = ref('');

const q = computed(() => keyword.value.trim());

/* ---------- 本地：匹配页面 ---------- */
function flatMenus(list: MenuRecordRaw[], parent = ''): Row[] {
  const out: Row[] = [];
  for (const m of list) {
    const name = t(String(m.name ?? ''));
    if (m.children?.length) out.push(...flatMenus(m.children, name));
    else if (m.path && !m.path.includes(':'))
      out.push({
        icon: iconUrl(FALLBACK_ICON),
        key: `page:${m.path}`,
        subtitle: parent,
        title: name,
        to: m.path,
      });
  }
  return out;
}

const pages = computed<Row[]>(() => {
  if (props.admin) return flatMenus(accessStore.accessMenus);
  const out: Row[] = [];
  for (const g of clientGroups.value) {
    const icon = g.iconSrc || iconUrl(g.icon);
    for (const it of g.items)
      out.push({
        href: it.href,
        icon,
        key: `page:${it.path}`,
        subtitle: g.title,
        title: it.title,
        to: it.href ? undefined : it.path,
      });
  }
  return out;
});

const PAGE_MAX = 5;
const pageHits = computed<Row[]>(() => {
  const k = q.value.toLowerCase();
  if (!k) return [];
  return pages.value
    .filter((p) => (p.subtitle + p.title).toLowerCase().includes(k))
    .slice(0, PAGE_MAX);
});

const sections = computed<Section[]>(() => {
  const out: Section[] = [];
  if (pageHits.value.length > 0)
    out.push({
      key: 'page',
      label: props.admin ? t('菜单') : '服务',
      rows: pageHits.value,
    });
  if (answered.value !== q.value) return out;
  for (const g of remote.value) {
    const line = TYPES[g.type]?.line;
    if (line && !lineOn(line)) continue;
    out.push({
      key: g.type,
      // 组名用后端给的；没给就显示类型本身
      label: g.label || g.type,
      rows: g.items.map((it) => ({
        icon: iconOf(it),
        key: `${it.type}:${it.id}`,
        subtitle: it.subtitle,
        title: it.title,
        to: TYPES[it.type]?.to?.(it),
      })),
    });
  }
  return out;
});

const flat = computed(() => sections.value.flatMap((s) => s.rows));
const indexOf = (row: Row) => flat.value.indexOf(row);
const canOpen = (row?: Row) => Boolean(row && (row.to || row.href));
/** 高亮落在第一条能打开的结果上（不认识的类型没有可去的页面） */
watch(flat, (rows) => {
  active.value = Math.max(
    rows.findIndex((r) => canOpen(r)),
    0,
  );
});

/* ---------- 取数：停顿一下再搜，只认最后一次的结果 ---------- */
let timer: ReturnType<typeof setTimeout> | undefined;
let seq = 0;

watch(q, (k) => {
  clearTimeout(timer);
  active.value = 0;
  failed.value = false;
  if (!k) {
    seq++;
    remote.value = [];
    answered.value = '';
    loading.value = false;
    return;
  }
  loading.value = true;
  timer = setTimeout(async () => {
    const mine = ++seq;
    try {
      const groups = await globalSearch(k.slice(0, 64), props.admin);
      if (mine !== seq) return;
      remote.value = groups;
    } catch {
      if (mine !== seq) return;
      remote.value = [];
      failed.value = true;
    }
    answered.value = k;
    loading.value = false;
  }, 220);
});

/* ---------- 打开一条 ---------- */
function go(row?: Row) {
  if (!row) return;
  if (row.href) {
    window.open(row.href, '_blank', 'noopener');
  } else if (row.to) {
    router.push(row.to);
  } else {
    return;
  }
  close();
}

function close() {
  open.value = false;
  keyword.value = '';
  input.value?.blur();
}

function show() {
  open.value = true;
  nextTick(() => input.value?.focus());
}

/** 上下键：跳过没有可去页面的结果 */
function move(step: number) {
  const n = flat.value.length;
  if (n === 0) return;
  let i = active.value;
  for (let k = 0; k < n; k++) {
    i = (i + step + n) % n;
    if (canOpen(flat.value[i])) break;
  }
  active.value = i;
  nextTick(() =>
    pop.value
      ?.querySelector('.gs-row.on')
      ?.scrollIntoView({ block: 'nearest' }),
  );
}

/**
 * 下拉挂在 body 上、按输入框的位置摆：顶栏会裁掉超出它高度的内容，放在顶栏里面显示不出来。
 * 手机宽度下由样式铺满整行，这里算的位置不起作用。
 */
const popStyle = ref<Record<string, string>>({});
function place() {
  const r = box.value?.getBoundingClientRect();
  if (!r) return;
  const width = Math.max(r.width, 520);
  const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8));
  popStyle.value = {
    left: `${left}px`,
    top: `${r.bottom + 6}px`,
    width: `${width}px`,
  };
}

function onKey(e: KeyboardEvent) {
  switch (e.key) {
    case 'ArrowDown': {
      e.preventDefault();
      move(1);
      break;
    }
    case 'ArrowUp': {
      e.preventDefault();
      move(-1);
      break;
    }
    case 'Enter': {
      // 输入法还在选字时的回车不算
      if (e.isComposing) return;
      e.preventDefault();
      go(flat.value[active.value]);
      break;
    }
    case 'Escape': {
      e.preventDefault();
      close();
      break;
    }
  }
}

/** Ctrl+K / ⌘K 随时唤起；/ 只在没在输入别的东西时唤起 */
function onGlobalKey(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && !e.altKey && e.key.toLowerCase() === 'k') {
    e.preventDefault();
    show();
    return;
  }
  if (e.key !== '/' || e.ctrlKey || e.metaKey || e.altKey) return;
  const el = document.activeElement as HTMLElement | null;
  const typing =
    el &&
    (/^(?:INPUT|TEXTAREA|SELECT)$/.test(el.tagName) || el.isContentEditable);
  if (typing) return;
  e.preventDefault();
  show();
}

function onDocDown(e: MouseEvent) {
  const el = e.target as Node;
  if (open.value && !box.value?.contains(el) && !pop.value?.contains(el))
    open.value = false;
}

const isMac = /mac|iphone|ipad/i.test(
  navigator.platform || navigator.userAgent,
);
const hotkey = isMac ? '⌘K' : 'Ctrl K';

const placeholder = computed(() =>
  props.admin
    ? t('搜索客户、实例、订单、工单')
    : '搜索实例名、IP、域名、订单号',
);

/** 没输入时下拉里放几个例子，告诉人能搜什么。域名、邮箱这两类只在那条产品线开着时才提 */
const HINTS = computed(() =>
  props.admin
    ? [
        { icon: 'icons-feature-6', text: '客户：用户名、手机、邮箱、公司名' },
        { icon: 'icons-product-2', text: '实例：名称、编号、IP' },
        { icon: 'icons-promo-2', text: '订单：订单号' },
        { icon: 'icons-feature-4', text: '工单：标题、工单号' },
      ]
    : [
        { icon: 'icons-product-1', text: '实例：名称、编号、IP' },
        ...(lineOn('domain')
          ? [{ icon: 'icons-product-4', text: '域名：域名的一部分即可' }]
          : []),
        ...(lineOn('mail')
          ? [{ icon: 'icons-product-mail', text: '企业邮箱：绑定的域名' }]
          : []),
        { icon: 'icons-promo-2', text: '订单和账单：单号' },
        { icon: 'icons-feature-4', text: '工单：标题、工单号' },
        { icon: 'icons-feature-3', text: '服务：续费、充值、工单……' },
      ],
);

const nothing = computed(
  () =>
    q.value !== '' &&
    !loading.value &&
    answered.value === q.value &&
    flat.value.length === 0,
);

onMounted(() => {
  window.addEventListener('keydown', onGlobalKey);
  window.addEventListener('resize', place);
  document.addEventListener('mousedown', onDocDown);
});
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKey);
  window.removeEventListener('resize', place);
  document.removeEventListener('mousedown', onDocDown);
  clearTimeout(timer);
});
watch(open, (v) => v && nextTick(place));
// 换了页面就收起来
watch(
  () => route.fullPath,
  () => (open.value = false),
);

defineExpose({ show });
</script>

<template>
  <div ref="box" class="gs" :class="{ open }">
    <!-- 手机宽度下顶栏放不下输入框，只留一个放大镜，点了再展开 -->
    <button
      :aria-label="admin ? t('搜索') : '搜索'"
      class="gs-fab"
      type="button"
      @click="show"
    >
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <circle
          cx="7"
          cy="7"
          r="4.5"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
        />
        <path
          d="M10.5 10.5 14 14"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-width="1.5"
        />
      </svg>
    </button>

    <label class="gs-box">
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <circle
          cx="7"
          cy="7"
          r="4.5"
          fill="none"
          stroke="currentColor"
          stroke-width="1.5"
        />
        <path
          d="M10.5 10.5 14 14"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-width="1.5"
        />
      </svg>
      <input
        ref="input"
        v-model="keyword"
        :aria-expanded="open"
        aria-autocomplete="list"
        :aria-label="admin ? t('全局搜索') : '全局搜索'"
        autocomplete="off"
        maxlength="64"
        :placeholder="placeholder"
        role="combobox"
        spellcheck="false"
        @focus="open = true"
        @keydown="onKey"
      />
      <kbd v-if="!open">{{ hotkey }}</kbd>
      <button
        v-else
        :aria-label="admin ? t('关闭') : '关闭'"
        class="gs-x"
        type="button"
        @mousedown.prevent
        @click="close"
      >
        ×
      </button>
    </label>

    <Teleport to="body">
      <div
        v-if="open"
        ref="pop"
        class="gs-pop"
        role="listbox"
        :style="popStyle"
      >
        <template v-if="q === ''">
          <ul class="gs-hints">
            <li v-for="h in HINTS" :key="h.text">
              <img alt="" :src="iconUrl(h.icon)" />{{
                admin ? t(h.text) : h.text
              }}
            </li>
          </ul>
          <button
            v-if="!admin"
            class="gs-all"
            type="button"
            @mousedown.prevent
            @click="
              close();
              emit('switcher');
            "
          >
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <rect x="1" y="1" width="6" height="6" rx="1.5" />
              <rect x="9" y="1" width="6" height="6" rx="1.5" />
              <rect x="1" y="9" width="6" height="6" rx="1.5" />
              <rect x="9" y="9" width="6" height="6" rx="1.5" />
            </svg>
            全部产品与服务
          </button>
        </template>

        <template v-else>
          <div v-for="s in sections" :key="s.key" class="gs-group">
            <h4>{{ s.label }}</h4>
            <button
              v-for="r in s.rows"
              :key="r.key"
              :aria-selected="indexOf(r) === active"
              class="gs-row"
              :class="{ on: indexOf(r) === active, dead: !r.to && !r.href }"
              role="option"
              type="button"
              @mousedown.prevent
              @mousemove="active = indexOf(r)"
              @click="go(r)"
            >
              <img alt="" :src="r.icon" />
              <span class="gs-main">
                <b>{{ r.title }}</b>
                <small v-if="r.subtitle">{{ r.subtitle }}</small>
              </span>
              <span v-if="r.to || r.href" class="gs-enter">↵</span>
            </button>
          </div>
          <p v-if="loading" class="gs-note">
            {{ admin ? t('正在搜索…') : '正在搜索…' }}
          </p>
          <p v-else-if="failed && flat.length === 0" class="gs-note">
            {{
              admin ? t('搜索没有成功，请稍后再试') : '搜索没有成功，请稍后再试'
            }}
          </p>
          <p v-else-if="nothing" class="gs-note">
            {{
              admin
                ? t('没有找到「{v1}」', { v1: q })
                : `没有找到「${q}」。换个词试试，比如实例名的一部分。`
            }}
          </p>
        </template>

        <footer class="gs-foot">
          <span><kbd>↑</kbd><kbd>↓</kbd>{{ admin ? t('选择') : '选择' }}</span>
          <span><kbd>↵</kbd>{{ admin ? t('打开') : '打开' }}</span>
          <span><kbd>Esc</kbd>{{ admin ? t('关闭') : '关闭' }}</span>
        </footer>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.gs {
  position: relative;
  width: min(420px, 32vw);
  margin-left: 16px;
}

.gs-fab {
  display: none;
}

.gs-box {
  display: flex;
  gap: 8px;
  align-items: center;
  height: 32px;
  padding: 0 10px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
  cursor: text;
  background: hsl(var(--background-deep));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.gs-box:hover,
.gs-box:focus-within {
  border-color: hsl(var(--primary));
}

.gs-box:focus-within {
  background: hsl(var(--card));
}

.gs-box svg {
  flex: none;
  width: 14px;
  height: 14px;
}

.gs-box input {
  flex: 1;
  min-width: 0;
  color: hsl(var(--foreground));
  outline: 0;
  background: none;
  border: 0;
}

.gs-box input::placeholder {
  color: hsl(var(--muted-foreground));
}

.gs kbd,
.gs-pop kbd {
  padding: 2px 5px;
  font-family: inherit;
  font-size: 11px;
  line-height: 1;
  white-space: nowrap;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 3px;
}

.gs-x {
  width: 20px;
  height: 20px;
  font-size: 16px;
  line-height: 1;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.gs-x:hover {
  color: hsl(var(--foreground));
  background: hsl(var(--muted));
}

.gs-pop {
  position: fixed;
  z-index: 1000;
  max-height: min(70vh, 560px);
  overflow-y: auto;
  font-size: 14px;
  color: hsl(var(--foreground));
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
  box-shadow: 0 12px 32px rgb(23 26 33 / 14%);
}

.gs-group {
  padding: 6px 6px 2px;
}

.gs-group + .gs-group {
  border-top: 1px solid hsl(var(--border) / 60%);
}

.gs-group h4 {
  padding: 4px 8px;
  font-size: 12px;
  font-weight: 500;
  color: hsl(var(--muted-foreground));
}

.gs-row {
  display: flex;
  gap: 10px;
  align-items: center;
  width: 100%;
  padding: 6px 8px;
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 6px;
}

.gs-row.on {
  background: hsl(var(--primary) / 8%);
}

.gs-row.dead {
  cursor: default;
}

.gs-row img {
  flex: none;
  width: 26px;
  height: 26px;
  object-fit: contain;
}

.gs-main {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.gs-main b {
  overflow: hidden;
  text-overflow: ellipsis;
  font-weight: 600;
  white-space: nowrap;
}

.gs-row.on .gs-main b {
  color: hsl(var(--primary));
}

.gs-main small {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.gs-enter {
  visibility: hidden;
  flex: none;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.gs-row.on .gs-enter {
  visibility: visible;
}

.gs-note {
  padding: 14px 16px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.gs-hints {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px 12px;
  padding: 12px 14px 8px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.gs-hints li {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 4px 0;
}

.gs-hints img {
  flex: none;
  width: 24px;
  height: 24px;
  object-fit: contain;
}

.gs-all {
  display: flex;
  gap: 8px;
  align-items: center;
  width: calc(100% - 12px);
  padding: 8px;
  margin: 0 6px 6px;
  font-size: 13px;
  color: hsl(var(--primary));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 6px;
}

.gs-all:hover {
  background: hsl(var(--primary) / 8%);
}

.gs-all svg {
  width: 14px;
  height: 14px;
  fill: currentcolor;
}

.gs-foot {
  position: sticky;
  bottom: 0;
  display: flex;
  gap: 14px;
  padding: 7px 14px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  background: hsl(var(--muted) / 60%);
  border-top: 1px solid hsl(var(--border) / 60%);
  backdrop-filter: blur(6px);
}

.gs-foot kbd {
  margin-right: 4px;
}

@media (width <= 768px) {
  .gs {
    position: static;
    width: auto;
    margin-left: 8px;
  }

  .gs-fab {
    display: grid;
    place-items: center;
    width: 32px;
    height: 32px;
    color: hsl(var(--muted-foreground));
    cursor: pointer;
    background: none;
    border: 0;
    border-radius: 6px;
  }

  .gs-fab svg {
    width: 16px;
    height: 16px;
  }

  .gs-box {
    display: none;
  }

  /* 展开：输入框铺满顶栏，结果铺满顶栏下面的宽度 */
  .gs.open .gs-fab {
    display: none;
  }

  .gs.open .gs-box {
    position: fixed;
    top: 9px;
    right: 10px;
    left: 10px;
    z-index: 301;
    display: flex;
  }

  /* 位置是脚本按输入框算的行内样式，这里要盖过它 */
  .gs-pop {
    top: 50px !important;
    right: 0;
    left: 0 !important;
    width: auto !important;
    max-height: calc(100vh - 50px);
    border-width: 1px 0;
    border-radius: 0;
  }

  .gs-hints {
    grid-template-columns: minmax(0, 1fr);
  }

  .gs-foot {
    display: none;
  }
}
</style>
