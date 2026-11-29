import type { Ref } from 'vue';

import { onActivated, provide, reactive, watch } from 'vue';

import { THEME_KEY } from 'vue-echarts';

import { ChartTheme, ChartThemeDark } from '#/admin/kit';
import { useThemeStore } from '@/store/modules/theme';

import { useBodyResize } from './use-body-resize';

interface Resizable {
  resize?: () => void;
}

/**
 * 页面里的图表跟着两件事变：
 * 深浅色切换时换配色（配色通过 provide 交给页面里所有的图表组件）；
 * 窗口大小变了、或者从别的页签切回来时重新排版。
 * refs 是页面里各个图表组件的引用。
 */
export function useEcharts(refs: Array<Ref<null | Resizable | undefined>>) {
  const themeStore = useThemeStore();
  const theme = reactive({ ...(themeStore.darkMode ? ChartThemeDark : ChartTheme) });
  provide(THEME_KEY, theme);

  const resizeAll = () => {
    for (const r of refs) r.value?.resize?.();
  };

  watch(
    () => themeStore.darkMode,
    (dark) => Object.assign(theme, dark ? ChartThemeDark : ChartTheme),
  );
  useBodyResize(resizeAll);
  onActivated(resizeAll);
}
