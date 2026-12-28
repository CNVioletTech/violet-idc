<script lang="ts" setup>
/**
 * 「从上游同步规格」的结果（2.6.3.4）。商品列表点「同步上游规格」以后弹出来的那一页用它，
 * 批量更新上游商品的结果里点「查看」也用它（那边没有规格数量那句汇总，也不给「再同步一次」）。
 *
 * 从上到下：
 *  1. 标红的：放开了但低于成本的、写重了又分不出哪条是站长定的（没有动，要他自己删）；
 *  2. 这次按上游成本价补上的，按方案成表，每行一个「去计价页」；整项重写的标红并列出原来的价；
 *  3. 先没放开的：要到计价页补价的写明填什么；只是没读到价的给「再同步一次」；
 *  4. 已经自动收成一条的写重项；
 *  5. 后端的原话，一条不落。
 * 怎么整理见 admin/sync-specs-result.ts。
 */
import type { SpecHold, SyncSpecsResult } from '#/admin/sync-specs-result';

import { computed } from 'vue';

import { ElAlert, ElButton, ElTable, ElTableColumn, ElTag } from 'element-plus';

import { t } from '#/admin/kit';
import {
  buildSyncSpecsView,
  planLabel,
  pricingPageTo,
  specLabel,
} from '#/admin/sync-specs-result';

const props = defineProps<{
  /** 这个商品的编号：「去计价页」要用 */
  productId: number;
  result: null | SyncSpecsResult | undefined;
  /** 正在再同步 */
  retrying?: boolean;
  /** 给不给「再同步一次」的按钮（批量结果里不给，写一句怎么做） */
  showRetry?: boolean;
}>();
defineEmits<{ retry: [] }>();

const view = computed(() => buildSyncSpecsView(props.result));
const pricingTo = computed(() => pricingPageTo(props.productId));

/** 单个同步才有的那句汇总：同步了几项规格、几条组合规则、生成了几项档位计价 */
const summary = computed(() => {
  const r = props.result;
  if (!r || r.synced === undefined) return '';
  let msg = t('已从上游同步 {v1} 项规格', { v1: r.synced ?? 0 });
  if (Number(r.rules ?? 0) > 0) msg += t('、{n} 条组合规则', { n: r.rules });
  if (Number(r.priced ?? 0) > 0) {
    msg += t('，并按上游价生成 {n} 项档位计价（成本价）', { n: r.priced });
  }
  return msg;
});

/** 到计价页补价时两个数量怎么填 */
function fillHint(h: SpecHold) {
  if (!h.value && !h.value_end) return t('整个规格还没有价');
  if (!h.value_end) {
    return t('计价项的「起始数量」填 {v1}，「结束数量」留空', { v1: h.value });
  }
  return t('计价项的「起始数量」填 {v1}，「结束数量」填 {v2}', {
    v1: h.value,
    v2: h.value_end,
  });
}
</script>

