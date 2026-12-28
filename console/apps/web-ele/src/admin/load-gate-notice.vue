<script lang="ts" setup>
/**
 * 「数据没取到，不能保存」的提示条，配 utils/load-gate.ts 用：
 *
 *   <LoadGateNotice :failed="gate.failed.value" :reason="gate.error.value" @retry="reload" />
 *
 * 取数失败时显示，写明原因，给一个「重试」；取到了就不占地方。
 * 文字可以换（比如「权限没取到，不能保存」），不传就用通用那句。
 */
import { ElAlert, ElButton } from 'element-plus';

import { t } from '#/admin/kit';

defineProps<{
  /** 取数失败了（闸门的 failed） */
  failed: boolean;
  /** 失败的原因（闸门的 error），后端的原话 */
  reason?: string;
  /** 换一句标题；不传是「数据没取到，不能保存」 */
  title?: string;
}>();
defineEmits<{ retry: [] }>();
</script>

<template>
  <ElAlert
    v-if="failed"
    class="load-gate-notice"
    :closable="false"
    show-icon
    type="error"
  >
    <template #title>
      <span>{{ title || t('数据没取到，不能保存') }}</span>
      <ElButton
        class="load-gate-notice__retry"
        link
        type="primary"
        @click="$emit('retry')"
      >
        {{ t('重试') }}
      </ElButton>
    </template>
    <div v-if="reason" class="load-gate-notice__reason">{{ reason }}</div>
  </ElAlert>
</template>

<style scoped>
.load-gate-notice {
  margin-bottom: 12px;
}

.load-gate-notice__retry {
  margin-left: 8px;
  vertical-align: baseline;
}

.load-gate-notice__reason {
  overflow-wrap: anywhere;
}
</style>
