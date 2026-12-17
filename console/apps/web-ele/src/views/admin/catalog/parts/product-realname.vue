<script lang="ts" setup>
import type { ProductRealnamePolicy } from '#/api/admin-product-realname';

import { computed, onMounted, ref, watch } from 'vue';

import {
  ElButton,
  ElFormItem,
  ElRadioButton,
  ElRadioGroup,
} from 'element-plus';

import { hasPermission, t } from '#/admin/kit';
import {
  getProductRealname,
  PERM_PRODUCT_REALNAME_GET,
  PERM_PRODUCT_REALNAME_PUT,
  saveProductRealname,
} from '#/api/admin-product-realname';

/**
 * 商品编辑弹窗里的「实名要求」一项（2.6.0.0 需求表 #12 第 2 条）：跟随全站 / 必须实名 / 不需要。
 * 生效顺序：商品设了听商品 → 商品跟随时看客户所选可用区 → 可用区也跟随时看全站开关。只拦客户新下单（含购物车结算），
 * 代客下单只提示；已经买的不追溯。
 *
 * 这一项不走商品保存接口：打开弹窗时单独取，商品保存成功后由弹窗调这里的 save() 单独存
 * （新建的商品拿到新编号后再存）。没改过就不发请求。
 * 商品管理页按 glob 取它。
 */
defineOptions({ name: 'AdminProductRealname' });

const props = defineProps<{
  /**
   * 第几次打开（商品编辑弹窗每打开一次加一）。弹窗关掉不销毁内容：靠它在每次打开时重新取，
   * 不沿用上一次取到的值和没保存的选择。
   */
  openSeq?: number;
  /** 正在编辑的商品；0 = 新建 */
  productId: number;
}>();

/** 三个选项，「跟随全站」在前（没设置过的商品就是它） */
const POLICIES: { text: string; value: ProductRealnamePolicy }[] = [
  { text: '跟随全站', value: 'inherit' },
  { text: '必须实名', value: 'on' },
  { text: '不需要', value: 'off' },
];
const HINT: Record<ProductRealnamePolicy, string> = {
  inherit:
    '不按商品设置：先看客户所选可用区的实名要求，可用区也是跟随就看全站开关。',
  off: '不管可用区、全站怎么设，买这个商品都不要求实名。',
  on: '不管可用区、全站怎么设，客户没完成实名认证就不能买这个商品。只拦新下单，已经买的不受影响；代客下单不拦，只提示。',
};

const can = {
  get: hasPermission(PERM_PRODUCT_REALNAME_GET),
  put: hasPermission(PERM_PRODUCT_REALNAME_PUT),
};

/** 页面上现在选的 */
const policy = ref<ProductRealnamePolicy>('inherit');
/** 后端现在存的（新建的商品还没存过，就是跟随全站） */
const saved = ref<ProductRealnamePolicy>('inherit');
/** 全站开关「下单必须实名」开没开；null = 不知道（新建的商品还没处问） */
const globalRequired = ref<boolean | null>(null);
const loading = ref(false);
const loadError = ref('');
const saveError = ref('');

/** 已有的商品要有「商品-详情」的权限点才取得到现在的设置；取不到就不显示这一项，免得把别人设好的盖掉 */
const shown = computed(() => (props.productId ? can.get : can.put));
const locked = computed(() => !can.put || loading.value || !!loadError.value);
const dirty = computed(() => policy.value !== saved.value);

/** 同时发出的几次取数只认最后一次（连着打开两个商品） */
let ticket = 0;
async function load() {
  const mine = ++ticket;
  policy.value = 'inherit';
  saved.value = 'inherit';
  globalRequired.value = null;
  loadError.value = '';
  saveError.value = '';
  loading.value = false;
  const id = props.productId;
  if (!id || !can.get) return;
  loading.value = true;
  try {
    const d = await getProductRealname(id);
    if (mine !== ticket) return;
    const value = POLICIES.some((p) => p.value === d.realname_policy)
      ? d.realname_policy
      : 'inherit';
    policy.value = value;
    saved.value = value;
    globalRequired.value =
      typeof d.global_required === 'boolean' ? d.global_required : null;
  } catch (error: any) {
    if (mine !== ticket) return;
    loadError.value = error?.message || t('加载失败');
  } finally {
    if (mine === ticket) loading.value = false;
  }
}

/**
 * 商品保存成功后由弹窗调：把这一项存到 productId（新建的商品传刚拿到的新编号）。
 * 返回空串 = 存好了，或者没改过、不用存；否则是失败的原因（弹窗据此提示，不关窗）。
 */
async function save(productId: number): Promise<string> {
  saveError.value = '';
  if (!shown.value || !can.put || loadError.value || !dirty.value) return '';
  if (!productId) {
    saveError.value = t('没拿到商品编号，请重新打开这个商品再设置');
    return saveError.value;
  }
  try {
    const d = await saveProductRealname(productId, policy.value);
    saved.value = d?.realname_policy ?? policy.value;
    if (typeof d?.global_required === 'boolean')
      globalRequired.value = d.global_required;
    return '';
  } catch (error: any) {
    saveError.value = error?.message || t('保存失败');
    return saveError.value;
  }
}

defineExpose({ save });

// 同一个弹窗再打开（换了商品，或同一个商品重新打开）：重新取。
// 不盯 productId：新建的商品存好以后编号从 0 变成新编号，这时选好的值不能被冲掉
watch(() => props.openSeq, load);
onMounted(load);
</script>

<template>
  <ElFormItem
    v-if="shown"
    class="prn"
    :error="saveError"
    :label="t('实名要求')"
  >
    <ElRadioGroup v-model="policy" :disabled="locked">
      <ElRadioButton v-for="p in POLICIES" :key="p.value" :value="p.value">
        {{ t(p.text) }}
      </ElRadioButton>
    </ElRadioGroup>
    <p v-if="loadError" class="prn-hint prn-bad">
      {{ t('现在的设置没取到：{v1}', { v1: loadError }) }}
      <ElButton link type="primary" @click="load">{{ t('重试') }}</ElButton>
    </p>
    <p v-else class="prn-hint">
      {{ t(HINT[policy]) }}
      <template v-if="policy === 'inherit' && globalRequired !== null">
        {{
          globalRequired
            ? t('全站开关现在：下单必须实名。')
            : t('全站开关现在：不要求实名。')
        }}
      </template>
      <template v-if="!can.put">
        {{ t('你没有修改商品的权限，这一项只能看。') }}
      </template>
    </p>
  </ElFormItem>
</template>

<style scoped>
.prn-hint {
  width: 100%;
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.prn-bad {
  color: var(--el-color-danger);
}
</style>
