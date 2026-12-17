<script lang="ts" setup>
/**
 * 从上游批量导入 · 第一步：选接入点（需求表 #3）。
 * 列出能批量导入的接入点（魔方 V10、老财务的接入点，和只填了全局配置的插件）；
 * 不能用的（插件没启用、接入点停用）置灰并写原因。选好点「读取上游目录」，目录由外面的页面去拉。
 */
import type { BatchEndpoint } from '#/api/admin-upstream-batch';

import { onMounted, ref } from 'vue';

import { ElAlert, ElButton, ElRadio, ElTag } from 'element-plus';

import { hasPermission, KitCard, t } from '#/admin/kit';
import { listBatchEndpoints } from '#/api/admin-upstream-batch';

defineOptions({ name: 'AdminBatchSource' });
const props = defineProps<{
  /** 外面正在读这个接入点的上游目录 */
  busy?: boolean;
  /** 读目录失败的原话 */
  error?: string;
  modelValue: BatchEndpoint | null;
}>();
const emit = defineEmits<{
  next: [];
  'update:modelValue': [value: BatchEndpoint | null];
}>();

const canEndpoints = hasPermission('admin:provisioner-endpoints:get');

const loading = ref(false);
const loadError = ref('');
const endpoints = ref<BatchEndpoint[]>([]);

/** 接入点 id 为 0 的是插件的全局配置，要连插件名一起才分得开 */
const keyOf = (e: BatchEndpoint | null) =>
  e ? `${e.plugin}#${e.endpoint_id}` : '';

async function load() {
  loading.value = true;
  loadError.value = '';
  try {
    endpoints.value = await listBatchEndpoints();
    const usable = endpoints.value.filter((e) => e.enabled);
    // 只有一个能用的：替管理员选上（还是要自己点下一步）
    if (!props.modelValue && usable.length === 1)
      emit('update:modelValue', usable[0]!);
  } catch (error: any) {
    loadError.value = error?.message || t('加载失败');
  } finally {
    loading.value = false;
  }
}

function pick(e: BatchEndpoint) {
  if (!e.enabled || props.busy) return;
  emit('update:modelValue', e);
}

onMounted(load);
</script>

<template>
  <KitCard :header="t('选一个上游')">
    <p class="ubs-sub">
      {{
        t(
          '把一个上游的商品连同分组、商品类型一起导进来，每个商品都建成「跟随上游」商品。现在支持魔方业务系统 V10 和老财务（魔方财务 3.x）；魔方 V10 只有魔方云、物理机商品能导。',
        )
      }}
    </p>
    <ElAlert
      v-if="loadError"
      class="ubs-alert"
      :closable="false"
      show-icon
      :title="loadError"
      type="error"
    >
      <ElButton size="small" @click="load">{{ t('再试') }}</ElButton>
    </ElAlert>
    <div v-loading="loading" class="ubs-list">
      <div
        v-for="e in endpoints"
        :key="keyOf(e)"
        class="ubs-item"
        :class="{
          'is-off': !e.enabled,
          'is-on': keyOf(e) === keyOf(modelValue),
        }"
        @click="pick(e)"
      >
        <ElRadio
          :disabled="!e.enabled || busy"
          :model-value="keyOf(modelValue)"
          :value="keyOf(e)"
        >
          <span class="ubs-name">{{ e.title }}</span>
        </ElRadio>
        <ElTag disable-transitions size="small" type="info">
          {{ e.plugin_title || e.plugin }}
        </ElTag>
        <span class="ubs-url">{{ e.base_url }}</span>
        <span v-if="e.endpoint_id === 0" class="ubs-note">
          {{ t('插件里填的全局配置（没建接入点）') }}
        </span>
        <span v-if="!e.enabled" class="ubs-why">
          {{ t('不能用：{v1}', { v1: e.reason || t('未启用') }) }}
        </span>
      </div>
      <div
        v-if="!loading && !loadError && endpoints.length === 0"
        class="ubs-empty"
      >
        <p>{{ t('没有能批量导入的接入点。') }}</p>
        <p class="ubs-sub">
          {{
            t(
              '先在「插件管理」启用「魔方业务系统(v10)上游」或「魔方财务(老财务)上游」，再建一个接入点、填上游地址和账号。',
            )
          }}
          <RouterLink v-if="canEndpoints" to="/deliver/endpoints">
            {{ t('去接入点') }}
          </RouterLink>
        </p>
      </div>
    </div>
    <ElAlert
      v-if="error"
      class="ubs-alert"
      :closable="false"
      show-icon
      :title="t('读取上游目录失败')"
      type="error"
    >
      {{ error }}
    </ElAlert>
    <div class="ubs-foot">
      <ElButton
        :disabled="!modelValue || !modelValue.enabled"
        :loading="busy"
        type="primary"
        @click="emit('next')"
      >
        {{ busy ? t('正在读取上游目录…') : t('读取上游目录') }}
      </ElButton>
      <span v-if="busy" class="ubs-sub">
        {{ t('第一次读要向上游取全部商品和分组，可能要十几秒。') }}
      </span>
    </div>
  </KitCard>
</template>

<style scoped>
.ubs-sub {
  margin: 0 0 12px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.ubs-alert {
  margin: 0 0 12px;
}

.ubs-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 56px;
}

.ubs-item {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  align-items: center;
  padding: 8px 14px;
  cursor: pointer;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
}

.ubs-item.is-on {
  background: var(--el-color-primary-light-9);
  border-color: var(--el-color-primary);
}

.ubs-item.is-off {
  cursor: not-allowed;
  background: var(--el-fill-color-light);
}

.ubs-item :deep(.el-radio) {
  height: auto;
  margin-right: 0;
}

.ubs-name {
  font-weight: 600;
}

.ubs-url,
.ubs-note {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.ubs-url {
  font-family: var(--el-font-family-mono, ui-monospace, monospace);
}

.ubs-why {
  font-size: 12px;
  color: var(--el-color-danger);
}

.ubs-empty {
  padding: 12px 0;
}

.ubs-empty p {
  margin: 0 0 6px;
}

.ubs-foot {
  display: flex;
  gap: 12px;
  align-items: center;
  margin-top: 16px;
}

.ubs-foot .ubs-sub {
  margin: 0;
}
</style>
