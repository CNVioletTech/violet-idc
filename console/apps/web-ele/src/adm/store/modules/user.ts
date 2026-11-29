import { computed, ref } from 'vue';

import { useUserStore as useVbenUserStore } from '@vben/stores';

import { defineStore } from 'pinia';

import request from '@/utils/request';

/** 当前管理员的资料（个人中心等页面显示和修改） */
export interface AdminProfile {
  [key: string]: any;
  avatar?: string;
  email?: string;
  nickname?: string;
  notes?: string;
  phone?: string;
  role?: string;
  totpEnabled?: boolean;
  userId?: number;
  username?: string;
}

/**
 * 管理后台页面读「当前是谁、有哪些权限」的地方。
 * 权限点和角色在登录时已经放进了外壳的用户信息（roles），这里只是换个形状给页面用；
 * 资料（邮箱、手机、两步验证开没开）从 /v1/admin/info 取。
 */
export const useUserStore = defineStore('adm-user', () => {
  const shell = useVbenUserStore();
  const info = ref<AdminProfile | null>(
    shell.userInfo
      ? {
          avatar: shell.userInfo.avatar,
          nickname: shell.userInfo.realName,
          userId: Number(shell.userInfo.userId) || undefined,
          username: shell.userInfo.username,
        }
      : null,
  );
  const owned = computed<string[]>(() => shell.userInfo?.roles ?? []);
  /** 权限点（形如 admin:orders:get） */
  const authorities = computed(() => owned.value.filter((r) => r.includes(':')));
  /** 角色编码 */
  const roles = computed(() => owned.value.filter((r) => !r.includes(':')));

  function setInfo(data?: AdminProfile | null) {
    info.value = data ? { ...info.value, ...data } : null;
    // 顶栏右上角显示的名字和头像跟着变
    if (data && shell.userInfo) {
      shell.setUserInfo({
        ...shell.userInfo,
        avatar: data.avatar ?? shell.userInfo.avatar,
        realName: data.nickname || shell.userInfo.realName,
      });
    }
  }

  async function fetchUserInfo() {
    const res = await request.get('/v1/admin/info');
    const d = res.data?.code === 0 ? res.data.data : null;
    if (!d) throw new Error(res.data?.message || '取不到管理员信息');
    setInfo({
      avatar: d.avatar,
      email: d.email,
      nickname: d.nickname || d.username,
      notes: d.introduction,
      phone: d.phone,
      role: d.roles?.[0]?.roleName || '',
      status: d.status,
      tenantId: d.tenantId,
      totpEnabled: Boolean(d.totpEnabled),
      userId: d.userId,
      username: d.username,
    });
    // 返回值按宽松类型给：个别页面还会从里面读别的字段
    return info.value as any;
  }

  // 第一次用到时把完整资料取回来；失败不影响页面，用登录时已有的那几项
  fetchUserInfo().catch(() => {});

  return { authorities, fetchUserInfo, info, roles, setInfo };
});
