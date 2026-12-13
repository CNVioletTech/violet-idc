<script lang="ts" setup>
import type { Notice } from '#/api/account';

import { computed, onMounted, ref } from 'vue';

import { getNotice, listNotices, NOTICE_CATEGORY } from '#/api/account';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { renderMarkdown } from '#/utils/mini-markdown';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 服务公告：左边列表，右边正文。正文是后台用 Markdown 写的。
 * 公告的标题和正文是后台写的内容，不翻；分类名（api 里的 NOTICE_CATEGORY）留着中文原文，显示时包 t()。
 */
const loading = ref(true);
const list = ref<Notice[]>([]);
const current = ref<Notice | null>(null);
const reading = ref(false);

const dateOf = (n: Notice) => fmtDate(n.published_at || n.created_at);
const categoryOf = (n: Notice) =>
  t(NOTICE_CATEGORY[n.category ?? ''] ?? '公告');
/** 公告内容是 Markdown。转换时先整体转义，原文里的 HTML 只当文字显示 */
const body = computed(() =>
  renderMarkdown(current.value?.content?.trim() ?? ''),
);

async function open(n: Notice) {
  current.value = n;
  if (n.content) return;
  reading.value = true;
  try {
    const full = await getNotice(n.id);
    current.value = { ...n, ...full };
  } catch {
    /* 正文取不到就只显示标题 */
  } finally {
    reading.value = false;
  }
}

onMounted(async () => {
  try {
    list.value = await listNotices();
  } catch {
    list.value = [];
  }
  loading.value = false;
  if (list.value[0]) open(list.value[0]);
});

// 页签缓存：切回来时悄悄重取列表（可能发了新公告），正在看的那一条不动；取不到就留着原来的。
// 这一页不看地址，不会跟着别的页签乱取数
useTabPage(async () => {
  try {
    const fresh = await listNotices();
    list.value = fresh;
    if (!current.value && fresh[0]) open(fresh[0]);
  } catch {
    /* 留着原来的 */
  }
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('服务公告') }}</h1>
    </header>

    <div v-loading="loading" class="nc">
      <section v-if="list.length > 0" class="sc-card nc-list">
        <button
          v-for="n in list"
          :key="n.id"
          :class="{ on: current?.id === n.id }"
          type="button"
          @click="open(n)"
        >
          <span class="nc-title">{{ n.title }}</span>
          <span class="nc-meta">
            <span class="sc-hint sc-hint--plain">{{ categoryOf(n) }}</span>
            <time>{{ dateOf(n) }}</time>
          </span>
        </button>
      </section>

      <article v-if="current" v-loading="reading" class="sc-card nc-body">
        <h2>{{ current.title }}</h2>
        <div class="nc-meta">
          <span class="sc-hint sc-hint--plain">{{ categoryOf(current) }}</span>
          <time>{{ dateOf(current) }}</time>
        </div>
        <!-- eslint-disable-next-line vue/no-v-html -- renderMarkdown 已转义 -->
        <div v-if="body" class="nc-md" v-html="body"></div>
        <p v-else-if="!reading" class="sc-muted">
          {{ t('这条公告没有正文。') }}
        </p>
      </article>

      <section
        v-if="!loading && list.length === 0"
        class="sc-card pg-empty nc-empty"
      >
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <p>{{ t('暂时没有公告') }}</p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.nc {
  display: grid;
  grid-template-columns: 340px minmax(0, 1fr);
  gap: 16px;
  align-items: start;
  min-height: 200px;
}

.nc-empty {
  grid-column: 1 / -1;
}

.nc-list {
  overflow: hidden;
}

.nc-list button {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 100%;
  padding: 12px 16px;
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-top: 1px solid var(--sc-split);
  border-left: 2px solid transparent;
}

.nc-list button:first-child {
  border-top: 0;
}

.nc-list button:hover {
  background: var(--sc-fill);
}

/* 选中：浅主色底加左边一条主色线（Ant Design 菜单选中的样子） */
.nc-list button.on {
  background: hsl(var(--primary) / 6%);
  border-left-color: hsl(var(--primary));
}

.nc-list button.on .nc-title {
  color: hsl(var(--primary));
}

.nc-title {
  font-weight: 500;
  overflow-wrap: anywhere;
}

.nc-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 8px;
  align-items: center;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.nc-meta .sc-hint {
  font-size: 12px;
}

.nc-body {
  min-height: 200px;
  padding: 20px 24px 24px;
}

.nc-body h2 {
  margin-bottom: 8px;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
  overflow-wrap: anywhere;
}

.nc-body > .nc-meta {
  padding-bottom: 16px;
  border-bottom: 1px solid var(--sc-split);
}

.nc-body > p {
  max-width: 76ch;
  margin-top: 16px;
}

.nc-md {
  max-width: 76ch;
  overflow-wrap: anywhere;
}

.nc-md :deep(p),
.nc-md :deep(ul),
.nc-md :deep(ol),
.nc-md :deep(blockquote),
.nc-md :deep(pre) {
  margin-top: 14px;
}

.nc-md :deep(h3),
.nc-md :deep(h4),
.nc-md :deep(h5),
.nc-md :deep(h6) {
  margin-top: 22px;
  font-size: 15px;
  font-weight: 600;
}

.nc-md :deep(h3) {
  font-size: 16px;
}

.nc-md :deep(ul),
.nc-md :deep(ol) {
  padding-left: 22px;
}

.nc-md :deep(ul) {
  list-style: disc;
}

.nc-md :deep(ol) {
  list-style: decimal;
}

.nc-md :deep(li) {
  margin-top: 4px;
}

.nc-md :deep(a) {
  color: hsl(var(--primary));
}

.nc-md :deep(a:hover) {
  color: hsl(var(--primary) / 80%);
}

.nc-md :deep(code) {
  padding: 1px 5px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 13px;
  background: rgb(0 0 0 / 4%);
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.nc-md :deep(pre) {
  padding: 10px 12px;
  overflow-x: auto;
  background: var(--sc-fill);
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.nc-md :deep(pre code) {
  padding: 0;
  background: none;
  border: 0;
}

.nc-md :deep(blockquote) {
  padding-left: 12px;
  color: hsl(var(--muted-foreground));
  border-left: 3px solid var(--sc-split);
}

.nc-md :deep(hr) {
  margin: 18px 0;
  border: 0;
  border-top: 1px solid var(--sc-split);
}

@media (width <= 900px) {
  .nc {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (width <= 640px) {
  .nc {
    gap: 8px;
  }

  .nc-body {
    padding: 16px;
  }
}
</style>
