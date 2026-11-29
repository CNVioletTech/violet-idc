<script lang="ts" setup>
import { computed } from 'vue';

/**
 * 操作系统名称前面的小图标。按名称里的关键词认系统，认不出来的显示首字色块。
 * 图标和官网「支持的系统」是同一套（Simple Icons，CC0），白色图形叠在品牌色方块上，
 * 文件在 src/assets/os，随控制台一起打包，不联网取。
 */
const props = defineProps<{
  /** 只要图标，不带后面的名称 */
  bare?: boolean;
  name?: string;
  /** 图标边长，像素 */
  size?: number;
}>();

const files = import.meta.glob('../../../assets/os/*.svg', {
  eager: true,
  import: 'default',
}) as Record<string, string>;

/** 关键词（不分大小写）→ 图标文件、品牌色。写在前面的优先 */
const ICONS: Array<[RegExp, string, string]> = [
  [/windows|win\s?server|^win/i, 'windows', '#0078d4'],
  [/debian/i, 'debian', '#a81d33'],
  [/ubuntu/i, 'ubuntu', '#e95420'],
  [/centos/i, 'centos', '#262577'],
  [/rocky/i, 'rockylinux', '#10b981'],
  [/alma/i, 'almalinux', '#0f4266'],
  [/fedora/i, 'fedora', '#51a2da'],
  [/arch/i, 'archlinux', '#1793d1'],
  [/suse/i, 'opensuse', '#73ba25'],
  [/freebsd/i, 'freebsd', '#ab2b28'],
  [/alpine/i, 'alpinelinux', '#0d597f'],
  [/red ?hat|rhel/i, 'redhat', '#ee0000'],
  [/docker/i, 'docker', '#2496ed'],
  [/wordpress/i, 'wordpress', '#21759b'],
  [/nginx/i, 'nginx', '#009639'],
  [/mysql/i, 'mysql', '#4479a1'],
  [/linux/i, 'linux', '#1f2733'],
];

const hit = computed(() => {
  const found = ICONS.find(([re]) => re.test(props.name ?? ''));
  if (!found) return null;
  return {
    color: found[2],
    src: files[`../../../assets/os/${found[1]}.svg`] ?? '',
  };
});

/** 认不出的系统：显示名称的第一个字 */
const initial = computed(() => (props.name ?? '').trim().slice(0, 1));
const box = computed(() => {
  const px = `${props.size ?? 16}px`;
  return {
    background: hit.value?.color ?? '',
    fontSize: `${Math.round((props.size ?? 16) * 0.55)}px`,
    height: px,
    width: px,
  };
});
</script>

<template>
  <span v-if="name" class="os">
    <i aria-hidden="true" class="os-ic" :class="{ unknown: !hit }" :style="box">
      <img v-if="hit?.src" alt="" :src="hit.src" />
      <template v-else>{{ initial }}</template>
    </i>
    <template v-if="!bare">{{ name }}</template>
  </span>
</template>

<style scoped>
.os {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  white-space: nowrap;
}

.os-ic {
  display: grid;
  flex: none;
  place-items: center;
  font-style: normal;
  font-weight: 600;
  line-height: 1;
  color: #fff;
  border-radius: 24%;
}

.os-ic.unknown {
  background: hsl(var(--muted-foreground) / 55%);
}

.os-ic img {
  width: 64%;
  height: 64%;
}
</style>
