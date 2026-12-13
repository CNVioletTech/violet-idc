<script lang="ts" setup>
import type { Ticket, TicketReply } from '#/api/account';

import { computed, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';

import { useTabbarStore } from '@vben/stores';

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
import { t } from '#/console/i18n';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

import AttachBox from './parts/attach-box.vue';
import AttachList from './parts/attach-list.vue';

/**
 * 工单详情：问题和往来回复按时间排成对话，下面是回复框。
 * 内容一律按纯文本显示（保留换行），不解析 HTML——工单内容是用户和客服随手写的。
 * 正文和每条回复都可以带附件：图片点开放大，别的文件点了下载。
 *
 * 文案：api 里的状态 / 优先级常量留着中文原文，显示的地方再包一层 t()；工单标题、内容、分类名是数据，不翻。
 */
const route = useRoute();
/**
 * 这一页是哪张工单：页面打开时地址上的那个，之后不跟着地址变。
 * 页签按路径分，一个页面实例一辈子对应一张；页签缓存着这一页时（客户在看别的页签）全局地址是别的页面的，
 * 跟着变的话切回来的刷新、发回复、关闭都会落到别的工单上。
 */
const ownId = Number(route.params.id);
const ownPath = route.path;
const id = computed(() => ownId);

const loading = ref(true);
const missing = ref(false);
const ticket = ref<null | Ticket>(null);
const replies = ref<TicketReply[]>([]);
const draft = ref('');
const busy = ref(false);
const attach = ref<InstanceType<typeof AttachBox>>();

const closed = computed(() => ticket.value?.status === 4);

/**
 * 多页签开着时，把这一页的页签标题换成工单标题（不然开几张都叫「工单详情」分不清）。
 * 地址已经是别的页面的了（这一页被页签缓存着）就不设，不然会把别的页签改了名。
 */
function nameTab(name?: string) {
  if (!name || route.path !== ownPath) return;
  try {
    const tabs = useTabbarStore();
    tabs.setUpdateTime();
    void tabs.setTabTitle(route, name);
  } catch {
    /* 页签标题只是锦上添花 */
  }
}

async function load() {
  loading.value = true;
  missing.value = false;
  try {
    const d = await getTicket(id.value);
    ticket.value = d.ticket;
    replies.value = d.replies;
    nameTab(d.ticket?.title);
  } catch {
    ticket.value = null;
    missing.value = true;
  } finally {
    loading.value = false;
  }
}

/**
 * 切回这个页签时悄悄重取一次（客服可能回复了、状态变了）：不转圈，取不到就留着原来的。
 * 只换工单和对话，写了一半的回复、加了的附件都不动。
 */
async function refresh() {
  if (busy.value || loading.value) return;
  try {
    const d = await getTicket(id.value);
    ticket.value = d.ticket;
    replies.value = d.replies;
    missing.value = false;
  } catch {
    /* 留着原来的 */
  }
}

async function send() {
  const text = draft.value.trim();
  if (text.length < 2) {
    ElMessage.warning(t('先写点内容再发送'));
    return;
  }
  if (attach.value?.pending()) {
    ElMessage.warning(t('还有附件没传好：等它传完，或者把传失败的移除'));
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
      t('问题解决了就可以关闭。关闭后不能再回复，有新问题请另提工单。'),
      t('关闭工单'),
      {
        cancelButtonText: t('先不关'),
        confirmButtonText: t('关闭工单'),
        type: 'info',
      },
    );
  } catch {
    return;
  }
  try {
    await closeTicket(id.value);
    ElMessage.success(t('工单已关闭'));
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
    ElMessage.success(t('谢谢你的评价'));
  } catch {
    /* 已提示 */
  }
}

onMounted(load);
useTabPage(refresh);
</script>

