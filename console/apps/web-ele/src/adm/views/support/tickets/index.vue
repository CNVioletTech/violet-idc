<!-- 工单管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button @click="catVisible = true">{{ $t('分类管理') }}</el-button>
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'maximized']"
        cache-key="AdminTicketsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="TICKET_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.priority"
              :placeholder="$t('优先级')"
              clearable
              style="width: 120px"
              @change="reload"
            >
              <el-option
                v-for="(p, k) in TICKET_PRIORITY"
                :key="k"
                :label="p.text"
                :value="Number(k)"
              />
            </el-select>
            <el-select
              v-model="where.category_id"
              :placeholder="$t('分类')"
              clearable
              style="width: 140px"
              @change="reload"
            >
              <el-option
                v-for="c in categories"
                :key="c.id"
                :label="c.name"
                :value="c.id"
              />
            </el-select>
            <el-input
              v-model="where.keyword"
              :placeholder="$t('标题 / TK工单号')"
              clearable
              style="width: 220px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
          </el-space>
        </template>
        <!--
          手机上「操作」列不固定，要把表格划到最右头才点得到「处理」；手机上工单号本身可以点，直接进工单处理页。
          电脑上还是普通文字。
        -->
        <template #ticketNo="{ row }">
          <router-link
            v-if="narrow"
            class="tk-no"
            :to="'/support/tickets/' + row.id"
            >{{ row.ticket_no }}</router-link
          >
          <template v-else>{{ row.ticket_no }}</template>
        </template>
        <!-- 平台内部单（回访工单这类）：客户看不到，标出来免得客服把它当成客户提的单 -->
        <template #title="{ row }">
          <el-tag
            v-if="isInternalTicket(row)"
            size="small"
            type="warning"
            effect="plain"
            style="margin-right: 6px"
            >{{ $t('内部') }}</el-tag
          >{{ row.title }}
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(TICKET_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ TICKET_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #priority="{ row }">
          <el-tag
            size="small"
            :type="(TICKET_PRIORITY[row.priority]?.type as any) || 'info'"
            effect="plain"
          >
            {{ TICKET_PRIORITY[row.priority]?.text || row.priority }}
          </el-tag>
        </template>
        <template #assigned="{ row }">
          <span v-if="row.assigned_admin_name">{{
            row.assigned_admin_name
          }}</span>
          <kit-text v-else type="placeholder">{{ $t('未分配') }}</kit-text>
        </template>
        <template #rating="{ row }">
          <el-rate
            v-if="row.rating"
            :model-value="row.rating"
            disabled
            size="small"
          />
          <kit-text v-else type="placeholder">{{ $t('未评价') }}</kit-text>
        </template>
        <template #action="{ row }">
          <router-link
            :to="'/support/tickets/' + row.id"
            class="tk-op"
            >{{ $t('处理') }}</router-link
          >
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 分类管理 -->
    <kit-modal v-model="catVisible" :title="$t('工单分类管理')" width="520px">
      <el-space style="margin-bottom: 10px">
        <el-input
          v-model="newCatName"
          :placeholder="$t('新分类名称')"
          style="width: 220px"
        />
        <el-button
          type="primary"
          :disabled="!newCatName.trim()"
          @click="addCategory"
          >{{ $t('添加') }}</el-button
        >
      </el-space>
      <el-table
        :data="adminCategories"
        size="small"
        border
        :empty-text="$t('暂无分类，可在上方添加')"
      >
        <el-table-column prop="name" :label="$t('名称')" min-width="140" />
        <el-table-column :label="$t('状态')" width="90" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.status === 1"
              @change="(v: any) => toggleCategory(row, !!v)"
            />
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="70" align="center">
          <template #default="{ row }">
            <el-popconfirm
              :title="$t('确认删除？')"
              @confirm="removeCategory(row)"
            >
              <template #reference
                ><el-link type="danger" :underline="false">{{
                  $t('删除')
                }}</el-link></template
              >
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, onMounted, computed } from 'vue';
  import { useMediaQuery } from '@vueuse/core';
  import { useLive } from '@/utils/live';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListTickets,
    adminListTicketCategories,
    adminCreateTicketCategory,
    adminUpdateTicketCategory,
    adminDeleteTicketCategory,
    TICKET_STATUS,
    TICKET_PRIORITY,
    type TicketCategoryItem
  } from '@/api/smart/ticket';
  import { fmtTime } from '@/api/smart/finance';
  import { isInternalTicket } from './internal';

  defineOptions({ name: 'AdminTickets' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{
    status?: number;
    priority?: number;
    category_id?: number;
    keyword?: string;
  }>({});
  const catVisible = ref(false);
  const categories = ref<TicketCategoryItem[]>([]);
  const adminCategories = ref<TicketCategoryItem[]>([]);
  const newCatName = ref('');

  /** 手机宽度（和公用表格取消固定列用的是同一个界线） */
  const narrow = useMediaQuery('(max-width: 768px)');

  const columns = computed<Columns>(() => [
    { prop: 'ticket_no', label: t('工单号'), width: 155, slot: 'ticketNo' },
    { prop: 'title', label: t('标题'), minWidth: 180, slot: 'title' },
    {
      prop: 'user_name',
      label: t('用户'),
      width: 110,
      formatter: (r: any) => r.user_name || r.user_id
    },
    {
      prop: 'category_name',
      label: t('分类'),
      width: 100,
      formatter: (r: any) => r.category_name || '-'
    },
    {
      columnKey: 'priority',
      label: t('优先级'),
      slot: 'priority',
      width: 82,
      align: 'center'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 88,
      align: 'center'
    },
    {
      prop: 'assigned_admin_name',
      label: t('受理人'),
      width: 100,
      slot: 'assigned'
    },
    {
      columnKey: 'rating',
      label: t('评价'),
      slot: 'rating',
      width: 120,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 70,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListTickets({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  useLive(['tickets'], () => tableRef.value?.reload?.());

  const loadCategories = () =>
    adminListTicketCategories()
      .then((l) => {
        adminCategories.value = l;
        categories.value = l.filter((c) => c.status === 1);
      })
      .catch(() => {});

  const addCategory = () =>
    adminCreateTicketCategory({ name: newCatName.value.trim() })
      .then(() => {
        newCatName.value = '';
        loadCategories();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  const toggleCategory = (row: TicketCategoryItem, on: boolean) =>
    adminUpdateTicketCategory(row.id, { status: on ? 1 : 2 })
      .then(loadCategories)
      .catch((e: Error) => KitMessage.error(e.message));
  const removeCategory = (row: TicketCategoryItem) =>
    adminDeleteTicketCategory(row.id)
      .then(loadCategories)
      .catch((e: Error) => KitMessage.error(e.message));

  onMounted(loadCategories);
</script>

<style scoped>
  /* 操作列的「处理」是 router-link：默认主色（原来写在行内样式里）；简洁皮肤里和别的操作链接一个颜色，见 admin/shell/skin-clean.css */
  .tk-op,
  .tk-no {
    color: var(--el-color-primary);
  }
</style>
