<script lang="ts" setup>
import type { Ticket } from '#/api/account';

import { computed, onDeactivated, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElDialog, ElMessage } from 'element-plus';

import {
  createTicket,
  listTicketCategories,
  listTickets,
  TICKET_PRIORITY,
  TICKET_STATUS,
} from '#/api/account';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

import AttachBox from './parts/attach-box.vue';

/**
 * 我的工单：列表加「提交工单」弹窗（可以带附件）。
 * 常量表（TABS、api 里的状态 / 优先级）留着中文原文，显示的地方再包一层 t()。
 */
const router = useRouter();
const route = useRoute();
const TABS: Array<{ status?: number; text: string }> = [
  { text: '全部' },
  { status: 1, text: '待处理' },
  { status: 2, text: '处理中' },
  { status: 3, text: '已回复' },
  { status: 4, text: '已关闭' },
];
const tab = ref(0);

const { limit, load, loading, page, refresh, reset, rows, total } =
  usePaged<Ticket>((p, l) => listTickets(p, l, TABS[tab.value]!.status));

function pick(i: number) {
  tab.value = i;
  reset();
}

/* ---------- 提交工单 ---------- */
const dialog = ref(false);
const busy = ref(false);
const categories = ref<Array<{ id: number; name: string }>>([]);
const form = reactive({ category: 0, content: '', priority: 2, title: '' });
const attach = ref<InstanceType<typeof AttachBox>>();

const problem = computed(() => {
  if (form.title.trim().length < 4) return '标题至少写 4 个字';
  if (form.content.trim().length < 10)
    return '问题描述至少写 10 个字，写清楚更容易一次解决';
  return '';
});

async function openNew() {
  Object.assign(form, { category: 0, content: '', priority: 2, title: '' });
  attach.value?.reset();
  dialog.value = true;
  if (categories.value.length === 0)
    categories.value = await listTicketCategories();
}

