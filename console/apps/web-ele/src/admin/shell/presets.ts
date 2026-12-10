import type { AdminLook } from './look';

import { DEFAULT_LOOK, look, saveLook } from './look';

/**
 * 设置面板「常用布局」里的预设：几组常用的组合，点一下全套换上。
 * 每个预设是在默认外观（左侧一列）上改几项；从面板（setting-drawer.vue）里拆出来好写单测。
 */
export const PRESETS: {
  label: string;
  patch: Partial<AdminLook>;
  thumb: string;
}[] = [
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

/** 预设管的那几项：这几项都和某个预设一样，那个预设就亮着 */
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

export function applyPreset(patch: Partial<AdminLook>) {
  // 预设只管布局和配色，主题色、暗黑模式、皮肤这些个人习惯保留
  const keep = {
    color: look.color,
    dark: look.dark,
    skin: look.skin,
    weak: look.weak,
  };
  saveLook({ ...DEFAULT_LOOK, ...keep, ...patch });
}

export function presetActive(patch: Partial<AdminLook>) {
  const want = { ...DEFAULT_LOOK, ...patch };
  return PRESET_KEYS.every((k) => look[k] === want[k]);
}
