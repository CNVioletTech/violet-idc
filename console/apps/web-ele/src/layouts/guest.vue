<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { preferences } from '@vben/preferences';
import { useAccessStore } from '@vben/stores';

import { customerLoggedIn } from '#/api/core/user';
import { getSiteShell } from '#/api/storefront';
import { editionHas } from '#/console/edition';
import { loginLocation } from '#/console/guest';
import { guestCartCount, recountGuestCart } from '#/console/guest-cart';
import { lineOn, loadFixedLines } from '#/console/lines';
import { loadSite, site, siteInitial } from '#/console/site';

/**
 * 访客选购外壳。
 *
 * 没登录的访客从官网点进商品目录、配置页、购物车时，看到的不是控制台的侧栏和顶栏，
 * 而是官网的页头页脚——对访客来说这三页是官网的一部分。
 *
 * 页头页脚的 HTML 来自 GET /api/v1/site/shell（后端用官网同一套模板渲染），
 * 导航、品牌主色、联系方式、备案号都跟着后台装修走，这里不重写一遍。
 * 用 Shadow DOM 包起来：官网样式表里有 .nav、.btn、a{…} 这类很泛的选择器，
 * 直接放进控制台会冲掉这边的样式；反过来控制台的全局样式也不会影响页头页脚。
 *
 * 取不到（后端版本旧、接口报错、样式表加载失败）就用下面自带的简单页头页脚，访客照样能买。
 */
const route = useRoute();
const router = useRouter();

const headerHost = ref<HTMLElement>();
const footerHost = ref<HTMLElement>();
/** loading：还在取；shell：官网页头页脚已挂上；plain：没取到，用自带的 */
const mode = ref<'loading' | 'plain' | 'shell'>('loading');

const brandName = computed(() => site.name || preferences.app.name);
const here = computed(() => route.fullPath);
/** 配置页自己有一条商品切换栏，购物车入口放在那上面，外壳的这一条就不显示了 */
const showBar = computed(() => route.name !== 'BuyConfigure');

/**
 * 客户登录着：页头不显示「登录」「免费注册」，换成「进入控制台」。
 * 平常登录着的客户进不到这个外壳（守卫按客户生成路由），会出现的是这几种：
 * 这个标签页早先确认过客户没登录、记成了访客，之后客户在别的标签页登录了；或者那一次没问成。
 * 没有「登录过」的标记就是谁都没登录，不用问。回到这个标签页时再问一次。
 *
 * 官网页头的约定（smart 仓库 internal/storefront/tpl/partials.gohtml）：根元素带 sf-authed 时
 * 隐藏 [data-auth]、露出 [data-authed]；装进 Shadow DOM 时打在宿主元素上（样式表写了 :host(.sf-authed)）。
 */
const accessStore = useAccessStore();
const customer = ref(false);
async function checkCustomer() {
  customer.value = !!accessStore.accessToken && (await customerLoggedIn());
}

function mount(host: HTMLElement, css: string, brandCss: string, html: string) {
  const root = host.shadowRoot ?? host.attachShadow({ mode: 'open' });
  root.replaceChildren();
  const link = document.createElement('link');
  link.rel = 'stylesheet';
  link.href = css;
  root.append(link);
  if (brandCss) {
    const st = document.createElement('style');
    st.textContent = brandCss;
    root.append(st);
  }
  const box = document.createElement('div');
  // 这段 HTML 是本站后端用模板渲染的（字段都转义过），不是用户输入
  box.innerHTML = html;
  root.append(box);
  return { link, root };
}

/** 页头里要脚本的几处：手机菜单开合、产品大菜单切换、登录注册带上「登录后回到这里」 */
function wireHeader(root: ShadowRoot) {
  const nav = root.querySelector('.nav');
  const btn = root.querySelector('[data-mnav]');
  btn?.addEventListener('click', () => {
    const open = nav?.classList.toggle('mopen');
    btn.setAttribute('aria-expanded', open ? 'true' : 'false');
  });
  for (const a of root.querySelectorAll<HTMLElement>('[data-mega]')) {
    a.addEventListener('mouseenter', () => {
      const i = a.dataset.mega;
      for (const e of root.querySelectorAll('[data-mega]'))
        e.classList.toggle('on', e === a);
      for (const e of root.querySelectorAll<HTMLElement>('[data-mega-panel]'))
        e.classList.toggle('on', e.dataset.megaPanel === i);
    });
  }
  // 登录、注册：官网上这两个链接是整页跳转到登录页；在这里改成站内跳转，登录完回到当前页
  const auth = (sel: string, register: boolean) => {
    for (const a of root.querySelectorAll<HTMLAnchorElement>(sel)) {
      a.addEventListener('click', (e) => {
        e.preventDefault();
        router.push(loginLocation(here.value, register));
      });
    }
  };
  auth('a[href$="/console/login"]', false);
  auth('a[href$="/console/register"]', true);
}

