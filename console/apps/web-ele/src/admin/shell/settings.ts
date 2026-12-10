import { ref } from 'vue';

/** 主题风格设置面板开着没有（顶栏「⋮」打开，面板在 setting-drawer.vue） */
export const settingsOpen = ref(false);

export function openSettings() {
  settingsOpen.value = true;
}
