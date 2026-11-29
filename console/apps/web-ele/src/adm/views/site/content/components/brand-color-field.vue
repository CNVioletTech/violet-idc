<!--
  后台「站点信息 › 品牌主色」：8 个预设色 + 自定义取色，带实时预览和对比度提醒。
  值为空 = 系统默认蓝（亮色 #2f54eb / 暗色 #0052d9）。颜色偏浅只提醒、不拦保存。
-->
<template>
  <div class="bc-field">
    <div class="bc-swatches">
      <button
        v-for="p in PRESETS"
        :key="p.value || 'default'"
        type="button"
        class="bc-swatch"
        :class="{ 'is-active': (modelValue || '') === p.value }"
        :style="{ background: p.color, '--bc-ring': p.color }"
        :title="t(p.label) + (p.value ? ' ' + p.value : '')"
        @click="emit('update:modelValue', p.value)"
      >
        <el-icon v-if="(modelValue || '') === p.value"
          ><CheckOutlined
        /></el-icon>
      </button>
      <el-color-picker
        :model-value="modelValue || null"
        :predefine="PRESETS.map((p) => p.color)"
        @change="(v: string | null) => emit('update:modelValue', normalize(v))"
      />
      <el-input
        :model-value="hexText"
        class="bc-hex"
        :placeholder="t('默认')"
        @update:model-value="onHexInput"
        @blur="hexText = modelValue || ''"
      />
    </div>
    <div class="bc-preview" :style="previewVars">
      <el-button type="primary">{{ t('主要按钮') }}</el-button>
      <el-button>{{ t('次要按钮') }}</el-button>
      <el-link type="primary" underline="never">{{ t('链接文字') }}</el-link>
      <el-tag>{{ t('标签') }}</el-tag>
      <el-switch :model-value="true" />
    </div>
    <div class="bc-contrast" :class="low ? 'is-warn' : 'is-ok'">
      <el-icon>
        <WarningOutlined v-if="low" />
        <CheckCircleOutlined v-else />
      </el-icon>
      <span v-if="low">
        {{
          t(
            '颜色偏浅：按钮上的白字对比度只有 {v}:1，可能看不清。仍然可以保存。',
            {
              v: ratio
            }
          )
        }}
      </span>
      <span v-else>{{ t('按钮白字对比度 {v}:1', { v: ratio }) }}</span>
    </div>
  </div>
</template>

<script lang="ts" setup>
  import { ref, computed, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import {
    CheckOutlined,
    WarningOutlined,
    CheckCircleOutlined
  } from '@/components/icons';
  import { contrastWithWhite, CONTRAST_WARN } from '@/utils/brand-color';

  const props = defineProps<{ modelValue?: string }>();
  const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>();
  const { t } = useI18n();

  /** 系统默认主色（styles/variables.scss），留空时就是它 */
  const DEFAULT_COLOR = '#2f54eb';
  const PRESETS = [
    { value: '', color: DEFAULT_COLOR, label: '默认' },
    { value: '#1677ff', color: '#1677ff', label: '科技蓝' },
    { value: '#0052d9', color: '#0052d9', label: '深海蓝' },
    { value: '#13a8a8', color: '#13a8a8', label: '青碧' },
    { value: '#18a058', color: '#18a058', label: '翠绿' },
    { value: '#ff6a00', color: '#ff6a00', label: '活力橙' },
    { value: '#e03e36', color: '#e03e36', label: '朱红' },
    { value: '#722ed1', color: '#722ed1', label: '雅紫' }
  ];

  const normalize = (v?: string | null) => {
    const s = String(v ?? '')
      .trim()
      .toLowerCase();
    const m = s.match(/^#?([0-9a-f]{3}|[0-9a-f]{6})$/);
    if (!m) return '';
    const h = m[1].length === 3 ? [...m[1]].map((c) => c + c).join('') : m[1];
    return '#' + h;
  };

  const hexText = ref(props.modelValue || '');
  watch(
    () => props.modelValue,
    (v) => (hexText.value = v || '')
  );
  const onHexInput = (v: string) => {
    hexText.value = v;
    if (!v.trim()) emit('update:modelValue', '');
    else if (/^#?([0-9a-f]{6})$/i.test(v.trim()))
      emit('update:modelValue', normalize(v));
  };

  const effective = computed(() => props.modelValue || DEFAULT_COLOR);
  const ratioNum = computed(() => contrastWithWhite(effective.value));
  const ratio = computed(() => ratioNum.value.toFixed(2));
  const low = computed(() => ratioNum.value < CONTRAST_WARN);

  /** 预览区只在局部套这个颜色，不影响整个后台（保存后才全站生效） */
  const previewVars = computed(() => {
    const c = effective.value;
    const mix = (w: number) => `color-mix(in srgb, ${c} ${100 - w}%, #fff)`;
    return {
      '--el-color-primary': c,
      '--el-color-primary-light-3': mix(30),
      '--el-color-primary-light-5': mix(50),
      '--el-color-primary-light-7': mix(70),
      '--el-color-primary-light-8': mix(80),
      '--el-color-primary-light-9': mix(90),
      '--el-color-primary-dark-2': `color-mix(in srgb, ${c} 80%, #000)`
    } as Record<string, string>;
  });
</script>

<style lang="scss" scoped>
  .bc-field {
    width: 100%;
  }

  .bc-swatches {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }

  .bc-swatch {
    width: 28px;
    height: 28px;
    padding: 0;
    border: 0;
    border-radius: 7px;
    display: grid;
    place-items: center;
    color: #fff;
    cursor: pointer;

    &.is-active {
      box-shadow:
        0 0 0 2px var(--el-bg-color),
        0 0 0 4px var(--bc-ring);
    }
  }

  .bc-hex {
    width: 104px;

    :deep(input) {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    }
  }

  .bc-preview {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 12px;
    margin-top: 12px;
    padding: 12px 14px;
    border-radius: 8px;
    background: var(--el-fill-color-lighter);
    border: 1px solid var(--el-border-color-lighter);
  }

  .bc-contrast {
    display: flex;
    align-items: center;
    gap: 6px;
    margin-top: 8px;
    font-size: 12px;

    &.is-ok {
      color: var(--el-color-success);
    }

    &.is-warn {
      color: var(--el-color-warning);
    }
  }
</style>
