<script lang="ts" setup>
import type { Message } from '#/api/account';

import { onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  deleteMessage,
  listMessages,
  markAllMessagesRead,
  markMessageRead,
} from '#/api/account';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 站内信：系统发给这个账号的通知（到期提醒、订单、工单回复等）。
 * 点开一条就标成已读。「已读」是整个账号共用的，子账号读了主账号那边也算读过。
 */
const unreadOnly = ref(false);
const opened = ref(0);

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<Message>((p, l) => listMessages(p, l, unreadOnly.value));

function setFilter(v: boolean) {
  unreadOnly.value = v;
  opened.value = 0;
  reset();
}

async function open(m: Message) {
  opened.value = opened.value === m.id ? 0 : m.id;
  if (opened.value && !m.read_at) {
    try {
      await markMessageRead(m.id);
      m.read_at = new Date().toISOString();
      rows.value = [...rows.value];
    } catch {
      /* 标已读失败不影响阅读 */
    }
  }
}

async function readAll() {
  try {
    await markAllMessagesRead();
    ElMessage.success(t('已全部标为已读'));
    load();
  } catch {
    /* 已提示 */
  }
}

async function remove(m: Message) {
  try {
    await deleteMessage(m.id);
    load();
  } catch {
    /* 已提示 */
  }
}

onMounted(load);
// 页签缓存：切回来时悄悄重取当前这一页（可能来了新消息），筛选、页码、点开的那一条都不动。
// 这一页不看地址，不会跟着别的页签乱取数
useTabPage(refresh);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('站内信') }}</h1>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="readAll">
        {{ t('全部标为已读') }}
      </button>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          :aria-selected="!unreadOnly"
          :class="{ on: !unreadOnly }"
          role="tab"
          type="button"
          @click="setFilter(false)"
        >
          {{ t('全部') }}
        </button>
        <button
          :aria-selected="unreadOnly"
          :class="{ on: unreadOnly }"
          role="tab"
          type="button"
          @click="setFilter(true)"
        >
          {{ t('未读') }}
        </button>
      </div>

      <ul v-if="rows.length > 0" class="ms-list">
        <li
          v-for="m in rows"
          :key="m.id"
          :class="{ unread: !m.read_at, open: opened === m.id }"
        >
          <button
            class="ms-head"
            type="button"
            :aria-expanded="opened === m.id"
            @click="open(m)"
          >
            <i aria-hidden="true"></i>
            <span class="ms-title">{{ m.title }}</span>
            <time>{{ fmtDate(m.created_at, true) }}</time>
          </button>
          <div v-if="opened === m.id" class="ms-body">
            <p>{{ m.content }}</p>
            <button class="sc-link sc-small" type="button" @click="remove(m)">
              {{ t('删除这条') }}
            </button>
          </div>
        </li>
      </ul>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <p>{{ unreadOnly ? t('没有未读的消息') : t('还没有消息') }}</p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

<style scoped>
.ms-list {
  padding: 0;
  margin: 0;
  list-style: none;
}

.ms-list li {
  border-top: 1px solid var(--sc-split);
}

.ms-list li:first-child {
  border-top: 0;
}

.ms-head {
  display: flex;
  gap: 10px;
  align-items: center;
  width: 100%;
  padding: 12px 24px;
  color: hsl(var(--muted-foreground));
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
}

.ms-head:hover,
.open .ms-head {
  background: var(--sc-fill);
}

.ms-head i {
  flex: none;
  width: 6px;
  height: 6px;
  border-radius: 50%;
}

.unread .ms-head {
  color: var(--sc-text);
}

.unread .ms-head i {
  background: hsl(var(--primary));
}

.unread .ms-title {
  font-weight: 600;
}

.ms-title {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

/* 点开的那一条标题不截断，折行显示全 */
.open .ms-title {
  overflow-wrap: anywhere;
  white-space: normal;
}

.ms-head time {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.ms-body {
  padding: 12px 24px 14px 40px;
  background: var(--sc-fill);
  border-top: 1px solid var(--sc-split);
}

.ms-body p {
  max-width: 88ch;
  margin-bottom: 8px;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

@media (width <= 640px) {
  .ms-head {
    flex-wrap: wrap;
    gap: 2px 10px;
    padding: 12px 16px;
  }

  /* 手机上时间折到标题下面，标题能多显示几个字 */
  .ms-title {
    flex-basis: calc(100% - 16px);
  }

  .ms-head time {
    padding-left: 16px;
  }

  .ms-body {
    padding: 12px 16px 14px 32px;
  }
}
</style>
