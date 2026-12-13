<script lang="ts" setup>
import type { ServiceStatus } from '#/api/support-extra';

import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

import { getServiceStatus } from '#/api/support-extra';
import { CLIENT_LANGS, locale, switchClientLang, t } from '#/console/i18n';
import { isAdminMode } from '#/console/mode';

import { alt } from './alt';

/**
 * 公开的服务状态页（/status，不用登录）。
 *
 * 这一页给人看的是「可信不可信」，不是功能：先给结论横幅，再给每个组件近 90 天一天一格的可用性条，最后才是事件明细。
 *
 * 它不在控制台外壳里，访客、客户、管理员的标签页都可能打开；管理员的标签页上用户端的公共样式不生效
 * （console.css 的 html:not(.adm-shell)），所以这一页的样子全写在自己的 scoped 样式里，颜色直接写值，
 * 哪种身份打开都是同一个样子。
 */
const OVERALL: Record<number, { level: string; text: string }> = {
  1: { level: 'ok', text: '所有系统运行正常' },
  2: { level: 'warn', text: '部分服务性能下降' },
  3: { level: 'warn', text: '部分服务出现故障' },
  4: { level: 'bad', text: '重大故障处理中' },
  5: { level: 'warn', text: '计划维护中' },
};
const COMP: Record<number, { level: string; text: string }> = {
  1: { level: 'ok', text: '正常' },
  2: { level: 'warn', text: '性能下降' },
  3: { level: 'bad', text: '部分故障' },
  4: { level: 'bad', text: '重大故障' },
  5: { level: 'warn', text: '维护中' },
};
const INCIDENT: Record<number, string> = {
  1: '调查中',
  2: '已定位',
  3: '修复中',
  4: '已恢复',
};
const IMPACT_TEXT: Record<string, string> = {
  bad: '服务中断',
  ok: '正常',
  warn: '轻微影响',
};

const data = ref<ServiceStatus>({});
const loading = ref(false);

const components = computed(() => data.value.components ?? []);
const incidents = computed(() => data.value.incidents ?? []);
const overall = computed(
  () => OVERALL[data.value.overall_status || 1] ?? OVERALL[1]!,
);

const barLevel = (impact: number) =>
  impact >= 2 ? 'bad' : impact === 1 ? 'warn' : 'ok';

interface Update {
  at: string;
  content: string;
  status: number;
}
function parseUpdates(raw?: string): Update[] {
  try {
    const list = JSON.parse(raw || '[]');
    return Array.isArray(list) ? list : [];
  } catch {
    return [];
  }
}

async function load() {
  loading.value = true;
  try {
    const d = await getServiceStatus(true);
    if (d) data.value = d;
  } catch {
    /* 公开页取不到数据时留着上一次的内容，不弹提示打扰访客 */
  } finally {
    loading.value = false;
  }
}

// 出故障时访客常开着这一页等恢复，不自动刷新就只能看着一屏过期的数据。
// 只在标签页看得见时每分钟取一次：放在后台的标签页不发请求
let timer: ReturnType<typeof setInterval> | undefined;
function startPolling() {
  timer ??= setInterval(load, 60_000);
}
function stopPolling() {
  if (timer) clearInterval(timer);
  timer = undefined;
}
function onVisibility() {
  if (document.hidden) {
    stopPolling();
  } else {
    load();
    startPolling();
  }
}

onMounted(() => {
  load();
  startPolling();
  document.addEventListener('visibilitychange', onVisibility);
});
onBeforeUnmount(() => {
  stopPolling();
  document.removeEventListener('visibilitychange', onVisibility);
});

// 语言按钮：切的是用户端的语言。管理员的标签页用的是后台自己的语言和词表，不给这个按钮
const showLang = !isAdminMode();
const nextLang = computed(
  () => CLIENT_LANGS.find((l) => l.key !== locale.value) ?? CLIENT_LANGS[0]!,
);
</script>

