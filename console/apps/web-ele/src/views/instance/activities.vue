<script lang="ts" setup>
import type { Activity, ActivityGroup } from '#/api/activity';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import {
  ACTOR_TYPES,
  listActivities,
  listActivityGroups,
} from '#/api/activity';
import { lineQuery } from '#/api/instance';
import { t } from '#/console/i18n';
import {
  groupIconUrl,
  iconUrl,
  instancePath,
  lineGroups,
  lineTitleOf,
  useLine,
} from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import { activityAction, actorName, lt } from './activity-text';
import { fmtDate } from './parts/shared';

/**
 * 操作记录：实例上做过的操作（开关机、重装、快照、过户……），新的在前。
 * 两个地方用这一页：
 *  - 每条业务线下面的「操作记录」（/<业务线>/activities）：只看这条线的（各个开通渠道合在一起）；
 *  - 账号中心的「操作记录」（/account/activities）：所有实例的，可以再按业务线筛。
 *
 * 客户自助续费、升降配走订单，不在这里，页面上有一句说明指到订单页。
 * 地址上带 ?instance=实例ID 时只看这一台（实例详情的「查看全部」这样进来）。
 *
 * 文案走 t('中文原文')（console/i18n.ts）：常量表（RANGES、接口文件里的 ACTOR_TYPES）留中文原文，显示时再包 t()。
 * 操作名、操作类型的分组名是后端给的中文：词表里有的（开机、重装系统……）显示英文，没有的按原样。
 *
 * 页签缓存（console/tab-cache.ts）：每条线、账号中心各是一个页面实例，各记各的路径。
 * 页面被缓存着时全局地址在变，所以「挂在哪条线下」在打开时就定下，地址上的 ?instance= 也只认自己地址上的。
 */
const route = useRoute();
const router = useRouter();
const { group: routeLine } = useLine();
/** 这一页自己的业务线：打开时地址上的那条（账号中心那一页没有） */
const line = routeLine.value?.instanceLine ? routeLine.value : undefined;
/** 挂在某条业务线下面的那一页：业务线已经定了，不能再选 */
const scoped = Boolean(line);

const groups = ref<ActivityGroup[]>([]);
const filter = reactive({
  actor: '',
  end: '',
  group: '',
  /** 汇总页选的业务线（key），空是全部 */
  line: '',
  start: '',
});
const instanceId = ref(Number(route.query.instance) || 0);

const lineOptions = computed(() =>
  lineGroups.value.filter((g) => g.instanceLine),
);
/** 按业务线筛的参数：本页挂在哪条线下就是那条，汇总页看选的 */
const lineParams = () => {
  const key = line ? line.key : filter.line;
  return key ? lineQuery(key) : {};
};

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<Activity>((p, l) =>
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
    ? t('开始日期不能晚于结束日期')
    : '',
);

watch(
  () => [filter.actor, filter.group, filter.line, filter.start, filter.end],
  () => {
    if (!dateProblem.value) reset();
  },
);
// 页签缓存：切回来时悄悄重取当前这一页，筛选、页码、展开的那一行都不动
const { isMine } = useTabPage(refresh);
// 地址上的 ?instance= 变了（从实例详情的「查看全部」再进来，或者点了「取消只看这一台」）：只认自己地址上的
watch(
  () => route.query.instance,
  (v) => {
    if (isMine()) instanceId.value = Number(v) || 0;
  },
);
// 换了要看的实例：筛选条件清掉重新取
watch(instanceId, () => {
  Object.assign(filter, {
    actor: '',
    end: '',
    group: '',
    line: '',
    start: '',
  });
  range.value = 0;
  reset();
});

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

const headIcon = line ? groupIconUrl(line) : iconUrl('icons-feature-2');

