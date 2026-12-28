<!-- 工单处理（管理端详情） -->
<template>
  <kit-page bare v-loading="!loaded" element-loading-text="加载中...">
    <nav class="kit-crumb">
      <RouterLink to="/support/tickets">{{ $t('工单管理') }}</RouterLink>
      <span>/</span>
      <b>{{ ticket?.ticket_no || $t('工单处理') }}</b>
    </nav>

    <template v-if="ticket">
      <!-- 头图：标题、状态、谁提的，右边改优先级、受理人、关闭 -->
      <section class="kit-hero">
        <img :src="art('icons-feature-4')" alt="" />
        <div class="kit-hero__main">
          <h1>
            {{ ticket.title }}
            <el-tag
              v-if="isInternalTicket(ticket)"
              size="small"
              type="warning"
              effect="plain"
              >{{ $t('内部') }}</el-tag
            >
            <el-tag
              size="small"
              :type="(TICKET_STATUS[ticket.status]?.type as any) || 'info'"
            >
              {{ TICKET_STATUS[ticket.status]?.text }}
            </el-tag>
          </h1>
          <div class="kit-hero__meta">
            <span class="sc-mono">{{ ticket.ticket_no }}</span>
            <span>{{
              $t('用户 {v1}', { v1: ticket.user_name || ticket.user_id })
            }}</span>
            <span v-if="ticket.category_name"
              >分类 {{ ticket.category_name }}</span
            >
            <span>{{ $t('创建于 {v1}', { v1: ticket.created_at }) }}</span>
            <span v-if="ticket.rating" class="tk-rate">
              {{ $t('用户评价') }}
              <el-rate :model-value="ticket.rating" disabled size="small" />
            </span>
          </div>
        </div>
        <div class="kit-hero__ops">
          <el-select
            :model-value="ticket.priority"
            style="width: 132px"
            @change="setPriority"
          >
            <template #prefix
              ><span class="tk-sel-label">{{ $t('优先级') }}</span></template
            >
            <el-option
              v-for="(p, k) in TICKET_PRIORITY"
              :key="k"
              :label="p.text"
              :value="Number(k)"
            />
          </el-select>
          <el-select
            :model-value="ticket.assigned_admin_id || undefined"
            :placeholder="$t('未分配')"
            clearable
            style="width: 168px"
            @change="assign"
          >
            <template #prefix
              ><span class="tk-sel-label">{{ $t('受理人') }}</span></template
            >
            <el-option
              v-for="a in admins"
              :key="a.id"
              :label="a.nickname || a.username"
              :value="a.id"
            />
          </el-select>
          <el-popconfirm
            v-if="ticket.status !== 4"
            :title="$t('关闭后将无法继续回复，确认关闭？')"
            @confirm="doClose"
          >
            <template #reference
              ><el-button type="danger" plain>{{
                $t('关闭工单')
              }}</el-button></template
            >
          </el-popconfirm>
        </div>
      </section>

      <!-- 往来记录：客户的在左，客服的在右 -->
      <section class="sc-card tk-thread">
        <article class="tk-msg tk-msg-user">
          <header>
            <b>{{ ticket.user_name || '用户' }}</b>
            <time>{{ ticket.created_at }}</time>
          </header>
          <p>{{ ticket.content }}</p>
          <AttachList admin :items="parseAttachments(ticket.attachments)" />
        </article>
        <article
          v-for="r in replies"
          :key="r.id"
          class="tk-msg"
          :class="r.replier_type === 2 ? 'tk-msg-admin' : 'tk-msg-user'"
        >
          <header>
            <b>{{ r.replier_name || (r.replier_type === 2 ? '客服' : '用户') }}</b>
            <span v-if="r.replier_type === 2" class="sc-hint sc-hint--auto"
              >客服</span
            >
            <time>{{ r.created_at }}</time>
          </header>
          <p>{{ r.content }}</p>
          <AttachList admin :items="parseAttachments(r.attachments)" />
        </article>
      </section>

      <!-- AI 客服助手 -->
      <section v-if="ticket.status !== 4" class="sc-card tk-ai">
        <div class="tk-ai-head">
          <span class="tk-ai-title">{{ $t('AI 助手') }}</span>
          <el-button size="small" :loading="aiLoading" @click="askAI">
            {{ ai ? t('重新生成') : t('生成建议回复') }}
          </el-button>
          <kit-text v-if="ai?.provider" type="placeholder" size="xs">
            模型 {{ ai.provider }} · 耗时 {{ ai.elapsed_ms }}ms · 消耗
            {{ ai.tokens_used }} tokens
          </kit-text>
        </div>

        <el-alert
          v-if="ai && !ai.available"
          type="info"
          :closable="false"
          :title="
            'AI 建议不可用：' +
            (ai.unavailable || '未知原因') +
            '（不影响人工回复）'
          "
        />

        <template v-if="ai?.available">
          <div class="tk-ai-meta">
            <el-tag
              v-if="ai.category"
              size="small"
              type="primary"
              effect="plain"
              >建议分类：{{ ai.category }}</el-tag
            >
            <el-tag
              v-if="ai.priority"
              size="small"
              :type="(TICKET_PRIORITY[ai.priority]?.type as any) || 'info'"
              effect="plain"
            >
              建议优先级：{{ TICKET_PRIORITY[ai.priority]?.text }}
            </el-tag>
            <el-button
              v-if="ai.priority && ai.priority !== ticket.priority"
              size="small"
              text
              type="primary"
              @click="applyPriority"
              >{{ $t('采用优先级') }}</el-button
            >
          </div>
          <div class="tk-ai-reply">{{ ai.reply }}</div>
          <div class="tk-ai-refs" v-if="ai.references?.length">
            {{ $t('参考：') }}
            <el-tag
              v-for="r in ai.references"
              :key="r.source + r.id"
              size="small"
              effect="plain"
              style="margin-right: 4px"
            >
              {{ r.source === 'kb' ? t('知识库') : t('历史工单') }}·{{
                r.title
              }}
            </el-tag>
          </div>
          <div class="tk-ai-op">
            <el-button type="primary" size="small" @click="adoptReply">{{
              $t('采纳到回复框')
            }}</el-button>
            <kit-text type="placeholder" size="xs">{{
              $t('建议内容请人工确认后再发送')
            }}</kit-text>
          </div>
        </template>
      </section>

      <section v-if="ticket.status !== 4" class="sc-card tk-replybox">
        <!-- 内部单：回复只有后台看得到，先说清楚，免得客服以为是在回客户 -->
        <el-alert
          v-if="isInternalTicket(ticket)"
          type="warning"
          :closable="false"
          show-icon
          :title="$t('这是平台内部单：客户看不到这张工单和里面的回复')"
          style="margin-bottom: 8px"
        />
        <el-input
          v-model="replyText"
          type="textarea"
          :rows="4"
          :placeholder="
            $t('输入回复内容（发送后状态变为「已回复」，未分配时自动认领）')
          "
          @paste="attach?.addFiles($event.clipboardData?.files)"
        />
        <AttachBox ref="attach" admin style="margin-top: 8px" />
        <div class="fm-foot">
          <el-button
            type="primary"
            :loading="replying"
            :disabled="!replyText.trim()"
            @click="doReply"
          >
            {{ $t('发送回复') }}
          </el-button>
        </div>
      </section>
      <el-alert
        v-else
        type="info"
        :closable="false"
        :title="$t('工单已关闭')"
      />
    </template>
    <kit-card v-else-if="loaded">
      <el-empty :description="$t('工单不存在')" />
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, onMounted } from 'vue';
  import { useLive } from '@/utils/live';
  import { art, useI18n } from '#/admin/kit';
  import { useRoute } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import {
    adminGetTicket,
    adminReplyTicket,
    adminAssignTicket,
    adminUpdateTicket,
    adminCloseTicket,
    aiSuggestForTicket,
    TICKET_STATUS,
    TICKET_PRIORITY,
    type TicketItem,
    type TicketReplyItem,
    type AiSuggestion
  } from '@/api/smart/ticket';
  import { listAdmins } from '@/api/smart/admin-system';
  import { parseAttachments } from '#/api/attachment';
  import AttachBox from '#/views/support/parts/attach-box.vue';
  import AttachList from '#/views/support/parts/attach-list.vue';
  import { isInternalTicket } from '../tickets/internal';

  defineOptions({ name: 'AdminTicketDetail' });

  const { t } = useI18n();

  const route = useRoute();
  const ticketId = Number(route.params.id || 0);
  const ticket = ref<TicketItem | null>(null);
  const replies = ref<TicketReplyItem[]>([]);
  const loaded = ref(false);
  const replyText = ref('');
  const replying = ref(false);
  /** 回复带的附件：上传框自己管上传，这里只取传好的附件 ID */
  const attach = ref<InstanceType<typeof AttachBox>>();
  const admins = ref<any[]>([]);

  // AI 助手：按需触发（避免每次打开工单都消耗模型额度）
  const ai = ref<AiSuggestion | null>(null);
  const aiLoading = ref(false);
  const askAI = async () => {
    aiLoading.value = true;
    try {
      ai.value = await aiSuggestForTicket(ticketId);
    } finally {
      aiLoading.value = false;
    }
  };
  const adoptReply = () => {
    if (ai.value?.reply) {
      replyText.value = ai.value.reply;
      KitMessage.success(t('已填入回复框，请确认后发送'));
    }
  };
  const applyPriority = () => {
    if (!ai.value?.priority) return;
    adminUpdateTicket(ticketId, { priority: ai.value.priority })
      .then(() => {
        KitMessage.success(t('已调整优先级'));
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };

  const load = async () => {
    try {
      const d = await adminGetTicket(ticketId);
      ticket.value = d.ticket;
      replies.value = d.replies || [];
    } catch {
      ticket.value = null;
    } finally {
      loaded.value = true;
    }
  };

  const doReply = () => {
    if (attach.value?.pending()) {
      KitMessage.warning(t('还有附件没传好：等它传完，或者把传失败的移除'));
      return;
    }
    replying.value = true;
    adminReplyTicket(
      ticketId,
      replyText.value.trim(),
      attach.value?.ids() ?? []
    )
      .then(() => {
        replyText.value = '';
        attach.value?.reset();
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (replying.value = false));
  };
  const assign = (adminId: number | undefined) => {
    if (!adminId) return;
    adminAssignTicket(ticketId, adminId)
      .then(() => {
        KitMessage.success(t('已分配'));
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };
  const setPriority = (p: number) =>
    adminUpdateTicket(ticketId, { priority: p })
      .then(load)
      .catch((e: Error) => KitMessage.error(e.message));
  const doClose = () =>
    adminCloseTicket(ticketId)
      .then(() => {
        KitMessage.success(t('已关闭'));
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  useLive(['tickets'], load);

  onMounted(() => {
    load();
    listAdmins({ page: 1, limit: 100 })
      .then((d: any) => (admins.value = d.list || []))
      .catch(() => {});
  });
</script>

<style lang="scss" scoped>
  // 版式和客户端的工单详情页（views/support/ticket-detail.vue）一致
  .tk-rate {
    display: inline-flex;
    gap: 4px;
    align-items: center;
  }
  .tk-sel-label {
    font-size: 12px;
    color: #6a7181;
  }
  .tk-thread {
    display: flex;
    flex-direction: column;
    gap: 12px;
    padding: 16px;
    margin-bottom: 12px;
  }
  .tk-msg {
    max-width: min(760px, 88%);
    padding: 10px 14px;
    border-radius: 8px;

    header {
      display: flex;
      gap: 8px;
      align-items: center;
      margin-bottom: 4px;
      font-size: 12px;
    }
    header b {
      font-size: 13px;
      font-weight: 600;
    }
    time {
      margin-left: auto;
      color: #6a7181;
    }
    p {
      overflow-wrap: anywhere;
      white-space: pre-wrap;
    }
  }
  .tk-msg-user {
    align-self: flex-start;
    background: hsl(var(--muted) / 55%);
  }
  .tk-msg-admin {
    align-self: flex-end;
    background: hsl(var(--primary) / 9%);
  }
  .tk-replybox {
    padding: 14px 16px 16px;

    .fm-foot {
      margin-top: 10px;
    }
  }
  .tk-ai {
    padding: 12px 16px 14px;
    margin-bottom: 12px;
  }
  .tk-ai-head {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
  }
  .tk-ai-head + * {
    margin-top: 10px;
  }
  .tk-ai-title {
    font-size: 14px;
    font-weight: 600;
  }
  .tk-ai-meta {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    margin-bottom: 8px;
  }
  .tk-ai-reply {
    padding: 10px 12px;
    font-size: 13px;
    line-height: 1.7;
    overflow-wrap: break-word;
    white-space: pre-wrap;
    background: var(--k-head, #fafbfc);
    border: 1px solid #eef0f4;
    border-radius: 6px;
  }
  .tk-ai-refs {
    margin-top: 8px;
    font-size: 12px;
    color: #6a7181;
  }
  .tk-ai-op {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
    margin-top: 10px;
  }
</style>