<template>
  <div v-loading="loading" class="pg">
    <nav class="td-crumb">
      <RouterLink to="/support/tickets">{{ t('我的工单') }}</RouterLink>
      <template v-if="ticket">
        <i aria-hidden="true">/</i>
        <span>{{ ticket.ticket_no }}</span>
      </template>
    </nav>

    <section v-if="missing" class="sc-card pg-empty">
      <p>{{ t('没有找到这张工单') }}</p>
      <RouterLink class="sc-btn" to="/support/tickets">
        {{ t('回到我的工单') }}
      </RouterLink>
    </section>

    <template v-else-if="ticket">
      <section class="sc-card td-head">
        <div class="td-grow">
          <h1>
            <span>{{ ticket.title }}</span>
            <span
              class="sc-hint"
              :class="`sc-hint--${TICKET_STATUS[ticket.status]?.kind ?? 'plain'}`"
            >
              {{ t(TICKET_STATUS[ticket.status]?.text ?? '未知') }}
            </span>
          </h1>
          <dl class="td-meta">
            <div>
              <dt>{{ t('分类') }}</dt>
              <dd>{{ ticket.category_name || t('未分类') }}</dd>
            </div>
            <div>
              <dt>{{ t('优先级') }}</dt>
              <dd>{{ t(TICKET_PRIORITY[ticket.priority] ?? '中') }}</dd>
            </div>
            <div>
              <dt>{{ t('提交时间') }}</dt>
              <dd>{{ fmtDate(ticket.created_at, true) }}</dd>
            </div>
          </dl>
        </div>
        <button v-if="!closed" class="sc-btn" type="button" @click="close">
          {{ t('关闭工单') }}
        </button>
      </section>

      <section class="sc-card td-thread">
        <h2>{{ t('沟通记录') }}</h2>
        <article class="td-msg mine">
          <i aria-hidden="true" class="td-who">{{ t('我') }}</i>
          <div class="td-say">
            <header>
              <b>{{ t('我') }}</b>
              <time>{{ fmtDate(ticket.created_at, true) }}</time>
            </header>
            <p>{{ ticket.content }}</p>
            <AttachList :items="parseAttachments(ticket.attachments)" />
          </div>
        </article>
        <article
          v-for="r in replies"
          :key="r.id"
          class="td-msg"
          :class="{ mine: r.replier_type === 1 }"
        >
          <i aria-hidden="true" class="td-who">
            {{ r.replier_type === 1 ? t('我') : t('客服') }}
          </i>
          <div class="td-say">
            <header>
              <b>
                {{
                  r.replier_type === 1 ? t('我') : r.replier_name || t('客服')
                }}
              </b>
              <span v-if="r.replier_type !== 1" class="sc-hint sc-hint--auto">
                {{ t('客服') }}
              </span>
              <time>{{ fmtDate(r.created_at, true) }}</time>
            </header>
            <p>{{ r.content }}</p>
            <AttachList :items="parseAttachments(r.attachments)" />
          </div>
        </article>
      </section>

      <section v-if="!closed" class="sc-card td-reply">
        <h2>
          <label for="td-draft">{{ t('补充说明或回复') }}</label>
        </h2>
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
            {{ t('发送') }}
          </button>
        </div>
      </section>

      <section v-else class="sc-card td-rate">
        <span>
          {{
            ticket.rating > 0
              ? t('这张工单已关闭。你的评价：')
              : t('这张工单已关闭。这次服务怎么样？')
          }}
        </span>
        <span class="td-stars" role="radiogroup">
          <button
            v-for="n in 5"
            :key="n"
            :aria-checked="ticket.rating === n"
            :aria-label="t('{n} 星', { n })"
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
/* 面包屑：Ant Design 的样子，前面的灰、当前的深 */
.td-crumb {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  margin-bottom: 16px;
  font-size: 14px;
  line-height: 22px;
  color: var(--sc-text);
}

.td-crumb a {
  color: hsl(var(--muted-foreground));
}

.td-crumb a:hover {
  color: hsl(var(--primary));
}

.td-crumb i {
  font-style: normal;
  color: hsl(var(--muted-foreground));
}

.td-head {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  padding: 20px 24px;
  margin-bottom: 16px;
}

.td-grow {
  flex: 1;
  min-width: 0;
}

.td-head h1 {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 12px;
  align-items: center;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
  overflow-wrap: anywhere;
}

.td-head h1 .sc-hint {
  font-weight: 400;
}

.td-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 32px;
  margin-top: 8px;
  font-size: 14px;
}

.td-meta > div {
  display: flex;
  gap: 8px;
}

.td-meta dt {
  color: hsl(var(--muted-foreground));
}

.td-thread,
.td-reply {
  padding: 0 24px;
  margin-bottom: 16px;
}

.td-thread > h2,
.td-reply > h2 {
  padding: 16px 0;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.td-thread > h2 {
  border-bottom: 1px solid var(--sc-split);
}

/* 对话：一条一行，白底，细线隔开；左边一个小圆牌说明是谁说的，不用彩色气泡 */
.td-msg {
  display: flex;
  gap: 12px;
  padding: 16px 0;
  border-top: 1px solid var(--sc-split);
}

.td-thread > h2 + .td-msg {
  border-top: 0;
}

.td-who {
  display: grid;
  flex: none;
  place-items: center;
  width: 32px;
  height: 32px;
  overflow: hidden;
  font-size: 12px;
  font-style: normal;
  color: var(--sc-ok);
  white-space: nowrap;
  background: var(--sc-ok-bg);
  border: 1px solid var(--sc-ok-bd);
  border-radius: 50%;
}

.td-msg.mine .td-who {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 6%);
  border-color: hsl(var(--primary) / 30%);
}

/* 英文的 Me / Staff 放不进小圆牌时缩一号字 */
html[lang^='en'] .td-who {
  font-size: 10px;
}

.td-say {
  flex: 1;
  min-width: 0;
}

.td-msg header {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 8px;
  align-items: center;
  margin-bottom: 4px;
  font-size: 12px;
  line-height: 22px;
}

.td-msg header b {
  font-size: 14px;
  font-weight: 600;
}

.td-msg time {
  color: hsl(var(--muted-foreground));
}

.td-msg p {
  max-width: 88ch;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.td-reply {
  padding-bottom: 20px;
}

.td-reply textarea {
  display: block;
  resize: vertical;
}

.td-attach {
  margin-top: 12px;
}

.td-rate {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
  padding: 16px 24px;
}

.td-stars button {
  padding: 0 2px;
  font-size: 22px;
  line-height: 1;
  color: var(--sc-line);
  cursor: pointer;
  background: none;
  border: 0;
}

.td-stars button.on {
  color: #fadb14;
}

.td-stars button:disabled {
  cursor: default;
}

@media (width <= 640px) {
  .td-crumb {
    padding: 4px 4px 0;
    margin-bottom: 8px;
  }

  .td-head {
    flex-wrap: wrap;
    padding: 16px;
    margin-bottom: 8px;
  }

  .td-grow {
    flex-basis: 100%;
  }

  .td-meta {
    flex-direction: column;
  }

  .td-thread,
  .td-reply {
    padding-right: 16px;
    padding-left: 16px;
    margin-bottom: 8px;
  }

  .td-reply {
    padding-bottom: 16px;
  }

  .td-rate {
    padding: 16px;
  }
}
</style>
