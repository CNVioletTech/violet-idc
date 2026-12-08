<script lang="ts" setup>
import { computed, defineAsyncComponent, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { AuthenticationLoginExpiredModal } from '@vben/common-ui';
import { BasicLayout, UserDropdown } from '@vben/layouts';
import { preferences } from '@vben/preferences';
import { useAccessStore, useUserStore } from '@vben/stores';

import { User } from '@element-plus/icons-vue';

import {
  ADMIN_LANGS,
  locale as adminLocale,
  switchAdminLang,
  t,
} from '#/admin/kit/i18n';
import { adminGroups } from '#/admin/menu';
import { getCartCount } from '#/api/console';
import { ADMIN_HOME, ADMIN_PROFILE, isAdminMode } from '#/console/mode';
import { loadSite, site, siteInitial } from '#/console/site';
import { useAuthStore } from '#/store';
import LoginForm from '#/views/_core/authentication/login.vue';

import GlobalSearch from './widgets/global-search.vue';
import ProductSwitcher from './widgets/product-switcher.vue';

/**
 * 控制台外壳：顶栏 + 双列侧栏。对应原型 reports/console-2026-11.prototype.html。
 * 顶栏左边：站点名、当前所在的产品线、全局搜索（实例、订单、工单……，见 widgets/global-search.vue）；
 * 右边：费用 / 工单快捷入口、购物车（带件数）、用户名和头像菜单。
 * 九宫格（全部产品与服务）从窄侧栏底下的「全部」和搜索下拉里进。
 *
 * 管理后台用同一个外壳：窄侧栏是菜单组，顶栏的搜索搜的是客户、实例、订单、工单，
 * 不放购物车这些客户端的东西。
 */
/** 这个标签页是不是管理后台。身份在登录时定下，换身份会整页重新进入，不用响应式 */
const admin = isAdminMode();
const home = admin ? ADMIN_HOME : '/overview';

/**
 * 管理后台顶栏的通知铃铛、页面底部的授权提示条。
 * 它们是管理后台的组件，只在管理后台加载；用 glob 取是为了不让客户端的打包带上它们。
 */
const adminParts = import.meta.glob(
  '../adm/components/{NotifyBell,LicenseBanner}/index.vue',
);
const adminPart = (name: string) =>
  admin
    ? defineAsyncComponent(
        adminParts[`../adm/components/${name}/index.vue`] as () => Promise<any>,
      )
    : null;
const NotifyBell = adminPart('NotifyBell');
const LicenseBanner = adminPart('LicenseBanner');
/** 有升级权限的管理员进后台、有新版本时弹出来（什么时候弹见 admin/update/notice.ts） */
const updateNoticeParts = import.meta.glob('../admin/update/notice-host.vue');
const UpdateNotice = admin
  ? defineAsyncComponent(
      updateNoticeParts[
        '../admin/update/notice-host.vue'
      ] as () => Promise<any>,
    )
  : null;
const route = useRoute();
const router = useRouter();
const userStore = useUserStore();
const authStore = useAuthStore();
const accessStore = useAccessStore();

const cartCount = ref(0);
const switcher = ref<InstanceType<typeof ProductSwitcher>>();

const brandName = computed(() => site.name || preferences.app.name);
/** 当前在哪条产品线：取一级菜单的标题，总览页显示「控制台」 */
const section = computed(() => {
  if (admin) {
    // 页面挂在哪一组看路由（「资金流水」的地址是 /analytics/… 但挂在交易与账务下），
    // 不在任何组里的（工作台、个人中心）再看地址的第一段
    const group = route.matched.find((r) =>
      String(r.name ?? '').startsWith('admin-group:'),
    );
    const key = group
      ? String(group.name).slice('admin-group:'.length)
      : route.path.split('/')[1];
    // 管理后台可以切成英文，标题过一遍词表
    return t(
      adminGroups.find((g) => g.key === key)?.title ??
        (key === 'dashboard' ? '工作台' : ''),
    );
  }
  const top = route.matched.find((r) => r.meta?.icon && r.path !== '/overview');
  return String(top?.meta?.title ?? '控制台');
});

// 头像菜单只留「个人中心」，退出按钮由组件自带（与 2.4.0.0 的旧控制台一致）
const menus = computed(() => [
  {
    handler: () => router.push(admin ? ADMIN_PROFILE : '/account/profile'),
    icon: User,
    text: admin ? t('个人中心') : '个人中心',
  },
]);

/** 顶栏的语言按钮：显示的是点了之后会换成的那种语言 */
const nextLang = computed(
  () => ADMIN_LANGS.find((l) => l.key !== adminLocale.value) ?? ADMIN_LANGS[0]!,
);

const avatar = computed(
  () => userStore.userInfo?.avatar || preferences.app.defaultAvatar,
);

async function handleLogout() {
  await authStore.logout(false);
}

function refreshCart() {
  if (admin) return;
  getCartCount()
    .then((n) => (cartCount.value = n))
    .catch(() => {});
}

onMounted(() => {
  loadSite();
  refreshCart();
});
// 从选购页、购物车页离开时件数可能变了，换页面就重新取一次（接口很轻）
watch(() => route.path, refreshCart);
</script>

<template>
  <BasicLayout @clear-preferences-and-logout="handleLogout">
    <template #header-left-1>
      <RouterLink class="hd-brand" :to="home">
        <img v-if="site.logo" :src="site.logo" alt="" />
        <i v-else aria-hidden="true">{{ siteInitial(brandName) }}</i>
        {{ brandName }}
      </RouterLink>
      <span v-if="section" class="hd-section">{{ section }}</span>
      <span v-if="admin" class="hd-admin">{{ t('管理后台') }}</span>
      <!-- 全局搜索：位置照原型，紧跟在当前位置后面。管理后台搜的是客户、实例、订单、工单 -->
      <GlobalSearch :admin @switcher="switcher?.show()" />
    </template>
    <template #header-right-60>
      <template v-if="admin">
        <!-- 语言：管理后台可以用英文，客户端只出中文。点了会刷新页面 -->
        <button
          class="hd-lang"
          :title="nextLang.text"
          type="button"
          @click="switchAdminLang(nextLang.key)"
        >
          {{ nextLang.key === 'en' ? 'EN' : '中' }}
        </button>
        <component :is="NotifyBell" />
      </template>
      <template v-else>
        <RouterLink class="hd-link" to="/billing/overview">费用</RouterLink>
        <RouterLink class="hd-link" to="/support/tickets">工单</RouterLink>
        <RouterLink class="hd-cart" to="/cart">
          购物车<b v-if="cartCount > 0">{{ cartCount }}</b>
        </RouterLink>
      </template>
    </template>
    <template #user-dropdown>
      <UserDropdown
        :avatar
        :menus
        :text="userStore.userInfo?.realName"
        :description="userStore.userInfo?.username"
        @logout="handleLogout"
        @clear-preferences-and-logout="handleLogout"
      />
      <span class="hd-user">{{ userStore.userInfo?.username }}</span>
    </template>
    <template #extra>
      <AuthenticationLoginExpiredModal
        v-model:open="accessStore.loginExpired"
        :avatar
      >
        <LoginForm />
      </AuthenticationLoginExpiredModal>
      <ProductSwitcher v-if="!admin" ref="switcher" />
      <component :is="LicenseBanner" v-if="admin" />
      <component :is="UpdateNotice" v-if="admin" />
      <!-- 窄侧栏最底下的「全部」：打开九宫格。侧栏是 Vben 的组件，没有留插槽，所以单独定位上去 -->
      <button
        v-if="!admin"
        class="rail-all"
        type="button"
        @click="switcher?.show()"
      >
        <svg viewBox="0 0 16 16" aria-hidden="true">
          <rect x="1" y="1" width="6" height="6" rx="1.5" />
          <rect x="9" y="1" width="6" height="6" rx="1.5" />
          <rect x="1" y="9" width="6" height="6" rx="1.5" />
          <rect x="9" y="9" width="6" height="6" rx="1.5" />
        </svg>
        全部
      </button>
    </template>
  </BasicLayout>
</template>

<style scoped>
.hd-brand {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  font-size: 15px;
  font-weight: 600;
  color: hsl(var(--foreground));
  white-space: nowrap;
}

.hd-brand img {
  width: auto;
  height: 22px;
}

/* 没配站点 logo 时的字标：站名首字，跟着主色走（和官网页头的一样） */
.hd-brand i {
  display: inline-grid;
  place-items: center;
  width: 22px;
  height: 22px;
  font-size: 13px;
  font-style: normal;
  font-weight: 700;
  line-height: 1;
  color: #fff;
  background: hsl(var(--primary));
  border-radius: 6px;
}

.hd-section {
  padding-left: 12px;
  margin-left: 12px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
  border-left: 1px solid hsl(var(--border));
}

.hd-admin {
  padding: 1px 8px;
  margin-left: 12px;
  font-size: 12px;
  color: hsl(var(--primary));
  white-space: nowrap;
  background: hsl(var(--primary) / 10%);
  border-radius: 4px;
}

.hd-lang {
  width: 30px;
  height: 30px;
  margin-right: 4px;
  font-size: 12px;
  font-weight: 600;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 6px;
}

.hd-lang:hover {
  color: hsl(var(--foreground));
  background: hsl(var(--muted));
}

.hd-link {
  padding: 6px 8px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
  border-radius: 6px;
}

.hd-link:hover {
  color: hsl(var(--foreground));
  background: hsl(var(--muted));
}

.hd-cart {
  display: inline-flex;
  align-items: center;
  height: 32px;
  padding: 0 12px;
  margin: 0 8px;
  font-size: 14px;
  color: hsl(var(--foreground));
  white-space: nowrap;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.hd-cart:hover {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.hd-cart b {
  display: inline-block;
  min-width: 18px;
  height: 18px;
  padding: 0 4px;
  margin-left: 6px;
  font-size: 12px;
  font-weight: 500;
  line-height: 18px;
  color: hsl(var(--primary-foreground));
  text-align: center;
  background: hsl(var(--primary));
  border-radius: 9px;
}

.hd-user {
  margin-right: 12px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.rail-all {
  position: fixed;
  bottom: 10px;
  left: 6px;
  z-index: 210;
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: center;
  width: 60px;
  padding: 8px 0 6px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 6px;
}

.rail-all:hover {
  color: hsl(var(--foreground));
  background: hsl(var(--muted));
}

.rail-all svg {
  width: 18px;
  height: 18px;
  fill: currentcolor;
}

@media (width <= 768px) {
  .hd-section,
  .hd-link,
  .hd-user,
  .rail-all {
    display: none;
  }
}
</style>
