<script lang="ts" setup>
import type {
  AdminLook,
  AdminSkin,
  AdminTabStyle,
  AdminTransition,
} from './look';

import { ref } from 'vue';

import { Check } from '@vben/icons';

import { t } from '#/admin/kit/i18n';

import { currentColor, DEFAULT_LOOK, look, resetLook, saveLook } from './look';
import { settingsOpen } from './settings';

/**
 * 主题风格设置面板：照经典版后台右上角「⋮」打开的那个面板的结构和选项来做，
 * 选项接到 Vben 的偏好设置和我们自己的样式上（admin/shell/look.ts）。缩略图是自己用色块画的，
 * 皮肤是自己配的几套颜色（不用图片）。
 */
const tab = ref<'layout' | 'skin' | 'theme'>('theme');

/** 主题色：第一格跟站点品牌色走，其余是 Ant Design 公开色板里的几种主色 */
const COLORS = [
  { color: '', name: '默认' },
  { color: '#1677ff', name: '拂晓蓝' },
  { color: '#f5222d', name: '薄暮' },
  { color: '#fa8c16', name: '日暮' },
  { color: '#fa541c', name: '火山' },
  { color: '#722ed1', name: '酱紫' },
  { color: '#52c41a', name: '极光绿' },
  { color: '#2f54eb', name: '极客蓝' },
];

const TAB_STYLES: { label: string; value: AdminTabStyle }[] = [
  { label: '默认', value: 'default' },
  { label: '圆点', value: 'dot' },
  { label: '标签', value: 'tag' },
  { label: '卡片', value: 'card' },
];

const TRANSITIONS: { label: string; value: AdminTransition }[] = [
  { label: '滑动消退', value: 'fade-slide' },
  { label: '底部消退', value: 'fade-up' },
  { label: '放大渐变', value: 'zoom-in' },
  { label: '缩小渐变', value: 'zoom-out' },
  { label: '淡入淡出', value: 'fade' },
  { label: '无', value: 'none' },
];

/** 常用布局：几组常用的组合，点一下全套换上 */
const PRESETS: { label: string; patch: Partial<AdminLook>; thumb: string }[] = [
  { label: '常规布局', patch: {}, thumb: 'side' },
  { label: '暗色侧栏', patch: { sidebar: 'dark' }, thumb: 'side dark' },
  { label: '双侧栏布局', patch: { double: true }, thumb: 'double' },
  {
    label: '暗色双侧栏',
    patch: { double: true, sidebar: 'dark' },
    thumb: 'double dark',
  },
  { label: '紧凑侧栏布局', patch: { collapsed: true }, thumb: 'side slim' },
  { label: '侧栏彩色图标', patch: { colorful: true }, thumb: 'side colorful' },
  { label: '主色顶栏', patch: { header: 'primary' }, thumb: 'side primary' },
  { label: '卡片页签', patch: { tabStyle: 'card' }, thumb: 'side cards' },
  { label: '上下布局', patch: { logoInHeader: true }, thumb: 'mix' },
  { label: '顶部菜单', patch: { layout: 'top' }, thumb: 'top' },
  { label: '混合菜单', patch: { layout: 'mix' }, thumb: 'mix dark' },
  { label: '内容固定宽度', patch: { fluid: false }, thumb: 'side narrow' },
];

/** 皮肤：自己配的几套颜色 */
const SKINS: { label: string; value: AdminSkin }[] = [
  { label: '经典主题', value: 'classic' },
  { label: '清新主题', value: 'fresh' },
  { label: '现代主题', value: 'modern' },
  { label: '极光渐变', value: 'aurora' },
  { label: '深蓝科技', value: 'tech' },
];

const PRESET_KEYS = [
  'layout',
  'double',
  'sidebar',
  'header',
  'tabStyle',
  'fluid',
  'collapsed',
  'colorful',
  'logoInHeader',
] as const;

function set<K extends keyof AdminLook>(key: K, value: AdminLook[K]) {
  saveLook({ [key]: value } as Partial<AdminLook>);
}

function setCustomColor(v: null | string) {
  saveLook({ color: v || '' });
}