<template>
  <div class="sp-page">
    <div class="sp-wrap">
      <header class="sp-header">
        <div class="sp-brand">
          <span class="sp-brand-mark"></span>
          <h1>{{ t('服务状态') }}</h1>
        </div>
        <div class="sp-header-right">
          <span class="sp-updated">
            {{ t('更新于 {time}', { time: data.updated_at || '—' }) }}
          </span>
          <button
            :aria-label="t('刷新')"
            class="sp-icon-btn"
            :disabled="loading"
            :title="t('刷新')"
            type="button"
            @click="load"
          >
            <span :class="{ 'sp-spin': loading }">↻</span>
          </button>
          <button
            v-if="showLang"
            class="sp-lang"
            type="button"
            @click="switchClientLang(nextLang.key)"
          >
            {{ nextLang.text }}
          </button>
        </div>
      </header>

      <!-- 结论横幅：整体状态取所有组件里最差的一个 -->
      <section class="sp-banner" :class="`sp-tone-${overall.level}`">
        <span class="sp-banner-dot"></span>
        <div>
          <div class="sp-banner-title">{{ t(overall.text) }}</div>
          <div class="sp-banner-sub">
            {{
              t('近 90 天整体可用性 {uptime}%', {
                uptime: data.uptime_90d || '100.00',
              })
            }}
          </div>
        </div>
      </section>

      <!-- 组件 + 90 天可用性条 -->
      <section class="sp-card">
        <h2>{{ t('服务组件') }}</h2>

        <div v-if="components.length === 0" class="sp-empty">
          {{ t('暂未配置服务组件') }}
        </div>

        <div v-for="c in components" :key="c.id" class="sp-comp">
          <div class="sp-comp-head">
            <div>
              <div class="sp-comp-name">{{ c.name }}</div>
              <div v-if="c.description" class="sp-comp-desc">
                {{ c.description }}
              </div>
            </div>
            <span
              class="sp-chip"
              :class="`sp-tone-${COMP[c.status]?.level || 'ok'}`"
            >
              {{ alt('status', COMP[c.status]?.text || '未知') }}
            </span>
          </div>

          <div class="sp-bars">
            <span
              v-for="d in c.history || []"
              :key="d.date"
              class="sp-bar"
              :class="`sp-bar-${barLevel(d.impact)}`"
              :title="`${d.date} · ${alt('status', IMPACT_TEXT[barLevel(d.impact)]!)}`"
            ></span>
          </div>

          <div class="sp-bars-axis">
            <span>{{ t('90 天前') }}</span>
            <span class="sp-uptime">
              {{ t('可用性 {uptime}%', { uptime: c.uptime || '100.00' }) }}
            </span>
            <span>{{ t('今天') }}</span>
          </div>
        </div>
      </section>

      <!-- 事件历史 -->
      <section class="sp-card">
        <h2>{{ t('近 90 天事件') }}</h2>

        <div v-if="incidents.length === 0" class="sp-empty">
          {{ t('近 90 天无故障记录') }}
        </div>

        <article v-for="i in incidents" :key="i.id" class="sp-incident">
          <div class="sp-incident-head">
            <span class="sp-incident-title">{{ i.title }}</span>
            <span
              class="sp-chip"
              :class="i.status === 4 ? 'sp-tone-ok' : 'sp-tone-warn'"
            >
              {{ t(INCIDENT[i.status] || '进行中') }}
            </span>
            <span class="sp-chip sp-chip-plain">
              {{ i.incident_type === 2 ? t('计划维护') : t('故障') }}
            </span>
          </div>
          <div class="sp-incident-time">
            {{ i.started_at
            }}<template v-if="i.resolved_at"> → {{ i.resolved_at }}</template>
          </div>

          <!-- 进展有先后，用时间轴排，不平铺 -->
          <ol v-if="parseUpdates(i.updates).length > 0" class="sp-updates">
            <li v-for="(u, idx) in parseUpdates(i.updates)" :key="idx">
              <div class="sp-update-meta">
                <b>{{ t(INCIDENT[u.status] || '更新') }}</b>
                <span>{{ u.at }}</span>
              </div>
              <div class="sp-update-body">{{ u.content }}</div>
            </li>
          </ol>
        </article>
      </section>

      <footer class="sp-footer">{{ t('本页面每分钟自动刷新') }}</footer>
    </div>
  </div>
</template>

<style scoped>
/* 颜色都写在这一页自己身上（Ant Design 的中性灰和状态色），不靠外面的主题变量：
 * 访客、客户、管理员的标签页打开都是同一个样子 */
.sp-page {
  --sp-text: rgb(0 0 0 / 88%);
  --sp-text-2: rgb(0 0 0 / 55%);
  --sp-line: #d9d9d9;
  --sp-split: #f0f0f0;
  --sp-fill: #fafafa;
  --sp-ok: #389e0d;
  --sp-ok-bg: #f6ffed;
  --sp-ok-bd: #b7eb8f;
  --sp-warn: #d46b08;
  --sp-warn-bg: #fff7e6;
  --sp-warn-bd: #ffd591;
  --sp-bad: #cf1322;
  --sp-bad-bg: #fff1f0;
  --sp-bad-bd: #ffa39e;

  min-height: 100vh;
  padding: 48px 16px 64px;
  font-size: 14px;
  line-height: 1.5715;
  color: var(--sp-text);
  background: #f5f5f5;
}

.sp-wrap {
  max-width: 840px;
  margin: 0 auto;
}

/* ---------- 页头 ---------- */
.sp-header {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.sp-brand {
  display: flex;
  gap: 10px;
  align-items: center;
}

.sp-brand-mark {
  width: 4px;
  height: 20px;
  background: hsl(var(--primary, 228 82% 55%));
}

.sp-brand h1 {
  margin: 0;
  font-size: 20px;
  font-weight: 600;
}

.sp-header-right {
  display: flex;
  gap: 8px;
  align-items: center;
}

.sp-updated {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--sp-text-2);
}

.sp-icon-btn,
.sp-lang {
  height: 28px;
  padding: 0 8px;
  font-size: 13px;
  color: var(--sp-text);
  cursor: pointer;
  background: #fff;
  border: 1px solid var(--sp-line);
  border-radius: 2px;
  transition:
    color 0.2s,
    border-color 0.2s;
}