<template>
  <div class="ssr">
    <p v-if="summary" class="ssr-summary">{{ summary }}</p>

    <!-- 1. 标红的 -->
    <ElAlert
      v-if="view.belowCost.length > 0"
      class="ssr-block"
      :closable="false"
      data-ssr="below-cost"
      show-icon
      type="error"
    >
      <template #title>
        {{
          t('低于成本：这次放开的数量，按你现在写的价卖会亏（{v1} 处）', {
            v1: view.belowCost.length,
          })
        }}
      </template>
      <ul class="ssr-list">
        <li v-for="(b, i) in view.belowCost" :key="i">
          <b>{{ planLabel(b.plan_name, b.cycle_name) }}</b>
          · {{ specLabel(b.spec_name, b.range) }}：{{
            t('买 {v1} 时这一项收 {v2}，上游成本是 {v3}', {
              v1: b.quantity,
              v2: b.price,
              v3: b.cost,
            })
          }}
          <RouterLink class="ssr-link" target="_blank" :to="pricingTo">
            {{ t('去计价页') }}
          </RouterLink>
        </li>
      </ul>
      <div class="ssr-note">{{ t('价没有替你改，请到计价页核对。') }}</div>
    </ElAlert>
    <ElAlert
      v-if="view.unresolved.length > 0"
      class="ssr-block"
      :closable="false"
      data-ssr="unresolved"
      show-icon
      type="error"
    >
      <template #title>
        {{
          t('同一项的价写重了，分不出哪条是你定的，没有动（{v1} 处）', {
            v1: view.unresolved.length,
          })
        }}
      </template>
      <ul class="ssr-list">
        <li v-for="(d, i) in view.unresolved" :key="i">
          <b>{{ planLabel(d.plan_name, d.cycle_name) }}</b>
          · {{ specLabel(d.spec_name, d.range) }}：{{
            t('现在在用的是 {v1}', { v1: d.kept })
          }}<template v-if="(d.removed ?? []).length > 0"
            >；{{
              t('另外还有 {v1}', { v1: (d.removed ?? []).join('、') })
            }}</template
          >
          <RouterLink class="ssr-link" target="_blank" :to="pricingTo">
            {{ t('去计价页') }}
          </RouterLink>
        </li>
      </ul>
      <div class="ssr-note">{{ t('请到计价页把多余的那几条删掉。') }}</div>
    </ElAlert>

    <!-- 2. 按上游成本价补上的 -->
    <section
      v-if="view.costGroups.length > 0"
      class="ssr-block"
      data-ssr="cost"
    >
      <h4 class="ssr-title">
        {{ t('这次按上游成本价补上的，请到计价页改成你的售价') }}
      </h4>
      <p v-if="view.rewritten > 0" class="ssr-danger">
        {{
          t(
            '标红的 {v1} 项是旧版写的老价，和现在的规格对不上，已经整项重写：这一项你改过的售价没有保留，原来的价列在旁边，请照着核对。',
            { v1: view.rewritten },
          )
        }}
      </p>
      <div v-for="g in view.costGroups" :key="g.planId" class="ssr-group">
        <div class="ssr-plan">
          {{ t('方案') }}：{{ planLabel(g.planName, g.cycleName) }}
        </div>
        <ElTable
          border
          :data="g.rows"
          :row-class-name="
            ({ row }: any) => (row.danger ? 'ssr-row-danger' : '')
          "
          size="small"
        >
          <ElTableColumn :label="t('规格')" min-width="110">
            <template #default="{ row }">{{ row.spec_name }}</template>
          </ElTableColumn>
          <ElTableColumn :label="t('档位 / 数量段')" min-width="110">
            <template #default="{ row }">
              {{ row.range || t('整个规格') }}
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('补的成本价')" min-width="150">
            <template #default="{ row }">
              <span>{{ row.price || '—' }}</span>
              <div v-if="row.old_price" class="ssr-old">
                {{ t('原来的价：{v1}', { v1: row.old_price }) }}
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('怎么来的')" min-width="120">
            <template #default="{ row }">
              <ElTag
                disable-transitions
                size="small"
                :type="row.danger ? 'danger' : 'info'"
              >
                {{ t(row.title) }}
              </ElTag>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('操作')" width="96">
            <template #default>
              <RouterLink class="ssr-link" target="_blank" :to="pricingTo">
                {{ t('去计价页') }}
              </RouterLink>
            </template>
          </ElTableColumn>
        </ElTable>
      </div>
    </section>

    <!-- 3. 先没放开的 -->
    <section
      v-if="view.heldToPrice.length + view.heldRetry.length > 0"
      class="ssr-block"
      data-ssr="held"
    >
      <h4 class="ssr-title">
        {{ t('上游有、这次先没放开的（放开就会按 0 元或低一档卖）') }}
      </h4>
      <div
        v-for="(hold, i) in view.heldToPrice"
        :key="`p${i}`"
        class="ssr-hold"
      >
        <div>
          <b>{{ specLabel(hold.spec_name, hold.range) }}</b>
          <ElTag
            class="ssr-gap"
            disable-transitions
            size="small"
            type="warning"
          >
            {{ t('要先配价') }}
          </ElTag>
        </div>
        <ul class="ssr-list">
          <li v-for="p in hold.plans" :key="p.plan_id">
            {{ planLabel(p.plan_name, p.cycle_name) }}：{{ p.reason }}
          </li>
        </ul>
        <div class="ssr-note">
          {{
            t('怎么办：到计价页给上面的方案补上这一项的价，再同步一次就放开。')
          }}
          {{ fillHint(hold) }}。
          <RouterLink class="ssr-link" target="_blank" :to="pricingTo">
            {{ t('去计价页') }}
          </RouterLink>
        </div>
      </div>
      <div v-for="(hold, i) in view.heldRetry" :key="`r${i}`" class="ssr-hold">
        <div>
          <b>{{ specLabel(hold.spec_name, hold.range) }}</b>
          <ElTag class="ssr-gap" disable-transitions size="small" type="info">
            {{ t('这次没读到价') }}
          </ElTag>
        </div>
        <ul class="ssr-list">
          <li v-for="p in hold.plans" :key="p.plan_id">
            {{ planLabel(p.plan_name, p.cycle_name) }}：{{ p.reason }}
          </li>
        </ul>
        <div class="ssr-note">
          {{
            showRetry
              ? t(
                  '怎么办：不用配价。等上面的原因处理好（上游恢复、补上汇率），再同步一次就补上。',
                )
              : t(
                  '怎么办：不用配价。等上面的原因处理好，到商品列表点这个商品的「同步上游规格」再同步一次就补上。',
                )
          }}
        </div>
      </div>
      <ElButton
        v-if="showRetry && view.heldRetry.length > 0"
        :loading="retrying"
        size="small"
        type="primary"
        @click="$emit('retry')"
      >
        {{ t('再同步一次') }}
      </ElButton>
    </section>

    <!-- 4. 已经自动收成一条的 -->
    <section
      v-if="view.resolved.length > 0"
      class="ssr-block"
      data-ssr="resolved"
    >
      <h4 class="ssr-title">{{ t('同一项的价写重了，已收成一条') }}</h4>
      <ul class="ssr-list">
        <li v-for="(d, i) in view.resolved" :key="i">
          {{ planLabel(d.plan_name, d.cycle_name) }} ·
          {{ specLabel(d.spec_name, d.range) }}：{{
            t('留下 {v1}', { v1: d.kept })
          }}<template v-if="(d.removed ?? []).length > 0"
            >，{{
              t('删掉 {v1}', { v1: (d.removed ?? []).join('、') })
            }}</template
          ><template v-else>{{ t('（几条一样，留了一条）') }}</template>
        </li>
      </ul>
    </section>

    <!-- 5. 原话 -->
    <section
      v-if="view.warnings.length > 0"
      class="ssr-block"
      data-ssr="warnings"
    >
      <h4 class="ssr-title">
        {{
          view.todo > 0
            ? t('同步时的全部提示（上面表里的内容这里也各有一句）')
            : t('同步时的提示')
        }}
      </h4>
      <ul class="ssr-list">
        <li v-for="(w, i) in view.warnings" :key="i">{{ w }}</li>
      </ul>
    </section>
  </div>
