<!-- 返佣管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button @click="openConfig">{{ $t('返佣配置') }}</el-button>
      <el-popconfirm
        :title="$t('立即结算所有到期佣金？')"
        @confirm="settleNow"
      >
        <template #reference
          ><el-button type="warning" plain>{{ $t('立即结算') }}</el-button></template
        >
      </el-popconfirm>
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminCommissionsTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="COMM_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.commission_no"
              :placeholder="$t('佣金单号')"
              clearable
              style="width: 170px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
          </el-space>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(COMM_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ COMM_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <el-popconfirm
            v-if="row.status === 1 || row.status === 2"
            :title="$t('确认冲回该佣金？已结算的将从推广人余额扣回')"
            @confirm="revoke(row)"
          >
            <template #reference
              ><el-link type="danger" :underline="false">{{
                $t('冲回')
              }}</el-link></template
            >
          </el-popconfirm>
          <span v-else style="color: var(--el-text-color-placeholder)">-</span>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 配置弹窗 -->
    <kit-modal v-model="configVisible" :title="$t('返佣配置')" width="420px">
      <el-form label-width="130px">
        <el-form-item :label="$t('返佣比例(%)')">
          <el-input-number
            v-model="cfg.ratePct"
            :min="0"
            :max="50"
            :precision="1"
            :step="1"
          />
        </el-form-item>
        <el-form-item :label="$t('结算延迟(天)')">
          <el-input-number v-model="cfg.delay" :min="0" :max="90" />
          <kit-text type="placeholder" size="xs" style="display: block">{{
            $t('延迟期内退款可直接作废佣金')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('启用返佣')">
          <el-switch v-model="cfg.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="configVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="savingCfg" @click="saveConfig">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import {
    pageList,
    fmtMoney,
    fmtTime,
    COMM_STATUS
  } from '@/api/smart/finance';

  defineOptions({ name: 'AdminReferral' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ status?: number; commission_no?: string }>({});
  const configVisible = ref(false);
  const savingCfg = ref(false);
  const cfg = reactive({ ratePct: 10, delay: 7, enabled: true });

  const columns = computed<Columns>(() => [
    { prop: 'commission_no', label: t('佣金单号'), minWidth: 160 },
    {
      prop: 'referrer_name',
      label: t('推广人'),
      minWidth: 120,
      formatter: (r: any) => r.referrer_name || `#${r.referrer_user_id}`
    },
    {
      prop: 'referee_tenant',
      label: t('来源客户'),
      minWidth: 120,
      formatter: (r: any) => r.referee_tenant || '-'
    },
    {
      prop: 'order_id',
      label: t('订单'),
      width: 80,
      align: 'center',
      formatter: (r: any) => (r.order_id ? `#${r.order_id}` : '-')
    },
    {
      prop: 'order_amount',
      label: t('订单金额'),
      width: 100,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => `${curSymbol.value}${fmtMoney(r.order_amount)}`
    },
    {
      prop: 'rate',
      label: t('比例'),
      width: 70,
      align: 'center',
      formatter: (r: any) => `${(Number(r.rate) * 100).toFixed(0)}%`
    },
    {
      prop: 'amount',
      label: t('佣金'),
      width: 95,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => `${curSymbol.value}${fmtMoney(r.amount)}`
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 85,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('产生时间'),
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
      return await pageList('/v1/admin/referral/commissions', {
        page,
        limit,
        ...where
      });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const revoke = async (row: any) => {
    const r = await request.post<ApiResult<any>>(
      `/v1/admin/referral/commissions/${row.id}/revoke`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已冲回'));
      reload();
    } else KitMessage.error(r.data.message);
  };

  const settleNow = async () => {
    const r = await request.post<ApiResult<any>>(
      '/v1/admin/referral/settle-now'
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已触发结算'));
      reload();
    } else KitMessage.error(r.data.message);
  };

  const openConfig = async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/referral/config');
      if (r.data.code === 0 && r.data.data) {
        cfg.ratePct = Number(r.data.data.rate) * 100;
        cfg.delay = Number(r.data.data.settle_delay_days);
        cfg.enabled =
          r.data.data.enabled !== 'false' && r.data.data.enabled !== '0';
      }
    } catch {
      /* 用默认值 */
    }
    configVisible.value = true;
  };

  const saveConfig = async () => {
    savingCfg.value = true;
    try {
      const r = await request.put<ApiResult<any>>('/v1/admin/referral/config', {
        rate: (cfg.ratePct / 100).toFixed(4),
        settle_delay_days: String(cfg.delay),
        enabled: cfg.enabled ? 'true' : 'false'
      });
      if (r.data.code !== 0) throw new Error(r.data.message);
      KitMessage.success(t('已保存'));
      configVisible.value = false;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      savingCfg.value = false;
    }
  };
</script>
