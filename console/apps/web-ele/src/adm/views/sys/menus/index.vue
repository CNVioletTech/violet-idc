<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <div style="margin-bottom:8px"><el-button type="success" @click="openEdit()">{{ $t('新建菜单') }}</el-button><el-button @click="load">{{ $t('刷新') }}</el-button></div>
      <el-table :data="tree" row-key="menuId" border default-expand-all :tree-props="{ children: 'children' }" v-loading="loading">
        <el-table-column prop="title" :label="$t('菜单标题')" min-width="200" />
        <el-table-column prop="path" :label="$t('路径')" min-width="180"><template #default="{ row }">{{ row.path || '-' }}</template></el-table-column>
        <el-table-column :label="$t('类型')" width="90" align="center"><template #default="{ row }">{{ row.menuType === 1 ? t('菜单') : t('目录') }}</template></el-table-column>
        <el-table-column prop="authority" :label="$t('权限标识')" min-width="160"><template #default="{ row }">{{ row.authority || '-' }}</template></el-table-column>
        <el-table-column :label="$t('操作')" width="180" align="center"><template #default="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{ $t('编辑') }}</el-link>
          <el-divider direction="vertical" />
          <el-link v-if="row.menuType === 1" type="warning" :underline="false" @click="openForm(row)">{{ $t('表单') }}</el-link>
          <el-divider v-if="row.menuType === 1" direction="vertical" />
          <el-popconfirm :title="$t('确认删除？')" @confirm="rm(row)"><template #reference><el-link type="danger" :underline="false">{{ $t('删除') }}</el-link></template></el-popconfirm>
        </template></el-table-column>
      </el-table>
    </kit-card>
    <kit-modal v-model="vis" :title="f.menuId ? t('编辑菜单') : t('新建菜单')" width="460px">
      <el-form ref="fr" :model="f" :rules="rules" label-width="90px">
        <el-form-item :label="$t('标题')" prop="title"><el-input v-model="f.title" /></el-form-item>
        <el-form-item :label="$t('类型')" prop="menuType"><el-radio-group v-model="f.menuType"><el-radio-button :value="0">{{ $t('目录') }}</el-radio-button><el-radio-button :value="1">{{ $t('菜单') }}</el-radio-button></el-radio-group></el-form-item>
        <el-form-item :label="$t('上级菜单')"><el-input-number v-model="f.parentId" :min="0" /><kit-text type="placeholder" size="xs" style="margin-left:6px">{{ $t('0为顶级') }}</kit-text></el-form-item>
        <el-form-item :label="$t('路径')"><el-input v-model="f.path" /></el-form-item>
        <el-form-item :label="$t('组件')"><el-input v-model="f.component" /></el-form-item>
        <el-form-item :label="$t('权限标识')"><el-input v-model="f.authority" :placeholder="$t('如 admin:users:get')" /></el-form-item>
        <el-form-item :label="$t('排序')"><el-input-number v-model="f.sortNumber" :min="0" /></el-form-item>
      </el-form>
      <template #footer><el-button @click="vis=false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="sv" @click="submit">{{ $t('保存') }}</el-button></template>
    </kit-modal>

    <!-- 菜单动态表单配置（menu-forms） -->
    <kit-modal v-model="formVis" :title="'表单配置 — ' + (formMenu?.title || '')" width="640px">
      <div v-loading="formLoading">
        <el-alert
          type="info"
          :closable="false"
          :title="$t('为该菜单页面配置表单构建器 schema（JSON），由页面运行时按需消费')"
          style="margin-bottom: 10px"
        />
        <el-input
          v-model="formSchema"
          type="textarea"
          :rows="14"
          spellcheck="false"
          placeholder='{"fields": [...]}'
          style="font-family: monospace"
        />
      </div>
      <template #footer>
        <el-popconfirm v-if="formId" :title="$t('确认删除该表单配置？')" @confirm="rmForm">
          <template #reference>
            <el-button type="danger" plain style="float: left">{{ $t('删除配置') }}</el-button>
          </template>
        </el-popconfirm>
        <el-button @click="formVis = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="formSaving" @click="submitForm">{{ $t('保存') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import {
    listMenus, createMenu, updateMenu, deleteMenu,
    getMenuFormByMenu, createMenuForm, updateMenuForm, deleteMenuForm
  } from '@/api/smart/admin-system';
  defineOptions({ name: 'SysMenus' });

  const { t } = useI18n();
  const tree = ref<any[]>([]); const loading = ref(false);
  const fr = ref<FormInstance>(); const vis = ref(false); const sv = ref(false);
  const f = reactive<any>({ menuId: 0, title: '', menuType: 0, parentId: 0, path: '', component: '', authority: '', sortNumber: 0 });
  const rules: FormRules = { title: [{ required: true, message: t('输入标题'), trigger: 'blur' }] };
  const load = async () => { loading.value = true; try { tree.value = await listMenus(); } catch (e: any) { KitMessage.error(e.message); } finally { loading.value = false; } };
  const openEdit = (row?: any) => { if (row) Object.assign(f, { menuId: row.menuId, title: row.title, menuType: row.menuType, parentId: row.parentId || 0, path: row.path || '', component: row.component || '', authority: row.authority || '', sortNumber: row.sortNumber || 0 }); else Object.assign(f, { menuId: 0, title: '', menuType: 0, parentId: 0, path: '', component: '', authority: '', sortNumber: 0 }); vis.value = true; };
  const submit = () => fr.value?.validate?.((v) => { if (!v) return; sv.value = true; const b: any = { title: f.title, menuType: f.menuType, parentId: f.parentId, path: f.path || undefined, component: f.component || undefined, authority: f.authority || undefined, sortNumber: f.sortNumber, tenantId: 0 }; (f.menuId ? updateMenu(f.menuId, b) : createMenu(b)).then(() => { KitMessage.success(t('已保存')); vis.value = false; load(); }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (sv.value = false)); });
  const rm = (row: any) => deleteMenu(row.menuId).then(() => { KitMessage.success(t('已删除')); load(); }).catch((e: Error) => KitMessage.error(e.message));
  // ==================== 菜单表单配置（menu-forms） ====================
  const formVis = ref(false);
  const formLoading = ref(false);
  const formSaving = ref(false);
  const formMenu = ref<any>(null);
  const formId = ref(0);
  const formSchema = ref('');

  const openForm = async (row: any) => {
    formMenu.value = row;
    formId.value = 0;
    formSchema.value = '';
    formVis.value = true;
    formLoading.value = true;
    try {
      const d = await getMenuFormByMenu(row.menuId);
      formId.value = d.id || 0;
      formSchema.value = typeof d.schema === 'string' ? d.schema : JSON.stringify(d.schema, null, 2);
    } catch {
      // 未配置：保持空白，保存时走创建
    } finally {
      formLoading.value = false;
    }
  };

  const submitForm = () => {
    const schema = formSchema.value.trim();
    if (!schema) { KitMessage.warning(t('请填写表单 schema')); return; }
    try { JSON.parse(schema); } catch { KitMessage.warning(t('schema 不是合法 JSON')); return; }
    formSaving.value = true;
    (formId.value ? updateMenuForm(formId.value, schema) : createMenuForm(formMenu.value.menuId, schema))
      .then(() => { formVis.value = false; KitMessage.success(t('已保存')); })
      .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
      .finally(() => (formSaving.value = false));
  };

  const rmForm = () =>
    deleteMenuForm(formId.value)
      .then(() => { formVis.value = false; KitMessage.success(t('已删除配置')); })
      .catch((e: Error) => KitMessage.error(e.message || t('删除失败')));

  onMounted(load);
</script>