</template>

<style scoped>
.ssr {
  font-size: 13px;
  line-height: 1.7;
  overflow-wrap: anywhere;
}

.ssr-summary {
  margin: 0 0 12px;
}

.ssr-block {
  margin-bottom: 16px;
}

.ssr-title {
  margin: 0 0 8px;
  font-size: 14px;
  font-weight: 600;
}

.ssr-danger {
  margin: 0 0 8px;
  color: var(--el-color-danger);
}

.ssr-group + .ssr-group {
  margin-top: 12px;
}

.ssr-plan {
  margin-bottom: 4px;
  color: var(--el-text-color-regular);
}

.ssr-list {
  padding-left: 18px;
  margin: 4px 0 0;
}

.ssr-note {
  margin-top: 4px;
  color: var(--el-text-color-secondary);
}

.ssr-old {
  font-size: 12px;
  color: var(--el-color-danger);
}

.ssr-link {
  margin-left: 6px;
  color: var(--el-color-primary);
  white-space: nowrap;
}

.ssr-gap {
  margin-left: 6px;
}

.ssr-hold {
  padding: 8px 10px;
  margin-bottom: 8px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 4px;
}

.ssr :deep(.ssr-row-danger) {
  --el-table-tr-bg-color: var(--el-color-danger-light-9);
}
</style>
