<!-- 备案申请（租户端）：草稿 → 提交 → 审核中 → 已备案/驳回（驳回可改后重新提交） -->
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
        cache-key="AccountIcpTable"
      >
        <template #toolbar>
          <el-button type="success" @click="openEdit()">{{ $t('新建备案申请') }}</el-button>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(FILING_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ FILING_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <template v-if="row.status === 0 || row.status === 4">
            <el-link type="primary" :underline="false" @click="openEdit(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :width="240"
              :title="$t('提交后进入平台审核流程，确认提交？')"
              @confirm="doSubmit(row)"
            >
              <template #reference>
                <el-link type="success" :underline="false">{{ $t('提交') }}</el-link>
              </template>
            </el-popconfirm>
          </template>
          <span v-else style="color: var(--el-text-color-placeholder)">
            {{ row.filing_no || row.remark || '-' }}
          </span>
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑备案申请') : t('新建备案申请')"
      width="520px"
    >
      <el-form ref="formRef" :model="form" :rules="rules" label-width="90px">
        <el-form-item :label="$t('备案域名')" prop="domain">
          <el-input v-model="form.domain" placeholder="example.com" />
        </el-form-item>
        <el-form-item :label="$t('主体类型')">
          <el-radio-group v-model="form.org_type">
            <el-radio :value="1">{{ $t('个人') }}</el-radio>
            <el-radio :value="2">{{ $t('企业') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('主体名称')" prop="org_name">
          <el-input
            v-model="form.org_name"
            :placeholder="
              form.org_type === 2 ? t('营业执照上的公司名称') : t('身份证姓名')
            "
          />
        </el-form-item>
        <el-form-item :label="$t('联系人')">
          <el-input v-model="form.contact_name" />
        </el-form-item>
        <el-form-item :label="$t('联系电话')">
          <el-input v-model="form.contact_phone" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submitForm"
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
    listMyFilings,
    createFiling,
    updateFiling,
    submitFiling,
    FILING_STATUS
  } from '@/api/smart/compliance';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'AccountIcp' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const editVisible = ref(false);
  const saving = ref(false);

  const form = reactive<any>({
    id: 0,
    domain: '',
    org_type: 1,
    org_name: '',
    contact_name: '',
    contact_phone: ''
  });

  const rules: FormRules = {
    domain: [{ required: true, message: t('请输入域名'), trigger: 'blur' }],
    org_name: [{ required: true, message: t('请输入主体名称'), trigger: 'blur' }]
  };

  const columns = computed<Columns>(() => [
    { prop: 'domain', label: t('域名'), minWidth: 160 },
    {
      prop: 'org_name',
      label: t('主体'),
      minWidth: 140,
      formatter: (r: any) =>
        t('{v1}（{v2}）', { v1: r.org_name, v2: r.org_type === 2 ? t('企业') : t('个人') })
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'filing_no',
      label: t('备案号'),
      minWidth: 130,
      formatter: (r: any) => r.filing_no || '-'
    },
    {
      prop: 'remark',
      label: t('审核备注'),
      minWidth: 140,
      formatter: (r: any) => r.remark || '-'
    },
    {
      prop: 'created_at',
      label: t('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 130,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listMyFilings({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openEdit = (row?: any) => {
    Object.assign(
      form,
      row
        ? {
            id: row.id,
            domain: row.domain,
            org_type: row.org_type,
            org_name: row.org_name,
            contact_name: row.contact_name || '',
            contact_phone: row.contact_phone || ''
          }
        : {
            id: 0,
            domain: '',
            org_type: 1,
            org_name: '',
            contact_name: '',
            contact_phone: ''
          }
    );
    editVisible.value = true;
  };

  const submitForm = () =>
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      const body = {
        domain: form.domain.trim(),
        org_type: form.org_type,
        org_name: form.org_name.trim(),
        contact_name: form.contact_name.trim(),
        contact_phone: form.contact_phone.trim()
      };
      (form.id ? updateFiling(form.id, body) : createFiling(body))
        .then(() => {
          KitMessage.success(t('已保存'));
          editVisible.value = false;
          reload();
        })
        .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
        .finally(() => (saving.value = false));
    });

  const doSubmit = (row: any) =>
    submitFiling(row.id)
      .then(() => {
        KitMessage.success(t('已提交审核'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('提交失败')));
</script>
