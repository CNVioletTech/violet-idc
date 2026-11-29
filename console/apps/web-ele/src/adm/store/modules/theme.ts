import { computed } from 'vue';

import { usePreferences } from '@vben/preferences';

import { defineStore } from 'pinia';

/** 外观相关的状态。管理后台页面只关心现在是不是深色（图表、编辑器要跟着换配色） */
export const useThemeStore = defineStore('adm-theme', () => {
  const { isDark } = usePreferences();
  const darkMode = computed(() => isDark.value);
  return { darkMode };
});
