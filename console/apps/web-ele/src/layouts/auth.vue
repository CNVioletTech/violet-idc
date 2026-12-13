<script lang="ts" setup>
import { computed, onMounted } from 'vue';

import { preferences } from '@vben/preferences';

import { CLIENT_LANGS, locale, switchClientLang, t } from '#/console/i18n';
import { loadSite, site, siteInitial } from '#/console/site';

/**
 * 登录页外壳：全屏左右分栏（2.4.0.0 定稿的版式）。
 * 左边品牌区：背景图铺满并自动加遮罩，上面叠 logo、站名、标语和最多 3 条卖点；
 * 没配背景图时用品牌主色渐变加几何纹理。右边固定宽度的表单栏。
 * 手机上品牌区缩成顶部一条。
 * 表单栏右上角有语言按钮（和登录后顶栏、访客页是同一套：记在浏览器里，换了刷新页面）。
 * 后台配的标语、卖点、登录提示是站长写的内容，不翻。
 */
const name = computed(() => site.name || preferences.app.name);
const bg = computed(() =>
  site.loginBackground
    ? { backgroundImage: `url("${site.loginBackground}")` }
    : {},
);

/** 语言按钮上写的是「另一种语言」的名字，点一下换过去 */
const nextLang = computed(
  () => CLIENT_LANGS.find((l) => l.key !== locale.value) ?? CLIENT_LANGS[0]!,
);

onMounted(loadSite);
</script>

<template>
  <div class="au">
    <section
      class="au-hero"
      :class="{ 'has-bg': site.loginBackground }"
      :style="bg"
    >
      <div class="au-brand">
        <img v-if="site.logo" :src="site.logo" alt="" />
        <i v-else aria-hidden="true">{{ siteInitial(name) }}</i>
        <span>{{ name }}</span>
      </div>
      <div class="au-copy">
        <h1>{{ site.slogan || t('欢迎使用{name}', { name }) }}</h1>
        <ul v-if="site.loginPoints.length > 0">
          <li v-for="p in site.loginPoints" :key="p.title">
            <b>{{ p.title }}</b>
            <span v-if="p.desc">{{ p.desc }}</span>
          </li>
        </ul>
      </div>
    </section>

    <main class="au-form">
      <button
        class="au-lang"
        :title="nextLang.text"
        type="button"
        @click="switchClientLang(nextLang.key)"
      >
        {{ nextLang.text }}
      </button>
      <div class="au-inner">
        <RouterView />
      </div>
    </main>
  </div>
</template>

<style scoped>
.au {
  display: flex;
  min-height: 100vh;
  font-size: 14px;
  color: hsl(var(--foreground));
  background: hsl(var(--card));
}

/* 品牌区：没有背景图时是主色渐变加斜向细线纹理 */
.au-hero {
  position: relative;
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
  padding: 40px 56px 64px;
  overflow: hidden;
  color: #fff;
  background:
    repeating-linear-gradient(
      135deg,
      rgb(255 255 255 / 5%) 0 1px,
      transparent 1px 28px
    ),
    radial-gradient(circle at 82% 18%, rgb(255 255 255 / 22%), transparent 42%),
    linear-gradient(
      150deg,
      hsl(var(--primary)) 0%,
      color-mix(in srgb, hsl(var(--primary)) 62%, #0b1030) 100%
    );
  background-position: center;
  background-size: cover;
}

/* 有背景图：盖一层深色遮罩，保证上面的白字看得清 */
.au-hero.has-bg::before {
  position: absolute;
  inset: 0;
  content: '';
  background: linear-gradient(180deg, rgb(10 14 30 / 55%), rgb(10 14 30 / 78%));
}

.au-brand,
.au-copy {
  position: relative;
}

.au-brand {
  display: flex;
  gap: 10px;
  align-items: center;
  font-size: 18px;
  font-weight: 600;
}

.au-brand img {
  width: auto;
  height: 30px;
}

.au-brand i {
  display: inline-grid;
  place-items: center;
  width: 30px;
  height: 30px;
  font-size: 16px;
  font-style: normal;
  font-weight: 800;
  line-height: 1;
  color: hsl(var(--primary));
  background: #fff;
  border-radius: 4px;
}

.au-copy {
  max-width: 560px;
  margin-top: auto;
}

.au-copy h1 {
  font-size: clamp(26px, 2.6vw, 38px);
  font-weight: 600;
  line-height: 1.3;
}

.au-copy ul {
  display: grid;
  gap: 16px;
  padding: 0;
  margin: 32px 0 0;
  list-style: none;
}

.au-copy li {
  padding-left: 16px;
  border-left: 2px solid rgb(255 255 255 / 55%);
}

.au-copy li b {
  display: block;
  font-size: 16px;
  font-weight: 600;
}

.au-copy li span {
  font-size: 13px;
  opacity: 0.82;
}

.au-form {
  position: relative;
  display: flex;
  flex: none;
  align-items: center;
  justify-content: center;
  width: clamp(440px, 41vw, 1080px);
  padding: 32px;
}

.au-inner {
  width: 100%;
  max-width: 400px;
}

/* 语言按钮：和访客页导航条上的是一个样子（带边框的小按钮） */
.au-lang {
  position: absolute;
  top: 24px;
  right: 32px;
  padding: 0 8px;
  font-size: 13px;
  line-height: 24px;
  color: rgb(0 0 0 / 65%);
  white-space: nowrap;
  cursor: pointer;
  background: none;
  border: 1px solid #d9d9d9;
  border-radius: 2px;
  transition:
    color 0.2s,
    border-color 0.2s;
}

.au-lang:hover {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

@media (width <= 900px) {
  .au {
    position: relative;
    flex-direction: column;
  }

  .au-hero {
    flex: none;
    padding: 18px 20px;
  }

  .au-copy {
    display: none;
  }

  .au-form {
    position: static;
    flex: 1;
    align-items: flex-start;
    width: 100%;
    padding: 28px 20px;
  }

  /* 手机上放不下右上角：挪到品牌条那一行的右边（品牌条是主色底，换成白字白边）。
   * 位置改成相对整页算（上面 .au、.au-form 那两行），跟着页面滚走，不浮在表单上 */
  .au-lang {
    top: 21px;
    right: 20px;
    z-index: 1;
    color: #fff;
    border-color: rgb(255 255 255 / 60%);
  }

  .au-lang:hover {
    color: #fff;
    border-color: #fff;
  }

  .au-brand {
    padding-right: 96px;
  }

  .au-brand span {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}
</style>
