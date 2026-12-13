import { ref } from 'vue';

import { defineStore } from 'pinia';

/**
 * 「有新版本可更新」的提示状态。在线更新页升级完成后调 refresh() 让提示消失。
 * 新外壳的顶栏还没有放更新提示，这里先只记状态。
 */
export const useUpdateStore = defineStore('adm-update', () => {
  /** 页面用的是不是旧版本的前端文件（升级后没刷新） */
  const stale = ref(false);
  async function refresh() {
    stale.value = false;
  }
  /** 退出登录时外壳会调：setup 写法的仓库要自己带（见 ./user.ts 的说明） */
  function $reset() {
    stale.value = false;
  }
  return { $reset, refresh, stale };
});
