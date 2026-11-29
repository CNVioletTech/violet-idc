<!-- 公告管理（管理端）：发布站内公告/通知/系统消息 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="t"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['reload', 'size']"
        :empty-text="$t('还没有发布过公告，点「新建公告」发布第一条')"
        cache-key="Announcements"
      >
        <template #toolbar
          ><el-button type="success" @click="openEdit()"
            >{{ $t('新建公告') }}</el-button
          ></template
        >
        <template #type="{ row }"
          ><el-tag
            size="small"
            effect="plain"
            :type="(TYPES[row.type]?.type as any) || 'info'"
            >{{ TYPES[row.type]?.text || row.type }}</el-tag
          ></template
        >
        <template #description="{ row }">
          <span v-if="row.description">{{ row.description }}</span>
          <kit-text v-else type="placeholder">{{ $t('未填写') }}</kit-text>
        </template>
        <template #status="{ row }"
          ><el-tag
            size="small"
            :type="(ST[row.status]?.type as any) || 'info'"
            >{{ ST[row.status]?.text || row.status }}</el-tag
          ></template
        >
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)"
            >{{ $t('编辑') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm
            :title="$t('删除后用户端不再展示这条公告，确认删除？')"
            :width="240"
            @confirm="rm(row)"
            ><template #reference
              ><el-link type="danger" :underline="false"
                >{{ $t('删除') }}</el-link
              ></template
            ></el-popconfirm
          >
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal
      v-model="vis"
      :title="f.id ? tr('编辑公告') : tr('新建公告')"
      width="560px"
    >
      <el-form ref="fr" :model="f" :rules="rules" label-width="80px">
        <el-form-item :label="$t('类型')" prop="type">
          <el-select v-model="f.type" style="width: 100%">
            <el-option
              v-for="(it, code) in TYPES"
              :key="code"
              :value="code"
              :label="it.text"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('标题')" prop="title"
          ><el-input v-model="f.title" :placeholder="$t('一句话说清这条公告讲什么')"
        /></el-form-item>
        <el-form-item :label="$t('摘要')"
          ><el-input
            v-model="f.description"
            :placeholder="$t('列表中展示的一句话简介，可留空')"
        /></el-form-item>
        <el-form-item :label="$t('内容')"
          ><el-input
            v-model="f.content"
            type="textarea"
            :rows="6"
            :placeholder="$t('公告正文，用户在站内消息中看到的完整内容')"
        /></el-form-item>
      </el-form>
      <template #footer
        ><el-button @click="vis = false">{{ $t('取消') }}</el-button
        ><el-button type="primary" :loading="sv" @click="submit"
          >{{ $t('保存') }}</el-button
        ></template
      >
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
    listMessages,
    createMessage,
    updateMessage,
    deleteMessage
  } from '@/api/smart/admin-system';
  import { getProfile } from '@/api/pve/auth';
  import { fmtTime } from '@/api/smart/finance';
  defineOptions({ name: 'Announcements' });

  const { t: tr } = useI18n();
  const ST: Record<number, { text: string; type: string }> = {
    1: { text: '待发送', type: 'warning' },
    2: { text: '已发送', type: 'success' },
    3: { text: '已读', type: 'info' },
    4: { text: '已完成', type: 'info' }
  };
  // 类型 code 只在接口层出现，界面一律显示中文名；表单选项也由这里生成，避免两处文案漂移
  const TYPES: Record<string, { text: string; type: string }> = {
    announcement: { text: '公告', type: 'primary' },
    notice: { text: '通知', type: 'warning' },
    system: { text: '系统消息', type: 'info' }
  };
  const t = ref<any>(null);
  const fr = ref<FormInstance>();
  const vis = ref(false);
  const sv = ref(false);
  const meId = ref(1);
  const f = reactive<any>({
    id: 0,
    type: 'announcement',
    title: '',
    content: '',
    description: ''
  });
  const rules: FormRules = {
    type: [{ required: true, message: tr('选择类型'), trigger: 'change' }],
    title: [{ required: true, message: tr('输入标题'), trigger: 'blur' }]
  };
  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { columnKey: 'type', label: tr('类型'), slot: 'type', width: 100 },
    { prop: 'title', label: tr('标题'), minWidth: 200, className: 'an-title' },
    {
      columnKey: 'description',
      label: tr('摘要'),
      slot: 'description',
      minWidth: 200
    },
    {
      columnKey: 'status',
      label: tr('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: tr('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: tr('操作'),
      width: 120,
      align: 'center',
      slot: 'action'
    }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listMessages({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => t.value?.reload?.({ page: 1 });
  const openEdit = (row?: any) => {
    if (row)
      Object.assign(f, {
        id: row.id,
        type: row.type,
        title: row.title,
        content: row.content || '',
        description: row.description || ''
      });
    else
      Object.assign(f, {
        id: 0,
        type: 'announcement',
        title: '',
        content: '',
        description: ''
      });
    vis.value = true;
  };
  const submit = () =>
    fr.value?.validate?.((v) => {
      if (!v) return;
      sv.value = true;
      const b: any = {
        type: f.type,
        title: f.title,
        content: f.content || undefined,
        description: f.description || undefined
      };
      if (!f.id) b.creator_id = meId.value;
      (f.id ? updateMessage(f.id, b) : createMessage(b))
        .then(() => {
          KitMessage.success(tr('已保存'));
          vis.value = false;
          reload();
        })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (sv.value = false));
    });
  const rm = (row: any) =>
    deleteMessage(row.id)
      .then(() => {
        KitMessage.success(tr('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  getProfile()
    .then((p: any) => (meId.value = p.userId || 1))
    .catch(() => {});
</script>
<style lang="scss" scoped>
  // 标题是这张表的主体信息，加粗让扫读时先落在它上面
  :deep(.an-title) {
    font-weight: 500;
    color: var(--el-text-color-primary);
  }
</style>
