<script lang="ts" setup>
import type { AdminLine, LineInput, LineOptions } from '#/api/admin-platform';

import { computed, onMounted, reactive, ref } from 'vue';

import {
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

import { art, KitCard, KitPage, t } from '#/admin/kit';
import {
  createLine,
  deleteLine,
  getLineOptions,
  listAdminLines,
  listProvisioners,
  updateLine,
  uploadImage,
} from '#/api/admin-platform';
import { iconUrl } from '#/console/lines';

/**
 * 产品线配置：客户端窄侧栏、九宫格、总览页「我的产品」里的那几条产品线。
 *
 * 产品线分两类：资源类型线（就是「分类与资源类型」里的资源类型，这里改的名称、图标、排序
 * 直接改在资源类型上）和系统自带的固定线（域名、企业邮箱：不能删、不能改种类，可以隐藏）。
 * 每条线能改：名称、图标（从内置 3D 图标里选，或上传图片）、排序、是否显示、面板种类。
 */
defineOptions({ name: 'AdminProductLines' });

const loading = ref(true);
const lines = ref<AdminLine[]>([]);
const options = ref<LineOptions>({ icons: [], kinds: [] });
const provisioners = ref<Array<{ name: string; title: string }>>([]);

/** 面板种类的名称：可选的那几种用接口给的，固定线的两种写在这里 */
const KIND_TEXT: Record<string, string> = {
  dedicated: '物理机',
  domain: '域名',
  generic: '通用',
  mail: '企业邮箱',
  ssl: '证书',
  vm: '云主机',
};
const kindText = (k?: string) =>
  options.value.kinds.find((x) => x.key === k)?.label ??
  t(KIND_TEXT[k ?? ''] ?? k ?? '');

const iconSrc = (icon?: { type: string; value: string }) =>
  icon?.type === 'image'
    ? icon.value
    : iconUrl(icon?.value ?? '') || art('icons-product-5');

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
      visible ? t('已设为显示') : t('已隐藏，客户端不再出现这条产品线'),
    );
  } catch {
    /* 已提示 */
  } finally {
    toggling.value = '';
  }
}

/* ---------- 新建 / 编辑 ---------- */
type IconMode = 'builtin' | 'default' | 'image';

const dialog = ref(false);
const saving = ref(false);
const editing = ref<AdminLine | null>(null);
const form = reactive({
  builtin: '',
  code: '',
  image: '',
  kind: '',
  mode: 'default' as IconMode,
  name: '',
  provisioner: 'manual',
  sort: 0,
  visible: true,
});
const fixed = computed(() => editing.value?.type === 'fixed');

const ICON_MODES: Array<{ key: IconMode; text: string }> = [
  { key: 'default', text: '默认' },
  { key: 'builtin', text: '内置图标' },
  { key: 'image', text: '上传图片' },
];

/** 没配图标时后端按种类给的默认图标（和接口文档 6.1 一致），预览用 */
const DEFAULT_ICON: Record<string, string> = {
  dedicated: 'icons-product-2',
  domain: 'icons-product-3',
  generic: 'icons-product-5',
  mail: 'icons-product-mail',
  ssl: 'icons-product-6',
  vm: 'icons-product-1',
};

/** 现在生效的种类：手选的，否则自动识别的 */
const effectiveKind = computed(
  () =>
    form.kind ||
    editing.value?.auto_kind ||
    (fixed.value ? editing.value?.kind : '') ||
    'generic',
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
    code: '',
    image: '',
    kind: '',
    mode: 'default',
    name: '',
    provisioner: 'manual',
    sort: (Math.max(0, ...lines.value.map((l) => l.sort_order)) || 0) + 10,
    visible: true,
  });
  dialog.value = true;
  if (provisioners.value.length === 0)
    listProvisioners().then((l) => (provisioners.value = l));
}