async function submit() {
  if (problem.value) {
    ElMessage.warning(t(problem.value));
    return;
  }
  if (attach.value?.pending()) {
    ElMessage.warning(t('还有附件没传好：等它传完，或者把传失败的移除'));
    return;
  }
  const ids = attach.value?.ids() ?? [];
  busy.value = true;
  try {
    await createTicket({
      ...(ids.length > 0 ? { attachments: JSON.stringify(ids) } : {}),
      category_id: form.category || undefined,
      content: form.content.trim(),
      priority: form.priority,
      title: form.title.trim(),
    });
    dialog.value = false;
    ElMessage.success(t('工单已提交，有回复会按你的消息设置通知你'));
    tab.value = 0;
    reset();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/**
 * 从别的页面带 ?new=1 进来（如实例详情流量快用完时的「提工单」，#110 B5）：直接打开提交工单的弹窗，
 * 带了 title 就先填上。打开后把地址里的这两项去掉，刷新页面不会再弹。
 * 这一页开着页签缓存：只认自己地址上的 ?new=1（别的页签的地址不管），切回来时也要看一眼。
 */
async function openFromQuery() {
  if (!isMine() || route.query.new !== '1') return;
  const title = route.query.title;
  router.replace({ query: {} });
  // openNew 先同步清空表单、打开弹窗，再去取分类：标题在清空之后填
  const opening = openNew();
  if (typeof title === 'string') form.title = title.trim().slice(0, 80);
  await opening.catch(() => {});
}

onMounted(() => {
  load();
  openFromQuery();
});
// 页签缓存：切回来时悄悄重取当前这一页（状态、回复数会变），页签和页码不动；
// 带着 ?new=1 切回来的（实例详情点「提工单」时这一页正缓存着）照样打开弹窗
const { isMine } = useTabPage(() => {
  refresh();
  openFromQuery();
});
// 弹窗挂在 body 上：页面被缓存到后台时（比如按了浏览器的后退）收起来，不然会盖在别的页面上
onDeactivated(() => {
  dialog.value = false;
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('我的工单') }}</h1>
      <span class="sp"></span>
      <button class="sc-btn sc-btn--pri" type="button" @click="openNew">
        {{ t('提交工单') }}
      </button>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="(x, i) in TABS"
          :key="x.text"
          :aria-selected="tab === i"
          :class="{ on: tab === i }"
          role="tab"
          type="button"
          @click="pick(i)"
        >
          {{ t(x.text) }}
        </button>
      </div>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards tk-table" style="min-width: 760px">
          <thead>
            <tr>
              <th>{{ t('标题') }}</th>
              <th>{{ t('分类') }}</th>
              <th>{{ t('优先级') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('最近回复') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="tk in rows"
              :key="tk.id"
              @click="router.push(`/support/tickets/${tk.id}`)"
            >
              <td class="c-main">
                <b>{{ tk.title }}</b>
                <div class="sc-mono sc-muted sc-small">{{ tk.ticket_no }}</div>
              </td>
              <td :data-label="t('分类')">
                <span>{{ tk.category_name || t('未分类') }}</span>
              </td>
              <td :data-label="t('优先级')">
                <span>{{ t(TICKET_PRIORITY[tk.priority] ?? '中') }}</span>
              </td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="`sc-hint--${TICKET_STATUS[tk.status]?.kind ?? 'plain'}`"
                >
                  {{ t(TICKET_STATUS[tk.status]?.text ?? '未知') }}
                </span>
              </td>
              <td :data-label="t('最近回复')">
                <span>{{
                  fmtDate(tk.last_reply_at || tk.created_at, true)
                }}</span>
                <div class="sc-muted sc-small">
                  {{ t('{n} 条回复', { n: tk.reply_count }) }}
                </div>
              </td>
              <td class="c-ops">
                <div class="pg-acts">
                  <RouterLink
                    class="sc-link"
                    :to="`/support/tickets/${tk.id}`"
                    @click.stop
                  >
                    {{ t('查看') }}
                  </RouterLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-feature-4')" alt="" />
        <p>{{ tab === 0 ? t('还没有工单') : t('这个状态下没有工单') }}</p>
        <p v-if="tab === 0" class="sc-small">
          {{ t('遇到问题随时提交，我们会尽快回复。') }}
        </p>
        <button
          v-if="tab === 0"
          class="sc-btn sc-btn--pri"
          type="button"
          @click="openNew"
        >
          {{ t('提交工单') }}
        </button>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="t('提交工单')"
      width="620px"
    >
      <form @submit.prevent="submit">
        <div v-if="categories.length > 0" class="fm-row tk-form">
          <span class="fm-label">{{ t('问题分类') }}</span>
          <div class="fm-seg">
            <button
              v-for="c in categories"
              :key="c.id"
              :class="{ on: form.category === c.id }"
              type="button"
              @click="form.category = form.category === c.id ? 0 : c.id"
            >
              {{ c.name }}
            </button>
          </div>
        </div>
        <div class="fm-row tk-form">
          <label for="tk-title">{{ t('标题') }}</label>
          <input
            id="tk-title"
            v-model="form.title"
            class="fm-input"
            maxlength="80"
            :placeholder="t('一句话说明问题')"
          />
        </div>
        <div class="fm-row tk-form">
          <label for="tk-content">{{ t('问题描述') }}</label>
          <div>
            <textarea
              id="tk-content"
              v-model="form.content"
              class="fm-input"
              rows="7"
              @paste="attach?.addFiles($event.clipboardData?.files)"
            ></textarea>
            <p class="fm-hint">
              {{
                t(
                  '写上是哪台实例、什么时候开始的、你做过什么操作、看到的报错原文。不要写密码。',
                )
              }}
            </p>
          </div>
        </div>
        <div class="fm-row tk-form">
          <span class="fm-label">{{ t('附件') }}</span>
          <AttachBox ref="attach" />
        </div>
        <div class="fm-row tk-form">
          <span class="fm-label">{{ t('紧急程度') }}</span>
          <div class="fm-seg">
            <button
              v-for="p in [1, 2, 3, 4]"
              :key="p"
              :class="{ on: form.priority === p }"
              type="button"
              @click="form.priority = p"
            >
              {{ t(TICKET_PRIORITY[p] ?? '') }}
            </button>
          </div>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('提交工单') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
.tk-table tbody tr {
  cursor: pointer;
}

.tk-table b {
  font-weight: 600;
}

.tk-form {
  grid-template-columns: 84px minmax(0, 1fr);
}

/* 英文标签长（Description、Category），标签列放宽 */
html[lang^='en'] .tk-form {
  grid-template-columns: 96px minmax(0, 1fr);
}

@media (width <= 640px) {
  /* 手机上标签在上、输入框在下（公共的 fm-row 规则被上面的列宽盖住了，这里再折回一列） */
  .tk-form,
  html[lang^='en'] .tk-form {
    grid-template-columns: minmax(0, 1fr);
  }

  /* 公共层的手机卡片里「最后一行的格子」那条规则比 c-main / c-state / c-ops 的优先级高，
   * 最后一张卡片（只有一条时就是唯一那张）的标题、状态、操作会被排成两列。这里按本页补上 */
  .sc-table.sc-cards.tk-table td.c-main,
  .sc-table.sc-cards.tk-table td.c-state,
  .sc-table.sc-cards.tk-table td.c-ops {
    display: block;
  }

  .sc-table.sc-cards.tk-table td.c-state {
    padding: 0;
  }

  /* 一条工单一张卡片，整张能点；标题可以折行 */
  .tk-table b {
    overflow-wrap: anywhere;
  }
}
</style>
