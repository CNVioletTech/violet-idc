<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

import { useUserStore } from '@vben/stores';

import { isImpersonating } from '#/console/actor';
import { t } from '#/console/i18n';

/**
 * 代登录横幅：管理员在后台点「以该客户登录」进来的客户端，页面底部一直挂着一条，写明现在是哪个客户。
 * 客服常常同时处理几个客户，光看顶栏右上角的账号名容易看错；在这里做的操作都记在这位客户名下。
 * 做成固定底栏（和后台的授权提醒条一个摆法）：不挤压页面，也不和页头抢位置。不能收起。
 */
const userStore = useUserStore();
const name = computed(() => userStore.userInfo?.username ?? '');
/** 别的标签页改了记号（客户自己重新登录了、又代登录了别人）时加一，让下面重新看一眼 */
const seen = ref(0);
const show = computed(() => seen.value >= 0 && isImpersonating(name.value));
const onStorage = () => seen.value++;
onMounted(() => window.addEventListener('storage', onStorage));
onBeforeUnmount(() => window.removeEventListener('storage', onStorage));
</script>

<template>
  <div v-if="show" class="actor-bar" role="status">
    <b>{{ t('代登录') }}</b>
    <span>{{
      t('正在以客户「{name}」的身份操作，在这里做的操作都记在这位客户名下。', {
        name,
      })
    }}</span>
  </div>
</template>

<style scoped>
.actor-bar {
  position: fixed;
  bottom: 12px;
  left: 50%;
  z-index: 1900;
  display: flex;
  gap: 8px;
  align-items: baseline;
  max-width: calc(100vw - 24px);
  padding: 8px 14px;
  font-size: 13px;
  line-height: 1.5;
  color: #7a4a00;
  pointer-events: none;
  background: #fff4dc;
  border: 1px solid #f0c36d;
  border-radius: 8px;
  box-shadow: 0 4px 14px rgb(0 0 0 / 12%);
  transform: translateX(-50%);
}

.actor-bar b {
  flex: none;
  padding: 0 6px;
  font-weight: 600;
  color: #fff;
  background: #d48806;
  border-radius: 4px;
}

@media (width <= 640px) {
  .actor-bar {
    width: calc(100vw - 24px);
  }
}
</style>
