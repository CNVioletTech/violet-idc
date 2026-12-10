<script lang="ts" setup>
import type { BatchKind } from '#/admin/product-ops';
import type { BatchResult } from '#/api/admin-products';

import { computed } from 'vue';

import { ElAlert, ElButton, ElTable, ElTableColumn } from 'element-plus';

import { KitModal, t } from '#/admin/kit';
import {
  batchSummary,
  instancesOfProduct,
  skippedInUse,
  skippedName,
  skipReason,
} from '#/admin/product-ops';

/**
 * 商品批量删除 / 批量上下架做完以后的结果（需求表 #16）：做成了几个、跳过了哪些、各是什么原因。
 * 批量删除时有实例在用的商品会被后端跳过——这里列出来，能一键把它们改成下架，也能点过去看是哪些实例。
 * 没有跳过的不弹这个窗口，列表页直接提示一句。两个版本都有，不引商业版的源码。
 */
defineOptions({ name: 'ProductBatchResult' });
const props = defineProps<{
  /** 正在把跳过的那几个下架 */
  busy?: boolean;
  /** 管理员能不能批量下架（「商品-批量上下架」权限点） */
  canOffline?: boolean;
  /** 管理员能不能看实例列表 */
  canSeeInstances?: boolean;
  kind: BatchKind;
  result: BatchResult | null;
}>();
const emit = defineEmits<{ offline: [ids: number[]] }>();
const open = defineModel<boolean>({ default: false });

const skipped = computed(() => props.result?.skipped ?? []);
const inUse = computed(() => (props.result ? skippedInUse(props.result) : []));
const title = computed(() =>
  props.kind === 'delete'
    ? t('批量删除结果')
    : props.kind === 'offline'
      ? t('批量下架结果')
      : t('批量上架结果'),
);
</script>

<template>
  <KitModal v-model="open" :title="title" width="600px">
    <template v-if="result">
      <ElAlert
        :closable="false"
        show-icon
        :title="batchSummary(kind, result, t)"
        :type="skipped.length > 0 ? 'warning' : 'success'"
      />
      <template v-if="skipped.length > 0">
        <p class="pbr-tip">
          {{
            kind === 'delete'
              ? t(
                  '下面这些没有删。有实例在用的商品不能删除：不想再卖可以改为下架，已有客户照常续费、升级降级。',
                )
              : t('下面这些没有处理：')
          }}
        </p>
        <ElTable border :data="skipped" max-height="320" size="small">
          <ElTableColumn
            :label="t('商品')"
            min-width="200"
            show-overflow-tooltip
          >
            <template #default="{ row }">{{ skippedName(row) }}</template>
          </ElTableColumn>
          <ElTableColumn :label="t('原因')" min-width="170">
            <template #default="{ row }">{{ skipReason(row, t) }}</template>
          </ElTableColumn>
          <ElTableColumn
            v-if="canSeeInstances && inUse.length > 0"
            align="center"
            :label="t('操作')"
            width="110"
          >
            <template #default="{ row }">
              <RouterLink
                v-if="row.reason === 'in_use'"
                class="pbr-link"
                :to="instancesOfProduct(row.id)"
                @click="open = false"
              >
                {{ t('查看实例') }}
              </RouterLink>
            </template>
          </ElTableColumn>
        </ElTable>
      </template>
    </template>
    <template #footer>
      <ElButton
        v-if="kind === 'delete' && canOffline && inUse.length > 0"
        :loading="busy"
        type="primary"
        @click="
          emit(
            'offline',
            inUse.map((s) => s.id),
          )
        "
      >
        {{ t('把在用的 {v1} 个下架', { v1: inUse.length }) }}
      </ElButton>
      <ElButton @click="open = false">{{ t('关闭') }}</ElButton>
    </template>
  </KitModal>
</template>

<style scoped>
.pbr-tip {
  margin: 12px 0 8px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--el-text-color-regular);
}

.pbr-link {
  color: var(--el-color-primary);
}

.pbr-link:hover {
  text-decoration: underline;
}
</style>
