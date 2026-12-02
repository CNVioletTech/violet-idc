<script lang="ts" setup>
import type { Activity, ActivityGroup } from '#/api/activity';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ACTOR_TYPES,
  actorText,
  listActivities,
  listActivityGroups,
} from '#/api/activity';
import { lineQuery } from '#/api/instance';
import {
  groupIconUrl,
  iconUrl,
  instancePath,
  lineGroups,
  lineTitleOf,
  useLine,
} from '#/console/lines';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import { fmtDate } from './parts/shared';

/**
 * 操作记录：实例上做过的操作（开关机、重装、快照、过户……），新的在前。
 * 两个地方用这一页：
 *  - 每条业务线下面的「操作记录」（/<业务线>/activities）：只看这条线的（各个开通渠道合在一起）；
 *  - 账号中心的「操作记录」（/account/activities）：所有实例的，可以再按业务线筛。
 *
 * 客户自助续费、升降配走订单，不在这里，页面上有一句说明指到订单页。
 * 地址上带 ?instance=实例ID 时只看这一台（实例详情的「查看全部」这样进来）。
 */
const route = useRoute();
const router = useRouter();
const { group: line } = useLine();
/** 挂在某条业务线下面的那一页：业务线已经定了，不能再选 */
const scoped = computed(() => Boolean(line.value?.instanceLine));

const groups = ref<ActivityGroup[]>([]);
const filter = reactive({
  actor: '',
  end: '',
  group: '',
  /** 汇总页选的业务线（key），空是全部 */
  line: '',
  start: '',
});
const instanceId = computed(() => Number(route.query.instance) || 0);

const lineOptions = computed(() =>
  lineGroups.value.filter((g) => g.instanceLine),
);
/** 按业务线筛的参数：本页挂在哪条线下就是那条，汇总页看选的 */
const lineParams = () => {
  const key = scoped.value ? line.value!.key : filter.line;
  return key ? lineQuery(key) : {};
};

const { limit, load, loading, page, reset, rows, total } = usePaged<Activity>(
  (p, l) =>
    listActivities(p, l, {
      actor_type: filter.actor,
      end: filter.end,
      group: filter.group,
      ...lineParams(),
      service_instance_id: instanceId.value,
      start: filter.start,
    }),
);

