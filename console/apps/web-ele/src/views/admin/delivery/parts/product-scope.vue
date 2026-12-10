<script lang="ts" setup>
/**
 * 商品编辑里的「可售范围」页签（后台改造第三步一期）：勾这个商品能卖哪些线路、排选购页上的先后。
 * 接口见 smart 仓库 docs/route-frontend-api.md 第 2 节。
 *
 * - 已勾的线路逐条标出现在是否仍满足一期的开通位置限制，不满足的标红写原因（这几条客户下单会被拒）；
 * - 没勾的线路里不能勾的置灰写原因。后端的 eligible 是「在已保存的勾选上再勾它」算的：
 *   页面上取消了已保存的线路以后，原来不能勾的可能已经能勾了，这时放开让管理员勾，保存时后端再查；
 * - 保存被拒（73121 / 73122）时把是哪几条、为什么逐条列出来。
 * 只在商业版的两个迁移小工具（从规格生成线路、把已有实例归到线路）在 route-tools.vue，开源导出时整份删掉：
 * 这里按 glob 取，文件不在就不出那两个按钮。
 */
import type { Component } from 'vue';

import type {
  ProductScope,
  RouteCapabilities,
  ScopeCandidate,
  ScopeSelected,
} from '#/api/admin-routes';

import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import {
  ElAlert,
  ElButton,
  ElCheckbox,
  ElMessageBox,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { hasPermission, KitMessage, t } from '#/admin/kit';
import { routeToolsEnabled } from '#/admin/route-edition';
import { BUILTIN_LINE_NAMES, routeSaleState } from '#/admin/route-text';
import {
  getProductScope,
  listRoutes,
  reasonsOf,
  ROUTE_CODE,
  saveProductScope,
} from '#/api/admin-routes';

defineOptions({ name: 'AdminProductScope' });

const props = defineProps<{
  /**
   * 第几次打开（商品编辑弹窗每打开一次加一）。弹窗关掉不销毁内容，这个页签一直留着：
   * 同一个商品再打开时靠它重新取，不沿用上一次取到的勾选和没保存的改动。
   */
  openSeq?: number;
  productId: number;
}>();

const router = useRouter();

const can = {
  routes: hasPermission('admin:routes:get'),
  save: hasPermission('admin:products::routes:put'),
};

/** 迁移小工具（商业版）：开源导出时 route-tools.vue 整份删掉，glob 取不到就不出 */
const toolFiles = import.meta.glob('./route-tools.vue');
const RouteTools: Component | null = toolFiles['./route-tools.vue']
  ? defineAsyncComponent(toolFiles['./route-tools.vue'] as any)
  : null;
const caps = ref<null | RouteCapabilities>(null);
const toolsShown = computed(
  () => !!RouteTools && routeToolsEnabled(caps.value),
);

const loading = ref(false);
const saving = ref(false);
const loadError = ref('');
const scope = ref<null | ProductScope>(null);
/** 页面上现在勾的（有先后：选购页的显示顺序） */
const picked = ref<number[]>([]);
/** 保存被拒：标题 + 逐条原因 */
const saveError = ref<null | { reasons: string[]; title: string }>(null);

const savedIds = computed(() => (scope.value?.selected ?? []).map((s) => s.id));
const dirty = computed(
  () => JSON.stringify(picked.value) !== JSON.stringify(savedIds.value),
);
/** 取消了已保存的线路：后端给的「能不能勾」是按已保存的勾选算的，这时不一定准，放开让管理员勾 */
const relaxed = computed(() =>
  savedIds.value.some((id) => !picked.value.includes(id)),
);

const MODE_TEXT: Record<string, string> = {
  manual: '手工交付：不限可用区',
  same_zone: '同一个可用区，接入点和商品一致',
  v10_line: '魔方 V10 转售：线路要对得上商品的上游线路规格',
};

type Row = {
  /** 已保存的勾选里有它时，它现在还满不满足限制 */
  check?: Pick<ScopeSelected, 'ok' | 'reason'>;
} & ScopeCandidate;

const rows = computed<Row[]>(() => {
  const s = scope.value;
  if (!s) return [];
  const checks = new Map(s.selected.map((x) => [x.id, x]));
  const byId = new Map<number, Row>();
  // 已勾的也可能不在候选里（比如后来换了业务线）：用 selected 里的那一条补上
  for (const x of s.selected)
    byId.set(x.id, { ...x, eligible: x.ok, selected: true });
  for (const c of s.candidates) byId.set(c.id, { ...c });
  for (const [id, r] of byId) {
    const c = checks.get(id);
    if (c) r.check = { ok: c.ok, reason: c.reason };
  }
  const head = picked.value.map((id) => byId.get(id)).filter(Boolean) as Row[];
  const rest = [...byId.values()]
    .filter((r) => !picked.value.includes(r.id))
    .toSorted(
      (a, b) =>
        a.region_id - b.region_id ||
        a.zone_id - b.zone_id ||
        a.sort_order - b.sort_order ||
        a.id - b.id,
    );
  return [...head, ...rest];
});

const brokenCount = computed(
  () => (scope.value?.selected ?? []).filter((s) => !s.ok).length,
);

function isPicked(id: number) {
  return picked.value.includes(id);
}

/** 这一行能不能勾 */
function lockedOf(r: Row): boolean {
  if (!can.save) return true;
  if (isPicked(r.id) || r.check) return false;
  return !r.eligible && !relaxed.value;
}

function toggle(r: Row, on: boolean) {
  saveError.value = null;
  picked.value = on
    ? [...picked.value.filter((x) => x !== r.id), r.id]
    : picked.value.filter((x) => x !== r.id);
}

function move(r: Row, dir: -1 | 1) {
  const list = [...picked.value];
  const i = list.indexOf(r.id);
  const j = i + dir;
  if (i < 0 || j < 0 || j >= list.length) return;
  [list[i], list[j]] = [list[j]!, list[i]!];
  picked.value = list;
}

/** 第几次取：换了商品 / 重新打开后，先发的请求晚到的响应丢弃，不显示在别的商品下面 */
let loadSeq = 0;
async function load() {
  const mine = ++loadSeq;
  loading.value = true;
  loadError.value = '';
  saveError.value = null;
  try {
    const d = await getProductScope(props.productId);
    if (mine !== loadSeq) return;
    scope.value = d;
    picked.value = d.selected.map((s) => s.id);
  } catch (error: any) {
    if (mine !== loadSeq) return;
    scope.value = null;
    loadError.value = error?.message || t('加载失败');
  } finally {
    if (mine === loadSeq) loading.value = false;
  }
}

/** 本构建和后端有没有迁移小工具：线路列表接口带回 capabilities */
async function loadCaps() {
  if (!RouteTools || !can.routes) return;
  try {
    const d = await listRoutes({ limit: 1, page: 1 });
    caps.value = d.capabilities;
  } catch {
    caps.value = null;
  }
}

async function save() {
  if (picked.value.length === 0 && savedIds.value.length > 0) {
    try {
      await ElMessageBox.confirm(
        t(
          '一条都不勾，这个商品就回到改造前的样子：选购页不出现「可用区 / 线路」这一步，下单也不记线路。已经归在这些线路上的实例不受影响。',
        ),
        t('全部取消勾选'),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: t('确定'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  saving.value = true;
  saveError.value = null;
  // 保存途中换了商品 / 重新打开了：结果不写到现在显示的这一份上
  const at = loadSeq;
  try {
    const d = await saveProductScope(props.productId, picked.value);
    KitMessage.success(t('可售范围已保存'));
    if (at !== loadSeq) return;
    scope.value = d;
    picked.value = d.selected.map((s) => s.id);
  } catch (error: any) {
    if (at !== loadSeq) {
      KitMessage.error(error?.message || t('保存失败'));
      return;
    }
    const code = Number(error?.code);
    if (code === ROUTE_CODE.scopeRejected || code === ROUTE_CODE.scopeLine) {
      saveError.value = reasonsOf(error);
    } else {
      KitMessage.error(error?.message || t('保存失败'));
    }
  } finally {
    saving.value = false;
  }
}

function undo() {
  saveError.value = null;
  picked.value = [...savedIds.value];
}

function goRoutes(zoneId?: number) {
  router.push({
    path: '/deliver/routes',
    query: zoneId ? { zone: String(zoneId) } : {},
  });
}

const lineText = (key: string) => t(BUILTIN_LINE_NAMES[key] ?? key);

// 换了商品、或同一个商品重新打开：重新取（上一次没保存的勾选不留）
watch(
  () => [props.productId, props.openSeq] as const,
  ([id, seq], [oldId, oldSeq]) => {
    if (id && (id !== oldId || seq !== oldSeq)) load();
  },
);

onMounted(() => {
  load();
  loadCaps();
});
</script>

<template>
  <div v-loading="loading" class="ps">
    <ElAlert
      v-if="loadError"
      :closable="false"
      show-icon
      :title="loadError"
      type="error"
    />
    <template v-else-if="scope">
      <div class="ps-head">
        <span>
          {{ t('业务线') }}：<b>{{ lineText(scope.product.business_line) }}</b>
        </span>
        <span>
          {{ t('开通渠道') }}：<b>{{
            scope.product.provisioner || t('手工交付')
          }}</b>
        </span>
        <span v-if="scope.product.endpoint_id">
          {{ t('接入点') }}：<b>{{ scope.product.endpoint_title }}</b>
        </span>
        <span>
          {{ t('勾选规则') }}：<b>{{
            t(MODE_TEXT[scope.product.mode] ?? scope.product.mode)
          }}</b>
        </span>
      </div>

      <ElAlert class="ps-alert" :closable="false" type="info">
        <template #title>
          <b>{{ t('这一期的限制') }}</b>
        </template>
        <ul class="ps-list">
          <li>
            {{
              t(
                '机器仍按商品的开通参数开：线路这一期只决定能不能买、买的是哪条，并记在订单和实例上（开通位置跟随线路是二期）。',
              )
            }}
          </li>
          <li>
            {{
              t(
                '所以勾的线路要和机器实际开在哪对得上，否则保存会被拦下并说明原因；手工交付的商品不受可用区限制（人按订单上的线路去开机）。',
              )
            }}
          </li>
          <li>{{ scope.product.mode_help }}</li>
          <li>
            {{
              t(
                '一条都不勾 = 和改造前完全一样：选购页不出现「可用区 / 线路」这一步。线路不改价格，价格还是这个商品的计价方案。',
              )
            }}
          </li>
        </ul>
      </ElAlert>

      <ElAlert
        v-if="!scope.scope_ok"
        class="ps-alert"
        :closable="false"
        show-icon
        type="error"
      >
        <template #title>
          {{
            t(
              '已勾的线路里有 {v1} 条现在不满足开通位置限制（下面标红的）：客户选它们下单会被拒，选购页上置灰。',
              { v1: brokenCount },
            )
          }}
        </template>
        {{
          t(
            '多半是商品或可用区后来换了接入点。改回一致的接入点，或者取消勾选这几条后保存。',
          )
        }}
      </ElAlert>

      <ElAlert
        v-if="saveError"
        class="ps-alert"
        :closable="false"
        show-icon
        type="error"
      >
        <template #title>{{ t('没有保存：') }}{{ saveError.title }}</template>
        <ul class="ps-list">
          <li v-for="(r, i) in saveError.reasons" :key="i">{{ r }}</li>
        </ul>
      </ElAlert>

      <p v-if="relaxed && can.save" class="ps-relaxed">
        {{
          t(
            '你取消了已保存的线路：下面「不能勾」的原因是按已保存的勾选算的，现在可能已经不成立，所以先放开让你勾，保存时会再检查一遍。',
          )
        }}
      </p>

      <ElTable
        :data="rows"
        :empty-text="t('还没有适用这个商品业务线的线路')"
        :row-class-name="
          ({ row }: { row: Row }) =>
            row.check && !row.check.ok && isPicked(row.id)
              ? 'ps-row--bad'
              : isPicked(row.id)
                ? 'ps-row--on'
                : ''
        "
        row-key="id"
        size="small"
      >
        <ElTableColumn align="center" width="44">
          <template #default="{ row }: { row: Row }">
            <ElCheckbox
              :aria-label="t('勾选{v1}', { v1: row.name })"
              :disabled="lockedOf(row)"
              :model-value="isPicked(row.id)"
              @change="(v) => toggle(row, !!v)"
            />
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('线路')" min-width="150">
          <template #default="{ row }: { row: Row }">
            <b :class="{ 'ps-dim': lockedOf(row) && !isPicked(row.id) }">{{
              row.name
            }}</b>
            <span v-if="row.subtitle" class="ps-sub">
              · {{ row.subtitle }}</span
            >
            <div class="ps-sub">{{ row.code }}</div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('可用区')" min-width="150">
          <template #default="{ row }: { row: Row }">
            {{ row.region_name }} › {{ row.zone_name }}
            <div class="ps-sub">
              {{
                row.zone_endpoint_id
                  ? t('接入点：{v1}', { v1: row.zone_endpoint_title })
                  : t('可用区没绑接入点')
              }}
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('线路状态')" width="140">
          <template #default="{ row }: { row: Row }">
            <span :class="`ps-state--${routeSaleState(row).kind}`">{{
              t(routeSaleState(row).text)
            }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('能不能卖')" min-width="230">
          <template #default="{ row }: { row: Row }">
            <template v-if="isPicked(row.id)">
              <div v-if="row.check && !row.check.ok" class="ps-bad">
                <ElTag disable-transitions size="small" type="danger">
                  {{ t('已不满足限制') }}
                </ElTag>
                {{ row.check.reason }}
                <div class="ps-sub">
                  {{ t('客户选这条下单会被拒，选购页上置灰。') }}
                </div>
              </div>
              <span v-else-if="row.check" class="ps-ok">{{
                t('已勾，满足限制')
              }}</span>
              <span v-else class="ps-sub">{{ t('新勾的，保存时检查') }}</span>
            </template>
            <template v-else-if="!row.eligible">
              <span class="ps-sub">{{ row.reason }}</span>
            </template>
            <span v-else class="ps-sub">{{ t('可以勾') }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('选购页顺序')" align="center" width="110">
          <template #default="{ row }: { row: Row }">
            <template v-if="isPicked(row.id) && can.save">
              <ElButton
                :aria-label="t('上移')"
                :disabled="picked.indexOf(row.id) === 0"
                link
                @click="move(row, -1)"
              >
                ↑
              </ElButton>
              <span class="ps-sub">{{ picked.indexOf(row.id) + 1 }}</span>
              <ElButton
                :aria-label="t('下移')"
                :disabled="picked.indexOf(row.id) === picked.length - 1"
                link
                @click="move(row, 1)"
              >
                ↓
              </ElButton>
            </template>
            <span v-else-if="isPicked(row.id)" class="ps-sub">{{
              picked.indexOf(row.id) + 1
            }}</span>
          </template>
        </ElTableColumn>
      </ElTable>

      <div class="ps-foot">
        <span class="ps-sub">
          {{
            picked.length > 0
              ? t('已勾 {v1} 条线路', { v1: picked.length })
              : t('没勾线路：选购、下单、开通和改造前一样')
          }}
          <a
            v-if="can.routes"
            class="ps-link"
            href="#"
            @click.prevent="goRoutes()"
          >
            {{ t('去线路页新建或修改线路 →') }}
          </a>
        </span>
        <span class="ps-sp"></span>
        <component
          :is="RouteTools"
          v-if="toolsShown"
          :product="scope.product"
          :selected="scope.selected"
          @changed="load"
        />
        <template v-if="can.save">
          <ElButton :disabled="!dirty" @click="undo">{{
            t('撤销修改')
          }}</ElButton>
          <ElButton
            :disabled="!dirty"
            :loading="saving"
            type="primary"
            @click="save"
          >
            {{ t('保存可售范围') }}
          </ElButton>
        </template>
      </div>
    </template>
  </div>
</template>

<style scoped>
.ps {
  min-height: 160px;
}

.ps-head {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 18px;
  margin-bottom: 10px;
  font-size: 13px;
}

.ps-alert {
  margin-bottom: 10px;
}

.ps-list {
  padding-left: 18px;
  margin: 4px 0 0;
  line-height: 1.6;
}

.ps-sub {
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

.ps-dim {
  color: var(--el-text-color-secondary);
}

.ps-bad {
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-danger);
}

.ps-ok {
  font-size: 12px;
  color: var(--el-color-success);
}

.ps-relaxed {
  padding: 6px 10px;
  margin: 0 0 8px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-warning-dark-2);
  background: var(--el-color-warning-light-9);
  border-radius: 4px;
}

.ps-state--bad {
  color: var(--el-color-danger);
}

.ps-state--warn {
  color: var(--el-color-warning);
}

.ps-state--ok {
  color: var(--el-color-success);
}

.ps-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-top: 12px;
}

.ps-sp {
  flex: 1;
}

.ps-link {
  margin-left: 8px;
  color: var(--el-color-primary);
}

:deep(.ps-row--bad) {
  --el-table-tr-bg-color: var(--el-color-danger-light-9);
}

:deep(.ps-row--on) {
  --el-table-tr-bg-color: var(--el-color-primary-light-9);
}
</style>
