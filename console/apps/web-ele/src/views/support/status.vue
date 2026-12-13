<script lang="ts" setup>
import type { ServiceStatus } from '#/api/support-extra';

import { computed, onMounted, ref } from 'vue';

import { getServiceStatus } from '#/api/support-extra';
import { t } from '#/console/i18n';
import { useTabPage } from '#/console/tab-cache';
import { alt } from '#/views/public/alt';

/**
 * 服务状态（登录后菜单里的这一页）：整体结论、近 90 天可用性、各组件现在的状态、近期事件。
 * 数据和公开的 /status 页是同一个接口，这里只列结论，不画 90 天的小格子。
 */
const loading = ref(false);
const data = ref<ServiceStatus>({});

const overall = computed(() => data.value.overall_status ?? 1);
const components = computed(() => data.value.components ?? []);
const incidents = computed(() => data.value.incidents ?? []);

/** 整体结论：1 正常，2 性能下降，其余算中断 */
const OVERALL_TEXT = ['全部系统运行正常', '部分系统性能下降', '存在服务中断'];
/** 组件状态：1 正常，2 降级，其余算故障 */
const COMP_TEXT = ['正常', '降级', '故障'];
const KIND = ['ok', 'warn', 'err'];
const level = (status: number) => (status === 1 ? 0 : status === 2 ? 1 : 2);

async function load(quiet = false) {
  if (!quiet) loading.value = true;
  try {
    data.value = (await getServiceStatus(quiet)) ?? {};
  } catch {
    /* 取不到时留着上一次的内容；原因已由请求层提示 */
  } finally {
    loading.value = false;
  }
}

onMounted(() => load());
// 页签缓存：切回来时悄悄重取一次。这一页不看地址，不会跟着别的页签乱取数
useTabPage(() => load(true));
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('服务状态') }}</h1>
      <span class="sp"></span>
      <button class="sc-btn" :disabled="loading" type="button" @click="load()">
        {{ t('刷新') }}
      </button>
    </header>

    <section v-loading="loading" class="sc-card ss-card">
      <p
        class="sc-alert ss-overall"
        :class="`sc-alert--${KIND[level(overall)]}`"
        role="status"
      >
        <i
          aria-hidden="true"
          :class="`ss-dot ss-dot--${KIND[level(overall)]}`"
        ></i>
        <b>{{ t(OVERALL_TEXT[level(overall)]!) }}</b>
      </p>
      <p class="ss-sum">
        {{
          t('近 90 天可用性 {uptime}% · 更新于 {time}', {
            time: data.updated_at ?? '',
            uptime: data.uptime_90d ?? '100.00',
          })
        }}
      </p>

      <div v-if="components.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('组件') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('说明') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in components" :key="c.id">
              <td class="c-main">{{ c.name }}</td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="`ss-tag--${KIND[level(c.status)]}`"
                >
                  {{ alt('status', COMP_TEXT[level(c.status)]!) }}
                </span>
              </td>
              <td :data-label="t('说明')">
                <span>{{ c.description || '-' }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="ss-none">{{ t('暂无监控组件') }}</p>

      <template v-if="incidents.length > 0">
        <h2 class="ss-h">{{ t('近期事件') }}</h2>
        <div v-for="ic in incidents" :key="ic.id" class="ss-incident">
          <b>{{ ic.title }}</b>
          <p v-if="ic.content || ic.description">
            {{ ic.content || ic.description }}
          </p>
        </div>
      </template>
    </section>
  </div>
</template>

<style scoped>
.ss-card {
  padding: 24px;
}

.ss-overall {
  align-items: center;
  margin-bottom: 12px;
}

.ss-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.ss-dot--ok {
  background: var(--sc-ok);
}

.ss-dot--warn {
  background: var(--sc-warn);
}

.ss-dot--err {
  background: var(--sc-err);
}

.ss-sum {
  margin-bottom: 16px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.ss-tag--ok {
  color: var(--sc-ok);
  background: var(--sc-ok-bg);
  border-color: var(--sc-ok-bd);
}

.ss-tag--warn {
  color: var(--sc-warn);
  background: var(--sc-warn-bg);
  border-color: var(--sc-warn-bd);
}

.ss-tag--err {
  color: var(--sc-err);
  background: var(--sc-err-bg);
  border-color: var(--sc-err-bd);
}

.ss-none {
  padding: 24px 0;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.ss-h {
  margin: 24px 0 12px;
  font-size: 16px;
  font-weight: 600;
}

.ss-incident {
  padding: 12px 16px;
  margin-bottom: 8px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.ss-incident p {
  margin-top: 2px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  overflow-wrap: anywhere;
}

@media (width <= 640px) {
  .ss-card {
    padding: 16px 0 0;
  }

  .ss-overall,
  .ss-sum,
  .ss-h,
  .ss-incident {
    margin-right: 16px;
    margin-left: 16px;
  }
}
</style>
