<!-- 站内信日志：发给租户的站内消息全量流水（租户端「消息中心」看到的就是这些） -->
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
        cache-key="LogInbox"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.read"
            :numeric="false"
            :options="READ_TABS"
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
              :placeholder="$t('标题 / 内容 / 租户')"
              style="width: 220px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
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
        <template #read="{ row }">
          <el-tag v-if="row.read_at" size="small" type="success">{{
            $t('已读')
          }}</el-tag>
          <el-tag v-else size="small" type="info">{{ $t('未读') }}</el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="open(row)">{{
            $t('详情')
          }}</el-link>
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-drawer v-model="visible" :title="$t('站内信详情')" size="560px">
      <el-descriptions
        v-if="current"
        :column="1"
        border
        size="small"
        style="margin-bottom: 14px"
      >
        <el-descriptions-item :label="$t('租户')">
          {{
            current.tenant_name ||
            (current.tenant_id ? '#' + current.tenant_id : '-')
          }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('事件')">{{
          eventLabel(current.event)
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('标题')">{{
          current.title
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('发送时间')">{{
          current.created_at
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('阅读时间')">{{
          current.read_at || $t('未读')
        }}</el-descriptions-item>
      </el-descriptions>
      <pre class="ib-pre">{{ current?.content || '-' }}</pre>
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
  import { listInboxLogs, type InboxLog } from '@/api/smart/admin-system';
  import { useNotifyCatalog } from '@/views/ops/notify-common';

  defineOptions({ name: 'LogInbox' });

  const { t: tr } = useI18n();
  const { categories, events, eventLabel } = useNotifyCatalog();
  const tableRef = ref<any>(null);
  const where = reactive<{ read?: string; event?: string; keyword?: string }>(
    {}
  );
  const visible = ref(false);
  const current = ref<InboxLog | null>(null);
  // 已读状态页签：值和接口的 read 参数一致（字符串 0 / 1）
  const READ_TABS = { 0: '未读', 1: '已读' };

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 80, align: 'center' },
    { columnKey: 'tenant', label: tr('租户'), slot: 'tenant', width: 150 },
    { columnKey: 'event', label: tr('事件'), slot: 'event', width: 130 },
    { prop: 'title', label: tr('标题'), minWidth: 200 },
    { prop: 'content', label: tr('内容'), minWidth: 260 },
    {
      columnKey: 'read',
      label: tr('已读'),
      slot: 'read',
      width: 80,
      align: 'center'
    },
    { prop: 'created_at', label: tr('发送时间'), width: 160 },
    {
      columnKey: 'action',
      label: tr('操作'),
      slot: 'action',
      width: 70,
      align: 'center'
    }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listInboxLogs({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.read = undefined;
    where.event = undefined;
    where.keyword = undefined;
    reload();
  };
  const open = (row: InboxLog) => {
    current.value = row;
    visible.value = true;
  };
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) tableRef.value?.reload?.();
    activatedOnce = true;
  });
</script>

<style scoped>
  .ib-pre {
    margin: 0;
    white-space: pre-wrap;
    word-break: break-word;
    font-family: inherit;
    background: var(--el-fill-color-light);
    border-radius: 6px;
    padding: 12px 14px;
  }
</style>
