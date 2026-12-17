<script lang="ts" setup>
/**
 * 线路的两个迁移小工具（后台改造第三步一期），挂在商品编辑「可售范围」页签的底部：
 *  - 从规格生成线路：魔方 V10 转售商品，按「线路（line_id）」规格的选项各建一条线路并勾进可售范围；
 *  - 把已有实例归到线路：这个商品下还没归线路的实例，按规格里的上游线路对上商品勾的线路（只改标签，不碰远端）。
 * 都是先预览（只读）、确认后才写入；预览之后数据变了后端回 73151，提示重新预览。
 * 接口见 smart 仓库 docs/route-frontend-api.md 第 8 节。
 *
 * 归到线路以后保留天数按线路的算（后端 971cc1aa，对接说明 8.2）：已经过期 / 欠费暂停的实例如果超过了目标线路的
 * 保留天数，写入后下一轮出账就会被终止并删除上游机器，不可恢复。后端只在预览里标出来、不拦，所以这里逐台标红写原因、
 * 汇总用醒目的样式，确认写入前再二次确认；写入结果里有会被终止的台数时再说一次。
 *
 * 可售范围页签按 glob 取它。接口封装在 api/admin-route-tools.ts，英文词条在 adm/i18n/lang/en-route-tools.ts。
 */
import type { Region } from '#/api/admin-delivery';
import type {
  AssignItem,
  AssignPreview,
  FromSpecsPreview,
} from '#/api/admin-route-tools';
import type { ScopeProduct, ScopeSelected } from '#/api/admin-routes';

import { computed, ref } from 'vue';