function openEdit(row: AdminLine) {
  editing.value = row;
  // 没手选过图标时接口给的是按种类算出来的默认图标，这里分不出来，一律当「内置图标」选中它
  Object.assign(form, {
    builtin: row.icon?.type === 'builtin' ? row.icon.value : '',
    code: row.code,
    image: row.icon?.type === 'image' ? row.icon.value : '',
    kind: row.kind_source === 'manual' ? row.kind : '',
    mode: row.icon?.type === 'image' ? 'image' : 'builtin',
    name: row.name,
    provisioner: row.provisioner_type || 'manual',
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
  // 固定线的种类是定死的，不提交
  if (!fixed.value) body.kind = form.kind;
  saving.value = true;
  try {
    await (editing.value
      ? updateLine(editing.value.key, body)
      : createLine({
          ...body,
          code: form.code.trim() || undefined,
          provisioner_type: form.provisioner,
        }));
    dialog.value = false;
    ElMessage.success(t('已保存，客户刷新页面后生效'));
    load();
  } catch {
    /* 已提示 */
  } finally {
    saving.value = false;
  }
}

async function remove(row: AdminLine) {
  try {
    await ElMessageBox.confirm(
      t(
        '删除产品线就是删除这个资源类型。还有商品或实例在用时删不掉；只是不想让客户看到的话，关掉「显示」就行。',
      ),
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
    /* 没有「表单选项」权限时图标只能上传，种类只能自动识别 */
  }
});
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton @click="load">{{ t('刷新') }}</ElButton>
      <ElButton
        v-permission="'admin:product-lines:post'"
        type="primary"
        @click="openCreate"
      >
        {{ t('新建产品线') }}
      </ElButton>
    </template>

    <section class="sc-card pl-intro">
      <img alt="" :src="art('icons-feature-3')" />
      <div>
        <b>{{ t('客户端按这里的名称、图标和顺序显示产品线') }}</b>
        <p>
          {{
            t(
              '出现在窄侧栏、「全部产品与服务」和总览页的「我的产品」里。一条产品线对应一个资源类型；域名、企业邮箱是系统自带的，装了对应的插件并且可用时才会出现在客户端。',
            )
          }}
        </p>
      </div>
    </section>

    <KitCard :body-style="{ padding: 0 }">
      <ElTable v-loading="loading" :data="lines" row-key="key">
        <ElTableColumn :label="t('产品线')" min-width="240">
          <template #default="{ row }: { row: AdminLine }">
            <div class="pl-name">
              <img alt="" :src="iconSrc(row.icon)" />
              <div>
                <b>{{ row.name }}</b>
                <span class="pl-sub">
                  {{ row.key
                  }}<template v-if="row.code"> · {{ row.code }}</template>
                </span>
              </div>
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('类型')" width="110">
          <template #default="{ row }: { row: AdminLine }">
            <ElTag
              disable-transitions
              v-if="row.type === 'fixed'"
              effect="plain"
              size="small"
              type="warning"
            >
              {{ t('系统自带') }}
            </ElTag>
            <ElTag
              v-else
              disable-transitions
              effect="plain"
              size="small"
              type="info"
            >
              {{ t('资源类型') }}
            </ElTag>
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('面板种类')" min-width="130">
          <template #default="{ row }: { row: AdminLine }">
            {{ kindText(row.kind) }}
            <div class="pl-sub">
              {{
                row.kind_source === 'manual'
                  ? t('手动指定')
                  : row.kind_source === 'auto'
                    ? t('自动识别')
                    : t('固定')
              }}
            </div>
          </template>
        </ElTableColumn>
        <ElTableColumn align="right" :label="t('在售 / 商品')" width="110">
          <template #default="{ row }: { row: AdminLine }">
            <template v-if="row.type === 'fixed'">—</template>
            <template v-else>
              {{ row.on_sale_count ?? 0 }} / {{ row.product_count ?? 0 }}
            </template>
          </template>
        </ElTableColumn>
        <ElTableColumn
          align="right"
          :label="t('数量')"
          prop="instance_count"
          width="90"
        />
        <ElTableColumn :label="t('状态')" min-width="150">
          <template #default="{ row }: { row: AdminLine }">
            <template v-if="row.type === 'fixed'">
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
            <ElTag
              disable-transitions
              v-else
              size="small"
              :type="row.status === 2 ? 'info' : 'success'"
            >
              {{ row.status === 2 ? t('停用') : t('启用') }}
            </ElTag>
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
              v-if="row.type !== 'fixed'"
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
            <p>{{ t('还没有产品线') }}</p>
          </div>
        </template>
      </ElTable>
    </KitCard>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="
        editing ? t('编辑「{v1}」', { v1: editing.name }) : t('新建产品线')
      "
      width="760px"
    >
      <div class="pl-edit">
        <ElForm label-position="top" @submit.prevent>
          <ElFormItem :label="t('名称')" required>
            <ElInput
              v-model="form.name"
              maxlength="64"
              :placeholder="t('客户看到的名字，如 云服务器')"
            />
          </ElFormItem>
          <template v-if="!editing">
            <ElFormItem :label="t('对接模块')" required>
              <ElSelect v-model="form.provisioner" style="width: 100%">
                <ElOption
                  :label="t('手动 / 状态流转（不自动创建资源）')"
                  value="manual"
                />
                <ElOption
                  v-for="p in provisioners"
                  :key="p.name"
                  :label="`${p.title}（${p.name}）`"
                  :value="p.name"
                />
              </ElSelect>
              <p class="pl-hint">
                {{
                  t(
                    '这条线的商品付款后用哪个模块开通。建好之后在「分类与资源类型」里改。',
                  )
                }}
              </p>
            </ElFormItem>
            <ElFormItem :label="t('编码')">
              <ElInput
                v-model="form.code"
                maxlength="64"
                :placeholder="t('选填，留空自动生成')"
              />
            </ElFormItem>
          </template>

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
              {{ t('按面板种类用默认的图标。') }}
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

          <ElFormItem :label="t('面板种类')">
            <ElSelect
              v-if="!fixed"
              v-model="form.kind"
              :empty-values="[null, undefined]"
              style="width: 100%"
            >
              <ElOption
                :label="
                  editing?.auto_kind
                    ? t('自动识别（现在是 {v1}）', {
                        v1: kindText(editing.auto_kind),
                      })
                    : t('自动识别')
                "
                value=""
              />
              <ElOption
                v-for="k in options.kinds"
                :key="k.key"
                :label="k.label"
                :value="k.key"
              />
            </ElSelect>
            <ElInput v-else disabled :model-value="kindText(editing?.kind)" />
            <p class="pl-hint">
              {{
                fixed
                  ? t('系统自带的产品线，种类不能改。')
                  : t(
                      '决定客户进这条产品线后看到哪一套页面：云主机和物理机有电源、系统这些；证书、通用类没有。',
                    )
              }}
            </p>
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
                    '关掉后客户端不出现这条线，已买的实例也进不去，一般只在下线产品时用。',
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
.pl-intro {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 14px 18px;
  margin-bottom: 12px;
}

.pl-intro img {
  flex: none;
  width: 52px;
  height: 52px;
  object-fit: contain;
}

.pl-intro b {
  font-size: 14px;
  font-weight: 600;
}

.pl-intro p {
  margin-top: 2px;
  font-size: 13px;
  color: #6a7181;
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
  font-size: 12px;
  color: #6a7181;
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
  color: #6a7181;
}

.pl-modes {
  display: inline-flex;
  padding: 2px;
  background: #eef0f4;
  border-radius: 6px;
}

.pl-modes button {
  height: 28px;
  padding: 0 14px;
  font-size: 13px;
  color: #6a7181;
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.pl-modes button.on {
  font-weight: 600;
  color: #171a21;
  background: #fff;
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
  background: #fff;
  border: 1px solid #e3e6ec;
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
  border: 1px solid #e3e6ec;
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
  background: #f4f5f7;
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
  background: #fff;
  border: 1px solid #e3e6ec;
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
  .pl-row {
    grid-template-columns: minmax(0, 1fr);
  }

  .pl-preview {
    flex-flow: row wrap;
    justify-content: center;
  }

  .pl-tile {
    width: 160px;
  }
}
</style>
