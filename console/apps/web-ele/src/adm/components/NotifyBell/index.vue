<template>
  <el-popover
    placement="bottom-end"
    :width="340"
    trigger="click"
    @show="loadList"
  >
    <template #reference>
      <!-- 结构对齐顶栏其它工具（语言切换/全屏）：外层撑满高度居中，
           角标收进 header 内部，不再顶出去 -->
      <span class="notify-bell">
        <el-badge
          :value="count"
          :hidden="!count"
          :max="99"
          :offset="[2, 2]"
          class="notify-bell__badge"
        >
          <el-icon class="notify-bell__icon"><Bell /></el-icon>
        </el-badge>
      </span>
    </template>
    <div class="bell-panel">
      <div class="bell-header">
        <span>通知中心</span>
        <el-button link type="primary" :disabled="!count" @click="onMarkAll">
          全部已读
        </el-button>
      </div>
      <el-divider style="margin: 6px 0" />
      <div v-if="loading" class="bell-empty">加载中...</div>
      <div v-else-if="!list.length" class="bell-empty">暂无未读消息</div>
      <ul v-else class="bell-list">
        <li
          v-for="m in list"
          :key="m.id"
          class="bell-item"
          @click="goDetail(m)"
        >
          <div class="bell-title">
            <el-tag size="small" :type="typeTag(m.type)">
              {{ typeText(m.type) }}
            </el-tag>
            <span class="bell-text">{{ m.title }}</span>
          </div>
          <div class="bell-time">{{ fmtTime(m.created_at) }}</div>
        </li>
      </ul>
      <el-divider style="margin: 6px 0" />
      <div class="bell-footer">
        <el-button link type="primary" @click="goAll">查看更多</el-button>
      </div>
    </div>
  </el-popover>
</template>

<script lang="ts" setup>
  import { getLoginMode } from '@/utils/login-mode';
  import { onMounted, onUnmounted, ref } from 'vue';
  import { useRouter } from 'vue-router';
  import { Bell } from '@element-plus/icons-vue';
  import { KitMessage } from '#/admin/kit';
  import { type ApiError, PERMISSION_DENIED } from '#/api/request';
  import {
    messageUnreadCount,
    listUnreadMessages,
    markAllMessagesRead,
    markMessageRead,
    type UnreadMessage
  } from '@/api/smart/admin-system';
  import { fmtTime } from '@/api/smart/finance';
  import {
    tenantUnreadCount,
    listTenantMessages,
    markTenantMessageRead,
    markAllTenantMessagesRead
  } from '@/api/smart/tenant-center';

  defineOptions({ name: 'NotifyBell' });

  // 双模式：管理端走 admin 消息接口；租户端走 /v1/messages（tenant_messages）。
  const isAdmin = getLoginMode() !== 'user';

  const router = useRouter();
  const count = ref(0);
  const list = ref<UnreadMessage[]>([]);
  const loading = ref(false);
  let timer: any = null;

  // 消息 type 是 messages.type 的原始 code，与公告管理页用同一套中文文案
  const TYPES: Record<string, { text: string; tag: string }> = {
    announcement: { text: '公告', tag: 'primary' },
    notice: { text: '通知', tag: 'warning' },
    system: { text: '系统', tag: 'info' },
    'service.expiring': { text: '到期提醒', tag: 'warning' },
    'account.low_balance': { text: '余额不足', tag: 'warning' },
    'invoice.generated': { text: '新账单', tag: 'primary' },
    'invoice.overdue': { text: '账单逾期', tag: 'danger' },
    'service.suspended': { text: '服务停机', tag: 'danger' },
    'notify.test': { text: '测试', tag: 'info' }
  };
  const typeTag = (t: string) => (TYPES[t]?.tag ?? 'info') as any;
  const typeText = (t: string) => TYPES[t]?.text ?? t;

  async function refreshCount() {
    try {
      count.value = isAdmin
        ? await messageUnreadCount()
        : await tenantUnreadCount();
    } catch (e) {
      // 角标拿不到不该打断页面。没有权限的管理员不用每 30 秒再问一遍
      if ((e as ApiError)?.code === PERMISSION_DENIED && timer) {
        clearInterval(timer);
        timer = null;
      }
    }
  }

  async function loadList() {
    loading.value = true;
    try {
      if (isAdmin) {
        const res = await listUnreadMessages(5);
        list.value = res.list;
        count.value = res.count;
      } else {
        const res = await listTenantMessages({ page: 1, limit: 5, unread: 1 });
        list.value = res.list.map((m: any) => ({
          id: m.id,
          title: m.title,
          type: m.event || 'notice',
          created_at: m.created_at
        })) as any;
        count.value = res.count;
      }
    } catch {
      list.value = [];
    } finally {
      loading.value = false;
    }
  }

  // 只有服务端确实写了 read_at 才清空角标：放在 finally 里清会在请求失败时
  // 显示成"已全部已读"，下一次 30s 轮询又跳回来，属于假成功
  async function onMarkAll() {
    try {
      await (isAdmin ? markAllMessagesRead() : markAllTenantMessagesRead());
      count.value = 0;
      list.value = [];
    } catch (e) {
      KitMessage.error((e as Error).message || '标记已读失败');
      refreshCount();
    }
  }

  async function goDetail(m: UnreadMessage) {
    try {
      await (isAdmin ? markMessageRead(m.id) : markTenantMessageRead(m.id));
      list.value = list.value.filter((it) => it.id !== m.id);
    } catch {
      /* 标记失败就不改本地列表，下次刷新仍是未读 */
    }
    refreshCount();
    goAll();
  }

  // 管理端消息落在公告管理页；租户端有独立的消息中心
  function goAll() {
    router.push(isAdmin ? '/ops/announcements' : '/account/messages');
  }

  onMounted(() => {
    refreshCount();
    timer = setInterval(refreshCount, 30000);
  });

  onUnmounted(() => {
    if (timer) clearInterval(timer);
  });
</script>

<style scoped>
  .notify-bell {
    display: flex;
    align-items: center;
    height: 100%;
    cursor: pointer;
  }
  .notify-bell__badge {
    line-height: 1;
    display: flex;
    align-items: center;
  }
  .notify-bell__icon {
    font-size: 16px;
    transform: scale(1.17);
  }
  .notify-bell__badge :deep(.el-badge__content) {
    height: 16px;
    min-width: 16px;
    padding: 0 4px;
    font-size: 11px;
    line-height: 16px;
    border-width: 1px;
  }
  .bell-panel {
    padding: 4px 2px;
  }
  .bell-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    font-weight: 600;
  }
  .bell-empty {
    text-align: center;
    color: var(--el-text-color-secondary);
    padding: 24px 0;
    font-size: 13px;
  }
  .bell-list {
    list-style: none;
    margin: 0;
    padding: 0;
    max-height: 320px;
    overflow-y: auto;
  }
  .bell-item {
    padding: 8px 6px;
    cursor: pointer;
    border-radius: 4px;
  }
  .bell-item:hover {
    background: var(--el-fill-color-light);
  }
  .bell-title {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .bell-text {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 240px;
  }
  .bell-time {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    margin-top: 2px;
  }
  .bell-footer {
    text-align: center;
  }
</style>
