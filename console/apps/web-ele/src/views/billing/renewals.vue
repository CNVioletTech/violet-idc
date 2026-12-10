<script lang="ts" setup>
import type { Instance } from '#/api/instance';

import { computed, onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import { listInstances, setAutoRenew } from '#/api/instance';
import { iconUrl } from '#/console/lines';
import {
  BILLING_TYPE,
  CYCLE,
  daysLeft,
  expireHint,
  fmtDate,
  STATE_TEXT,
  suspendReason,
  viewState,
} from '#/views/instance/parts/shared';

import RenewDialog from './parts/renew-dialog.vue';

/**
 * 续费管理：所有有到期日的服务按到期先后排，在这里续费、开关自动续费。
 * 已过期和快到期的排在最前面。
 */
type Filter = 'all' | 'expired' | 'soon';

const loading = ref(true);
const all = ref<Instance[]>([]);
const filter = ref<Filter>('all');
const target = ref<Instance | null>(null);
const dialog = ref(false);
const busy = ref<Set<number>>(new Set());

const TABS: Array<{
  key: Filter;
  test: (it: Instance) => boolean;
  text: string;
}> = [
  { key: 'all', test: () => true, text: '全部' },
  {
    key: 'soon',
    test: (it) => {
      const d = daysLeft(it.expire_at);
      return d !== null && d >= 0 && d <= 7;
    },
    text: '7 天内到期',
  },
  {
    key: 'expired',
    test: (it) => (daysLeft(it.expire_at) ?? 0) < 0,
    text: '已过期',
  },
];

const counts = computed(() =>
  Object.fromEntries(
    TABS.map((t) => [t.key, all.value.filter((r) => t.test(r)).length]),
  ),
);
const rows = computed(() =>
  all.value.filter((r) => TABS.find((t) => t.key === filter.value)!.test(r)),
);
/** 列出来的行里有没有写着暂停原因的：有的话表格放宽，免得「状态」一列多出来的字把别的列挤窄 */
const hasWhy = computed(() =>
  rows.value.some((it) => suspendReason(it) !== ''),
);

async function load() {
  loading.value = true;
  try {
    const { list } = await listInstances({ exclude_terminated: true });
    // 只有包周期的服务才需要续费；按到期时间从近到远排
    all.value = list
      .filter((it) => it.billing_type === 1 && it.expire_at)
      .toSorted(
        (a, b) =>
          new Date(a.expire_at).getTime() - new Date(b.expire_at).getTime(),
      );
  } catch {
    all.value = [];
  } finally {
    loading.value = false;
  }
}

function renew(it: Instance) {
  target.value = it;
  dialog.value = true;
}

async function toggleAuto(it: Instance) {
  if (busy.value.has(it.id)) return;
  const on = !it.auto_renew;
  busy.value = new Set(busy.value).add(it.id);
  try {
    await setAutoRenew(it.id, on);
    it.auto_renew = on ? 1 : 0;
    ElMessage.success(
      on ? `${it.name} 已开启自动续费` : `${it.name} 已关闭自动续费`,
    );
  } catch {
    /* 已提示 */
  } finally {
    const next = new Set(busy.value);
    next.delete(it.id);
    busy.value = next;
  }
}

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>续费管理</h1>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load">刷新</button>
    </header>

    <p class="rw-note">
      开启自动续费后，到期前会按当前续费价从余额扣款续一个周期；余额不够不会成功，会再提醒你。
    </p>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="t in TABS"
          :key="t.key"
          :aria-selected="filter === t.key"
          :class="{ on: filter === t.key }"
          role="tab"
          type="button"
          @click="filter = t.key"
        >
          {{ t.text }} {{ counts[t.key] }}
        </button>
      </div>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table
          class="sc-table"
          :style="{ minWidth: hasWhy ? '970px' : '860px' }"
        >
          <thead>
            <tr>
              <th>名称 / 编号</th>
              <th>商品</th>
              <th>状态</th>
              <th>计费方式</th>
              <th>到期</th>
              <th>自动续费</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="it in rows" :key="it.id">
              <td>
                <RouterLink class="rw-name" :to="`/instances/${it.id}`">
                  {{ it.name || `#${it.id}` }}
                </RouterLink>
                <div class="sc-mono sc-muted sc-small">
                  {{ it.instance_no }}
                </div>
              </td>
              <td>{{ it.product_name }}</td>
              <td>
                <span
                  class="sc-tag"
                  :class="`sc-tag--${viewState(it)}`"
                  :title="suspendReason(it) || undefined"
                >
                  {{ STATE_TEXT[viewState(it)] }}
                </span>
                <!-- 已暂停的写明原因（#100），和实例列表一样：管理员暂停的续费也恢复不了，在这里就让客户知道 -->
                <div
                  v-if="suspendReason(it)"
                  class="sc-muted sc-small rw-why"
                  :title="suspendReason(it)"
                >
                  {{ suspendReason(it) }}
                </div>
              </td>
              <td>
                {{ BILLING_TYPE[it.billing_type] }}
                {{ CYCLE[it.billing_cycle] ?? '' }}
              </td>
              <td>
                {{ fmtDate(it.expire_at) }}
                <span
                  v-if="expireHint(it)"
                  class="sc-hint"
                  :class="`sc-hint--${expireHint(it)!.kind}`"
                >
                  {{ expireHint(it)!.text }}
                </span>
              </td>
              <td>
                <button
                  :aria-checked="Boolean(it.auto_renew)"
                  :aria-label="`${it.name} 自动续费`"
                  class="rw-switch"
                  :class="{ on: it.auto_renew }"
                  :disabled="busy.has(it.id)"
                  role="switch"
                  type="button"
                  @click="toggleAuto(it)"
                ></button>
              </td>
              <td>
                <div class="pg-acts">
                  <!-- 开通中的（刚付款、还没开好）先不给续费：到期日开好以后才算数 -->
                  <button
                    class="sc-link"
                    :disabled="it.status === 0"
                    type="button"
                    @click="renew(it)"
                  >
                    续费
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-6')" alt="" />
        <p>
          {{ all.length === 0 ? '没有需要续费的服务' : '这个筛选下没有服务' }}
        </p>
      </div>
    </section>

    <RenewDialog v-model="dialog" :instance="target" />
  </div>
</template>

<style scoped>
.rw-note {
  margin-bottom: 12px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.rw-name {
  font-weight: 600;
  color: hsl(var(--foreground));
}

.rw-name:hover {
  color: hsl(var(--primary));
}

/* 暂停原因：固定 14 个字宽、最多两行（后端的几句固定说明都放得下），再长的截断 */
.rw-why {
  display: -webkit-box;
  width: 14em;
  margin-top: 2px;
  overflow: hidden;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}

.rw-switch {
  position: relative;
  width: 34px;
  height: 20px;
  padding: 0;
  vertical-align: middle;
  cursor: pointer;
  background: #c9ced8;
  border: 0;
  border-radius: 10px;
}

.rw-switch::after {
  position: absolute;
  top: 2px;
  left: 2px;
  width: 16px;
  height: 16px;
  content: '';
  background: #fff;
  border-radius: 50%;
  transition: left 0.15s;
}

.rw-switch.on {
  background: hsl(var(--primary));
}

.rw-switch.on::after {
  left: 16px;
}

.rw-switch:disabled {
  cursor: wait;
  opacity: 0.6;
}
</style>
