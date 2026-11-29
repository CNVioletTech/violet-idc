/**
 * 个人中心的数据：一处加载，各区块共用。
 *
 * 两套「手机 / 邮箱」别搞混：
 * - 登录手机 / 登录邮箱：账号自己绑定的（/v1/user/me，已脱敏），管登录、验证码、找回密码；
 * - 联系手机 / 联系邮箱：租户资料里的（/v1/tenant），续费、工单回复等通知发到这里
 *   （后端 notify_service/dispatch.go 读的就是 tenants.contact_*）。
 * 子账号有自己的登录手机，但通知统一发给租户联系人。
 */
import { reactive, computed } from 'vue';
import { useUserStore } from '@/store/modules/user';
import { isTenantLogin } from '@/api/smart/account';
import {
  getAuthOptions,
  getMyContact,
  type AuthOptions
} from '@/api/smart/auth-extra';
import { getMyTenant, getRealNameStatus } from '@/api/smart/market';
import { getMyTenantRole } from '@/api/smart/tenant-center';

export function useProfile() {
  const isTenant = isTenantLogin();
  const userStore = useUserStore();

  const state = reactive({
    loaded: false,
    /** 登录身份本身（租户端来自 /v1/user/me，管理端来自 store） */
    username: '',
    email: '',
    phone: '',
    hasPassword: true,
    /** 租户资料（子账号拿到的是所属租户的） */
    tenant: {} as Record<string, any>,
    /** 租户内角色：owner / admin / finance / readonly */
    role: 'owner',
    /** 渠道核验通过的姓名 / 证件掩码（插件路径），人工路径的在 tenant.real_name_info */
    latestCert: null as null | { cert_name?: string; cert_no_mask?: string },
    options: null as AuthOptions | null
  });

  const info = computed<Record<string, any>>(
    () => (userStore.info as any) ?? {}
  );
  /** 管理员两步验证开没开（/v1/admin/info 的 totpEnabled） */
  const totpEnabled = computed(() => !!info.value.totpEnabled);
  /** 能不能改租户资料：与后端 memberRoleAllows 一致，只有主账号和「管理员」角色 */
  const canEditTenant = computed(
    () => state.role === 'owner' || state.role === 'admin'
  );
  const isOwner = computed(() => state.role === 'owner');

  async function reloadContact() {
    if (!isTenant) {
      state.username = info.value.username || '';
      state.email = info.value.email || '';
      state.phone = info.value.phone || '';
      state.hasPassword = true;
      return;
    }
    const m = await getMyContact();
    state.username = m.username;
    state.email = m.email;
    state.phone = m.phone;
    state.hasPassword = m.has_password;
  }

  async function reloadTenant() {
    if (!isTenant) return;
    await Promise.allSettled([
      getMyTenant().then((t: any) => (state.tenant = t || {})),
      getMyTenantRole().then((r) => (state.role = r || 'owner')),
      getRealNameStatus().then((s) => (state.latestCert = s?.latest ?? null))
    ]);
  }

  async function load() {
    await Promise.allSettled([
      reloadContact(),
      reloadTenant(),
      getAuthOptions().then((o) => (state.options = o))
    ]);
    state.loaded = true;
  }

  return {
    isTenant,
    state,
    info,
    totpEnabled,
    canEditTenant,
    isOwner,
    load,
    reloadContact,
    reloadTenant
  };
}

export type ProfileCtx = ReturnType<typeof useProfile>;

/** 子账号角色的中文名（与「子账号」页一致） */
export const ROLE_LABELS: Record<string, string> = {
  owner: '主账号',
  admin: '管理员',
  finance: '财务',
  readonly: '只读'
};
