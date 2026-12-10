<script lang="ts" setup>
import type {
  AdminLine,
  LineChannel,
  LineInput,
  LineOptions,
} from '#/api/admin-platform';

import { computed, onMounted, reactive, ref } from 'vue';

import {
  ElAlert,
  ElButton,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElMessage,
  ElMessageBox,
  ElOption,
  ElSelect,
  ElSwitch,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { art, hasPermission, KitCard, KitPage, t } from '#/admin/kit';
import {
  assignChannel,
  createLine,
  deleteLine,
  getLineOptions,
  listAdminLines,
  updateLine,
  uploadImage,
} from '#/api/admin-platform';
import { iconUrl } from '#/console/lines';

/**
 * 产品线（业务线）配置：客户端窄侧栏、九宫格、总览页「我的产品」里的那几条线。
 *
 * 客户看到的是业务线，开通渠道（资源类型）只在这里出现：
 *  - 内置线：云服务器、物理服务器、裸金属、SSL 证书、其他（key 就是页面样式，不能删，可以隐藏）；
 *  - 自建线：管理员新建（如「高防」「托管」），选一种页面样式（云主机 / 物理机 / 通用），可以删；
 *  - 系统自带的固定线：域名、企业邮箱（不能删，可以隐藏）。
 * 每个开通渠道归到一条线：不指定就按对接模块自动归，指定了就按指定的。
 * 每条线能改名称、图标、排序、是否显示。接口约定见 reports/ndy-upstream-2026-12-01/API.md 第 2 节。
 */
defineOptions({ name: 'AdminProductLines' });

const loading = ref(true);
const lines = ref<AdminLine[]>([]);
const options = ref<LineOptions>({ icons: [], kinds: [] });

/** 页面样式的名称（表格、编辑框里显示） */
const KIND_TEXT: Record<string, string> = {
  baremetal: '物理机页面',
  dedicated: '物理机页面',
  domain: '域名',
  generic: '通用页面',
  mail: '企业邮箱',
  ssl: '证书页面',
  vm: '云主机页面',
};
const kindText = (k?: string) => t(KIND_TEXT[k ?? ''] ?? k ?? '');

/** 自建线能选的三种页面样式。接口给了就用接口的名称 */
const STYLE_HINT: Record<string, string> = {
  dedicated: '开关机、重装、IPMI 信息',
  generic: '只有基本信息和续费',
  vm: '开关机、重装、监控、快照',
};
const styles = computed(() => {
  const list =
    options.value.kinds.length > 0
      ? options.value.kinds
      : [
          { key: 'vm', label: '云主机' },
          { key: 'dedicated', label: '物理机' },
          { key: 'generic', label: '通用' },
        ];
  return list.map((k) => ({
    hint: STYLE_HINT[k.key] ?? '',
    key: k.key,
    label: k.label.replace(/页面$/, ''),
  }));
});

/** 没配图标时按页面样式给的默认图标（和接口约定一致），预览用 */
const DEFAULT_ICON: Record<string, string> = {
  baremetal: 'icons-product-2',
  dedicated: 'icons-product-2',
  domain: 'icons-product-3',
  generic: 'icons-product-5',
  mail: 'icons-product-mail',
  ssl: 'icons-product-6',
  vm: 'icons-product-1',
};

const iconSrc = (icon?: { type: string; value: string }) =>
  icon?.type === 'image'
    ? icon.value
    : iconUrl(icon?.value ?? '') || art('icons-product-5');

const isFixed = (l?: AdminLine | null) => l?.type === 'fixed';
const isCustom = (l?: AdminLine | null) =>
  l?.type === 'custom' || /^cl-\d+$/.test(l?.key ?? '');
/** 实例类的线（能归渠道的）：内置线和自建线 */
const takesChannels = (l: AdminLine) => !isFixed(l);

/** 渠道「归到」下拉里的业务线：内置线和自建线 */
const targets = computed(() => lines.value.filter((l) => takesChannels(l)));
const lineName = (key?: string) =>
  lines.value.find((l) => l.key === key)?.name ?? key ?? '';

/** 有渠道的线默认展开 */
const expanded = computed(() =>
  lines.value.filter((l) => (l.channels?.length ?? 0) > 0).map((l) => l.key),
);

async function load() {
  loading.value = true;
  try {
    lines.value = await listAdminLines();
  } catch {
    lines.value = [];
  } finally {
    loading.value = false;
  }
}

/* ---------- 显示开关：行内直接改 ---------- */
const toggling = ref('');
async function setVisible(row: AdminLine, visible: boolean) {
  toggling.value = row.key;
  try {
    await updateLine(row.key, { visible });
    row.visible = visible;
    ElMessage.success(
      visible ? t('已设为显示') : t('已隐藏，客户端不再出现这条业务线'),
    );
  } catch {
    /* 已提示 */
  } finally {
    toggling.value = '';
  }
}

/* ---------- 渠道归到哪条线 ---------- */
const canAssign = computed(() =>
  hasPermission('admin:product-lines:channels::put'),
);
const assigning = ref(0);
async function assign(ch: LineChannel, line: string) {
  assigning.value = ch.resource_type_id;
  try {
    const list = await assignChannel(ch.resource_type_id, line);
    if (list) lines.value = list;
    else await load();
    ElMessage.success(
      line
        ? t('「{v1}」已归到「{v2}」，客户刷新页面后生效', {
            v1: ch.name,
            v2: lineName(line),
          })
        : t('「{v1}」已改回自动归类', { v1: ch.name }),
    );
  } catch {
    /* 已提示 */
  } finally {
    assigning.value = 0;
  }
}

/* ---------- 新建 / 编辑 ---------- */
type IconMode = 'builtin' | 'default' | 'image';

const dialog = ref(false);
const saving = ref(false);
const editing = ref<AdminLine | null>(null);
const form = reactive({
  builtin: '',
  image: '',
  kind: 'vm',
  mode: 'default' as IconMode,
  name: '',
  sort: 0,
  visible: true,
});
/** 页面样式能不能选：新建的、自建线能；内置线、固定线是定死的 */
const styleEditable = computed(() => !editing.value || isCustom(editing.value));

const ICON_MODES: Array<{ key: IconMode; text: string }> = [
  { key: 'default', text: '默认' },
  { key: 'builtin', text: '内置图标' },
  { key: 'image', text: '上传图片' },
];

const effectiveKind = computed(() =>
  styleEditable.value ? form.kind : (editing.value?.kind ?? 'generic'),
);

const preview = computed(() => {
  if (form.mode === 'image' && form.image) return form.image;
  if (form.mode === 'builtin' && form.builtin) return iconUrl(form.builtin);
  return iconUrl(DEFAULT_ICON[effectiveKind.value] ?? 'icons-product-5');
});

function openCreate() {
  editing.value = null;
  Object.assign(form, {
    builtin: '',
    image: '',
    kind: 'vm',
    mode: 'default',
    name: '',
    sort:
      (Math.max(
        0,
        ...lines.value.filter((l) => !isFixed(l)).map((l) => l.sort_order),
      ) || 0) + 10,
    visible: true,
  });
  dialog.value = true;
}

function openEdit(row: AdminLine) {
  editing.value = row;
  // 老后端不给 icon_customized：分不出是不是默认图标，一律当「内置图标」选中它
  const custom = row.icon_customized ?? true;
  Object.assign(form, {
    builtin: row.icon?.type === 'builtin' ? row.icon.value : '',
    image: row.icon?.type === 'image' ? row.icon.value : '',
    kind: row.kind || 'generic',
    mode: custom
      ? row.icon?.type === 'image'
        ? 'image'
        : 'builtin'
      : 'default',
    name: row.name,
    sort: row.sort_order,
    visible: row.visible,
  });
  dialog.value = true;
}

/* ---------- 上传图标 ---------- */
const picker = ref<HTMLInputElement>();
const uploading = ref(false);
const IMAGE_MAX = 2 * 1024 * 1024;

async function onPick(e: Event) {
  const el = e.target as HTMLInputElement;
  const file = el.files?.[0];
  el.value = '';
  if (!file) return;
  if (!/\.(?:jpe?g|png|webp|gif)$/i.test(file.name)) {
    ElMessage.warning(t('图标只能用 jpg、png、webp 或 gif 图片'));
    return;
  }
  if (file.size > IMAGE_MAX) {
    ElMessage.warning(t('图标图片不要超过 2 MB'));
    return;
  }
  uploading.value = true;
  try {
    const url = await uploadImage(file);
    if (url) {
      form.image = url;
      form.mode = 'image';
    }
  } catch {
    /* 已提示 */
  } finally {
    uploading.value = false;
  }
}

async function save() {
  const name = form.name.trim();
  if (!name) {
    ElMessage.warning(t('请填写名称'));
    return;
  }
  if (form.mode === 'image' && !form.image) {
    ElMessage.warning(t('还没有上传图片；不想上传就选「默认」或「内置图标」'));
    return;
  }
  if (form.mode === 'builtin' && !form.builtin) {
    ElMessage.warning(t('请选一个内置图标'));
    return;
  }
  const icon =
    form.mode === 'image'
      ? form.image
      : form.mode === 'builtin'
        ? form.builtin
        : '';
  const body: LineInput = {
    icon,
    name,
    sort_order: Number(form.sort) || 0,
    visible: form.visible,
  };
  // 页面样式只有自建线能定（新建时必填）；内置线、固定线不提交
  if (styleEditable.value) body.kind = form.kind;
  saving.value = true;
  try {
    await (editing.value
      ? updateLine(editing.value.key, body)
      : createLine(body));
    dialog.value = false;
    ElMessage.success(
      editing.value
        ? t('已保存，客户刷新页面后生效')
        : t('已新建。到下面的开通渠道里把「归到」改成这条线，客户端才会出现它'),
    );
    load();
  } catch {
    /* 已提示 */
  } finally {
    saving.value = false;
  }
}

async function remove(row: AdminLine) {
  if ((row.channels?.length ?? 0) > 0) {
    ElMessage.warning(
      t('「{v1}」下面还有开通渠道，先把它们改归别的业务线再删', {
        v1: row.name,
      }),
    );
    return;
  }
  try {
    await ElMessageBox.confirm(
      t('删掉这条自建业务线。开通渠道、商品和实例都不受影响。'),
      t('删除「{v1}」', { v1: row.name }),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await deleteLine(row.key);
    ElMessage.success(t('已删除'));
    load();
  } catch {
    /* 已提示 */
  }
}

onMounted(async () => {
  load();
  try {
    options.value = await getLineOptions();
  } catch {
    /* 没有「表单选项」权限时图标只能上传，页面样式用内置的三种 */
  }
});
</script>

<template>
  <KitPage>
    <!-- 版式照经典版的列表页：卡片顶上一排按钮，下面一条说明，再下面是表格 -->
    <KitCard class="pl-card" :body-style="{ padding: 0 }">
      <div class="pl-bar">
        <ElButton
          v-permission="'admin:product-lines:post'"
          type="success"
          @click="openCreate"
        >
          {{ t('新建业务线') }}
        </ElButton>
        <ElButton @click="load">{{ t('刷新') }}</ElButton>
      </div>
      <ElAlert
        class="pl-intro"
        :closable="false"
        show-icon
        :title="
          t(
            '客户端按业务线分组：侧栏、「全部产品与服务」、总览「我的产品」都用这里的名称、图标和顺序',
          )
        "
        type="info"
      >
        {{
          t(
            '每个开通渠道（资源类型）归到一条业务线，客户只看到业务线，看不到渠道。新加的渠道按对接模块自动归类，不对的话在下面改「归到」。一条线下面没有在售商品、客户也没有实例时，客户端不显示它；域名、企业邮箱装了对应的插件并且可用时才会出现。',
          )
        }}
      </ElAlert>
      <div class="pl-table">
        <ElTable
          v-loading="loading"
          :data="lines"
          :expand-row-keys="expanded"
          row-key="key"
        >
          <ElTableColumn type="expand" width="36">
            <template #default="{ row }: { row: AdminLine }">
              <div class="pl-chs">
                <p v-if="isFixed(row)" class="pl-hint">
                  {{ t('系统自带的业务线，不归开通渠道。') }}
                </p>
                <p
                  v-else-if="(row.channels?.length ?? 0) === 0"
                  class="pl-hint"
                >
                  {{
                    t(
                      '还没有开通渠道归到这条线，客户端不会出现它。到其他线的渠道里把「归到」改成这条线即可。',
                    )
                  }}
                </p>
                <table v-else class="pl-ch-table">
                  <colgroup>
                    <col style="width: 34%" />
                    <col style="width: 16%" />
                    <col style="width: 12%" />
                    <col style="width: 8%" />
                    <col />
                  </colgroup>
                  <thead>
                    <tr>
                      <th>{{ t('开通渠道（资源类型）') }}</th>
                      <th>{{ t('对接模块') }}</th>
                      <th class="r">{{ t('在售 / 商品') }}</th>
                      <th class="r">{{ t('实例') }}</th>
                      <th>{{ t('归到') }}</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-for="ch in row.channels" :key="ch.resource_type_id">
                      <td>
                        {{ ch.name }}
                        <span class="pl-sub">rt-{{ ch.resource_type_id }}</span>
                        <ElTag
                          v-if="ch.status === 2"
                          disable-transitions
                          size="small"
                          type="info"
                        >
                          {{ t('停用') }}
                        </ElTag>
                      </td>
                      <td>{{ ch.provisioner_type || 'manual' }}</td>
                      <td class="r">
                        {{ ch.on_sale_count ?? 0 }} /
                        {{ ch.product_count ?? 0 }}
                      </td>
                      <td class="r">{{ ch.instance_count ?? 0 }}</td>
                      <td>
                        <div class="pl-assign">
                          <ElSelect
                            :aria-label="t('「{v1}」归到', { v1: ch.name })"
                            :disabled="!canAssign || assigning !== 0"
                            :empty-values="[null, undefined]"
                            :loading="assigning === ch.resource_type_id"
                            :model-value="ch.assign === 'manual' ? row.key : ''"
                            size="small"
                            style="width: 200px"
                            @change="(v: string) => assign(ch, v)"
                          >
                            <ElOption
                              :label="
                                t('自动（{v1}）', {
                                  v1: lineName(ch.auto_line) || t('其他'),
                                })
                              "
                              value=""
                            />
                            <ElOption
                              v-for="l in targets"
                              :key="l.key"
                              :label="l.name"
                              :value="l.key"
                            />
                          </ElSelect>
                          <ElTag
                            v-if="ch.assign === 'manual'"
                            disable-transitions
                            effect="plain"
                            size="small"
                            type="warning"
                          >
                            {{ t('手动指定') }}
                          </ElTag>
                        </div>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('业务线')" min-width="220">
            <template #default="{ row }: { row: AdminLine }">
              <div class="pl-name">
                <img alt="" :src="iconSrc(row.icon)" />
                <div>
                  <b>{{ row.name }}</b>
                  <span class="pl-sub">
                    {{ row.key
                    }}<template v-if="isCustom(row)">
                      · {{ t('管理员自建') }}</template
                    >
                  </span>
                </div>
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('类型')" width="110">
            <template #default="{ row }: { row: AdminLine }">
              <ElTag
                v-if="isFixed(row)"
                disable-transitions
                effect="plain"
                size="small"
                type="warning"
              >
                {{ t('系统自带') }}
              </ElTag>
              <ElTag
                v-else-if="isCustom(row)"
                disable-transitions
                effect="plain"
                size="small"
              >
                {{ t('自建') }}
              </ElTag>
              <ElTag
                v-else
                disable-transitions
                effect="plain"
                size="small"
                type="info"
              >
                {{ t('内置') }}
              </ElTag>
            </template>
          </ElTableColumn>
          <ElTableColumn :label="t('页面样式')" min-width="120">
            <template #default="{ row }: { row: AdminLine }">
              {{ kindText(row.kind) }}
            </template>
          </ElTableColumn>
          <ElTableColumn align="right" :label="t('渠道')" width="80">
            <template #default="{ row }: { row: AdminLine }">
              <template v-if="isFixed(row)">—</template>
              <span v-else :class="{ 'pl-zero': !row.channels?.length }">
                {{ row.channels?.length ?? 0 }}
              </span>
            </template>
          </ElTableColumn>
          <ElTableColumn
            align="right"
            :label="t('实例')"
            prop="instance_count"
            width="90"
          />
          <ElTableColumn :label="t('状态')" min-width="120">
            <template #default="{ row }: { row: AdminLine }">
              <ElTag
                disable-transitions
                size="small"
                :type="row.available ? 'success' : 'info'"
              >
                {{ row.available ? t('可用') : t('不可用') }}
              </ElTag>
              <div v-if="!row.available && row.reason" class="pl-sub">
                {{ row.reason }}
              </div>
            </template>
          </ElTableColumn>
          <ElTableColumn
            align="right"
            :label="t('排序')"
            prop="sort_order"
            width="80"
          />
          <ElTableColumn align="center" :label="t('显示')" width="90">
            <template #default="{ row }: { row: AdminLine }">
              <ElSwitch
                :disabled="toggling === row.key"
                :model-value="row.visible"
                @change="(v) => setVisible(row, Boolean(v))"
              />
            </template>
          </ElTableColumn>
          <ElTableColumn
            align="right"
            fixed="right"
            :label="t('操作')"
            width="130"
          >
            <template #default="{ row }: { row: AdminLine }">
              <ElButton link type="primary" @click="openEdit(row)">
                {{ t('编辑') }}
              </ElButton>
              <ElButton
                v-if="isCustom(row)"
                v-permission="'admin:product-lines::delete'"
                link
                type="danger"
                @click="remove(row)"
              >
                {{ t('删除') }}
              </ElButton>
            </template>
          </ElTableColumn>
          <template #empty>
            <div class="kit-empty">
              <img alt="" :src="art('icons-product-1')" />
              <p>{{ t('还没有业务线') }}</p>
            </div>
          </template>
        </ElTable>
      </div>
    </KitCard>
    <p class="pl-foot">
      {{
        t(
          '没有渠道的内置线（如物理服务器、裸金属）客户端不出现，在这里照样列着，方便把渠道归过去。内置线、系统自带的线不能删，可以隐藏；自建线要先把渠道改归别的线才能删。',
        )
      }}
    </p>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="
        editing ? t('编辑「{v1}」', { v1: editing.name }) : t('新建业务线')
      "
      width="760px"
    >
      <div class="pl-edit">
        <ElForm label-position="top" @submit.prevent>
          <ElFormItem :label="t('名称')" required>
            <ElInput
              v-model="form.name"
              maxlength="64"
              :placeholder="t('客户看到的名字，如 高防服务器')"
            />
          </ElFormItem>

          <ElFormItem :label="t('页面样式')" :required="styleEditable">
            <div v-if="styleEditable" class="pl-styles" role="radiogroup">
              <button
                v-for="k in styles"
                :key="k.key"
                :aria-checked="form.kind === k.key"
                :class="{ on: form.kind === k.key }"
                role="radio"
                type="button"
                @click="form.kind = k.key"
              >
                <b>{{ t(k.label) }}</b>
                <span>{{ t(k.hint) }}</span>
              </button>
            </div>
            <ElInput v-else disabled :model-value="kindText(editing?.kind)" />
            <p class="pl-hint">
              {{
                styleEditable
                  ? t(
                      '客户进这条线以后看到哪一套页面。建好以后到开通渠道里把「归到」改成这条线。',
                    )
                  : t('内置的业务线、系统自带的业务线，页面样式不能改。')
              }}
            </p>
          </ElFormItem>

          <ElFormItem :label="t('图标')">
            <div class="pl-modes" role="tablist">
              <button
                v-for="m in ICON_MODES"
                :key="m.key"
                :aria-selected="form.mode === m.key"
                :class="{ on: form.mode === m.key }"
                role="tab"
                type="button"
                @click="form.mode = m.key"
              >
                {{ t(m.text) }}
              </button>
            </div>
            <p v-if="form.mode === 'default'" class="pl-hint">
              {{ t('按页面样式用默认的图标。') }}
            </p>
            <div v-else-if="form.mode === 'builtin'" class="pl-icons">
              <button
                v-for="name in options.icons"
                :key="name"
                :aria-pressed="form.builtin === name"
                :class="{ on: form.builtin === name }"
                :title="name"
                type="button"
                @click="form.builtin = name"
              >
                <img alt="" :src="iconUrl(name)" />
              </button>
              <p v-if="options.icons.length === 0" class="pl-hint">
                {{ t('没有取到内置图标的清单，可以改用上传图片。') }}
              </p>
            </div>
            <div v-else class="pl-upload">
              <img v-if="form.image" alt="" :src="form.image" />
              <ElButton :loading="uploading" @click="picker?.click()">
                {{ form.image ? t('换一张') : t('选择图片') }}
              </ElButton>
              <span class="pl-hint">
                {{
                  t(
                    '正方形、透明底的图片效果最好，建议 128×128 以上，不超过 2 MB。',
                  )
                }}
              </span>
              <input
                ref="picker"
                accept=".jpg,.jpeg,.png,.webp,.gif"
                hidden
                type="file"
                @change="onPick"
              />
            </div>
          </ElFormItem>

          <div class="pl-row">
            <ElFormItem :label="t('排序')">
              <ElInputNumber
                v-model="form.sort"
                :max="9999"
                :min="0"
                :step="10"
              />
              <p class="pl-hint">{{ t('数字小的排前面。') }}</p>
            </ElFormItem>
            <ElFormItem :label="t('在客户端显示')">
              <ElSwitch v-model="form.visible" />
              <p class="pl-hint">
                {{
                  t(
                    '关掉后客户端不出现这条线，已买的实例也进不去，一般只在下线业务时用。',
                  )
                }}
              </p>
            </ElFormItem>
          </div>
        </ElForm>

        <aside class="pl-preview">
          <span class="pl-hint">{{ t('客户端的样子') }}</span>
          <div class="pl-rail">
            <img alt="" :src="preview" />
            <span>{{ form.name || t('名称') }}</span>
          </div>
          <div class="pl-tile">
            <img alt="" :src="preview" />
            <b>{{ form.name || t('名称') }}</b>
            <span class="pl-tile-n">{{ editing?.instance_count ?? 0 }}</span>
          </div>
          <p v-if="!form.visible" class="pl-hint">
            {{ t('现在设的是不显示。') }}
          </p>
        </aside>
      </div>
      <template #footer>
        <ElButton @click="dialog = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="save">
          {{ t('保存') }}
        </ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.pl-bar {
  display: flex;
  gap: 8px;
  align-items: center;
  padding: 16px 20px 12px;
}

.pl-bar .el-button + .el-button {
  margin-left: 0;
}

.pl-intro {
  width: auto;
  margin: 0 20px 12px;
}

.pl-table {
  padding: 0 20px 16px;
}

.pl-name {
  display: flex;
  gap: 10px;
  align-items: center;
}

.pl-name img {
  flex: none;
  width: 36px;
  height: 36px;
  object-fit: contain;
}

.pl-name b {
  display: block;
  font-weight: 600;
}

.pl-sub {
  margin: 0 4px;
  font-size: 12px;
  color: var(--k-ink-3, #6a7181);
}

.pl-name .pl-sub {
  margin: 0;
}

.pl-zero {
  color: var(--el-text-color-placeholder, #9aa0ad);
}

.pl-chs {
  padding: 0 16px 12px 48px;
}

.pl-ch-table {
  width: 100%;
  overflow: hidden;
  font-size: 13px;
  table-layout: fixed;
  border-collapse: collapse;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.pl-ch-table th {
  padding: 6px 10px;
  font-weight: 600;
  color: var(--k-ink-3, #6a7181);
  text-align: left;
  white-space: nowrap;
  background: var(--k-head, #f7f8fa);
}

.pl-ch-table td {
  padding: 7px 10px;
  border-top: 1px solid var(--k-line-2, #eef0f4);
}

.pl-ch-table .r {
  text-align: right;
}

.pl-assign {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.pl-foot {
  margin-top: 10px;
  font-size: 12px;
  color: var(--k-ink-3, #6a7181);
}

.pl-edit {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 200px;
  gap: 24px;
}

.pl-hint {
  width: 100%;
  margin-top: 4px;
  font-size: 12px;
  line-height: 1.6;
  color: var(--k-ink-3, #6a7181);
}

.pl-styles {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  width: 100%;
}

.pl-styles button {
  padding: 8px 10px;
  line-height: 1.5;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.pl-styles button:hover {
  border-color: hsl(var(--primary));
}

.pl-styles button.on {
  background: hsl(var(--primary) / 8%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.pl-styles b {
  display: block;
  font-size: 13px;
  font-weight: 600;
}

.pl-styles span {
  font-size: 12px;
  color: var(--k-ink-3, #6a7181);
}

.pl-modes {
  display: inline-flex;
  padding: 2px;
  background: var(--k-line-2, #eef0f4);
  border-radius: 6px;
}

.pl-modes button {
  height: 28px;
  padding: 0 14px;
  font-size: 13px;
  color: var(--k-ink-3, #6a7181);
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.pl-modes button.on {
  font-weight: 600;
  color: hsl(var(--foreground));
  background: hsl(var(--card));
  box-shadow: 0 1px 2px rgb(23 26 33 / 12%);
}

.pl-icons {
  display: grid;
  grid-template-columns: repeat(auto-fill, 52px);
  gap: 8px;
  width: 100%;
  margin-top: 10px;
}

.pl-icons button {
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  padding: 0;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.pl-icons button:hover {
  border-color: hsl(var(--primary));
}

.pl-icons button.on {
  background: hsl(var(--primary) / 8%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.pl-icons img {
  width: 36px;
  height: 36px;
  object-fit: contain;
}

.pl-upload {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  width: 100%;
  margin-top: 10px;
}

.pl-upload img {
  width: 52px;
  height: 52px;
  object-fit: contain;
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.pl-upload .pl-hint {
  flex: 1;
  min-width: 180px;
  margin-top: 0;
}

.pl-row {
  display: grid;
  grid-template-columns: 160px minmax(0, 1fr);
  gap: 16px;
}

.pl-preview {
  display: flex;
  flex-direction: column;
  gap: 12px;
  align-items: center;
  align-self: start;
  padding: 14px 12px;
  background: var(--el-fill-color-light, #f4f5f7);
  border-radius: 8px;
}

.pl-rail {
  display: flex;
  flex-direction: column;
  gap: 2px;
  align-items: center;
  width: 68px;
  padding: 7px 0 5px;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.3;
  color: hsl(var(--primary));
  text-align: center;
  background: hsl(var(--primary) / 9%);
  border-radius: 6px;
}

.pl-rail img {
  width: 28px;
  height: 28px;
  object-fit: contain;
}

.pl-rail span {
  max-width: 64px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.pl-tile {
  display: flex;
  flex-direction: column;
  gap: 2px;
  align-items: flex-start;
  width: 100%;
  padding: 12px 14px;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.pl-tile img {
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.pl-tile b {
  font-weight: 600;
}

.pl-tile-n {
  font-size: 22px;
  font-weight: 600;
  line-height: 1.2;
}

@media (width <= 760px) {
  .pl-edit,
  .pl-row,
  .pl-styles {
    grid-template-columns: minmax(0, 1fr);
  }

  .pl-preview {
    flex-flow: row wrap;
    justify-content: center;
  }

  .pl-tile {
    width: 160px;
  }

  .pl-chs {
    padding-left: 12px;
    overflow-x: auto;
  }

  .pl-ch-table {
    min-width: 640px;
  }
}
</style>
