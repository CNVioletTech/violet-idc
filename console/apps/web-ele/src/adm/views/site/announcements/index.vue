<!-- 网站公告管理（announcements 表）：面向官网/租户公开展示，支持草稿与多语言。
     与「消息与通知 → 公告管理」（管理端站内公告/铃铛）是两套，别混用。 -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button
        v-permission="'admin:announcements:post'"
        type="primary"
        @click="openEdit()"
        >{{ $t('新建公告') }}</el-button
      >
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'columns', 'maximized']"
        cache-key="SiteAnnouncementsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="ANNOUNCEMENT_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.title"
              :placeholder="$t('标题')"
              clearable
              style="width: 180px"
              @keyup.enter="reload"
            />
            <el-button type="primary" @click="reload">{{ $t('查询') }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
          </el-space>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(ANNOUNCEMENT_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ ANNOUNCEMENT_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-link
            v-permission="'admin:announcements::put'"
            type="primary"
            :underline="false"
            @click="openEdit(row)"
            >{{ $t('编辑') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm
            :width="240"
            :title="t('删除公告「{v1}」？', { v1: row.title })"
            @confirm="remove(row)"
          >
            <template #reference>
              <el-link
                v-permission="'admin:announcements::delete'"
                type="danger"
                :underline="false"
                >{{ $t('删除') }}</el-link
              >
            </template>
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>
    <!-- 编辑弹窗 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑公告') : t('新建公告')"
      width="640px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="80px">
        <el-form-item :label="$t('标题')" prop="title">
          <el-input v-model="form.title" :placeholder="$t('公告标题')" />
        </el-form-item>
        <el-row :gutter="12">
          <el-col :span="8">
            <el-form-item :label="$t('分类')">
              <el-select v-model="form.category" style="width: 100%">
                <el-option
                  v-for="(txt, k) in ANNOUNCEMENT_CATEGORIES"
                  :key="k"
                  :value="k"
                  :label="txt"
                />
              </el-select>
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item :label="$t('版本号')">
              <el-input v-model="form.version" :placeholder="$t('如 1.2.0，可空')" />
            </el-form-item>
          </el-col>
          <el-col :span="8">
            <el-form-item :label="$t('语言')">
              <el-select v-model="form.lang" style="width: 100%">
                <el-option value="zh-CN" :label="$t('简体中文')" />
                <el-option value="en-US" label="English" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>
        <el-form-item :label="$t('内容')" prop="content">
          <el-input
            v-model="form.content"
            type="textarea"
            :rows="8"
            :placeholder="$t('支持 Markdown')"
          />
        </el-form-item>
        <el-form-item :label="$t('外部链接')">
          <el-input
            v-model="form.link"
            :placeholder="$t('选填，http(s):// 或 /站内路径')"
          />
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio :value="1">{{ $t('发布') }}</el-radio>
            <el-radio :value="2">{{ $t('存为草稿') }}</el-radio>
          </el-radio-group>
          <kit-text type="placeholder" size="xs" style="margin-left: 12px">
            {{ $t('仅「已发布」对租户与官网可见') }}
          </kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listAdminAnnouncements,
    createAnnouncement,
    updateAnnouncement,
    deleteAnnouncement,
    ANNOUNCEMENT_STATUS,
    ANNOUNCEMENT_CATEGORIES
  } from '@/api/smart/admin-ops';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'SiteAnnouncements' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const where = reactive<{ status?: number; title?: string }>({});
  const editVisible = ref(false);
  const saving = ref(false);

  const form = reactive<any>({
    id: 0,
    title: '',
    version: '',
    content: '',
    link: '',
    lang: 'zh-CN',
    category: 'update',
    status: 1
  });

  const rules: FormRules = {
    title: [{ required: true, message: t('请输入标题'), trigger: 'blur' }],
    content: [{ required: true, message: t('请输入内容'), trigger: 'blur' }]
  };

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'title', label: t('标题'), minWidth: 200 },
    {
      prop: 'category',
      label: t('分类'),
      width: 100,
      align: 'center',
      formatter: (r: any) =>
        ANNOUNCEMENT_CATEGORIES[r.category] || r.category || '-'
    },
    {
      prop: 'version',
      label: t('版本'),
      width: 90,
      align: 'center',
      formatter: (r: any) => r.version || '-'
    },
    { prop: 'lang', label: t('语言'), width: 90, align: 'center' },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'published_at',
      label: t('发布时间'),
      width: 165,
      formatter: (r: any) => (r.published_at ? fmtTime(r.published_at) : '-')
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 120,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminAnnouncements({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.status = undefined;
    where.title = undefined;
    reload();
  };

  const openEdit = (row?: any) => {
    if (row) {
      Object.assign(form, {
        id: row.id,
        title: row.title,
        version: row.version || '',
        content: row.content || '',
        link: row.link || '',
        lang: row.lang || 'zh-CN',
        category: row.category || 'update',
        status: row.status ?? 2
      });
    } else {
      Object.assign(form, {
        id: 0,
        title: '',
        version: '',
        content: '',
        link: '',
        lang: 'zh-CN',
        category: 'update',
        status: 1
      });
    }
    editVisible.value = true;
  };

  const submit = () =>
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      const body = {
        title: form.title,
        version: form.version,
        content: form.content,
        link: form.link,
        lang: form.lang,
        category: form.category,
        status: form.status
      };
      (form.id ? updateAnnouncement(form.id, body) : createAnnouncement(body))
        .then(() => {
          KitMessage.success(t('已保存'));
          editVisible.value = false;
          reload();
        })
        .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
        .finally(() => (saving.value = false));
    });

  const remove = (row: any) =>
    deleteAnnouncement(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('删除失败')));
</script>