import {
  ElAlert,
  ElButton,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElMessageBox,
  ElOption,
  ElOptionGroup,
  ElSelect,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { hasPermission, KitMessage, t } from '#/admin/kit';
import { listRegions } from '#/api/admin-delivery';
import {
  applyAssign,
  applyFromSpecs,
  previewAssign,
  previewFromSpecs,
  ROUTE_TOOL_CODE,
} from '#/api/admin-route-tools';
import { reasonsOf } from '#/api/admin-routes';

defineOptions({ name: 'AdminRouteTools' });
const props = defineProps<{
  product: ScopeProduct;
  selected: ScopeSelected[];
}>();
const emit = defineEmits<{ changed: [] }>();

const can = {
  assign: hasPermission('admin:route-assignments:preview:post'),
  assignWrite: hasPermission('admin:route-assignments:post'),
  fromSpecs: hasPermission('admin:products::routes:from-specs:preview:post'),
  fromSpecsWrite: hasPermission('admin:products::routes:from-specs:post'),
  regions: hasPermission('admin:regions:get'),
};

/** 只有魔方 V10 转售、带 line_id 规格、spec_map 映射了 line_id 的商品能生成（后端判成 v10_line） */
const fromSpecsShown = computed(
  () => can.fromSpecs && props.product.mode === 'v10_line',
);
/** 归实例要商品已经勾了线路 */
const assignShown = computed(() => can.assign && props.selected.length > 0);

/** 写入被拒时的提示（73151 预览之后数据变了 等） */
const stale = ref('');

function failOf(error: any): string {
  const code = Number(error?.code);
  if (code === ROUTE_TOOL_CODE.stale)
    return t(
      '预览之后数据变了（多了实例、线路有改动……），这次没有写入。请重新预览，看清楚再确认。',
    );
  return '';
}

/* ---------- 从规格生成线路 ---------- */
const specsOpen = ref(false);
const regions = ref<Region[]>([]);
const specsForm = ref({
  data_center_id: '',
  values: [] as string[],
  zone_id: 0,
});
const specsPreview = ref<FromSpecsPreview | null>(null);
/** 预览时用的请求体：写入时原样带上（token 绑着它） */
let specsBody: null | Record<string, unknown> = null;
/** 第一次预览列出来的全部 line_id 选项，给「只生成这几个」用 */
const specOptions = ref<Array<{ label: string; value: string }>>([]);
const specsBusy = ref('');
const specsError = ref<null | { reasons: string[]; title: string }>(null);

async function openFromSpecs() {
  specsOpen.value = true;
  specsPreview.value = null;
  specsError.value = null;
  stale.value = '';
  specOptions.value = [];
  specsForm.value = {
    data_center_id: '',
    values: [],
    zone_id: props.selected[0]?.zone_id ?? 0,
  };
  if (can.regions && regions.value.length === 0) {
    try {
      const d = await listRegions();
      regions.value = d.list;
    } catch {
      /* 取不到就只能选已勾线路所在的可用区 */
    }
  }
}

async function runSpecsPreview() {
  if (!specsForm.value.zone_id) {
    KitMessage.warning(t('请选择生成的线路挂在哪个可用区'));
    return;
  }
  const body = {
    zone_id: specsForm.value.zone_id,
    values: specsForm.value.values,
    ...(specsForm.value.data_center_id.trim()
      ? { data_center_id: specsForm.value.data_center_id.trim() }
      : {}),
  };
  specsBusy.value = 'preview';
  specsError.value = null;
  stale.value = '';
  try {
    const d = await previewFromSpecs(props.product.id, body);
    specsPreview.value = d;
    specsBody = body;
    if (specOptions.value.length === 0 || body.values.length === 0) {
      specOptions.value = d.items.map((i) => ({
        label: i.label,
        value: i.line_id,
      }));
    }
  } catch (error: any) {
    specsPreview.value = null;
    specsError.value = reasonsOf(error);
  } finally {
    specsBusy.value = '';
  }
}

async function applySpecs() {
  if (!specsPreview.value || !specsBody) return;
  specsBusy.value = 'apply';
  try {
    const d = await applyFromSpecs(props.product.id, {
      ...(specsBody as any),
      token: specsPreview.value.token,
    });
    KitMessage.success(
      t('新建 {v1} 条、复用 {v2} 条线路，已勾进可售范围', {
        v1: d.created?.length ?? 0,
        v2: d.reused?.length ?? 0,
      }),
    );
    specsOpen.value = false;
    emit('changed');
  } catch (error: any) {
    const why = failOf(error);
    if (why) {
      stale.value = why;
      specsPreview.value = null;
    } else {
      specsError.value = reasonsOf(error);
    }
  } finally {
    specsBusy.value = '';
  }
}

/* ---------- 把已有实例归到线路 ---------- */
const assignOpen = ref(false);
const assignRoute = ref(0);
const assignPreview = ref<AssignPreview | null>(null);
let assignBody: null | { product_id: number; route_id: number } = null;
const assignBusy = ref('');
const assignError = ref('');

const INSTANCE_STATUS: Record<number, string> = {
  0: '待开通',
  1: '运行中',
  2: '已暂停',
  3: '已过期',
};

/** 预览里写入后会被终止的台数（后端的汇总；老后端没有这个字段时按逐台的标记数） */
const willTerminate = computed(() => {
  const p = assignPreview.value;
  if (!p) return 0;
  return (
    p.will_terminate_count ?? p.items.filter((i) => i.will_terminate).length
  );
});
const assignRowClass = ({ row }: { row: AssignItem }) =>
  row.will_terminate ? 'rtool-row--danger' : '';

function openAssign() {
  assignOpen.value = true;
  assignRoute.value = 0;
  assignPreview.value = null;
  assignError.value = '';
  stale.value = '';
}

async function runAssignPreview() {
  const body = { product_id: props.product.id, route_id: assignRoute.value };
  assignBusy.value = 'preview';
  assignError.value = '';
  stale.value = '';
  try {
    assignPreview.value = await previewAssign(body);
    assignBody = body;
  } catch (error: any) {
    assignPreview.value = null;
    assignError.value = error?.message || t('预览失败');
  } finally {
    assignBusy.value = '';
  }
}

async function applyAssignNow() {
  if (!assignPreview.value || !assignBody) return;
  // 有实例写入后会被终止（不可恢复）：再问一次，不确认不写入
  if (willTerminate.value > 0) {
    try {
      await ElMessageBox.confirm(
        t(
          '这次要归的 {v1} 台实例里，有 {v2} 台已经过期或欠费暂停、超过了目标线路的保留天数：写入后下一轮出账就会把它们终止并删除上游机器，不可恢复。建议先处理这些实例（续费，或调大线路的保留天数）再写入。确定现在就写入吗？',
          { v1: assignPreview.value.items.length, v2: willTerminate.value },
        ),
        t('有 {v1} 台实例写入后会被终止', { v1: willTerminate.value }),
        {
          cancelButtonText: t('先不写入'),
          confirmButtonClass: 'el-button--danger',
          confirmButtonText: t('仍然写入'),
          type: 'error',
        },
      );
    } catch {
      return;
    }
  }
  assignBusy.value = 'apply';
  try {
    const d = await applyAssign({
      ...assignBody,
      token: assignPreview.value.token,
    });
    KitMessage.success(
      t('已把 {v1} 台实例归到线路，其中 {v2} 台顺带补上了可用区', {
        v1: d.assigned,
        v2: d.domain_filled,
      }),
    );
    assignOpen.value = false;
    emit('changed');
    // 写入的实例里有下一轮出账会被终止的：要管理员点了才关
    if ((d.will_terminate ?? 0) > 0) {
      ElMessageBox.alert(
        t(
          '已写入。其中 {v1} 台实例已经超过线路的保留天数，下一轮出账（到期处理每天 00:05、欠费处理每天 06:00，也可能被手动触发）就会被终止并删除上游机器，不可恢复。不想让它们被终止，请马上给这些实例续费，或调大线路的保留天数。',
          { v1: d.will_terminate },
        ),
        t('{v1} 台实例下一轮出账会被终止', { v1: d.will_terminate }),
        { confirmButtonText: t('知道了'), type: 'error' },
      ).catch(() => {});
    }
  } catch (error: any) {
    const why = failOf(error);
    if (why) {
      stale.value = why;
      assignPreview.value = null;
    } else {
      assignError.value = error?.message || t('写入失败');
    }
  } finally {
    assignBusy.value = '';
  }
}
</script>

<template>
  <span class="rtool">
    <ElButton v-if="fromSpecsShown" @click="openFromSpecs">
      {{ t('从规格生成线路') }}
    </ElButton>
    <ElButton v-if="assignShown" @click="openAssign">
      {{ t('把已有实例归到线路') }}
    </ElButton>

    <!-- 从规格生成线路 -->
    <ElDialog
      v-model="specsOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="t('从规格生成线路 · {v1}', { v1: product.name })"
      width="min(820px, 96vw)"
    >
      <p class="rtool-sub">
        {{
          t(
            '按这个商品「线路（line_id）」规格的选项，每个选项建一条线路（上游参数 line_id = 选项值），挂在下面选的可用区，并勾进可售范围（排在已勾的后面）。同一可用区里已有同样上游参数的线路直接复用，不重复建。先预览，确认后才写入。',
          )
        }}
      </p>
      <ElForm label-width="140px">
        <ElFormItem :label="t('挂在哪个可用区')" required>
          <ElSelect
            v-model="specsForm.zone_id"
            filterable
            :placeholder="t('选可用区')"
            style="width: 280px"
          >
            <ElOptionGroup v-for="r in regions" :key="r.id" :label="r.name">
              <ElOption
                v-for="z in r.zones"
                :key="z.id"
                :label="`${r.name} › ${z.name}`"
                :value="z.id"
              />
            </ElOptionGroup>
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="t('只生成这几个')">
          <ElSelect
            v-model="specsForm.values"
            clearable
            :disabled="specOptions.length === 0"
            multiple
            :placeholder="
              specOptions.length === 0
                ? t('先预览一次，列出全部选项')
                : t('不选 = 全部选项')
            "
            style="width: 420px"
          >
            <ElOption
              v-for="o in specOptions"
              :key="o.value"
              :label="`${o.label}（line_id=${o.value}）`"
              :value="o.value"
            />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="t('区域（data_center_id）')">
          <ElInput
            v-model="specsForm.data_center_id"
            :placeholder="t('可不填；填了一并写进每条线路')"
            style="width: 280px"
          />
          <div class="rtool-sub">
            {{
              t(
                '要在商品「区域」规格的选项里，且开通参数的 spec_map 映射了 data_center_id。',
              )
            }}
          </div>
        </ElFormItem>
      </ElForm>

      <ElAlert
        v-if="stale"
        class="rtool-alert"
        :closable="false"
        show-icon
        :title="stale"
        type="warning"
      />
      <ElAlert
        v-if="specsError"
        class="rtool-alert"
        :closable="false"
        show-icon
        type="error"
      >
        <template #title>{{ specsError.title }}</template>
        <ul v-if="specsError.reasons.length > 0" class="rtool-list">
          <li v-for="(r, i) in specsError.reasons" :key="i">{{ r }}</li>
        </ul>
      </ElAlert>

      <template v-if="specsPreview">
        <h4 class="rtool-h">
          {{
            t('预览：挂在「{v1}」，共 {v2} 条（只读，还没写入）', {
              v1: specsPreview.zone_name,
              v2: specsPreview.items.length,
            })
          }}
        </h4>
        <ElTable :data="specsPreview.items" row-key="line_id" size="small">
          <ElTableColumn :label="t('规格选项')" min-width="140">
            <template #default="{ row }">
              {{ row.label }}
              <span class="rtool-sub">line_id={{ row.line_id }}</span>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('做什么')" width="110">
            <template #default="{ row }">
              <ElTag
                disable-transitions
                size="small"
                :type="row.action === 'create' ? 'success' : 'info'"
              >
                {{ row.action === 'create' ? t('新建') : t('复用已有') }}
              </ElTag>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('线路名称 / 编码')" min-width="170">
            <template #default="{ row }">
              {{ row.name }}
              <div class="rtool-sub">{{ row.code }}</div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('上游参数')" min-width="150">
            <template #default="{ row }">
              <span class="rtool-sub">{{
                Object.entries(row.upstream_params)
                  .map(([k, v]) => `${k}=${v}`)
                  .join('、')
              }}</span>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('可售范围')" width="110">
            <template #default="{ row }">
              <span class="rtool-sub">{{
                row.already_selected ? t('已勾') : t('会勾上')
              }}</span>
            </template>
          </ElTableColumn>
        </ElTable>
        <ElAlert
          v-if="!specsPreview.scope_ok"
          class="rtool-alert"
          :closable="false"
          show-icon
          type="error"
        >
          <template #title>
            {{ t('这样勾进可售范围不满足开通位置限制，确认写入会被拒：') }}
          </template>
          <ul class="rtool-list">
            <li v-for="(p, i) in specsPreview.problems" :key="i">{{ p }}</li>
          </ul>
        </ElAlert>
      </template>

      <template #footer>
        <ElButton @click="specsOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="specsBusy === 'preview'" @click="runSpecsPreview">
          {{ specsPreview ? t('重新预览') : t('预览') }}
        </ElButton>
        <ElButton
          v-if="can.fromSpecsWrite"
          :disabled="!specsPreview || !specsPreview.scope_ok"
          :loading="specsBusy === 'apply'"
          type="primary"
          @click="applySpecs"
        >
          {{ t('确认写入') }}
        </ElButton>
      </template>
    </ElDialog>

    <!-- 把已有实例归到线路 -->
    <ElDialog
      v-model="assignOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="t('把已有实例归到线路 · {v1}', { v1: product.name })"
      width="min(860px, 96vw)"
    >
      <p class="rtool-sub">
        {{
          t(
            '只处理这个商品下还没归线路、没终止的实例（一次最多 5000 台）。只改标签、不碰远端：实例原来没有可用区的顺带补上。归上之后，这些实例开始受线路的续费 / 升级开关和保留天数约束。先预览，确认后才写入。',
          )
        }}
      </p>
      <ElForm label-width="100px">
        <ElFormItem :label="t('归到')">
          <ElSelect v-model="assignRoute" style="width: 420px">
            <ElOption
              :label="t('自动：按实例规格里的上游线路对上商品勾的线路')"
              :value="0"
            />
            <ElOption
              v-for="r in selected"
              :key="r.id"
              :label="
                t('都归到「{v1}」（{v2}）', { v1: r.name, v2: r.zone_name })
              "
              :value="r.id"
            />
          </ElSelect>
          <div class="rtool-sub">
            {{
              t(
                '选了某一条时，实例规格里的上游线路和它对不上的不归，列在「跳过」里。',
              )
            }}
          </div>
        </ElFormItem>
      </ElForm>

      <ElAlert
        v-if="stale"
        class="rtool-alert"
        :closable="false"
        show-icon
        :title="stale"
        type="warning"
      />
      <ElAlert
        v-if="assignError"
        class="rtool-alert"
        :closable="false"
        show-icon
        :title="assignError"
        type="error"
      />

      <template v-if="assignPreview">
        <h4 class="rtool-h">
          {{
            t('预览：会归 {v1} 台，跳过 {v2} 台（只读，还没写入）', {
              v1: assignPreview.items.length,
              v2: assignPreview.skipped.length,
            })
          }}
        </h4>
        <ElAlert
          v-if="willTerminate > 0"
          class="rtool-alert rtool-danger"
          :closable="false"
          show-icon
          type="error"
        >
          <template #title>
            {{
              t(
                '其中 {v1} 台写入后下一轮出账就会被终止并删除上游机器，不可恢复（下面标红的）。',
                { v1: willTerminate },
              )
            }}
          </template>
          <ul
            v-if="(assignPreview.notices ?? []).length > 0"
            class="rtool-list"
          >
            <li v-for="(n, i) in assignPreview.notices" :key="i">{{ n }}</li>
          </ul>
        </ElAlert>
        <ElTable
          class="rtool-table"
          :data="assignPreview.items"
          max-height="260"
          :row-class-name="assignRowClass"
          row-key="instance_id"
          size="small"
        >
          <ElTableColumn :label="t('实例')" min-width="170">
            <template #default="{ row }">
              {{ row.name }}
              <div class="rtool-sub">
                {{ row.instance_no || `#${row.instance_id}` }} ·
                {{ t(INSTANCE_STATUS[row.status] ?? String(row.status)) }}
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('归到线路')" min-width="140">
            <template #default="{ row }">
              {{ row.route_name }}
              <div class="rtool-sub">{{ row.zone_name }}</div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('按什么对上')" width="120">
            <template #default="{ row }">
              <span class="rtool-sub">{{ row.match || t('指定') }}</span>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('补可用区')" width="90">
            <template #default="{ row }">
              <span class="rtool-sub">{{
                row.set_domain ? t('补上') : '—'
              }}</span>
            </template>
          </ElTableColumn>
          <!-- 归上之后保留天数按线路的算：超过了的下一轮出账就会被终止 -->
          <ElTableColumn :label="t('归上之后')" min-width="200">
            <template #default="{ row }">
              <template v-if="row.will_terminate">
                <ElTag disable-transitions size="small" type="danger">
                  {{ t('会被终止') }}
                </ElTag>
                <div class="rtool-why">
                  {{ row.terminate_reason || t('超过了线路的保留天数') }}
                </div>
              </template>
              <span v-else-if="row.retain_days" class="rtool-sub">{{
                t('保留 {v1} 天', { v1: row.retain_days })
              }}</span>
              <span v-else class="rtool-sub">—</span>
            </template>
          </ElTableColumn>
        </ElTable>
        <template v-if="assignPreview.skipped.length > 0">
          <h4 class="rtool-h">{{ t('跳过') }}</h4>
          <ul class="rtool-list">
            <li v-for="s in assignPreview.skipped" :key="s.instance_id">
              {{ s.name || `#${s.instance_id}` }}：{{ s.reason }}
            </li>
          </ul>
        </template>
      </template>

      <template #footer>
        <ElButton @click="assignOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="assignBusy === 'preview'" @click="runAssignPreview">
          {{ assignPreview ? t('重新预览') : t('预览') }}
        </ElButton>
        <ElButton
          v-if="can.assignWrite"
          :disabled="!assignPreview || assignPreview.items.length === 0"
          :loading="assignBusy === 'apply'"
          :type="willTerminate > 0 ? 'danger' : 'primary'"
          @click="applyAssignNow"
        >
          {{
            willTerminate > 0
              ? t('确认归 {v1} 台（其中 {v2} 台会被终止）', {
                  v1: assignPreview?.items.length ?? 0,
                  v2: willTerminate,
                })
              : t('确认归 {v1} 台', { v1: assignPreview?.items.length ?? 0 })
          }}
        </ElButton>
      </template>
    </ElDialog>
  </span>
</template>

<style scoped>
.rtool {
  display: inline-flex;
  gap: 8px;
}

.rtool :deep(.el-button + .el-button) {
  margin-left: 0;
}

.rtool-sub {
  margin-left: 4px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
}

p.rtool-sub,
div.rtool-sub {
  margin: 2px 0 10px;
}

.rtool-alert {
  margin: 8px 0;
}

.rtool-h {
  margin: 12px 0 6px;
  font-size: 14px;
}

.rtool-list {
  padding-left: 18px;
  margin: 4px 0;
  font-size: 13px;
  line-height: 1.6;
}

.rtool-danger :deep(.el-alert__title) {
  font-size: 14px;
  font-weight: 600;
}

.rtool-table :deep(.rtool-row--danger) {
  --el-table-tr-bg-color: var(--el-color-danger-light-9);
}

.rtool-why {
  margin-top: 2px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--el-color-danger);
}
</style>