/** 页脚那句话中间夹着一个链接：整句过词表，再按 {link} 拆成前后两段 */
const footText = computed(() =>
  t('续费、升级和降低配置是通过订单办的，不记在这里，请到{link}查看。').split(
    '{link}',
  ),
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
      <h1>{{ t('操作记录') }}</h1>
      <span class="sc-muted sc-small">
        {{ line ? t(line.title) : t('所有实例') }}
      </span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load">
        {{ t('刷新') }}
      </button>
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
            {{ t(r.text) }}
          </button>
        </div>
        <label class="ac-date">
          <input
            v-model="filter.start"
            :aria-label="t('开始日期')"
            class="fm-input"
            type="date"
            @input="onDateInput"
          />
          <span class="sc-muted">{{ t('至') }}</span>
          <input
            v-model="filter.end"
            :aria-label="t('结束日期')"
            class="fm-input"
            type="date"
            @input="onDateInput"
          />
        </label>
        <select
          v-if="!scoped && lineOptions.length > 0"
          v-model="filter.line"
          :aria-label="t('业务线')"
          class="fm-input ac-select"
        >
          <option value="">{{ t('全部业务') }}</option>
          <option v-for="g in lineOptions" :key="g.key" :value="g.key">
            {{ t(g.title) }}
          </option>
        </select>
        <select
          v-model="filter.group"
          :aria-label="t('操作类型')"
          class="fm-input ac-select"
        >
          <option value="">{{ t('全部操作') }}</option>
          <option v-for="g in groups" :key="g.key" :value="g.key">
            {{ t(g.label) }}
          </option>
        </select>
        <select
          v-model="filter.actor"
          :aria-label="t('操作人')"
          class="fm-input ac-select"
        >
          <option value="">{{ t('全部操作人') }}</option>
          <option v-for="a in ACTOR_TYPES" :key="a.key" :value="a.key">
            {{ lt(a.text) }}
          </option>
        </select>
      </div>
      <p v-if="dateProblem" class="fm-err ac-note">{{ dateProblem }}</p>
      <p v-if="instanceId" class="ac-note">
        <span class="ac-chip">
          {{ t('只看实例 #{id}', { id: instanceId }) }}
          <button
            :aria-label="t('取消只看这一台')"
            type="button"
            @click="clearInstance"
          >
            ×
          </button>
        </span>
      </p>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 860px">
          <thead>
            <tr>
              <th>{{ t('时间') }}</th>
              <th>{{ t('实例') }}</th>
              <th v-if="!scoped">{{ t('业务') }}</th>
              <th>{{ t('操作') }}</th>
              <th>{{ t('结果') }}</th>
              <th>{{ t('操作人') }}</th>
              <th>{{ t('来源 IP') }}</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="a in rows" :key="a.id">
              <tr>
                <td class="ac-time" :data-label="t('时间')">
                  <span>{{ fmtDate(a.created_at, true) }}</span>
                </td>
                <td :data-label="t('实例')">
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
                    <div class="sc-muted sc-small">
                      {{ t('已不在本账号名下') }}
                    </div>
                  </template>
                </td>
                <td v-if="!scoped" class="ac-time" :data-label="t('业务')">
                  <span>{{
                    t(lineTitleOf(a.instance.product_line) || '其他')
                  }}</span>
                </td>
                <td :data-label="t('操作')">
                  <span>
                    {{ activityAction(a) }}
                    <button
                      v-if="paramsOf(a).length > 0"
                      class="sc-link sc-small ac-more"
                      type="button"
                      @click="openId = openId === a.id ? 0 : a.id"
                    >
                      {{ openId === a.id ? t('收起') : t('参数') }}
                    </button>
                  </span>
                  <div
                    v-if="a.result !== 'ok' && a.error"
                    class="sc-small ac-err"
                  >
                    {{ a.error }}
                  </div>
                </td>
                <td class="c-state">
                  <span
                    class="sc-hint"
                    :class="
                      a.result === 'ok' ? 'sc-hint--auto' : 'sc-hint--expired'
                    "
                  >
                    {{ a.result === 'ok' ? t('成功') : t('失败') }}
                  </span>
                </td>
                <td :data-label="t('操作人')">
                  <span>{{ actorName(a) }}</span>
                </td>
                <td class="sc-mono" :data-label="t('来源 IP')">
                  <span>{{ a.ip || '—' }}</span>
                </td>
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
        <p>
          {{ filtered ? t('这个条件下没有操作记录') : t('还没有操作记录') }}
        </p>
        <p v-if="!filtered" class="sc-small">
          {{ t('开关机、重装系统、快照、过户这些操作做过之后会记在这里。') }}
        </p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <p class="ac-foot sc-muted sc-small">
      {{ footText[0]
      }}<RouterLink class="sc-link" to="/billing/orders">{{
        t('订单管理')
      }}</RouterLink
      >{{ footText[1] }}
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
  gap: 8px 12px;
  align-items: center;
  padding: 16px 24px;
}

