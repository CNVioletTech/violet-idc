<!--
  服务状态页（公开，无需登录）

  这是整个系统唯一对外可见的页面，承担"可信度"而不是"功能"，
  所以信息密度让位于一眼可判断：先给结论横幅，再给每个组件的 90 天可用性条，最后才是事件明细。
-->
<template>
  <div class="sp-page">
    <div class="sp-wrap">
      <header class="sp-header">
        <div class="sp-brand">
          <span class="sp-brand-mark"></span>
          <span class="sp-brand-name">服务状态</span>
        </div>
        <div class="sp-header-right">
          <span class="sp-updated">更新于 {{ data.updated_at || '—' }}</span>
          <button
            class="sp-refresh"
            :disabled="loading"
            @click="load"
            title="刷新"
          >
            <span :class="{ 'sp-spin': loading }">↻</span>
          </button>
        </div>
      </header>

      <!-- 结论横幅：整体状态取所有组件里最差的一个 -->
      <section class="sp-banner" :class="`sp-tone-${overall.level}`">
        <span class="sp-banner-dot"></span>
        <div class="sp-banner-text">
          <div class="sp-banner-title">{{ overall.text }}</div>
          <div class="sp-banner-sub">
            近 90 天整体可用性 <b>{{ data.uptime_90d || '100.00' }}%</b>
          </div>
        </div>
      </section>

      <!-- 组件 + 90 天可用性条 -->
      <section class="sp-card">
        <h2 class="sp-card-title">服务组件</h2>

        <div v-if="!components.length" class="sp-empty">暂未配置服务组件</div>

        <div v-for="c in components" :key="c.id" class="sp-comp">
          <div class="sp-comp-head">
            <div>
              <div class="sp-comp-name">{{ c.name }}</div>
              <div v-if="c.description" class="sp-comp-desc">{{
                c.description
              }}</div>
            </div>
            <span
              class="sp-chip"
              :class="`sp-tone-${COMP[c.status]?.level || 'ok'}`"
            >
              {{ COMP[c.status]?.text || '未知' }}
            </span>
          </div>

          <div class="sp-bars">
            <span
              v-for="d in c.history || []"
              :key="d.date"
              class="sp-bar"
              :class="`sp-bar-${barLevel(d.impact)}`"
              :title="`${d.date} · ${IMPACT_TEXT[barLevel(d.impact)]}`"
            ></span>
          </div>

          <div class="sp-bars-axis">
            <span>90 天前</span>
            <span class="sp-uptime">可用性 {{ c.uptime || '100.00' }}%</span>
            <span>今天</span>
          </div>
        </div>
      </section>

      <!-- 事件历史 -->
      <section class="sp-card">
        <h2 class="sp-card-title">近 90 天事件</h2>

        <div v-if="!incidents.length" class="sp-empty">近 90 天无故障记录</div>

        <article v-for="i in incidents" :key="i.id" class="sp-incident">
          <div class="sp-incident-head">
            <span class="sp-incident-title">{{ i.title }}</span>
            <span
              class="sp-chip"
              :class="i.status === 4 ? 'sp-tone-ok' : 'sp-tone-warn'"
            >
              {{ INCIDENT[i.status] || '进行中' }}
            </span>
            <span class="sp-chip sp-chip-plain">
              {{ i.incident_type === 2 ? '计划维护' : '故障' }}
            </span>
          </div>
          <div class="sp-incident-time">
            {{ i.started_at
            }}<template v-if="i.resolved_at"> → {{ i.resolved_at }}</template>
          </div>

          <!-- 进展是有时序的，用时间轴表达顺序而不是平铺 -->
          <ol v-if="parseUpdates(i.updates).length" class="sp-updates">
            <li
              v-for="(u, idx) in parseUpdates(i.updates)"
              :key="idx"
              class="sp-update"
            >
              <div class="sp-update-meta">
                <span class="sp-update-status">{{
                  INCIDENT[u.status] || '更新'
                }}</span>
                <span class="sp-update-at">{{ u.at }}</span>
              </div>
              <div class="sp-update-body">{{ u.content }}</div>
            </li>
          </ol>
        </article>
      </section>

      <footer class="sp-footer">本页面每分钟自动刷新</footer>
    </div>
  </div>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted, onBeforeUnmount } from 'vue';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';

  defineOptions({ name: 'PublicStatusPage' });

  interface DayImpact {
    date: string;
    impact: number;
  }
  interface Component {
    id: number;
    name: string;
    description?: string;
    status: number;
    uptime?: string;
    history?: DayImpact[];
  }

  const OVERALL: Record<number, { text: string; level: string }> = {
    1: { text: '所有系统运行正常', level: 'ok' },
    2: { text: '部分服务性能下降', level: 'warn' },
    3: { text: '部分服务出现故障', level: 'warn' },
    4: { text: '重大故障处理中', level: 'bad' },
    5: { text: '计划维护中', level: 'warn' }
  };
  const COMP: Record<number, { text: string; level: string }> = {
    1: { text: '正常', level: 'ok' },
    2: { text: '性能下降', level: 'warn' },
    3: { text: '部分故障', level: 'bad' },
    4: { text: '重大故障', level: 'bad' },
    5: { text: '维护中', level: 'warn' }
  };
  const INCIDENT: Record<number, string> = {
    1: '调查中',
    2: '已定位',
    3: '修复中',
    4: '已恢复'
  };
  const IMPACT_TEXT: Record<string, string> = {
    ok: '正常',
    warn: '轻微影响',
    bad: '服务中断'
  };

  const data = ref<any>({});
  const loading = ref(false);

  const components = computed<Component[]>(() => data.value.components || []);
  const incidents = computed<any[]>(() => data.value.incidents || []);
  const overall = computed(
    () => OVERALL[data.value.overall_status || 1] || OVERALL[1]
  );

  const barLevel = (impact: number) =>
    impact >= 2 ? 'bad' : impact === 1 ? 'warn' : 'ok';

  const parseUpdates = (raw: string) => {
    try {
      return JSON.parse(raw || '[]') as {
        at: string;
        status: number;
        content: string;
      }[];
    } catch {
      return [];
    }
  };

  const load = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<any>>('/v1/status');
      if (r.data.code === 0 && r.data.data) data.value = r.data.data;
    } catch {
      /* 公开页拿不到数据时保持上一次内容，不弹错打扰访客 */
    } finally {
      loading.value = false;
    }
  };

  // 故障期间访客往往会开着这个页面等恢复，不自动刷新就只能看着一屏过期数据。
  // 只在标签页可见时轮询：后台标签不产生请求，避免开一天的页面白白打后端。
  let timer: ReturnType<typeof setInterval> | undefined;
  const startPolling = () => {
    if (!timer) timer = setInterval(load, 60000);
  };
  const stopPolling = () => {
    if (timer) {
      clearInterval(timer);
      timer = undefined;
    }
  };
  const onVisibility = () => {
    if (document.hidden) {
      stopPolling();
    } else {
      load();
      startPolling();
    }
  };

  onMounted(() => {
    load();
    startPolling();
    document.addEventListener('visibilitychange', onVisibility);
  });
  onBeforeUnmount(() => {
    stopPolling();
    document.removeEventListener('visibilitychange', onVisibility);
  });
