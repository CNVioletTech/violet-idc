<script lang="ts" setup>
import { computed, ref, watch } from 'vue';

import { countryName, flagLoader, normCode } from './flags';

/**
 * 地域名前的小国旗（#110 A11）。后端给的 region_country_code 没值、或图标集里没有这个国家时不画；
 * 图按需取（见 flags.ts），取到之前也不占位。alt 是国家名，title 是「国家名（代码）」。
 */
const props = defineProps<{ code?: null | string }>();

const url = ref('');
const name = computed(() => countryName(props.code));
const title = computed(() => {
  const c = normCode(props.code);
  return c && name.value !== c ? `${name.value}（${c}）` : c;
});

let seq = 0;
watch(
  () => props.code,
  async (code) => {
    const mine = ++seq;
    url.value = '';
    const load = flagLoader(code);
    if (!load) return;
    try {
      const u = await load();
      if (mine === seq) url.value = u;
    } catch {
      /* 取不到就不画 */
    }
  },
  { immediate: true },
);
</script>

<template>
  <img v-if="url" :alt="name" class="rf" :src="url" :title="title" />
</template>

<style scoped>
/* 和旁边的字一样高（4:3），基线对齐；浅色国旗加一圈细边免得看不出边界 */
.rf {
  display: inline-block;
  width: 1.2em;
  height: 0.9em;
  margin-right: 4px;
  vertical-align: -0.1em;
  object-fit: cover;
  border-radius: 2px;
  box-shadow: 0 0 0 1px rgb(0 0 0 / 8%);
}
</style>
