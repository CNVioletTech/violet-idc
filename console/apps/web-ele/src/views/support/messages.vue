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
import { iconUrl } from '#/console/lines';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 站内信：系统发给这个账号的通知（到期提醒、订单、工单回复等）。
 * 点开一条就标成已读。「已读」是整个账号共用的，子账号读了主账号那边也算读过。
 */
const unreadOnly = ref(false);
const opened = ref(0);

const { limit, load, loading, page, reset, rows, total } = usePaged<Message>(
  (p, l) => listMessages(p, l, unreadOnly.value),
);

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
    ElMessage.success('已全部标为已读');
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
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>站内信</h1>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="readAll">
        全部标为已读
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
          全部
        </button>
        <button
          :aria-selected="unreadOnly"
          :class="{ on: unreadOnly }"
          role="tab"
          type="button"
          @click="setFilter(true)"
        >
          未读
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
              删除这条
            </button>
          </div>
        </li>
      </ul>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-4')" alt="" />
        <p>{{ unreadOnly ? '没有未读的消息' : '还没有消息' }}</p>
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
  border-top: 1px solid hsl(var(--border) / 60%);
}

.ms-list li:first-child {
  border-top: 0;
}

.ms-head {
  display: flex;
  gap: 10px;
  align-items: center;
  width: 100%;
  padding: 12px 16px;
  color: hsl(var(--muted-foreground));
  text-align: left;
  cursor: pointer;
  background: none;
  border: 0;
}

.ms-head:hover {
  background: hsl(var(--muted) / 35%);
}

.ms-head i {
  flex: none;
  width: 7px;
  height: 7px;
  border-radius: 50%;
}

.unread .ms-head {
  color: hsl(var(--foreground));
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

.ms-head time {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.ms-body {
  padding: 0 16px 14px 33px;
}

.ms-body p {
  margin-bottom: 8px;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
</style>