</script>

<style lang="scss" scoped>
  .sp-page {
    min-height: 100vh;
    padding: 48px 16px 64px;
    background: var(--el-bg-color-page);
  }

  .sp-wrap {
    max-width: 840px;
    margin: 0 auto;
  }

  // ---------- 页头 ----------
  .sp-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    margin-bottom: 20px;
  }

  .sp-brand {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .sp-brand-mark {
    width: 4px;
    height: 22px;
    background: var(--el-color-primary);
    border-radius: 2px;
  }

  .sp-brand-name {
    font-size: 20px;
    font-weight: 700;
    letter-spacing: 0.01em;
    color: var(--el-text-color-primary);
  }

  .sp-header-right {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .sp-updated {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }

  .sp-refresh {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    font-size: 14px;
    color: var(--el-text-color-secondary);
    cursor: pointer;
    background: transparent;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    transition:
      color 0.2s,
      border-color 0.2s;

    &:hover:not(:disabled) {
      color: var(--el-color-primary);
      border-color: var(--el-color-primary);
    }

    &:disabled {
      cursor: default;
      opacity: 0.6;
    }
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

  // ---------- 结论横幅 ----------
  // 用淡色底 + 状态点，而不是整块饱和色：饱和大色块在暗色主题下会过曝，
  // 也容易让"正常"这种常态显得过于喧闹。
  .sp-banner {
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 20px 22px;
    margin-bottom: 18px;
    background: var(--sp-bg);
    border: 1px solid var(--sp-border);
    border-radius: 10px;
  }

  .sp-banner-dot {
    flex: none;
    width: 12px;
    height: 12px;
    background: var(--sp-c);
    border-radius: 50%;
    box-shadow: 0 0 0 4px var(--sp-bg);
  }

  .sp-banner-title {
    font-size: 18px;
    font-weight: 600;
    color: var(--el-text-color-primary);
  }

  .sp-banner-sub {
    margin-top: 3px;
    font-size: 13px;
    color: var(--el-text-color-secondary);

    b {
      color: var(--el-text-color-primary);
      font-variant-numeric: tabular-nums;
    }
  }

  // ---------- 卡片 ----------
  .sp-card {
    padding: 20px 22px;
    margin-bottom: 16px;
    background: var(--el-bg-color-overlay);
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 10px;
  }

  .sp-card-title {
    margin: 0 0 16px;
    font-size: 14px;
    font-weight: 600;
    color: var(--el-text-color-primary);
  }

  // ---------- 组件 + 可用性条 ----------
  .sp-comp {
    padding: 16px 0;
    border-bottom: 1px solid var(--el-border-color-lighter);

    &:first-of-type {
      padding-top: 0;
    }

    &:last-child {
      padding-bottom: 0;
      border-bottom: none;
    }
  }

  .sp-comp-head {
    display: flex;
    gap: 12px;
    align-items: flex-start;
    justify-content: space-between;
    margin-bottom: 10px;
  }

  .sp-comp-name {
    font-size: 15px;
    font-weight: 500;
    color: var(--el-text-color-primary);
  }

  .sp-comp-desc {
    margin-top: 2px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  // 90 根柱子必须能在窄屏挤下，所以按 flex 等分而不是给固定宽度
  .sp-bars {
    display: flex;
    gap: 2px;
    height: 28px;
  }

  .sp-bar {
    flex: 1 1 0;
    min-width: 2px;
    border-radius: 2px;
    transition: opacity 0.15s;

    &:hover {
      opacity: 0.65;
    }

    &-ok {
      background: var(--el-color-success);
    }

    &-warn {
      background: var(--el-color-warning);
    }

    &-bad {
      background: var(--el-color-danger);
    }
  }

  // 窄屏下 90×(2px 柱 + 2px 间隙) 的最小宽度约 358px，会顶破卡片被 body 的
  // overflow-x: hidden 裁掉（最右边的「今天」反而先没）。收窄柱子和间隙让它挤下，
  // 再留 overflow-x: auto 兜底，保证极窄设备上还能横向滑到今天。
  @media screen and (max-width: 576px) {
    .sp-bars {
      gap: 1px;
      overflow-x: auto;
      -webkit-overflow-scrolling: touch;
    }

    .sp-bar {
      min-width: 1px;
    }
  }

  .sp-bars-axis {
    display: flex;
    align-items: center;
    justify-content: space-between;
    margin-top: 6px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  .sp-uptime {
    font-variant-numeric: tabular-nums;
  }

  // ---------- 事件 ----------
  .sp-incident {
    padding: 14px 0;
    border-bottom: 1px solid var(--el-border-color-lighter);

    &:first-of-type {
      padding-top: 0;
    }

    &:last-child {
      padding-bottom: 0;
      border-bottom: none;
    }
  }

  .sp-incident-head {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
  }

  .sp-incident-title {
    font-size: 15px;
    font-weight: 600;
    color: var(--el-text-color-primary);
  }

  .sp-incident-time {
    margin-top: 4px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }

  // 进展有先后顺序，用连线表达时序
  .sp-updates {
    padding: 0;
    margin: 10px 0 0;
    list-style: none;
  }

  .sp-update {
    position: relative;
    padding: 0 0 12px 16px;
    border-left: 1px solid var(--el-border-color-light);

    &:last-child {
      padding-bottom: 0;
      border-left-color: transparent;
    }

    &::before {
      position: absolute;
      top: 6px;
      left: -3px;
      width: 5px;
      height: 5px;
      content: '';
      background: var(--el-color-primary);
      border-radius: 50%;
    }
  }

  .sp-update-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: baseline;
  }

  .sp-update-status {
    font-size: 13px;
    font-weight: 600;
    color: var(--el-color-primary);
  }

  .sp-update-at {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }

  .sp-update-body {
    margin-top: 2px;
    font-size: 13px;
    line-height: 1.7;
    color: var(--el-text-color-regular);
  }

  // ---------- 通用 ----------
  .sp-chip {
    flex: none;
    padding: 2px 9px;
    font-size: 12px;
    font-weight: 500;
    color: var(--sp-c);
    background: var(--sp-bg);
    border-radius: 11px;
  }

  .sp-chip-plain {
    color: var(--el-text-color-secondary);
    background: var(--el-fill-color);
  }

  .sp-empty {
    padding: 8px 0;
    font-size: 13px;
    color: var(--el-text-color-placeholder);
  }

  .sp-footer {
    margin-top: 24px;
    font-size: 12px;
    color: var(--el-text-color-placeholder);
    text-align: center;
  }

  // 语义色收敛到变量，横幅/胶囊/圆点共用。
  // 不用 color-mix()：构建目标 chrome63 不支持，且 light-9 会随主题切换自适应。
  .sp-tone-ok {
    --sp-c: var(--el-color-success);
    --sp-bg: var(--el-color-success-light-9);
    --sp-border: var(--el-color-success-light-7);
  }

  .sp-tone-warn {
    --sp-c: var(--el-color-warning);
    --sp-bg: var(--el-color-warning-light-9);
    --sp-border: var(--el-color-warning-light-7);
  }

  .sp-tone-bad {
    --sp-c: var(--el-color-danger);
    --sp-bg: var(--el-color-danger-light-9);
    --sp-border: var(--el-color-danger-light-7);
  }
</style>
