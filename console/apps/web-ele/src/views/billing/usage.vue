<script lang="ts" setup>
import type { UsageRecord } from '#/api/usage';

import { onMounted, ref } from 'vue';

import { listUsageRecords } from '#/api/usage';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/**
 * 用量记录：按量计费的服务每个采集周期记一条用量（流量、带宽等），出账时按这些记录算钱。
 * 可以按指标编码筛。2026-12 从旧后台页（adm/views/resource/usage）改写成用户端写法，功能一样。
 */
const keyword = ref('');
/** 正在生效的筛选：输入框里改了字，按回车或点「查询」才算数 */
const applied = ref('');

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<UsageRecord>((p, l) => listUsageRecords(p, l, applied.value));

function search() {
  applied.value = keyword.value.trim();
  reset();
}

function clear() {
  keyword.value = '';
  search();
}

onMounted(load);

// 页签缓存：这页不看地址；切回来时悄悄重取当前这一页，筛选和页码不动
useTabPage(refresh);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('用量记录') }}</h1>
      <span class="sp"></span>
      <RouterLink class="sc-btn" to="/billing/bills">{{
        t('账单管理')
      }}</RouterLink>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <form class="us-bar" @submit.prevent="search">
        <div class="us-in">
          <input
            v-model="keyword"
            :aria-label="t('指标编码')"
            class="fm-input"
            :placeholder="t('指标编码')"
            type="text"
          />
          <button
            v-if="keyword"
            :aria-label="t('清空')"
            class="us-x"
            type="button"
            @click="clear"
          >
            ×
          </button>
        </div>
        <button class="sc-btn sc-btn--pri" type="submit">
          {{ t('查询') }}
        </button>
      </form>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards us-table" style="min-width: 860px">
          <thead>
            <tr>
              <th>ID</th>
              <th>{{ t('服务实例') }}</th>
              <th>{{ t('指标') }}</th>
              <th class="is-right">{{ t('用量') }}</th>
              <th>{{ t('单位') }}</th>
              <th>{{ t('计费状态') }}</th>
              <th>{{ t('开始') }}</th>
              <th>{{ t('结束') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rows" :key="r.id">
              <td class="sc-mono" data-label="ID">
                <span>{{ r.id }}</span>
              </td>
              <td class="c-main">
                {{ r.service_instance_name || `#${r.service_instance_id}` }}
              </td>
              <td :data-label="t('指标')">
                <span>{{ r.metric_name || r.metric_code }}</span>
              </td>
              <td class="is-right us-num" :data-label="t('用量')">
                <span>{{ r.usage_value }}</span>
              </td>
              <td :data-label="t('单位')">
                <span>{{ r.unit || '-' }}</span>
              </td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="
                    r.billing_status === 2 ? 'sc-hint--auto' : 'sc-hint--soon'
                  "
                >
                  {{ r.billing_status === 2 ? t('已计费') : t('未计费') }}
                </span>
              </td>
              <td :data-label="t('开始')">
                <span>{{ fmtDate(r.usage_start, true) }}</span>
              </td>
              <td :data-label="t('结束')">
                <span>{{ fmtDate(r.usage_end, true) }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img alt="" :src="iconUrl('icons-promo-6')" />
        <p>
          {{ applied ? t('这个指标下没有用量记录') : t('还没有用量记录') }}
        </p>
        <p v-if="!applied" class="sc-small">
          {{
            t('按量计费的服务产生用量后，会一条一条记在这里，出账时按它算钱。')
          }}
        </p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

<style scoped>
.us-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  padding: 16px 24px;
  border-bottom: 1px solid var(--sc-split);
}

.us-in {
  position: relative;
  width: 220px;
}

.us-in .fm-input {
  padding-right: 28px;
}

.us-x {
  position: absolute;
  top: 0;
  right: 0;
  width: 28px;
  height: 100%;
  font-size: 16px;
  line-height: 1;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
}

.us-num {
  font-variant-numeric: tabular-nums;
}

@media (width <= 640px) {
  .us-bar {
    padding: 12px 16px;
  }

  /* 卡片里实例名放最上面（电脑上第一列是 ID） */
  .us-table tr {
    display: flex;
    flex-direction: column;
  }

  .us-table td.c-main {
    order: -1;
  }

  .us-in {
    flex: 1;
    width: auto;
    min-width: 0;
  }
}
</style>