/* ---------- 时间范围：几个常用的，加自己选 ---------- */
const pad = (n: number) => String(n).padStart(2, '0');
const ymd = (d: Date) =>
  `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const RANGES = [
  { days: 0, text: '全部时间' },
  { days: 1, text: '今天' },
  { days: 7, text: '近 7 天' },
  { days: 30, text: '近 30 天' },
];
/** 现在选的是哪个常用范围；自己改过日期就哪个都不是（-1） */
const range = ref(0);
function pickRange(days: number) {
  range.value = days;
  if (days === 0) {
    filter.start = '';
    filter.end = '';
  } else {
    const now = new Date();
    filter.end = ymd(now);
    filter.start = ymd(new Date(now.getTime() - (days - 1) * 86_400_000));
  }
}
function onDateInput() {
  range.value = -1;
}
const dateProblem = computed(() =>
  filter.start && filter.end && filter.start > filter.end
    ? '开始日期不能晚于结束日期'
    : '',
);

watch(
  () => [filter.actor, filter.group, filter.line, filter.start, filter.end],
  () => {
    if (!dateProblem.value) reset();
  },
);
// 换了业务线（组件不重建）或换了要看的实例：筛选条件清掉重新取
watch(
  () => [line.value?.key, instanceId.value],
  () => {
    Object.assign(filter, {
      actor: '',
      end: '',
      group: '',
      line: '',
      start: '',
    });
    range.value = 0;
    reset();
  },
);

const filtered = computed(
  () =>
    Boolean(filter.actor || filter.group || filter.line || filter.start) ||
    Boolean(filter.end) ||
    instanceId.value > 0,
);

function clearInstance() {
  const { instance: _instance, ...rest } = route.query;
  router.replace({ path: route.path, query: rest });
}

/** 展开看请求参数的那一行 */
const openId = ref(0);
const paramsOf = (a: Activity) =>
  a.params && Object.keys(a.params).length > 0
    ? Object.entries(a.params).map(([k, v]) => ({
        k,
        v: typeof v === 'object' ? JSON.stringify(v) : String(v),
      }))
    : [];

const headIcon = computed(() =>
  line.value ? groupIconUrl(line.value) : iconUrl('icons-feature-2'),
);

onMounted(async () => {
  load();
  groups.value = await listActivityGroups();
});
</script>

<template>
  <div class="pg ac">
    <header class="pg-head">
      <img alt="" class="ac-ic" :src="headIcon" />
      <h1>操作记录</h1>
      <span class="sc-muted sc-small">
        {{ scoped ? line?.title : '所有实例' }}
      </span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load">刷新</button>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="ac-bar">
        <div class="ac-range" role="tablist">
          <button
            v-for="r in RANGES"
            :key="r.days"
            :aria-selected="range === r.days"
            :class="{ on: range === r.days }"
            role="tab"
            type="button"
            @click="pickRange(r.days)"
          >
            {{ r.text }}
          </button>
        </div>
        <label class="ac-date">
          <input
            v-model="filter.start"
            aria-label="开始日期"
            class="fm-input"
            type="date"
            @input="onDateInput"
          />
          <span class="sc-muted">至</span>
          <input
            v-model="filter.end"
            aria-label="结束日期"
            class="fm-input"
            type="date"
            @input="onDateInput"
          />
        </label>
        <select
          v-if="!scoped && lineOptions.length > 0"
          v-model="filter.line"
          aria-label="业务线"
          class="fm-input ac-select"
        >
          <option value="">全部业务</option>
          <option v-for="g in lineOptions" :key="g.key" :value="g.key">
            {{ g.title }}
          </option>
        </select>
        <select
          v-model="filter.group"
          aria-label="操作类型"
          class="fm-input ac-select"
        >
          <option value="">全部操作</option>
          <option v-for="g in groups" :key="g.key" :value="g.key">
            {{ g.label }}
          </option>
        </select>
        <select
          v-model="filter.actor"
          aria-label="操作人"
          class="fm-input ac-select"
        >
          <option value="">全部操作人</option>
          <option v-for="a in ACTOR_TYPES" :key="a.key" :value="a.key">
            {{ a.text }}
          </option>
        </select>
      </div>
      <p v-if="dateProblem" class="fm-err ac-note">{{ dateProblem }}</p>
      <p v-if="instanceId" class="ac-note">
        <span class="ac-chip">
          只看实例 #{{ instanceId }}
          <button
            aria-label="取消只看这一台"
            type="button"
            @click="clearInstance"
          >
            ×
          </button>
        </span>
      </p>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table" style="min-width: 860px">
          <thead>
            <tr>
              <th>时间</th>
              <th>实例</th>
              <th v-if="!scoped">业务</th>
              <th>操作</th>
              <th>结果</th>
              <th>操作人</th>
              <th>来源 IP</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="a in rows" :key="a.id">
              <tr>
                <td class="ac-time">{{ fmtDate(a.created_at, true) }}</td>
                <td>
                  <template v-if="a.instance.owned">
                    <RouterLink
                      class="ac-name"
                      :to="instancePath(a.instance.id, a.instance.product_line)"
                    >
                      {{ a.instance.name || `#${a.instance.id}` }}
                    </RouterLink>
                    <!-- 实例没有单独编号时后端拿名称顶上，和上一行一样就不重复显示 -->
                    <div
                      v-if="
                        a.instance.instance_no &&
                        a.instance.instance_no !== a.instance.name
                      "
                      class="sc-mono sc-muted sc-small"
                    >
                      {{ a.instance.instance_no }}
                    </div>
                  </template>
                  <template v-else>
                    <span class="sc-muted">#{{ a.instance.id }}</span>
                    <div class="sc-muted sc-small">已不在本账号名下</div>
                  </template>
                </td>
                <td v-if="!scoped">
                  {{ lineTitleOf(a.instance.product_line) || '其他' }}
                </td>
                <td>
                  {{ a.action_label || a.action }}
                  <button
                    v-if="paramsOf(a).length > 0"
                    class="sc-link sc-small ac-more"
                    type="button"
                    @click="openId = openId === a.id ? 0 : a.id"
                  >
                    {{ openId === a.id ? '收起' : '参数' }}
                  </button>
                  <div
                    v-if="a.result !== 'ok' && a.error"
                    class="sc-small ac-err"
                  >
                    {{ a.error }}
                  </div>
                </td>
                <td>
                  <span
                    class="sc-hint"
                    :class="
                      a.result === 'ok' ? 'sc-hint--auto' : 'sc-hint--expired'
                    "
                  >
                    {{ a.result === 'ok' ? '成功' : '失败' }}
                  </span>
                </td>
                <td>{{ actorText(a) }}</td>
                <td class="sc-mono">{{ a.ip }}</td>
              </tr>
              <tr v-if="openId === a.id" class="ac-params">
                <td :colspan="scoped ? 6 : 7">
                  <span v-for="p in paramsOf(a)" :key="p.k">
                    <i>{{ p.k }}</i
                    >{{ p.v }}
                  </span>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-feature-2')" alt="" />
        <p>{{ filtered ? '这个条件下没有操作记录' : '还没有操作记录' }}</p>
        <p v-if="!filtered" class="sc-small">
          开关机、重装系统、快照、过户这些操作做过之后会记在这里。
        </p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <p class="ac-foot sc-muted sc-small">
      续费、升级和降低配置是通过订单办的，不记在这里，请到
      <RouterLink class="sc-link" to="/billing/orders">订单管理</RouterLink>
      查看。
    </p>
  </div>