function applyPreset(patch: Partial<AdminLook>) {
  // 预设只管布局和配色，主题色、暗黑模式、皮肤这些个人习惯保留
  const keep = {
    color: look.color,
    dark: look.dark,
    skin: look.skin,
    weak: look.weak,
  };
  saveLook({ ...DEFAULT_LOOK, ...keep, ...patch });
}

const presetActive = (patch: Partial<AdminLook>) => {
  const want = { ...DEFAULT_LOOK, ...patch };
  return PRESET_KEYS.every((k) => look[k] === want[k]);
};

const isPreset = (c: string) => COLORS.some((x) => x.color === c);
</script>

<template>
  <el-drawer
    v-model="settingsOpen"
    append-to-body
    class="as-set"
    :size="300"
    :title="t('主题风格设置')"
  >
    <div class="as-seg">
      <button
        :class="{ on: tab === 'theme' }"
        type="button"
        @click="tab = 'theme'"
      >
        {{ t('主题设置') }}
      </button>
      <button
        :class="{ on: tab === 'layout' }"
        type="button"
        @click="tab = 'layout'"
      >
        {{ t('常用布局') }}
      </button>
      <button
        :class="{ on: tab === 'skin' }"
        type="button"
        @click="tab = 'skin'"
      >
        {{ t('皮肤背景') }}
      </button>
    </div>

    <template v-if="tab === 'theme'">
      <!-- 侧栏风格 -->
      <div class="as-thumbs">
        <button
          v-for="s in ['light', 'dark'] as const"
          :key="s"
          class="as-pick"
          type="button"
          @click="set('sidebar', s)"
        >
          <span class="as-thumb side" :class="s === 'dark' ? 'dark' : ''">
            <i class="s"></i><i class="h"></i>
            <Check v-if="look.sidebar === s" class="ok" />
          </span>
          {{ s === 'light' ? t('亮色侧栏') : t('暗色侧栏') }}
        </button>
      </div>
      <!-- 顶栏风格 -->
      <div class="as-thumbs">
        <button
          v-for="h in ['light', 'dark', 'primary'] as const"
          :key="h"
          class="as-pick"
          type="button"
          @click="set('header', h)"
        >
          <span class="as-thumb head" :class="h">
            <i class="s"></i><i class="h"></i>
            <Check v-if="look.header === h" class="ok" />
          </span>
          {{
            h === 'light'
              ? t('亮色顶栏')
              : h === 'dark'
                ? t('暗色顶栏')
                : t('主色顶栏')
          }}
        </button>
      </div>
      <!-- 主题色 -->
      <div class="as-colors">
        <button
          v-for="c in COLORS"
          :key="c.name"
          :style="{ background: c.color || currentColor() }"
          :title="t(c.name)"
          type="button"
          @click="set('color', c.color)"
        >
          <Check v-if="look.color === c.color" class="size-3.5" />
        </button>
        <el-color-picker
          :model-value="isPreset(look.color) ? '' : look.color"
          size="small"
          :title="t('自定义')"
          @change="setCustomColor"
        />
      </div>
      <div class="as-row">
        <span>{{ t('开启暗黑模式') }}</span>
        <el-switch
          :model-value="look.dark"
          size="small"
          @change="set('dark', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('开启圆角主题') }}</span>
        <el-switch
          :model-value="look.rounded"
          size="small"
          @change="set('rounded', !!$event)"
        />
      </div>

      <div class="as-group">{{ t('导航模式') }}</div>
      <div class="as-thumbs">
        <button
          v-for="m in ['side', 'top', 'mix'] as const"
          :key="m"
          class="as-pick"
          type="button"
          @click="set('layout', m)"
        >
          <span class="as-thumb" :class="m">
            <i class="s"></i><i class="h"></i>
            <Check v-if="look.layout === m" class="ok" />
          </span>
          {{
            m === 'side'
              ? t('左侧菜单')
              : m === 'top'
                ? t('顶部菜单')
                : t('混合菜单')
          }}
        </button>
      </div>
      <div class="as-row">
        <span>{{ t('侧栏双排菜单') }}</span>
        <el-switch
          :disabled="look.layout !== 'side'"
          :model-value="look.double"
          size="small"
          @change="set('double', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('暗色二级侧栏') }}</span>
        <el-switch
          :disabled="look.layout !== 'side' || !look.double"
          :model-value="look.subDark"
          size="small"
          @change="set('subDark', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('混合菜单分割') }}</span>
        <el-switch
          :disabled="look.layout !== 'mix'"
          :model-value="look.split"
          size="small"
          @change="set('split', !!$event)"
        />
      </div>

      <div class="as-group">{{ t('更多配置') }}</div>
      <div class="as-row">
        <span>{{ t('固定顶栏区域') }}</span>
        <el-switch
          :model-value="look.fixedHeader"
          size="small"
          @change="set('fixedHeader', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('Logo置于顶栏') }}</span>
        <el-switch
          :disabled="look.layout !== 'side' || look.double"
          :model-value="look.logoInHeader"
          size="small"
          @change="set('logoInHeader', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('侧栏彩色图标') }}</span>
        <el-switch
          :model-value="look.colorful"
          size="small"
          @change="set('colorful', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('侧栏排它展开') }}</span>
        <el-switch
          :model-value="look.unique"
          size="small"
          @change="set('unique', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('内容区域铺满') }}</span>
        <el-switch
          :model-value="look.fluid"
          size="small"
          @change="set('fluid', !!$event)"
        />
      </div>

      <div class="as-group">{{ t('页签配置') }}</div>
      <div class="as-row">
        <span>{{ t('开启多页签栏') }}</span>
        <el-switch
          :model-value="look.tabs"
          size="small"
          @change="set('tabs', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('页签显示图标') }}</span>
        <el-switch
          :model-value="look.tabIcon"
          size="small"
          @change="set('tabIcon', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('刷新保留页签') }}</span>
        <el-switch
          :model-value="look.tabPersist"
          size="small"
          @change="set('tabPersist', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('页签显示风格') }}</span>
        <el-select
          :model-value="look.tabStyle"
          size="small"
          style="width: 110px"
          @change="set('tabStyle', $event)"
        >
          <el-option
            v-for="s in TAB_STYLES"
            :key="s.value"
            :label="t(s.label)"
            :value="s.value"
          />
        </el-select>
      </div>

      <div class="as-group">{{ t('其它配置') }}</div>
      <div class="as-row">
        <span>{{ t('页面切换缓存') }}</span>
        <el-switch
          :model-value="look.keepAlive"
          size="small"
          @change="set('keepAlive', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('开启全局页脚') }}</span>
        <el-switch
          :model-value="look.footer"
          size="small"
          @change="set('footer', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('开启色弱模式') }}</span>
        <el-switch
          :model-value="look.weak"
          size="small"
          @change="set('weak', !!$event)"
        />
      </div>
      <div class="as-row">
        <span>{{ t('路由切换动画') }}</span>
        <el-select
          :model-value="look.transition"
          size="small"
          style="width: 110px"
          @change="set('transition', $event)"
        >
          <el-option
            v-for="s in TRANSITIONS"
            :key="s.value"
            :label="t(s.label)"
            :value="s.value"
          />
        </el-select>
      </div>
      <el-button class="as-reset" @click="resetLook()">{{
        t('重置')
      }}</el-button>
    </template>

    <div v-else-if="tab === 'layout'" class="as-presets">
      <button
        v-for="p in PRESETS"
        :key="p.label"
        class="as-pick"
        :class="{ on: presetActive(p.patch) }"
        type="button"
        @click="applyPreset(p.patch)"
      >
        <span class="as-thumb big" :class="p.thumb">
          <i class="s"></i><i class="h"></i><i class="t"></i>
        </span>
        {{ t(p.label) }}
      </button>
    </div>

    <div v-else class="as-presets">
      <button
        v-for="s in SKINS"
        :key="s.value"
        class="as-pick"
        :class="{ on: look.skin === s.value }"
        type="button"
        @click="set('skin', s.value)"
      >
        <span class="as-skin" :class="`as-skin--${s.value}`">
          <i class="s"></i><i class="h"></i><i class="c"></i>
          <Check v-if="look.skin === s.value" class="ok" />
        </span>
        {{ t(s.label) }}
      </button>
    </div>
  </el-drawer>
</template>
