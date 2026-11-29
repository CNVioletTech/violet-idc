<script lang="ts" setup>
import type { Ticket, TicketReply } from '#/api/account';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  closeTicket,
  getTicket,
  rateTicket,
  replyTicket,
  TICKET_PRIORITY,
  TICKET_STATUS,
} from '#/api/account';
import { parseAttachments } from '#/api/attachment';
import { fmtDate } from '#/views/instance/parts/shared';

import AttachBox from './parts/attach-box.vue';
import AttachList from './parts/attach-list.vue';

/**
 * 工单详情：问题和往来回复按时间排成对话，下面是回复框。
 * 内容一律按纯文本显示（保留换行），不解析 HTML——工单内容是用户和客服随手写的。
 * 正文和每条回复都可以带附件：图片点开放大，别的文件点了下载。
 */
const route = useRoute();
const id = computed(() => Number(route.params.id));

const loading = ref(true);
const missing = ref(false);
const ticket = ref<null | Ticket>(null);
const replies = ref<TicketReply[]>([]);
const draft = ref('');
const busy = ref(false);
const attach = ref<InstanceType<typeof AttachBox>>();

const closed = computed(() => ticket.value?.status === 4);

async function load() {
  loading.value = true;
  missing.value = false;
  try {
    const d = await getTicket(id.value);
    ticket.value = d.ticket;
    replies.value = d.replies;
  } catch {
    ticket.value = null;
    missing.value = true;
  } finally {
    loading.value = false;
  }
}

async function send() {
  const text = draft.value.trim();
  if (text.length < 2) {
    ElMessage.warning('先写点内容再发送');
    return;
  }
  if (attach.value?.pending()) {
    ElMessage.warning('还有附件没传好：等它传完，或者把传失败的移除');
    return;
  }
  busy.value = true;
  try {
    await replyTicket(id.value, text, attach.value?.ids() ?? []);
    draft.value = '';
    attach.value?.reset();
    await load();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

async function close() {
  try {
    await ElMessageBox.confirm(
      '问题解决了就可以关闭。关闭后不能再回复，有新问题请另提工单。',
      '关闭工单',
      {
        cancelButtonText: '先不关',
        confirmButtonText: '关闭工单',
        type: 'info',
      },
    );
  } catch {
    return;
  }
  try {
    await closeTicket(id.value);
    ElMessage.success('工单已关闭');
    load();
  } catch {
    /* 已提示 */
  }
}

async function rate(n: number) {
  if (!ticket.value || ticket.value.rating > 0) return;
  try {
    await rateTicket(id.value, n);
    ticket.value = { ...ticket.value, rating: n };
    ElMessage.success('谢谢你的评价');
  } catch {
    /* 已提示 */
  }
}

onMounted(load);
watch(id, (v, old) => {
  if (v && v !== old) load();
});
</script>

<template>
  <div v-loading="loading" class="pg">
    <nav class="td-crumb">
      <RouterLink to="/support/tickets">我的工单</RouterLink>
      <template v-if="ticket"> / {{ ticket.ticket_no }}</template>
    </nav>

    <section v-if="missing" class="sc-card pg-empty">
      <p>没有找到这张工单</p>
      <RouterLink class="sc-btn" to="/support/tickets">回到我的工单</RouterLink>
    </section>

    <template v-else-if="ticket">
      <section class="sc-card td-head">
        <div class="td-grow">
          <h1>{{ ticket.title }}</h1>
          <div class="sc-muted sc-small">
            {{ ticket.category_name || '未分类' }}，优先级{{
              TICKET_PRIORITY[ticket.priority] ?? '中'
            }}， {{ fmtDate(ticket.created_at, true) }} 提交
          </div>
        </div>
        <span
          class="sc-hint"
          :class="`sc-hint--${TICKET_STATUS[ticket.status]?.kind ?? 'plain'}`"
        >
          {{ TICKET_STATUS[ticket.status]?.text ?? '未知' }}
        </span>
        <button
          v-if="!closed"
          class="sc-btn sc-btn--sm"
          type="button"
          @click="close"
        >
          关闭工单
        </button>
      </section>

      <section class="sc-card td-thread">
        <article class="td-msg mine">
          <header>
            <b>我</b><time>{{ fmtDate(ticket.created_at, true) }}</time>
          </header>
          <p>{{ ticket.content }}</p>
          <AttachList :items="parseAttachments(ticket.attachments)" />
        </article>
        <article
          v-for="r in replies"
          :key="r.id"
          class="td-msg"
          :class="{ mine: r.replier_type === 1 }"
        >
          <header>
            <b>{{ r.replier_type === 1 ? '我' : r.replier_name || '客服' }}</b>
            <span v-if="r.replier_type !== 1" class="sc-hint sc-hint--auto"
              >客服</span
            >
            <time>{{ fmtDate(r.created_at, true) }}</time>
          </header>
          <p>{{ r.content }}</p>
          <AttachList :items="parseAttachments(r.attachments)" />
        </article>
      </section>

      <section v-if="!closed" class="sc-card td-reply">
        <label class="sc-muted sc-small" for="td-draft">补充说明或回复</label>
        <textarea
          id="td-draft"
          v-model="draft"
          class="fm-input"
          rows="4"
          @paste="attach?.addFiles($event.clipboardData?.files)"
        ></textarea>
        <AttachBox ref="attach" class="td-attach" />
        <div class="fm-foot">
          <button
            class="sc-btn sc-btn--pri"
            :disabled="busy"
            type="button"
            @click="send"
          >
            发送
          </button>
        </div>
      </section>

      <section v-else class="sc-card td-rate">
        <span
          >这张工单已关闭。{{
            ticket.rating > 0 ? '你的评价：' : '这次服务怎么样？'
          }}</span
        >
        <span class="td-stars" role="radiogroup">
          <button
            v-for="n in 5"
            :key="n"
            :aria-checked="ticket.rating === n"
            :aria-label="`${n} 星`"
            :class="{ on: n <= ticket.rating }"
            :disabled="ticket.rating > 0"
            role="radio"
            type="button"
            @click="rate(n)"
          >
            ★
          </button>
        </span>
      </section>
    </template>
  </div>
</template>

<style scoped>
.td-crumb {
  margin-bottom: 10px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.td-crumb a {
  color: hsl(var(--primary));
}

.td-head {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 16px;
  margin-bottom: 12px;
}

.td-grow {
  flex: 1;
  min-width: 0;
}

.td-head h1 {
  font-size: 17px;
  font-weight: 600;
}

.td-thread {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 16px;
  margin-bottom: 12px;
}

.td-msg {
  max-width: min(760px, 88%);
  padding: 10px 14px;
  background: hsl(var(--muted) / 55%);
  border-radius: 8px;
}

.td-msg.mine {
  align-self: flex-end;
  background: hsl(var(--primary) / 9%);
}

.td-msg header {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 4px;
  font-size: 12px;
}

.td-msg header b {
  font-size: 13px;
  font-weight: 600;
}

.td-msg time {
  margin-left: auto;
  color: hsl(var(--muted-foreground));
}

.td-msg p {
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.td-reply {
  padding: 14px 16px 16px;
}

.td-reply textarea {
  margin-top: 6px;
}

.td-attach {
  margin-top: 8px;
}

.td-rate {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  padding: 14px 16px;
}

.td-stars button {
  padding: 0 2px;
  font-size: 22px;
  line-height: 1;
  color: hsl(var(--border));
  cursor: pointer;
  background: none;
  border: 0;
}

.td-stars button.on {
  color: #e0a100;
}

.td-stars button:disabled {
  cursor: default;
}
</style>
