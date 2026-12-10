<!--
  授权降级横幅。

  只读模式必须在**每一页**都看得见，不能只放在授权页——真出问题时管理员
  是在下单页发现"点了没反应"，那时候他不会想到去系统设置里翻授权状态。

  做成固定底栏而不是顶部条：不挤压既有布局，也不与页头抢位置。
-->
<template>
  <div
    v-if="show"
    class="license-banner"
    :class="{ 'is-readonly': state === 'readonly' }"
  >
    <el-icon class="license-banner__icon">
      <WarningFilled />
    </el-icon>
    <span class="license-banner__text">{{ message }}</span>
    <el-link
      type="primary"
      :underline="false"
      class="license-banner__link"
      @click="goLicense"
      >{{ $t('去处理') }}</el-link
    >
    <!-- 宽限期可以临时收起（还有十几天，天天挡着底部很烦）；
         只读模式不给关：系统已经不能正常下单了，藏起来只会让人更晚发现。 -->
    <el-icon
      v-if="state !== 'readonly'"
      class="license-banner__close"
      @click="dismiss"
    >
      <CloseOutlined />
    </el-icon>
  </div>
</template>

<script setup lang="ts">
  import { getLoginMode } from '@/utils/login-mode';
  import { ref, computed, onMounted, onBeforeUnmount } from 'vue';
  import { useRouter } from 'vue-router';
  import { WarningFilled } from '@element-plus/icons-vue';
  import { CloseOutlined } from '@/components/icons';
  import {
    getLicenseInfo,
    LICENSE_CHANGED,
    type LicenseState
  } from '@/api/smart/license';
  import { LICENSE_PATH } from '@/utils/license-state';
  import { hasPermission } from '#/admin/kit';

  defineOptions({ name: 'LicenseBanner' });

  const router = useRouter();
  const state = ref<LicenseState | ''>('');
  const message = ref('');
  const hidden = ref(false);

  const show = computed(
    () => !!state.value && state.value !== 'active' && !hidden.value
  );

  const goLicense = () => router.push(LICENSE_PATH);

  // 只在本次会话内隐藏。存 localStorage 的话，客户换了台电脑或换个管理员
  // 就再也看不到提醒了，而问题还在。
  const dismiss = () => {
    hidden.value = true;
    sessionStorage.setItem('license_banner_hidden', '1');
  };

  const load = () => {
    // 没有「系统授权-查看」权限的管理员不去请求（请求了也是 403），横幅不显示——和原来请求失败时一样
    if (!hasPermission('admin:license:get')) return;
    getLicenseInfo()
      .then((d) => {
        if (!d.enabled || !d.status) {
          state.value = '';
          return;
        }
        // 社区版不激活也能用全部功能：「未激活」不是要处理的事，不在每一页底下挂横幅。
        // 授权失效（update_off）只是在线更新关了，照常提示，可以收起
        if (d.community && d.status.state === 'unlicensed') {
          state.value = '';
          return;
        }
        state.value = d.status.state;
        message.value = d.status.message;
        // 只读模式无视本次会话的隐藏：系统已经不能正常工作了
        if (d.status.state === 'readonly') hidden.value = false;
      })
      .catch(() => {
        // 拿不到授权状态（没权限、接口不通）就什么都不显示。
        // 在这里报错等于给每个没有授权权限的管理员弹一个红叉。
      });
  };

  onMounted(() => {
    // 租户端用户不该看到授权提醒——那是我们和站长之间的事，
    // 而且接口本身也要管理员令牌。
    if (getLoginMode() === 'user') return;
    if (sessionStorage.getItem('license_banner_hidden') === '1') {
      hidden.value = true;
    }
    load();
    // 授权页改动授权后要立刻反映到横幅上 —— 否则用户在授权页激活完，
    // 底部还挂着「系统尚未激活」，看起来像是激活没生效。
    window.addEventListener(LICENSE_CHANGED, load);
  });

  onBeforeUnmount(() => window.removeEventListener(LICENSE_CHANGED, load));
</script>

<style lang="scss" scoped>
  .license-banner {
    position: fixed;
    left: 50%;
    bottom: 16px;
    transform: translateX(-50%);
    z-index: 2000;
    display: flex;
    align-items: center;
    gap: 10px;
    max-width: min(920px, calc(100vw - 32px));
    padding: 10px 16px;
    border-radius: 6px;
    font-size: 13px;
    line-height: 1.6;
    color: var(--el-color-warning);
    background: var(--el-color-warning-light-9);
    border: 1px solid var(--el-color-warning-light-5);
    box-shadow: var(--el-box-shadow-light);

    &.is-readonly {
      color: var(--el-color-danger);
      background: var(--el-color-danger-light-9);
      border-color: var(--el-color-danger-light-5);
    }
  }

  .license-banner__icon {
    flex-shrink: 0;
    font-size: 16px;
  }

  .license-banner__text {
    flex: 1;
    min-width: 0;
  }

  .license-banner__link,
  .license-banner__close {
    flex-shrink: 0;
  }

  .license-banner__close {
    cursor: pointer;
    opacity: 0.6;

    &:hover {
      opacity: 1;
    }
  }
</style>
