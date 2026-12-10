<script lang="ts" setup>
import { computed } from 'vue';

import { Fullscreen, Languages, Minimize } from '@vben/icons';

import { useFullscreen } from '@vueuse/core';

import {
  ADMIN_LANGS,
  locale as adminLocale,
  switchAdminLang,
  t,
} from '#/admin/kit/i18n';

/**
 * 经典版样式顶栏右边的前两个按钮：全屏、切换语言（后面是通知、头像，再后面是暗色开关和设置，见 header-end.vue）。
 */
const { isFullscreen, toggle } = useFullscreen();

/** 点了之后会换成的那种语言 */
const nextLang = computed(
  () => ADMIN_LANGS.find((l) => l.key !== adminLocale.value) ?? ADMIN_LANGS[0]!,
);
</script>

<template>
  <div class="as-hr">
    <button
      class="as-tool"
      :title="isFullscreen ? t('退出全屏') : t('全屏')"
      type="button"
      @click="toggle()"
    >
      <Minimize v-if="isFullscreen" class="size-4" />
      <Fullscreen v-else class="size-4" />
    </button>
    <button
      class="as-tool"
      :title="nextLang.text"
      type="button"
      @click="switchAdminLang(nextLang.key)"
    >
      <Languages class="size-4" />
    </button>
  </div>
</template>