async function load() {
  loadSite();
  // 域名这类固定产品线开着没有：决定导航条上出不出「注册域名」
  loadFixedLines();
  const shell = await getSiteShell();
  if (!shell || !headerHost.value || !footerHost.value) {
    mode.value = 'plain';
    return;
  }
  const head = mount(
    headerHost.value,
    shell.css,
    shell.brand_css,
    shell.header,
  );
  mount(footerHost.value, shell.css, shell.brand_css, shell.footer);
  wireHeader(head.root);
  // 样式表到了才算成；加载失败（开发环境没转发官网的静态资源等）就退回自带页头
  head.link.addEventListener('load', () => {
    if (mode.value === 'loading') mode.value = 'shell';
  });
  head.link.addEventListener('error', () => (mode.value = 'plain'));
}

onMounted(() => {
  load();
  checkCustomer();
  // 购物车存在本机：别的标签页加了东西，回到这个标签页时重新数一次
  window.addEventListener('focus', recountGuestCart);
  window.addEventListener('storage', recountGuestCart);
  window.addEventListener('focus', checkCustomer);
});
onBeforeUnmount(() => {
  window.removeEventListener('focus', recountGuestCart);
  window.removeEventListener('storage', recountGuestCart);
  window.removeEventListener('focus', checkCustomer);
});
</script>

<template>
  <div class="gs" :class="`gs--${mode}`">
    <!-- 官网页头。样式表没到之前先占住高度，页面不跳 -->
    <div
      v-show="mode !== 'plain'"
      ref="headerHost"
      class="gs-shell-head"
      :class="{ 'sf-authed': customer }"
    ></div>
    <header v-if="mode === 'plain'" class="gs-head">
      <div class="gs-in">
        <a class="gs-brand" href="/">
          <img v-if="site.logo" alt="" :src="site.logo" />
          <i v-else aria-hidden="true">{{ siteInitial(brandName) }}</i>
          {{ brandName }}
        </a>
        <span class="gs-sp"></span>
        <template v-if="!customer">
          <RouterLink class="gs-link" :to="loginLocation(here)"
            >登录</RouterLink
          >
          <RouterLink class="gs-reg" :to="loginLocation(here, true)">
            注册
          </RouterLink>
        </template>
      </div>
    </header>

    <nav v-if="showBar" class="gs-bar">
      <div class="gs-in">
        <RouterLink active-class="on" to="/buy">全部商品</RouterLink>
        <RouterLink
          v-if="lineOn('domain')"
          active-class="on"
          to="/domain/register"
        >
          注册域名
        </RouterLink>
        <RouterLink v-if="lineOn('mail')" active-class="on" to="/mail/buy">
          企业邮箱
        </RouterLink>
        <RouterLink active-class="on" to="/cart">
          购物车<b v-if="guestCartCount > 0">{{ guestCartCount }}</b>
        </RouterLink>
        <span class="gs-tip">
          现在显示的是访客价，<RouterLink :to="loginLocation(here)"
            >登录</RouterLink
          >后按{{ editionHas('membership') ? '你的会员等级' : '你的账号' }}计价
        </span>
      </div>
    </nav>

    <main class="gs-body">
      <RouterView />
    </main>

    <div
      v-show="mode === 'shell'"
      ref="footerHost"
      :class="{ 'sf-authed': customer }"
    ></div>
    <footer v-if="mode === 'plain'" class="gs-foot">
      <div class="gs-in">{{ brandName }}</div>
    </footer>
  </div>
</template>

<style scoped>
/*
 * 颜色、圆角取官网那一套（smart 仓库 internal/storefront/assets/css/site.css），
 * 品牌主色跟着控制台的主色走（console/site.ts 已按后台配置设好）。
 * 这些变量供三个访客页面共用，所以写在外壳上。
 */