</template>

<style scoped>
.ac-ic {
  width: 28px;
  height: 28px;
  object-fit: contain;
}

.ac-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 12px;
}

.ac-range {
  display: inline-flex;
  padding: 2px;
  background: hsl(var(--muted) / 70%);
  border-radius: 6px;
}

.ac-range button {
  height: 28px;
  padding: 0 12px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.ac-range button.on {
  font-weight: 600;
  color: hsl(var(--foreground));
  background: hsl(var(--card));
  box-shadow: 0 1px 2px rgb(23 26 33 / 12%);
}

.ac-date {
  display: inline-flex;
  gap: 6px;
  align-items: center;
}

.ac-date .fm-input {
  width: 138px;
  min-height: 32px;
  padding: 3px 8px;
}

.ac-select {
  width: auto;
  min-width: 128px;
  min-height: 32px;
  padding: 3px 8px;
}

.ac-note {
  padding: 0 12px 10px;
}

.ac-chip {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 2px 4px 2px 10px;
  font-size: 12px;
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-radius: 99px;
}

.ac-chip button {
  width: 18px;
  height: 18px;
  line-height: 1;
  color: inherit;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 50%;
}

.ac-chip button:hover {
  background: hsl(var(--primary) / 16%);
}

.ac-time {
  white-space: nowrap;
}

.ac-name {
  font-weight: 600;
  color: hsl(var(--foreground));
}

.ac-name:hover {
  color: hsl(var(--primary));
}

.ac-more {
  margin-left: 6px;
  color: hsl(var(--muted-foreground));
}

.ac-err {
  color: #c62f2f;
  overflow-wrap: anywhere;
}

.ac-params td {
  padding-top: 6px;
  padding-bottom: 10px;
  font-size: 12px;
  background: hsl(var(--muted) / 35%);
}

.ac-params span {
  display: inline-block;
  margin-right: 16px;
  overflow-wrap: anywhere;
}

.ac-params i {
  margin-right: 6px;
  font-style: normal;
  color: hsl(var(--muted-foreground));
}

.ac-foot {
  margin-top: 10px;
}

@media (width <= 640px) {
  .ac-date {
    width: 100%;
  }

  .ac-date .fm-input,
  .ac-select {
    flex: 1;
    width: auto;
  }
}
</style>
