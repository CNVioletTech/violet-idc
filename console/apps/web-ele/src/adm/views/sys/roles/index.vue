<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table ref="t" row-key="roleId" :columns="columns" :datasource="ds" :show-overflow-tooltip="true" :tools="['size']" cache-key="Roles">
        <template #toolbar><el-button type="success" @click="openEdit()">{{ $t('新建角色') }}</el-button></template>
        <template #action="{ row }">
          <!-- 自己所在的角色、权限比自己大的角色：不给编辑、分配权限、删除（超管不限） -->
          <kit-text v-if="locked.has(row.roleId)" tag="span" type="placeholder" size="xs">{{ roleLockText(locked.get(row.roleId)) }}</kit-text>
          <template v-else>
            <el-link type="primary" :underline="false" @click="openEdit(row)">{{ $t('编辑') }}</el-link>
            <el-divider direction="vertical" />
            <el-link type="warning" :underline="false" @click="openPerm(row)">{{ $t('分配权限') }}</el-link>
            <el-divider direction="vertical" />
            <el-popconfirm :title="$t('确认删除？')" @confirm="rm(row)"><template #reference><el-link type="danger" :underline="false">{{ $t('删除') }}</el-link></template></el-popconfirm>
          </template>
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal v-model="vis" :title="f.roleId ? tr('编辑角色') : tr('新建角色')" width="440px">
      <el-form ref="fr" :model="f" :rules="rules" label-width="80px">
        <el-form-item :label="$t('角色编码')" prop="roleCode"><el-input v-model="f.roleCode" :disabled="!!f.roleId" /></el-form-item>
        <el-form-item :label="$t('角色名称')" prop="roleName"><el-input v-model="f.roleName" /></el-form-item>
        <el-form-item :label="$t('备注')"><el-input v-model="f.comments" type="textarea" :rows="2" /></el-form-item>
      </el-form>
      <template #footer><el-button @click="vis=false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="sv" @click="submit">{{ $t('保存') }}</el-button></template>
    </kit-modal>
    <RolePermission v-model="permVis" :role="permRole" />
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { locale } from '#/admin/kit/i18n';
  import { KitMessage } from '#/admin/kit';
  import { lockedRoles, roleLockText, type RoleLock } from '@/utils/role-scope';
  import type { FormInstance, FormRules } from 'element-plus';
  import type { Columns, DatasourceFunction } from '#/admin/kit';
  import { listRoles, createRole, updateRole, deleteRole } from '@/api/smart/admin-system';
  import { fmtTime } from '@/api/smart/finance';
  import RolePermission from './components/role-permission.vue';
  defineOptions({ name: 'SysRoles' });

  const { t: tr } = useI18n();
  const t = ref<any>(null); const fr = ref<FormInstance>(); const vis = ref(false); const sv = ref(false);
  const f = reactive<any>({ roleId: 0, roleCode: '', roleName: '', comments: '' });
  const permVis = ref(false); const permRole = ref<any>(null);
  const openPerm = (row: any) => { permRole.value = row; permVis.value = true; };
  const rules: FormRules = { roleCode: [{ required: true, message: tr('输入编码'), trigger: 'blur' }], roleName: [{ required: true, message: tr('输入名称'), trigger: 'blur' }] };
  const columns = computed<Columns>(() => [
    { prop: 'roleId', label: 'ID', width: 70, align: 'center' },
    { prop: 'roleName', label: tr('角色名称'), minWidth: 140 },
    { prop: 'roleCode', label: tr('编码'), minWidth: 140 },
    { prop: 'comments', label: tr('备注'), minWidth: 160, formatter: (r: any) => r.comments || '-' },
    { prop: 'createTime', label: tr('创建时间'), width: 165, formatter: (r: any) => fmtTime(r.createTime) },
    // 英文下三个动作（Edit / Reset password / Delete 这类）210 宽放不下会折成两行，放宽
    { columnKey: 'action', label: tr('操作'), width: locale.value === 'en' ? 290 : 210, align: 'center', slot: 'action' }
  ]);
  /** 当前管理员动不了的角色（见 utils/role-scope.ts） */
  const locked = ref(new Map<number, RoleLock>());
  const ds: DatasourceFunction = async ({ page, limit }) => { try { const d = await listRoles({ page, limit }); locked.value = await lockedRoles(d.list); return d; } catch (e: any) { KitMessage.error(e.message); return { list: [], count: 0 }; } };
  const reload = () => t.value?.reload?.({ page: 1 });
  const openEdit = (row?: any) => { if (row) Object.assign(f, { roleId: row.roleId, roleCode: row.roleCode, roleName: row.roleName, comments: row.comments || '' }); else Object.assign(f, { roleId: 0, roleCode: '', roleName: '', comments: '' }); vis.value = true; };
  const submit = () => fr.value?.validate?.((v) => { if (!v) return; sv.value = true; const b = { roleCode: f.roleCode, roleName: f.roleName, comments: f.comments || undefined }; (f.roleId ? updateRole(f.roleId, b) : createRole(b)).then(() => { KitMessage.success(tr('已保存')); vis.value = false; reload(); }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (sv.value = false)); });
  const rm = (row: any) => deleteRole(row.roleId).then(() => { KitMessage.success(tr('已删除')); reload(); }).catch((e: Error) => KitMessage.error(e.message));
</script>