.gs {
  --g-brand: hsl(var(--primary));
  --g-brand-ink: color-mix(in oklab, var(--g-brand) 80%, #000);
  --g-brand-soft: color-mix(in oklab, var(--g-brand) 7%, #fff);
  --g-brand-soft-2: color-mix(in oklab, var(--g-brand) 14%, #fff);
  --g-brand-line: color-mix(in oklab, var(--g-brand) 26%, #fff);
  --g-ink: #0f1a33;
  --g-ink-2: #4b5672;
  --g-ink-3: #8590a6;
  --g-line: #e6ebf3;
  --g-line-2: #d3dae6;
  --g-surface: #f5f8fd;
  --g-hot: #ff5b29;
  --g-shadow:
    0 1px 2px rgb(16 30 70 / 4%), 0 12px 32px -14px rgb(16 30 70 / 16%);

  /* 官网页头的高度：页内吸顶的东西要让开它 */
  --g-head: 66px;

  display: flex;
  flex-direction: column;
  min-height: 100vh;
  font-size: 14px;
  color: var(--g-ink);
  background: #fff;
}

.gs-in {
  box-sizing: border-box;
  width: 100%;
  max-width: 1280px;
  padding: 0 clamp(16px, 4vw, 48px);
  margin: 0 auto;
}

.gs-shell-head {
  position: sticky;
  top: 0;
  z-index: 40;
  min-height: var(--g-head);
  background: #fff;
}

/* 自带的简单页头：官网页头取不到时用 */
.gs-head {
  position: sticky;
  top: 0;
  z-index: 40;
  background: rgb(255 255 255 / 92%);
  border-bottom: 1px solid var(--g-line);
  backdrop-filter: saturate(1.6) blur(14px);
}

.gs-head .gs-in {
  display: flex;
  gap: 16px;
  align-items: center;
  height: var(--g-head);
}

.gs-brand {
  display: inline-flex;
  gap: 10px;
  align-items: center;
  font-size: 18px;
  font-weight: 700;
  color: var(--g-ink);
}

.gs-brand img {
  width: auto;
  height: 30px;
}

.gs-brand i {
  display: inline-grid;
  place-items: center;
  width: 30px;
  height: 30px;
  font-size: 16px;
  font-style: normal;
  font-weight: 800;
  line-height: 1;
  color: #fff;
  background: var(--g-brand);
  border-radius: 8px;
}

.gs-sp {
  flex: 1;
}

.gs-link {
  color: var(--g-ink-2);
}

.gs-link:hover {
  color: var(--g-brand);
}

.gs-reg {
  display: inline-flex;
  align-items: center;
  height: 34px;
  padding: 0 16px;
  font-size: 13px;
  font-weight: 600;
  color: #fff;
  background: var(--g-brand);
  border-radius: 6px;
}

/* 页头下面的一条：全部商品、购物车、访客价提示 */
.gs-bar {
  background: #fff;
  border-bottom: 1px solid var(--g-line);
}

.gs-bar .gs-in {
  display: flex;
  gap: 4px;
  align-items: center;
  min-height: 48px;
}

.gs-bar a {
  padding: 13px 14px;
  color: var(--g-ink-2);
  border-bottom: 2px solid transparent;
}

.gs-bar a.on {
  font-weight: 600;
  color: var(--g-brand);
  border-color: var(--g-brand);
}

.gs-bar a b {
  display: inline-block;
  min-width: 18px;
  padding: 0 5px;
  margin-left: 6px;
  font-size: 12px;
  font-weight: 600;
  line-height: 18px;
  color: #fff;
  text-align: center;
  background: var(--g-hot);
  border-radius: 9px;
}

.gs-tip {
  margin-left: auto;
  font-size: 13px;
  color: var(--g-ink-3);
}

.gs-tip a {
  padding: 0;
  font-weight: 600;
  color: var(--g-brand);
  border: 0;
}

.gs-body {
  flex: 1;
  background: var(--g-surface);
}

.gs-foot {
  padding: 24px 0;
  font-size: 13px;
  color: var(--g-ink-3);
  background: #fff;
  border-top: 1px solid var(--g-line);
}

@media (width <= 760px) {
  .gs {
    --g-head: 56px;
  }

  .gs-tip {
    display: none;
  }
}
</style>
