<script lang="ts" setup>
import type { Ticket } from '#/api/account';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElDialog, ElMessage } from 'element-plus';

import {
  createTicket,
  listTicketCategories,
  listTickets,
  TICKET_PRIORITY,
  TICKET_STATUS,
} from '#/api/account';
import { iconUrl } from '#/console/lines';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

import AttachBox from './parts/attach-box.vue';

/** 我的工单：列表加「提交工单」弹窗（可以带附件） */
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

const { limit, load, loading, page, reset, rows, total } = usePaged<Ticket>(
  (p, l) => listTickets(p, l, TABS[tab.value]!.status),
);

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
    ElMessage.warning(problem.value);
    return;
  }
  if (attach.value?.pending()) {
    ElMessage.warning('还有附件没传好：等它传完，或者把传失败的移除');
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
    ElMessage.success('工单已提交，有回复会按你的消息设置通知你');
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
 */
async function openFromQuery() {
  if (route.query.new !== '1') return;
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
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>我的工单</h1>
      <span class="sp"></span>
      <button class="sc-btn sc-btn--pri" type="button" @click="openNew">
        提交工单
      </button>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="(t, i) in TABS"
          :key="t.text"
          :aria-selected="tab === i"
          :class="{ on: tab === i }"
          role="tab"
          type="button"
          @click="pick(i)"
        >
          {{ t.text }}
        </button>
      </div>

      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table tk-table" style="min-width: 760px">
          <thead>
            <tr>
              <th>标题</th>
              <th>分类</th>
              <th>优先级</th>
              <th>状态</th>
              <th>最近回复</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="t in rows"
              :key="t.id"
              @click="router.push(`/support/tickets/${t.id}`)"
            >
              <td>
                <b>{{ t.title }}</b>
                <div class="sc-mono sc-muted sc-small">{{ t.ticket_no }}</div>
              </td>
              <td>{{ t.category_name || '未分类' }}</td>
              <td>{{ TICKET_PRIORITY[t.priority] ?? '中' }}</td>
              <td>
                <span
                  class="sc-hint"
                  :class="`sc-hint--${TICKET_STATUS[t.status]?.kind ?? 'plain'}`"
                >
                  {{ TICKET_STATUS[t.status]?.text ?? '未知' }}
                </span>
              </td>
              <td>
                {{ fmtDate(t.last_reply_at || t.created_at, true) }}
                <div class="sc-muted sc-small">{{ t.reply_count }} 条回复</div>
              </td>
              <td>
                <div class="pg-acts">
                  <RouterLink
                    class="sc-link"
                    :to="`/support/tickets/${t.id}`"
                    @click.stop
                  >
                    查看
                  </RouterLink>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-feature-4')" alt="" />
        <p>{{ tab === 0 ? '还没有工单' : '这个状态下没有工单' }}</p>
        <p v-if="tab === 0" class="sc-small">
          遇到问题随时提交，我们会尽快回复。
        </p>
        <button
          v-if="tab === 0"
          class="sc-btn sc-btn--pri"
          type="button"
          @click="openNew"
        >
          提交工单
        </button>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <ElDialog v-model="dialog" append-to-body title="提交工单" width="620px">
      <form @submit.prevent="submit">
        <div v-if="categories.length > 0" class="fm-row tk-form">
          <span class="fm-label">问题分类</span>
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
          <label for="tk-title">标题</label>
          <input
            id="tk-title"
            v-model="form.title"
            class="fm-input"
            maxlength="80"
            placeholder="一句话说明问题"
          />
        </div>
        <div class="fm-row tk-form">
          <label for="tk-content">问题描述</label>
          <div>
            <textarea
              id="tk-content"
              v-model="form.content"
              class="fm-input"
              rows="7"
              @paste="attach?.addFiles($event.clipboardData?.files)"
            ></textarea>
            <p class="fm-hint">
              写上是哪台实例、什么时候开始的、你做过什么操作、看到的报错原文。不要写密码。
            </p>
          </div>
        </div>
        <div class="fm-row tk-form">
          <span class="fm-label">附件</span>
          <AttachBox ref="attach" />
        </div>
        <div class="fm-row tk-form">
          <span class="fm-label">紧急程度</span>
          <div class="fm-seg">
            <button
              v-for="p in [1, 2, 3, 4]"
              :key="p"
              :class="{ on: form.priority === p }"
              type="button"
              @click="form.priority = p"
            >
              {{ TICKET_PRIORITY[p] }}
            </button>
          </div>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            取消
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            提交工单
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
  grid-template-columns: 84px 1fr;
}
</style>
