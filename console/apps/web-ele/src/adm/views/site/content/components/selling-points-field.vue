<!--
  后台「站点信息 › 登录页卖点」：最多 3 条，每条「标题 + 一句说明」，显示在登录页品牌区标语下方。
  存储格式是 JSON 数组 [{"title":"…","desc":"…"}]，后端保存时会再校验一遍。不填则不显示。
-->
<template>
  <div class="sp-field">
    <div v-for="(p, i) in list" :key="i" class="sp-row">
      <span class="sp-no">{{ i + 1 }}</span>
      <el-input
        v-model="p.title"
        :maxlength="20"
        :placeholder="t('标题，如：分钟级开通')"
        class="sp-title"
        @input="sync"
      />
      <el-input
        v-model="p.desc"
        :maxlength="60"
        :placeholder="t('一句话说明')"
        class="sp-desc"
        @input="sync"
      />
      <el-button :icon="DeleteOutlined" @click="remove(i)" />
    </div>
    <el-button :icon="PlusOutlined" :disabled="list.length >= 3" @click="add">
      {{ t('添加（{n}/3）', { n: list.length }) }}
    </el-button>
  </div>
</template>

<script lang="ts" setup>
  import { ref, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { DeleteOutlined, PlusOutlined } from '@/components/icons';

  const props = defineProps<{ modelValue?: string }>();
  const emit = defineEmits<{ (e: 'update:modelValue', v: string): void }>();
  const { t } = useI18n();

  type Point = { title: string; desc: string };
  const parse = (raw?: string): Point[] => {
    try {
      const v = JSON.parse((raw || '').trim() || '[]');
      return Array.isArray(v)
        ? v.slice(0, 3).map((p: any) => ({
            title: String(p?.title ?? ''),
            desc: String(p?.desc ?? '')
          }))
        : [];
    } catch {
      return [];
    }
  };

  const list = ref<Point[]>(parse(props.modelValue));
  let lastEmitted = props.modelValue || '';
  watch(
    () => props.modelValue,
    (v) => {
      // 外部换了值（重新加载配置）才重建列表；自己 emit 回来的不动，免得输入框丢焦点
      if ((v || '') !== lastEmitted) {
        list.value = parse(v);
        lastEmitted = v || '';
      }
    }
  );

  const sync = () => {
    const kept = list.value.filter((p) => p.title.trim() || p.desc.trim());
    lastEmitted = kept.length ? JSON.stringify(kept) : '';
    emit('update:modelValue', lastEmitted);
  };
  const add = () => {
    if (list.value.length < 3) list.value.push({ title: '', desc: '' });
  };
  const remove = (i: number) => {
    list.value.splice(i, 1);
    sync();
  };
</script>

<style lang="scss" scoped>
  .sp-field {
    width: 100%;
    display: grid;
    gap: 10px;
    justify-items: start;
  }

  .sp-row {
    width: 100%;
    display: grid;
    grid-template-columns: 22px 160px minmax(0, 1fr) auto;
    gap: 8px;
    align-items: center;
  }

  .sp-no {
    width: 22px;
    height: 22px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    background: var(--el-fill-color);
  }

  @media screen and (max-width: 768px) {
    .sp-row {
      grid-template-columns: 22px minmax(0, 1fr) auto;

      .sp-desc {
        grid-column: 2 / 3;
      }
    }
  }
</style>
