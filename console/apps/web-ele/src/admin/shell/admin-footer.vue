<script lang="ts" setup>
import { computed } from 'vue';

import { preferences } from '@vben/preferences';

import { t } from '#/admin/kit/i18n';
import { site } from '#/console/site';

/**
 * 管理后台（经典版样式）的页脚：一行链接（官网、文档、备案号、后台配的页脚链接、客服），
 * 下面一行版权。内容都来自后台「站点信息」，没配的不显示。
 */
const website = computed(() =>
  /^https?:\/\//i.test(site.footer.website) ? site.footer.website : '/',
);
/** 客服入口：网址可点，电话可拨，别的只显示 */
const serviceHref = computed(() => {
  const v = site.footer.service;
  if (/^https?:\/\//i.test(v)) return v;
  if (/^\+?[\d\- ]{6,}$/.test(v)) return `tel:${v.replaceAll(' ', '')}`;
  return '';
});
const copyright = computed(
  () =>
    `Copyright © ${preferences.copyright.date} ${site.company || site.name || preferences.app.name}`,
);
</script>

<template>
  <div class="as-footer">
    <div class="as-footer__links">
      <a :href="website" target="_blank">{{ t('官网') }}</a>
      <a href="/help/" target="_blank">{{ t('文档') }}</a>
      <!-- 备案号只显示文字：外站地址不写进代码（开源导出的域名检查） -->
      <span v-if="site.footer.icp">{{ site.footer.icp }}</span>
      <span v-if="site.footer.police">{{ site.footer.police }}</span>
      <a
        v-for="(l, i) in site.footer.links"
        :key="i + l.url"
        :href="l.url"
        :target="/^https?:/.test(l.url) ? '_blank' : '_self'"
        >{{ l.name }}</a
      >
      <a v-if="serviceHref" :href="serviceHref" target="_blank"
        >{{ t('客服') }}：{{ site.footer.service }}</a
      >
      <span v-else-if="site.footer.service"
        >{{ t('客服') }}：{{ site.footer.service }}</span
      >
    </div>
    <div>{{ copyright }}</div>
  </div>
</template>