/* 常用时间范围：Ant Design 连在一起的按钮组，选中的描主色边 */
.ac-range {
  display: inline-flex;
}

.ac-range button {
  position: relative;
  height: 32px;
  padding: 0 15px;
  margin-left: -1px;
  font-size: 14px;
  color: var(--sc-text);
  white-space: nowrap;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
}

.ac-range button:first-child {
  margin-left: 0;
  border-radius: var(--sc-radius) 0 0 var(--sc-radius);
}

.ac-range button:last-child {
  border-radius: 0 var(--sc-radius) var(--sc-radius) 0;
}

.ac-range button:hover {
  color: hsl(var(--primary) / 80%);
}

.ac-range button.on {
  z-index: 1;
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.ac-date {
  display: inline-flex;
  gap: 8px;
  align-items: center;
}

.ac-date .fm-input {
  width: 140px;
}

.ac-select {
  width: auto;
  min-width: 128px;
}

.ac-note {
  padding: 0 24px 12px;
}

.ac-chip {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 0 4px 0 8px;
  font-size: 12px;
  line-height: 20px;
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 6%);
  border: 1px solid hsl(var(--primary) / 30%);
  border-radius: var(--sc-radius);
}

.ac-chip button {
  width: 18px;
  height: 18px;
  line-height: 1;
  color: inherit;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: var(--sc-radius);
}

.ac-chip button:hover {
  background: hsl(var(--primary) / 12%);
}

.ac-time {
  white-space: nowrap;
}

.ac-name {
  color: hsl(var(--primary));
}

.ac-name:hover {
  color: hsl(var(--primary) / 80%);
}

.ac-more {
  margin-left: 6px;
}

.ac-err {
  color: var(--sc-err);
  overflow-wrap: anywhere;
}

.ac-params td {
  padding-top: 8px;
  padding-bottom: 12px;
  font-size: 12px;
  background: var(--sc-fill);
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
  margin-top: 12px;
}

@media (width <= 640px) {
  .ac-bar {
    padding: 12px 16px;
  }

  .ac-range {
    width: 100%;
  }

  .ac-range button {
    flex: 1;
    padding: 0 6px;
  }

  .ac-date {
    width: 100%;
  }

  .ac-date .fm-input,
  .ac-select {
    flex: 1;
    width: auto;
    min-width: 0;
  }

  .ac-note {
    padding: 0 16px 12px;
  }

  /* 卡片里：结果标签浮在右上角，时间那一行给它让出位置；展开的参数是这张卡片的下半截 */
  .sc-cards tr > td.ac-time:first-child {
    padding-right: 72px;
  }

  .sc-cards td.ac-time {
    white-space: normal;
  }

  .sc-cards tr.ac-params {
    padding-top: 0;
    border-top: 0;
  }

  .sc-cards tr.ac-params td {
    padding: 8px 12px;
  }

  .ac-foot {
    padding: 0 4px;
  }
}
</style>
