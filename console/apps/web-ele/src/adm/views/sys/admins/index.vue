<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table ref="t" row-key="userId" :columns="columns" :datasource="ds" :show-overflow-tooltip="true" :tools="['size']" cache-key="SysAdmins">
        <template #toolbar><el-button type="success" @click="openEdit()">{{ $t('新建管理员') }}</el-button></template>
        <template #status="{ row }"><el-tag size="small" :type="(statusTag(row.status).type as any)">{{ statusTag(row.status).text }}</el-tag></template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{ $t('编辑') }}</el-link>
          <el-divider direction="vertical" />
          <el-link type="warning" :underline="false" @click="openReset(row)">{{ $t('重置密码') }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm :title="$t('确认删除？')" @confirm="rm(row)"><template #reference><el-link type="danger" :underline="false">{{ $t('删除') }}</el-link></template></el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal v-model="vis" :title="f.userId ? tr('编辑管理员') : tr('新建管理员')" width="460px">
      <el-form ref="fr" :model="f" :rules="rules" label-width="80px">
        <el-form-item :label="$t('用户名')" prop="username"><el-input v-model="f.username" :disabled="!!f.userId" /></el-form-item>
        <el-form-item v-if="!f.userId" :label="$t('密码')" prop="password"><el-input v-model="f.password" type="password" show-password :placeholder="$t('至少 8 位，含字母和数字')" /></el-form-item>
        <el-form-item :label="$t('昵称')"><el-input v-model="f.nickname" /></el-form-item>
        <el-form-item :label="$t('邮箱')"><el-input v-model="f.email" /></el-form-item>
        <el-form-item :label="$t('角色')"><el-select v-model="f.roleId" clearable :disabled="editingSelf" style="width:100%"><el-option v-for="r in roles" :key="r.roleId" :label="r.roleName" :value="r.roleId" /></el-select></el-form-item>
        <el-form-item :label="$t('状态')"><el-radio-group v-model="f.status" :disabled="editingSelf"><el-radio-button v-for="s in ACCOUNT_STATUS_OPTIONS" :key="s" :value="s">{{ ACCOUNT_STATUS[s].text }}</el-radio-button></el-radio-group><span v-if="!ACCOUNT_STATUS_OPTIONS.includes(f.status)" style="margin-left:8px;font-size:12px;color:var(--el-text-color-secondary)">当前：{{ statusTag(f.status).text }}</span></el-form-item>
        <!-- 后端禁止改自己的角色/状态（防提权 / 防自锁），控件必须跟着灰掉：
             以前只在 payload 里悄悄剥掉这两个字段，控件照样能拖，
             用户改完点保存看到「已保存」，其实什么都没变。 -->
        <el-form-item v-if="editingSelf">
          <kit-text type="placeholder" size="xs">{{ $t('不能修改自己的角色与状态，请让其他管理员操作') }}</kit-text>
        </el-form-item>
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
  import { ref, reactive, onMounted, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { locale } from '#/admin/kit/i18n';
  import { KitMessage } from '#/admin/kit';
  import { lockedRoles } from '@/utils/role-scope';
  import type { FormInstance, FormRules } from 'element-plus';
  import type { Columns, DatasourceFunction } from '#/admin/kit';
  import { listAdmins, createAdmin, updateAdmin, deleteAdmin, listRoles, ACCOUNT_STATUS, ACCOUNT_STATUS_OPTIONS } from '@/api/smart/admin-system';
  import { fmtTime } from '@/api/smart/finance';
  import { useUserStore } from '@/store/modules/user';
  defineOptions({ name: 'SysAdmins' });

  const { t: tr } = useI18n();
  // admins 与 users 共用 orm.Status 枚举；未收录的值落到「未指定」
  const statusTag = (v: number) => ACCOUNT_STATUS[v] ?? ACCOUNT_STATUS[0];
  const t = ref<any>(null); const fr = ref<FormInstance>(); const vis = ref(false); const sv = ref(false);
  const roles = ref<any[]>([]);
  const f = reactive<any>({ userId: 0, username: '', password: '', nickname: '', email: '', roleId: undefined, status: 1 });
  /**
   * 「正在编辑的是不是我自己」。
   * 只比 userId 不够：/v1/admin/info 不一定回 userId（回不来时 store 里就是 undefined），
   * 那时 `f.userId === undefined` 恒为 false，守卫整个失效，
   * 改自己的角色/状态会被后端 403 —— 而且是整单失败，连昵称都存不进去。
   * 所以 userId 拿不到就退回用户名比对，两者都拿不到时按「就是自己」处理（保守：
   * 宁可少放开两个字段，也不要让整单 403）。
   */
  const editingSelf = computed(() => {
    if (!f.userId) return false; // 新建
    const me = useUserStore().info as any;
    if (me?.userId != null && f.userId != null) {
      return Number(me.userId) === Number(f.userId);
    }
    if (me?.username && f.username) return me.username === f.username;
    return true;
  });
  /** 与后端一致的口令强度：至少 8 位且同时含字母与数字 */
  const PWD_RE = /^(?=.*[A-Za-z])(?=.*\d)/;
  const rules: FormRules = { username: [{ required: true, message: tr('输入用户名'), trigger: 'blur' }], password: [{ required: true, min: 8, message: tr('密码至少 8 位，且需同时包含字母和数字'), trigger: 'blur' }, { pattern: PWD_RE, message: tr('密码至少 8 位，且需同时包含字母和数字'), trigger: 'blur' }] };
  const columns = computed<Columns>(() => [
    { prop: 'userId', label: 'ID', width: 70, align: 'center' },
    { prop: 'username', label: tr('用户名'), minWidth: 130 },
    { prop: 'nickname', label: tr('昵称'), width: 120, formatter: (r: any) => r.nickname || '-' },
    { prop: 'email', label: tr('邮箱'), minWidth: 160, formatter: (r: any) => r.email || '-' },
    { columnKey: 'status', label: tr('状态'), slot: 'status', width: 80, align: 'center' },
    { prop: 'createTime', label: tr('创建时间'), width: 165, formatter: (r: any) => fmtTime(r.createTime || r.created_at) },
    // 英文下三个动作（Edit / Reset password / Delete 这类）190 宽放不下会折成两行，放宽
    { columnKey: 'action', label: tr('操作'), width: locale.value === 'en' ? 280 : 190, align: 'center', slot: 'action' }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => { try { return await listAdmins({ page, limit }); } catch (e: any) { KitMessage.error(e.message); return { list: [], count: 0 }; } };
  const reload = () => t.value?.reload?.({ page: 1 });
  const openEdit = (row?: any) => { if (row) Object.assign(f, { userId: row.userId, username: row.username, password: '', nickname: row.nickname || '', email: row.email || '', roleId: row.roleId, status: row.status }); else Object.assign(f, { userId: 0, username: '', password: '', nickname: '', email: '', roleId: undefined, status: 1 }); vis.value = true; };
  const submit = () => fr.value?.validate?.((v) => { if (!v) return; sv.value = true; const b: any = { username: f.username, nickname: f.nickname || undefined, email: f.email || undefined, roleId: f.roleId, status: f.status }; if (!f.userId) b.password = f.password; /* 后端禁止改自己的角色/状态(防提权/自锁)，整单会被 403 */ if (editingSelf.value) { delete b.roleId; delete b.status; } (f.userId ? updateAdmin(f.userId, b) : createAdmin(b)).then(() => { KitMessage.success(tr('已保存')); vis.value = false; reload(); }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (sv.value = false)); });
  const rm = (row: any) => deleteAdmin(row.userId).then(() => { KitMessage.success(tr('已删除')); reload(); }).catch((e: Error) => KitMessage.error(e.message));
  // reset pwd — 管理员重置走 updateAdmin 或独立接口, 这里用 updateAdmin 传 password
  const rvis = ref(false); const rsv = ref(false); const newPwd = ref(''); const rRow = ref<any>(null);
  const openReset = (row: any) => { rRow.value = row; newPwd.value = ''; rvis.value = true; };
  const submitReset = () => { if (newPwd.value.length < 8 || !PWD_RE.test(newPwd.value)) { KitMessage.error(tr('密码至少 8 位，且需同时包含字母和数字')); return; } rsv.value = true; updateAdmin(rRow.value.userId, { password: newPwd.value }).then(() => { KitMessage.success(tr('已重置')); rvis.value = false; }).catch((e: Error) => KitMessage.error(e.message)).finally(() => (rsv.value = false)); };
  // 权限比自己大的角色不列：后端不让把人换过去（30074）。自己所在的角色可以给别人
  onMounted(async () => {
    try {
      const { list } = await listRoles({ page: 1, limit: 100 });
      const locked = await lockedRoles(list);
      roles.value = list.filter((r: any) => locked.get(r.roleId) !== 'beyond');
    } catch {
      /* 角色取不到：下拉是空的 */
    }
  });
</script>
