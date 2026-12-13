import { computed } from 'vue';

import { usePreferences } from '@vben/preferences';

import { defineStore } from 'pinia';

/** 外观相关的状态。管理后台页面只关心现在是不是深色（图表、编辑器要跟着换配色） */
export const useThemeStore = defineStore('adm-theme', () => {
  const { isDark } = usePreferences();
  const darkMode = computed(() => isDark.value);
  /** 退出登录时外壳会调：setup 写法的仓库要自己带（见 ./user.ts 的说明）。这里没有自己的状态，不用清 */
  function $reset() {}
  return { $reset, darkMode };
});
