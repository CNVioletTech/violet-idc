<script lang="ts" setup>
/**
 * 单个导入（「快速新建商品」向导里选「跟随上游」）的上游预览：哪些规格要导入后到计价页手填价格。
 * 后端 GET /v1/admin/products/upstream-preview 的 specs[] 从 3314649c 起带
 * needs_manual_price / manual_price_reason / manual_price_cycles（为 false 时三个键都不出，老后端也没有）。
 * 付费镜像、档位不是数值、上游没给某些周期的价……这些规格导入后在部分或全部周期里没有计价项，不填就等于白送。
 * 两个版本都有这个向导：这个组件不引商业版的源码。
 */
import { computed } from 'vue';

import { ElAlert, ElTag } from 'element-plus';

import { t } from '#/admin/kit';

interface PreviewCycle {
  cycle: number;
  cycle_name: string;
}
interface PreviewSpec {
  code: string;
  /** 缺价的本地周期编码；空 = 所有周期都缺 */
  manual_price_cycles?: number[];
  manual_price_reason?: string;
  name: string;
  needs_manual_price?: boolean;
}

defineOptions({ name: 'UpstreamManualPrice' });
const props = defineProps<{
  /** 预览里的周期（本地周期编码 → 名字） */
  cycles?: PreviewCycle[];
  specs?: PreviewSpec[];
}>();

/** 本地周期编码的叫法（和后端 localCycleNames 一样），预览的周期里找不到时用 */
const CYCLE_NAMES: Record<number, string> = {
  1: '月付',
  2: '季付',
  3: '半年付',
  4: '年付',
  5: '按小时',
};

const manual = computed(() =>
  (props.specs ?? []).filter((sp) => sp.needs_manual_price === true),
);
const cycleText = (sp: PreviewSpec) => {
  const names = (sp.manual_price_cycles ?? []).map(
    (c) =>
      props.cycles?.find((x) => x.cycle === c)?.cycle_name ||
      t(CYCLE_NAMES[c] ?? String(c)),
  );
  return names.length > 0 ? names.join('、') : t('所有周期');
};
</script>

<template>
  <ElAlert
    v-if="manual.length > 0"
    class="qc-manual"
    :closable="false"
    show-icon
    :title="
      t('有 {v1} 个规格要导入后到计价页手填价格，不填就等于白送', {
        v1: manual.length,
      })
    "
    type="error"
  >
    <div v-for="sp in manual" :key="sp.code" class="qc-manual-line">
      <ElTag disable-transitions size="small" type="danger">
        {{ t('要手填价格') }}
      </ElTag>
      <b>{{ sp.name }}（{{ sp.code }}）</b>
      {{ sp.manual_price_reason }}
      <span class="qc-manual-cycles">
        {{ t('缺价的周期：{v1}', { v1: cycleText(sp) }) }}
      </span>
    </div>
  </ElAlert>
</template>

<style scoped>
.qc-manual {
  margin-bottom: 8px;
}

.qc-manual-line {
  margin-top: 4px;
  line-height: 1.7;
}

.qc-manual-line :deep(.el-tag) {
  margin-right: 6px;
}

.qc-manual-cycles {
  margin-left: 6px;
  color: var(--el-text-color-secondary);
}
</style>
