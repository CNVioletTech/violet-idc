<!-- 知识库管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminKbTable"
      >
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.keyword"
              :placeholder="$t('标题关键字')"
              clearable
              style="width: 180px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-select
              v-model="where.status"
              :placeholder="$t('状态')"
              clearable
              style="width: 100px"
              @change="reload"
            >
              <el-option :label="$t('已发布')" :value="1" />
              <el-option :label="$t('草稿')" :value="2" />
            </el-select>
            <el-button type="primary" @click="reload">{{ $t('查询') }}</el-button>
            <el-button type="success" @click="openEdit()">{{ $t('新建文章') }}</el-button>
          </el-space>
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">{{
            row.status === 1 ? t('已发布') : t('草稿')
          }}</el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)"
            >{{ $t('编辑') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm :title="$t('确认删除该文章？')" @confirm="doDelete(row)">
            <template #reference
              ><el-link type="danger" :underline="false"
                >{{ $t('删除') }}</el-link
              ></template
            >
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>

    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑文章') : t('新建文章')"
      width="720px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="70px">
        <el-form-item :label="$t('标题')" prop="title"
          ><el-input v-model="form.title" maxlength="120"
        /></el-form-item>
        <el-form-item :label="$t('分类')"
          ><el-input
            v-model="form.category"
            :placeholder="$t('如: 账务 / 产品 / 技术')"
            style="width: 240px"
        /></el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('发布') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('草稿') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('排序')"
          ><el-input-number v-model="form.sort_order" :min="0"
        /></el-form-item>
        <el-form-item :label="$t('内容')" prop="content">
          <el-input
            v-model="form.content"
            type="textarea"
            :rows="12"
            :placeholder="$t('支持 Markdown 文本')"
          />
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
    adminListKbArticles,
    adminCreateKbArticle,
    adminUpdateKbArticle,
    adminDeleteKbArticle,
    type KbArticleItem
  } from '@/api/smart/ticket';

  defineOptions({ name: 'AdminKb' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const where = reactive<{ keyword?: string; status?: number }>({});
  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive<any>({
    id: 0,
    title: '',
    category: '',
    content: '',
    status: 2,
    sort_order: 0
  });
  const rules: FormRules = {
    title: [{ required: true, message: t('请输入标题'), trigger: 'blur' }],
    content: [{ required: true, message: t('请输入内容'), trigger: 'blur' }]
  };

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'title', label: t('标题'), minWidth: 220 },
    {
      prop: 'category',
      label: t('分类'),
      width: 120,
      formatter: (r: any) => r.category || '-'
    },
    { prop: 'views', label: t('浏览量'), width: 90, align: 'center' },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    { prop: 'updated_at', label: t('更新时间'), width: 160 },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 110,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListKbArticles({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openEdit = (row?: KbArticleItem) => {
    if (row) {
      // 管理端列表已带正文
      Object.assign(form, {
        id: row.id,
        title: row.title,
        category: row.category,
        content: row.content || '',
        status: row.status,
        sort_order: row.sort_order
      });
    } else {
      Object.assign(form, {
        id: 0,
        title: '',
        category: '',
        content: '',
        status: 2,
        sort_order: 0
      });
    }
    editVisible.value = true;
  };

  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      const body: any = {
        title: form.title,
        category: form.category,
        content: form.content,
        status: form.status,
        sort_order: form.sort_order
      };
      const p = form.id
        ? adminUpdateKbArticle(form.id, body)
        : adminCreateKbArticle(body);
      p.then(() => {
        KitMessage.success(t('已保存'));
        editVisible.value = false;
        reload();
      })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (saving.value = false));
    });
  };
  const doDelete = (row: KbArticleItem) =>
    adminDeleteKbArticle(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
</script>
