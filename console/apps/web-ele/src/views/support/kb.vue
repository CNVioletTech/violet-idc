<script lang="ts" setup>
import type { KbArticle } from '#/api/support-extra';

import { onDeactivated, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { ElDrawer } from 'element-plus';

import { getKbArticle, listKbArticles } from '#/api/support-extra';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { alt } from '#/views/public/alt';

/**
 * 帮助文档：平台写的使用说明。按标题搜，点标题在右边抽屉里看正文（正文是纯文本）。
 * 地址上带 ?id=文章ID 时直接打开那一篇（顶栏搜索点进来的）。
 */
const keyword = ref('');
/** 实际拿去搜的词：按回车或点「搜索」才生效 */
const applied = ref('');

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<KbArticle>((p, l) => listKbArticles(p, l, applied.value));

function search() {
  applied.value = keyword.value.trim();
  reset();
}

function clear() {
  keyword.value = '';
  search();
}

const drawer = ref(false);
const article = ref<KbArticle | null>(null);
const narrow = ref(false);

async function openArticle(id: number) {
  try {
    article.value = await getKbArticle(id);
    narrow.value = window.innerWidth <= 640;
    drawer.value = true;
  } catch {
    /* 取不到的原因已由请求层提示 */
  }
}

const route = useRoute();
const { isMine } = useTabPage(refresh);
// 这一页被页签缓存着时，别的页面地址上的 ?id= 不是给它的
watch(
  () => (isMine() ? Number(route.query.id) || 0 : 0),
  (id) => {
    if (id) openArticle(id);
  },
  { immediate: true },
);

onMounted(load);
// 抽屉挂在 body 上：页面被缓存到后台时收起来，不然会盖在别的页面上
onDeactivated(() => {
  drawer.value = false;
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('帮助文档') }}</h1>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <form class="kb-bar" @submit.prevent="search">
        <input
          v-model="keyword"
          class="fm-input"
          :placeholder="t('搜索标题')"
          type="search"
          @search="search"
        />
        <button class="sc-btn sc-btn--pri" type="submit">
          {{ t('搜索') }}
        </button>
        <button v-if="applied" class="sc-link" type="button" @click="clear">
          {{ t('清除') }}
        </button>
      </form>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ alt('doc', '标题') }}</th>
              <th>{{ t('分类') }}</th>
              <th class="is-right">{{ t('浏览') }}</th>
              <th>{{ t('更新时间') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="a in rows" :key="a.id">
              <td class="c-main">
                <button
                  class="sc-link kb-title"
                  type="button"
                  @click="openArticle(a.id)"
                >
                  {{ a.title }}
                </button>
              </td>
              <td :data-label="t('分类')">
                <span>{{ a.category || '-' }}</span>
              </td>
              <td class="is-right" :data-label="t('浏览')">
                <span>{{ a.views }}</span>
              </td>
              <td :data-label="t('更新时间')">
                <span>{{ a.updated_at }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img alt="" :src="iconUrl('icons-promo-6')" />
        <p>{{ applied ? t('没有找到相关文档') : t('还没有帮助文档') }}</p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <!-- 手机上占满大半个屏幕：按比例只剩两百来像素，正文没法看 -->
    <ElDrawer
      v-model="drawer"
      append-to-body
      :size="narrow ? '92%' : '880px'"
      :title="article?.title || ''"
    >
      <div v-if="article" class="kb-article">
        <div class="kb-meta">
          <span v-if="article.category" class="sc-hint sc-hint--plain">
            {{ article.category }}
          </span>
          <span>{{ t('浏览 {n}', { n: article.views }) }}</span>
          <span>{{ t('更新于 {time}', { time: article.updated_at }) }}</span>
        </div>
        <div class="kb-content">{{ article.content }}</div>
      </div>
    </ElDrawer>
  </div>
</template>

<style scoped>
.kb-bar {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  padding: 16px 24px;
}

.kb-bar .fm-input {
  width: 240px;
}

.kb-title {
  text-align: left;
  white-space: normal;
}

.kb-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  align-items: center;
  margin-bottom: 16px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.kb-content {
  line-height: 1.8;

  /* 文档里常有长链接、命令，不断行会横向撑破抽屉 */
  overflow-wrap: break-word;
  white-space: pre-wrap;
}

@media (width <= 640px) {
  .kb-bar {
    padding: 12px 16px;
  }

  .kb-bar .fm-input {
    flex: 1 1 100%;
    width: auto;
  }
}
</style>
