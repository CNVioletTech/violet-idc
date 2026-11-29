<script lang="ts" setup>
import type { Notice } from '#/api/account';

import { computed, onMounted, ref } from 'vue';

import { getNotice, listNotices, NOTICE_CATEGORY } from '#/api/account';
import { iconUrl } from '#/console/lines';
import { renderMarkdown } from '#/utils/mini-markdown';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 服务公告：左边列表，右边正文。
 * 正文是后台用 Markdown 写的。这里先按纯文本原样显示（保留换行），不渲染成富文本——
 * 渲染 Markdown 要引入解析库并做内容过滤，等迁管理后台的公告编辑器时一起处理。
 */
const loading = ref(true);
const list = ref<Notice[]>([]);
const current = ref<Notice | null>(null);
const reading = ref(false);

const dateOf = (n: Notice) => fmtDate(n.published_at || n.created_at);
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
</script>

<template>
  <div class="pg">
    <header class="pg-head"><h1>服务公告</h1></header>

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
          <span class="sc-small sc-muted">
            {{ NOTICE_CATEGORY[n.category ?? ''] ?? '公告' }}，{{ dateOf(n) }}
          </span>
        </button>
      </section>

      <article v-if="current" v-loading="reading" class="sc-card nc-body">
        <h2>{{ current.title }}</h2>
        <div class="sc-small sc-muted">
          {{ NOTICE_CATEGORY[current.category ?? ''] ?? '公告' }}，{{
            dateOf(current)
          }}
        </div>
        <!-- eslint-disable-next-line vue/no-v-html -- renderMarkdown 已转义 -->
        <div v-if="body" class="nc-md" v-html="body"></div>
        <p v-else-if="!reading" class="sc-muted">这条公告没有正文。</p>
      </article>

      <section
        v-if="!loading && list.length === 0"
        class="sc-card pg-empty nc-empty"
      >
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <p>暂时没有公告</p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.nc {
  display: grid;
  grid-template-columns: 340px minmax(0, 1fr);
  gap: 12px;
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
  gap: 2px;
  width: 100%;
  padding: 12px 16px;
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.nc-list button:first-child {
  border-top: 0;
}

.nc-list button:hover {
  background: hsl(var(--muted) / 35%);
}

.nc-list button.on {
  background: hsl(var(--primary) / 8%);
}

.nc-list button.on .nc-title {
  color: hsl(var(--primary));
}

.nc-title {
  font-weight: 600;
}

.nc-body {
  min-height: 200px;
  padding: 20px 24px 24px;
}

.nc-body h2 {
  font-size: 18px;
  font-weight: 600;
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
  text-decoration: underline;
}

.nc-md :deep(code) {
  padding: 1px 5px;
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 13px;
  background: hsl(var(--muted) / 60%);
  border-radius: 4px;
}

.nc-md :deep(pre) {
  padding: 10px 12px;
  overflow-x: auto;
  background: hsl(var(--muted) / 60%);
  border-radius: 6px;
}

.nc-md :deep(pre code) {
  padding: 0;
  background: none;
}

.nc-md :deep(blockquote) {
  padding-left: 12px;
  color: hsl(var(--muted-foreground));
  border-left: 3px solid hsl(var(--border));
}

.nc-md :deep(hr) {
  margin: 18px 0;
  border: 0;
  border-top: 1px solid hsl(var(--border));
}

@media (width <= 900px) {
  .nc {
    grid-template-columns: 1fr;
  }
}
</style>
