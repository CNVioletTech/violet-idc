<!-- 通知外发日志（邮件/短信/其他渠道共用）：查"到底发出去没有、为什么没发出去" -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['reload', 'size']"
        :row-class-name="rowClass"
        :cache-key="cacheKey"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="STATUS_TABS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.event"
              :placeholder="$t('事件')"
              clearable
              filterable
              style="width: 180px"
              @change="reload"
            >
              <el-option-group
                v-for="c in categories"
                :key="c.key"
                :label="c.label"
              >
                <el-option
                  v-for="e in events.filter((x) => x.category === c.key)"
                  :key="e.key"
                  :label="e.label"
                  :value="e.key"
                />
              </el-option-group>
            </el-select>
            <el-input
              v-model="where.keyword"
              clearable
              :placeholder="$t('接收人 / 主题 / 租户 / 失败原因')"
              style="width: 240px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
            <el-tag v-if="failedCount" size="small" type="danger">
              {{ tr('本页 {v1} 条失败', { v1: failedCount }) }}
            </el-tag>
          </el-space>
        </template>
        <template #tenant="{ row }">
          <el-link
            v-if="row.tenant_id"
            type="primary"
            :underline="false"
            @click="$router.push(`/customer/tenants/${row.tenant_id}`)"
          >
            {{ row.tenant_name || '#' + row.tenant_id }}
          </el-link>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #event="{ row }">{{ eventLabel(row.event) }}</template>
        <template #channel="{ row }">{{
          NOTIFY_CHANNEL_TEXT[row.channel] || row.channel
        }}</template>
        <template #status="{ row }">
          <el-tag size="small" :type="st(row.status).type as any">{{
            st(row.status).text
          }}</el-tag>
        </template>
        <template #error="{ row }">
          <span
            v-if="row.error"
            :class="row.status === -2 ? 'nl-skip' : 'nl-err'"
            >{{ row.error }}</span
          >
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="open(row)">{{
            $t('详情')
          }}</el-link>
        </template>
      </kit-pro-table>
    </kit-card>

    <kit-drawer v-model="visible" :title="$t('通知详情')" size="640px">
      <el-descriptions
        v-if="current"
        :column="1"
        border
        size="small"
        class="nl-desc"
      >
        <el-descriptions-item :label="$t('渠道')">
          {{ NOTIFY_CHANNEL_TEXT[current.channel] || current.channel }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('事件')">{{
          eventLabel(current.event)
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('租户')">
          {{
            current.tenant_name ||
            (current.tenant_id ? '#' + current.tenant_id : '-')
          }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('接收人')">{{
          current.recipient || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('状态')">
          <el-tag size="small" :type="st(current.status).type as any">{{
            st(current.status).text
          }}</el-tag>
          <span
            v-if="current.error"
            :class="current.status === -2 ? 'nl-skip' : 'nl-err'"
            style="margin-left: 8px"
            >{{ current.error }}</span
          >
        </el-descriptions-item>
        <el-descriptions-item :label="$t('时间')">{{
          current.created_at
        }}</el-descriptions-item>
        <el-descriptions-item v-if="current.subject" :label="$t('主题')">{{
          current.subject
        }}</el-descriptions-item>
      </el-descriptions>
      <div class="nl-body-title">{{ $t('正文') }}</div>
      <!-- 邮件正文多数是服务端按模板渲染的 HTML（变量已转义），但没配模板时会
           原样落调用方文案——里面带着工单标题这类客户可控文本。这页是管理员看的，
           不过白名单就是把客户填的 <img onerror> 送进后台会话。 -->
      <div
        v-if="current && isHtml(current.content)"
        class="nl-html"
        v-html="sanitizeHtml(current.content)"
      ></div>
      <pre v-else class="nl-pre">{{ current?.content || '-' }}</pre>
    </kit-drawer>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, reactive, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listNotifyLogs, type NotifyLog } from '@/api/smart/admin-system';
  import { NOTIFY_CHANNEL_TEXT } from '@/api/smart/crm';
  import { useNotifyCatalog } from '@/views/ops/notify-common';
  import { sanitizeHtml } from '@/utils/sanitize-html';

  const props = defineProps<{
    /** email / sms / other（其他渠道，带渠道列） */
    channel: 'email' | 'sms' | 'other';
    cacheKey: string;
  }>();

  const { t: tr } = useI18n();
  const { categories, events, eventLabel } = useNotifyCatalog();
  const tableRef = ref<any>(null);
  const rows = ref<NotifyLog[]>([]);
  const where = reactive<{ status?: number; event?: string; keyword?: string }>(
    {}
  );
  const visible = ref(false);
  const current = ref<NotifyLog | null>(null);

  // 状态值与后端 notify_service 的 push* 常量一致：1 成功 / -1 失败 / 0 待发 /
  // -2 已跳过（系统没尝试发：没有已启用的插件、运营渠道被推送白名单挡住，原因在 error 列）
  const st = (s: number) =>
    s === 1
      ? { text: tr('成功'), type: 'success' }
      : s === -1
        ? { text: tr('失败'), type: 'danger' }
        : s === -2
          ? { text: tr('已跳过'), type: 'warning' }
          : { text: tr('待发送'), type: 'info' };
  // 状态页签（KitStatusTabs 自己翻译）。0、1 这类键在对象里总排在负数键前面，所以是这个顺序
  const STATUS_TABS = { 0: '待发送', 1: '成功', '-1': '失败', '-2': '已跳过' };
  const failedCount = computed(
    () => rows.value.filter((r) => r.status === -1).length
  );
  const rowClass = ({ row }: any) => (row?.status === -1 ? 'nl-failed' : '');
  const isHtml = (s: string) => /<[a-z][\s\S]*>/i.test(s || '');

  const columns = computed<Columns>(() => {
    const cols: Columns = [
      { prop: 'id', label: 'ID', width: 80, align: 'center' },
      { columnKey: 'tenant', label: tr('租户'), slot: 'tenant', width: 150 },
      { columnKey: 'event', label: tr('事件'), slot: 'event', width: 130 },
      { prop: 'recipient', label: tr('接收人'), minWidth: 170 }
    ];
    if (props.channel === 'other') {
      cols.splice(3, 0, {
        columnKey: 'channel',
        label: tr('渠道'),
        slot: 'channel',
        width: 90
      });
    }
    if (props.channel !== 'sms') {
      cols.push({ prop: 'subject', label: tr('主题'), minWidth: 200 });
    } else {
      cols.push({ prop: 'content', label: tr('内容'), minWidth: 240 });
    }
    cols.push(
      {
        columnKey: 'status',
        label: tr('状态'),
        slot: 'status',
        width: 80,
        align: 'center'
      },
      {
        columnKey: 'error',
        label: tr('结果说明'),
        slot: 'error',
        minWidth: 220
      },
      { prop: 'created_at', label: tr('发送时间'), width: 160 },
      {
        columnKey: 'action',
        label: tr('操作'),
        slot: 'action',
        width: 70,
        align: 'center'
      }
    );
    return cols;
  });

  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      const d = await listNotifyLogs({
        page,
        limit,
        channel: props.channel,
        ...where
      });
      rows.value = d.list;
      return d;
    } catch (e: any) {
      KitMessage.error(e.message);
      rows.value = [];
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.status = undefined;
    where.event = undefined;
    where.keyword = undefined;
    reload();
  };
  const open = (row: NotifyLog) => {
    current.value = row;
    visible.value = true;
  };
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) tableRef.value?.reload?.();
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  .nl-err {
    color: var(--el-color-danger);
  }
  .nl-skip {
    color: var(--el-color-warning);
  }
  // 失败的整行浅红。选择器要比 Element 表格的悬停底色长，否则盖不过
  :deep(.el-table__body tr.el-table__row.nl-failed > td.el-table__cell) {
    background: var(--el-color-danger-light-9);
  }
  :deep(.el-table__body tr.el-table__row.nl-failed:hover > td.el-table__cell) {
    background: var(--el-color-danger-light-8);
  }
  .nl-desc {
    margin-bottom: 14px;
  }
  .nl-body-title {
    font-weight: 600;
    margin-bottom: 8px;
  }
  .nl-html {
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    padding: 12px 14px;
    overflow: auto;
    word-break: break-word;
  }
  .nl-pre {
    margin: 0;
    white-space: pre-wrap;
    word-break: break-word;
    font-family: inherit;
    background: var(--el-fill-color-light);
    border-radius: 6px;
    padding: 12px 14px;
  }
</style>
