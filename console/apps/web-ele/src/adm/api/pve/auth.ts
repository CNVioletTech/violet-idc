import { useUserStore } from '@/store/modules/user';

/** 当前管理员的资料 */
export async function getProfile() {
  const store = useUserStore();
  return (await store.fetchUserInfo()) ?? {};
}
