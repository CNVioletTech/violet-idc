<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <div style="margin-bottom:8px"><el-button type="success" @click="openEdit()">{{ $t('新建组织') }}</el-button><el-button @click="load">{{ $t('刷新') }}</el-button></div>
      <el-table :data="tree" row-key="organizationId" border default-expand-all :tree-props="{ children: 'children' }" v-loading="loading">
        <el-table-column prop="organizationName" :label="$t('组织名称')" min-width="200" />
        <el-table-column prop="organizationCode" :label="$t('编码')" min-width="140" />
        <el-table-column prop="leaderNickname" :label="$t('负责人')" width="120"><template #default="{ row }">{{ row.leaderNickname || '-' }}</template></el-table-column>
        <el-table-column :label="$t('操作')" width="140" align="center"><template #default="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{ $t('编辑') }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm :title="$t('确认删除？')" @confirm="rm(row)"><template #reference><el-link type="danger" :underline="false">{{ $t('删除') }}</el-link></template></el-popconfirm>
        </template></el-table-column>
      </el-table>
    </kit-card>
    <kit-modal v-model="vis" :title="f.organizationId ? t('编辑组织') : t('新建组织')" width="440px">
      <el-form ref="fr" :model="f" :rules="rules" label-width="90px">
        <el-form-item :label="$t('组织名称')" prop="organizationName"><el-input v-model="f.organizationName" /></el-form-item>
        <el-form-item :label="$t('组织编码')" prop="organizationCode"><el-input v-model="f.organizationCode" :disabled="!!f.organizationId" /></el-form-item>
        <el-form-item :label="$t('上级组织')"><el-input-number v-model="f.parentId" :min="0" /><kit-text type="placeholder" size="xs" style="margin-left:6px">{{ $t('0为顶级') }}</kit-text></el-form-item>
        <el-form-item :label="$t('备注')"><el-input v-model="f.comments" /></el-form-item>
      </el-form>
      <template #footer><el-button @click="vis=false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="sv" @click="submit">{{ $t('保存') }}</el-button></template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import { listOrganizations, createOrganization, updateOrganization, deleteOrganization } from '@/api/smart/admin-system';
  defineOptions({ name: 'SysOrganizations' });

  const { t } = useI18n();
  const tree = ref<any[]>([]); const loading = ref(false);
  const fr = ref<FormInstance>(); const vis = ref(false); const sv = ref(false);
  const f = reactive<any>({ organizationId: 0, organizationName: '', organizationCode: '', parentId: 0, comments: '' });
  const rules: FormRules = { organizationName: [{ required: true, message: t('输入名称'), trigger: 'blur' }], organizationCode: [{ required: true, message: t('输入编码'), trigger: 'blur' }] };
  const load = async () => { loading.value = true; try { tree.value = await listOrganizations(); } catch (e: any) { KitMessage.error(e.message); } finally { loading.value = false; } };
  const openEdit = (row?: any) => { if (row) Object.assign(f, { organizationId: row.organizationId, organizationName: row.organizationName, organizationCode: row.organizationCode, parentId: row.parentId || 0, comments: row.comments || '' }); else Object.assign(f, { organizationId: 0, organizationName: '', organizationCode: '', parentId: 0, comments: '' }); vis.value = true; };
  const submit = () => fr.value?.validate?.((v) => { if (!v) return; sv.value = true; const b = { organizationName: f.organizationName, organizationCode: f.organizationCode, parentId: f.parentId, comments: f.comments || undefined }; (f.organizationId ? updateOrganization(f.organizationId, b) : createOrganization(b)).then(() => { KitMessage.success(t('已保存')); vis.value = false; load(); }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (sv.value = false)); });
  const rm = (row: any) => deleteOrganization(row.organizationId).then(() => { KitMessage.success(t('已删除')); load(); }).catch((e: Error) => KitMessage.error(e.message));
  onMounted(load);
</script>
