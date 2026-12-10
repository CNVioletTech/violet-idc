<script lang="ts" setup>
import { EllipsisVertical, Moon, Sun } from '@vben/icons';

import { t } from '#/admin/kit/i18n';

import { look, saveLook } from './look';
import { openSettings } from './settings';

/**
 * 经典版样式顶栏最右边：暗色开关、「⋮」打开主题风格设置面板。
 */
function toggleDark() {
  saveLook({ dark: !look.dark });
}
</script>

<template>
  <div class="as-he">
    <button
      class="as-dark"
      :class="{ on: look.dark }"
      :title="look.dark ? t('切换到亮色') : t('切换到暗色')"
      type="button"
      @click="toggleDark"
    >
      <i
        ><Moon v-if="look.dark" class="size-3" /><Sun v-else class="size-3"
      /></i>
    </button>
    <button
      class="as-tool as-more"
      :title="t('主题风格设置')"
      type="button"
      @click="openSettings()"
    >
      <EllipsisVertical class="size-4" />
    </button>
  </div>
</template>
