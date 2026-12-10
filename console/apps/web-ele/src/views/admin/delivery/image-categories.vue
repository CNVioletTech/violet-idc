<script lang="ts" setup>
/**
 * 镜像 › 系统类别（交付 › 资源布局 › 镜像的第二个页签）：Debian、Ubuntu、Windows……
 * 导入镜像时按名称自动归类（没有就新建），这里改名称、图标、排序、显示隐藏。
 * 类别没有删除接口（镜像会引用它），不要的隐藏即可。接口见 docs/delivery-frontend-api.md 3.4。
 */
import type { ImageCategory } from '#/api/admin-delivery';

import { onMounted, reactive, ref } from 'vue';

import {
  ElButton,
  ElDialog,
  ElForm,
  ElFormItem,
  ElInput,
  ElInputNumber,
  ElOption,
  ElSelect,
  ElSwitch,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { hasPermission, KitCard, KitMessage, KitPage, t } from '#/admin/kit';
import {
  createImageCategory,
  listImageCategories,
  setImageCategoryVisible,
  updateImageCategory,
} from '#/api/admin-delivery';

defineOptions({ name: 'AdminDeliveryImageCategories' });

const can = {
  create: hasPermission('admin:os-image-categories:post'),
  update: hasPermission('admin:os-image-categories::put'),
  visibility: hasPermission('admin:os-image-categories::visibility:put'),
};

/** 图标键：和实例详情里系统图标用的是同一套 */
const ICONS = [
  'debian',
  'ubuntu',
  'centos',
  'rocky',
  'alma',
  'fedora',
  'arch',
  'alpine',
  'opensuse',
  'freebsd',
  'windows',
  'linux',
];

const loading = ref(false);
const rows = ref<ImageCategory[]>([]);

async function load() {
  loading.value = true;
  try {
    rows.value = await listImageCategories();
  } catch (error: any) {
    KitMessage.error(error?.message || t('加载失败'));
  } finally {
    loading.value = false;
  }
}

const toggling = ref<Record<number, boolean>>({});
async function toggle(row: ImageCategory, v: boolean) {
  toggling.value[row.id] = true;
  try {
    await setImageCategoryVisible(row.id, v);
    row.visible = v;
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    toggling.value[row.id] = false;
  }
}

const editOpen = ref(false);
const saving = ref(false);
const form = reactive({
  icon: '',
  id: 0,
  name: '',
  os_type: 'linux',
  sort: 0,
  visible: true,
});

function openEdit(row?: ImageCategory) {
  Object.assign(form, {
    icon: row?.icon ?? '',
    id: row?.id ?? 0,
    name: row?.name ?? '',
    os_type: row?.os_type || 'linux',
    sort: row?.sort ?? 0,
    visible: row?.visible ?? true,
  });
  editOpen.value = true;
}

async function save() {
  if (!form.name.trim()) {
    KitMessage.warning(t('请填写名称'));
    return;
  }
  saving.value = true;
  try {
    const { id, ...body } = form;
    const data = { ...body, name: body.name.trim() };
    await (id ? updateImageCategory(id, data) : createImageCategory(data));
    KitMessage.success(t('已保存'));
    editOpen.value = false;
    await load();
  } catch (error: any) {
    KitMessage.error(error?.message || t('保存失败'));
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton v-if="can.create" type="primary" @click="openEdit()">
        {{ t('新建类别') }}
      </ElButton>
    </template>
    <KitCard :body-style="{ paddingTop: '8px' }">
      <ElTable v-loading="loading" :data="rows" row-key="id">
        <ElTableColumn :label="t('名称')" min-width="160" prop="name" />
        <ElTableColumn :label="t('系统')" width="110">
          <template #default="{ row }: { row: ImageCategory }">
            {{ row.os_type === 'windows' ? 'Windows' : 'Linux' }}
          </template>
        </ElTableColumn>
        <ElTableColumn :label="t('图标')" width="110">
          <template #default="{ row }: { row: ImageCategory }">
            <span class="ic-mono">{{ row.icon || '—' }}</span>
          </template>
        </ElTableColumn>
        <ElTableColumn
          align="center"
          :label="t('镜像数')"
          width="90"
          prop="image_count"
        />
        <ElTableColumn
          align="center"
          :label="t('排序')"
          width="80"
          prop="sort"
        />
        <ElTableColumn align="center" :label="t('显示')" width="90">
          <template #default="{ row }: { row: ImageCategory }">
            <ElSwitch
              v-if="can.visibility"
              :loading="toggling[row.id]"
              :model-value="row.visible"
              size="small"
              @change="(v: any) => toggle(row, Boolean(v))"
            />
            <ElTag
              v-else
              disable-transitions
              size="small"
              :type="row.visible ? 'success' : 'info'"
            >
              {{ row.visible ? t('显示') : t('隐藏') }}
            </ElTag>
          </template>
        </ElTableColumn>
        <ElTableColumn
          :label="t('更新时间')"
          min-width="150"
          prop="updated_at"
        />
        <ElTableColumn align="right" :label="t('操作')" width="90">
          <template #default="{ row }: { row: ImageCategory }">
            <ElButton
              v-if="can.update"
              link
              type="primary"
              @click="openEdit(row)"
            >
              {{ t('编辑') }}
            </ElButton>
          </template>
        </ElTableColumn>
      </ElTable>
      <p class="ic-sub">
        {{
          t(
            '导入镜像时按名称自动归类，没有对应的类别会自动新建。类别不能删除（镜像会引用它），不要的隐藏即可。',
          )
        }}
      </p>
    </KitCard>

    <ElDialog
      v-model="editOpen"
      append-to-body
      :title="form.id ? t('编辑类别') : t('新建类别')"
      width="480px"
    >
      <ElForm label-width="90px">
        <ElFormItem :label="t('名称')" required>
          <ElInput v-model="form.name" :placeholder="t('如 Debian')" />
        </ElFormItem>
        <ElFormItem :label="t('系统')">
          <ElSelect v-model="form.os_type" style="width: 160px">
            <ElOption label="Linux" value="linux" />
            <ElOption label="Windows" value="windows" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="t('图标')">
          <ElSelect
            v-model="form.icon"
            clearable
            filterable
            allow-create
            style="width: 160px"
          >
            <ElOption v-for="i in ICONS" :key="i" :label="i" :value="i" />
          </ElSelect>
        </ElFormItem>
        <ElFormItem :label="t('排序')">
          <ElInputNumber
            v-model="form.sort"
            controls-position="right"
            :min="0"
          />
        </ElFormItem>
        <ElFormItem :label="t('显示')">
          <ElSwitch v-model="form.visible" />
        </ElFormItem>
      </ElForm>
      <template #footer>
        <ElButton @click="editOpen = false">{{ t('取消') }}</ElButton>
        <ElButton :loading="saving" type="primary" @click="save">{{
          t('保存')
        }}</ElButton>
      </template>
    </ElDialog>
  </KitPage>
</template>

<style scoped>
.ic-mono {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
}

.ic-sub {
  margin: 10px 0 0;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
</style>
