<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table ref="t" row-key="id" :columns="columns" :datasource="ds" :show-overflow-tooltip="true" :tools="['size']" cache-key="SysUsers">
        <template #toolbar>
          <el-input v-model="where.username" :placeholder="$t('用户名')" clearable style="width:180px" @keyup.enter="reload" />
          <el-button type="primary" style="margin-left:8px" @click="reload">{{ $t('查询') }}</el-button>
          <el-button type="success" @click="openEdit()">{{ $t('新建用户') }}</el-button>
        </template>
        <template #status="{ row }"><el-tag size="small" :type="(statusTag(row.status).type as any)">{{ statusTag(row.status).text }}</el-tag></template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{ $t('编辑') }}</el-link>
          <el-divider direction="vertical" />
          <el-link type="warning" :underline="false" @click="openReset(row)">{{ $t('重置密码') }}</el-link>
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal v-model="vis" :title="f.id ? tr('编辑用户') : tr('新建用户')" width="440px">
      <el-form ref="fr" :model="f" :rules="rules" label-width="80px">
        <el-form-item :label="$t('用户名')" prop="username"><el-input v-model="f.username" :disabled="!!f.id" /></el-form-item>
        <el-form-item v-if="!f.id" :label="$t('密码')" prop="password"><el-input v-model="f.password" type="password" show-password :placeholder="$t('至少 8 位，含字母和数字')" /></el-form-item>
        <el-form-item :label="$t('昵称')"><el-input v-model="f.nickname" /></el-form-item>
        <el-form-item :label="$t('手机')"><el-input v-model="f.phone" /></el-form-item>
        <el-form-item :label="$t('邮箱')"><el-input v-model="f.email" /></el-form-item>
        <el-form-item :label="$t('状态')"><el-radio-group v-model="f.status"><el-radio-button v-for="s in ACCOUNT_STATUS_OPTIONS" :key="s" :value="s">{{ ACCOUNT_STATUS[s].text }}</el-radio-button></el-radio-group><span v-if="!ACCOUNT_STATUS_OPTIONS.includes(f.status)" style="margin-left:8px;font-size:12px;color:var(--el-text-color-secondary)">当前：{{ statusTag(f.status).text }}</span></el-form-item>
      </el-form>
      <template #footer><el-button @click="vis=false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="sv" @click="submit">{{ $t('保存') }}</el-button></template>
    </kit-modal>
    <kit-modal v-model="rvis" :title="$t('重置密码')" width="380px">
      <el-input v-model="newPwd" type="password" show-password :placeholder="$t('至少 8 位，含字母和数字')" />
      <template #footer><el-button @click="rvis=false">{{ $t('取消') }}</el-button><el-button type="primary" :loading="rsv" @click="submitReset">{{ $t('确认') }}</el-button></template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox, type FormInstance, type FormRules } from 'element-plus';
  import type { Columns, DatasourceFunction } from '#/admin/kit';
  import { listUsers, createUser, updateUser, resetUserPassword, ACCOUNT_STATUS, ACCOUNT_STATUS_OPTIONS } from '@/api/smart/admin-system';
  import { fmtTime } from '@/api/smart/finance';
  defineOptions({ name: 'SysUsers' });

  const { t: tr } = useI18n();
  // 未收录的值（含自助注册遗留的 0）落到「未指定」，避免误标成「禁用」
  const statusTag = (v: number) => ACCOUNT_STATUS[v] ?? ACCOUNT_STATUS[0];
  const t = ref<any>(null); const fr = ref<FormInstance>(); const vis = ref(false); const sv = ref(false);
  const where = reactive<{ username?: string }>({});
  const f = reactive<any>({ id: 0, username: '', password: '', nickname: '', phone: '', email: '', status: 1 });
  /** 与后端一致的口令强度：至少 8 位且同时含字母与数字 */
  const PWD_RE = /^(?=.*[A-Za-z])(?=.*\d)/;
  const rules: FormRules = { username: [{ required: true, message: tr('输入用户名'), trigger: 'blur' }], password: [{ required: true, min: 8, message: tr('密码至少 8 位，且需同时包含字母和数字'), trigger: 'blur' }, { pattern: /^(?=.*[A-Za-z])(?=.*\d)/, message: tr('密码至少 8 位，且需同时包含字母和数字'), trigger: 'blur' }] };
  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { prop: 'username', label: tr('用户名'), minWidth: 130 },
    { prop: 'nickname', label: tr('昵称'), width: 120, formatter: (r: any) => r.nickname || '-' },
    { prop: 'phone', label: tr('手机'), width: 130, formatter: (r: any) => r.phone || '-' },
    { prop: 'email', label: tr('邮箱'), minWidth: 150, formatter: (r: any) => r.email || '-' },
    { columnKey: 'status', label: tr('状态'), slot: 'status', width: 80, align: 'center' },
    { prop: 'created_at', label: tr('注册时间'), width: 165, formatter: (r: any) => fmtTime(r.created_at) },
    { columnKey: 'action', label: tr('操作'), width: 150, align: 'center', slot: 'action' }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => { try { return await listUsers({ page, limit, ...where }); } catch (e: any) { KitMessage.error(e.message); return { list: [], count: 0 }; } };
  const reload = () => t.value?.reload?.({ page: 1 });
  const openEdit = (row?: any) => { oldStatus.value = row?.status ?? 0; if (row) Object.assign(f, { id: row.id, username: row.username, password: '', nickname: row.nickname || '', phone: row.phone || '', email: row.email || '', status: row.status }); else Object.assign(f, { id: 0, username: '', password: '', nickname: '', phone: '', email: '', status: 1 }); vis.value = true; };
  /**
   * 改成「已禁用」先问一句：他的密钥、供货接口马上失效，他下游客户的机器不停、但续不了费。
   * 列表里看不出这个客户有没有密钥、下游，所以一律提示。原来就是禁用的（只改别的资料）不问
   */
  const DISABLED = 3;
  const oldStatus = ref(0);
  const confirmDisable = () =>
    !f.id || f.status !== DISABLED || oldStatus.value === DISABLED
      ? Promise.resolve(true)
      : ElMessageBox.confirm(
          tr('禁用后，这个客户的密钥和供货接口马上失效。如果他还有下游客户，下游的机器不会停，但续不了费。确定要禁用吗？'),
          tr('禁用用户 {v1}', { v1: f.username }),
          { type: 'warning', confirmButtonText: tr('确认禁用'), cancelButtonText: tr('取消') }
        ).then(() => true, () => false);
  const submit = () => fr.value?.validate?.(async (v) => { if (!v || !(await confirmDisable())) return; sv.value = true; const b: any = { username: f.username, nickname: f.nickname || undefined, phone: f.phone || undefined, email: f.email || undefined, status: f.status }; if (!f.id) b.password = f.password; (f.id ? updateUser(f.id, b) : createUser(b)).then(() => { KitMessage.success(tr('已保存')); vis.value = false; reload(); }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (sv.value = false)); });
  const rvis = ref(false); const rsv = ref(false); const newPwd = ref(''); const rRow = ref<any>(null);
  const openReset = (row: any) => { rRow.value = row; newPwd.value = ''; rvis.value = true; };
  const submitReset = () => { if (newPwd.value.length < 8 || !PWD_RE.test(newPwd.value)) { KitMessage.error(tr('密码至少 8 位，且需同时包含字母和数字')); return; } rsv.value = true; resetUserPassword(rRow.value.id, newPwd.value).then(() => { KitMessage.success(tr('已重置')); rvis.value = false; }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (rsv.value = false)); };
</script>