.sp-icon-btn {
  width: 28px;
  padding: 0;
  font-size: 14px;
}

.sp-icon-btn:hover:not(:disabled),
.sp-lang:hover {
  color: hsl(var(--primary, 228 82% 55%));
  border-color: hsl(var(--primary, 228 82% 55%));
}

.sp-icon-btn:disabled {
  cursor: default;
  opacity: 0.6;
}

.sp-spin {
  display: inline-block;
  animation: sp-rotate 0.9s linear infinite;
}

@keyframes sp-rotate {
  to {
    transform: rotate(360deg);
  }
}

/* ---------- 三种语气：正常、提醒、故障 ---------- */
.sp-tone-ok {
  color: var(--sp-ok);
  background: var(--sp-ok-bg);
  border-color: var(--sp-ok-bd);
}

.sp-tone-warn {
  color: var(--sp-warn);
  background: var(--sp-warn-bg);
  border-color: var(--sp-warn-bd);
}

.sp-tone-bad {
  color: var(--sp-bad);
  background: var(--sp-bad-bg);
  border-color: var(--sp-bad-bd);
}

/* ---------- 结论横幅 ---------- */
.sp-banner {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 20px 24px;
  margin-bottom: 16px;
  border: 1px solid;
  border-radius: 2px;
}

.sp-banner-dot {
  flex: none;
  width: 12px;
  height: 12px;
  background: currentcolor;
  border-radius: 50%;
}

.sp-banner-title {
  font-size: 18px;
  font-weight: 600;
}

.sp-banner-sub {
  margin-top: 2px;
  font-size: 13px;
  color: var(--sp-text-2);
}

/* ---------- 卡片 ---------- */
.sp-card {
  padding: 24px;
  margin-bottom: 16px;
  background: #fff;
  border-radius: 2px;
}

.sp-card h2 {
  margin: 0 0 8px;
  font-size: 16px;
  font-weight: 600;
}

.sp-empty {
  padding: 24px 0 8px;
  color: var(--sp-text-2);
  text-align: center;
}

.sp-chip {
  flex: none;
  padding: 0 7px;
  font-size: 12px;
  line-height: 20px;
  white-space: nowrap;
  border: 1px solid;
  border-radius: 2px;
}

.sp-chip-plain {
  color: var(--sp-text);
  background: var(--sp-fill);
  border-color: var(--sp-line);
}

/* ---------- 组件和 90 天的小格子 ---------- */
.sp-comp {
  padding: 16px 0;
  border-top: 1px solid var(--sp-split);
}

.sp-comp:first-of-type {
  border-top: 0;
}

.sp-comp-head {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  justify-content: space-between;
}

.sp-comp-name {
  font-weight: 600;
}

.sp-comp-desc {
  font-size: 12px;
  color: var(--sp-text-2);
}

.sp-bars {
  display: flex;
  gap: 2px;
  height: 28px;
  margin-top: 12px;
}

.sp-bar {
  flex: 1;
  min-width: 0;
}

.sp-bar-ok {
  background: #73d13d;
}

.sp-bar-warn {
  background: #ffa940;
}

.sp-bar-bad {
  background: #ff4d4f;
}

.sp-bars-axis {
  display: flex;
  justify-content: space-between;
  margin-top: 6px;
  font-size: 12px;
  color: var(--sp-text-2);
}

.sp-uptime {
  font-variant-numeric: tabular-nums;
}

/* ---------- 事件 ---------- */
.sp-incident {
  padding: 16px 0;
  border-top: 1px solid var(--sp-split);
}

.sp-incident:first-of-type {
  border-top: 0;
}

.sp-incident-head {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 8px;
  align-items: center;
}

.sp-incident-title {
  font-weight: 600;
  overflow-wrap: anywhere;
}

.sp-incident-time {
  margin-top: 2px;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--sp-text-2);
}

.sp-updates {
  padding: 0;
  margin: 12px 0 0;
  list-style: none;
}

.sp-updates li {
  position: relative;
  padding: 0 0 12px 18px;
  border-left: 1px solid var(--sp-split);
}

.sp-updates li:last-child {
  padding-bottom: 0;
}

.sp-updates li::before {
  position: absolute;
  top: 7px;
  left: -4px;
  width: 7px;
  height: 7px;
  content: '';
  background: #fff;
  border: 1px solid var(--sp-line);
  border-radius: 50%;
}

.sp-update-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 0 8px;
  align-items: baseline;
}

.sp-update-meta span {
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  color: var(--sp-text-2);
}

.sp-update-body {
  color: var(--sp-text-2);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.sp-footer {
  font-size: 12px;
  color: var(--sp-text-2);
  text-align: center;
}

@media (width <= 640px) {
  .sp-page {
    padding: 20px 8px 40px;
  }

  .sp-banner,
  .sp-card {
    padding: 16px;
  }

  .sp-bars {
    gap: 1px;
  }
}
</style>
