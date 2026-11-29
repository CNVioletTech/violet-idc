<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminInstances"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="SI_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.ip"
              :placeholder="$t('IP')"
              clearable
              style="width: 180px"
              @keyup.enter="reload"
            />
            <el-input
              v-model="where.external_id"
              :placeholder="$t('云主机 ID')"
              clearable
              style="width: 160px"
              @keyup.enter="reload"
            />
            <el-select
              v-model="where.provision_status"
              :placeholder="$t('开通状态')"
              clearable
              style="width: 140px"
            >
              <el-option
                v-for="(s, k) in PROVISION_STATUS"
                :key="k"
                :label="s.text"
                :value="k"
              />
            </el-select>
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
          </el-space>
        </template>
        <template #host="{ row }">
          <div v-if="row._host" class="inst-host">
            <span class="inst-ip">{{ row._host.main_ip || '-' }}</span>
            <el-tag
              v-if="
                row._host.power_status && row._host.power_status !== 'unknown'
              "
              size="small"
              effect="plain"
              :type="POWER_STATUS[row._host.power_status]?.type || 'info'"
              >{{ POWER_STATUS[row._host.power_status]?.text }}</el-tag
            >
          </div>
          <span v-else>-</span>
        </template>
        <template #provision="{ row }">
          <template v-if="row._host">
            <div class="inst-prov">
              <span>{{ row._host.provisioner || '-' }}</span>
              <el-tag
                v-if="row._host.provision_status !== 'none'"
                size="small"
                :type="
                  PROVISION_STATUS[row._host.provision_status]?.type || 'info'
                "
                >{{
                  PROVISION_STATUS[row._host.provision_status]?.text ||
                  row._host.provision_status
                }}</el-tag
              >
            </div>
          </template>
          <span v-else>-</span>
        </template>
        <template #name="{ row }">
          <el-link
            type="primary"
            :underline="false"
            @click="router.push(`/res/instances/${row.id}`)"
            >{{ row.name }}</el-link
          >
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(SI_STATUS[row.status]?.type as any) || 'info'"
            >{{ SI_STATUS[row.status]?.text || row.status }}</el-tag
          >
        </template>
        <template #expire="{ row }">
          <div class="inst-expire">
            <span>{{ fmtTime(row.expire_at) }}</span>
            <el-tag
              v-if="expireHint(row)"
              size="small"
              :type="expireHint(row)?.type as any"
            >
              {{ expireHint(row)?.text }}
            </el-tag>
          </div>
        </template>
        <template #action="{ row }">
          <template v-if="row.status === 1">
            <el-popconfirm
              :title="$t('确认暂停该实例？')"
              @confirm="doSuspend(row)"
            >
              <template #reference
                ><el-link
                  v-permission="'admin:service-instances::suspend:post'"
                  type="warning"
                  :underline="false"
                  >{{ $t('暂停') }}</el-link
                ></template
              >
            </el-popconfirm>
          </template>
          <el-link
            v-else-if="row.status === 2"
            v-permission="'admin:service-instances::unsuspend:post'"
            type="success"
            :underline="false"
            @click="doUnsuspend(row)"
            >{{ $t('恢复') }}</el-link
          >
          <template v-if="row.status !== 4">
            <!-- 待开通/已过期时前面没有暂停或恢复，补分隔线会变成悬空竖线 -->
            <el-divider
              v-if="row.status === 1 || row.status === 2"
              direction="vertical"
            />
            <el-link
              type="primary"
              :underline="false"
              @click="openRenew(row)"
              >{{ $t('续费') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              type="info"
              :underline="false"
              @click="openInstEdit(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="$t('确认终止该实例？不可恢复')"
              @confirm="doTerminate(row)"
            >
              <template #reference
                ><el-link
                  v-permission="'admin:service-instances::terminate:post'"
                  type="danger"
                  :underline="false"
                  >{{ $t('终止') }}</el-link
                ></template
              >
            </el-popconfirm>
          </template>
        </template>
      </kit-pro-table>
    </kit-card>
    <!-- 编辑实例（备注/自动续费） -->
    <kit-modal
      v-model="instEditVisible"
      :title="'编辑实例 ' + (instEditRow?.name || '')"
      width="440px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('自动续费')">
          <el-switch
            v-model="instEditForm.auto_renew"
            :active-value="1"
            :inactive-value="0"
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="instEditForm.remark"
            type="textarea"
            :rows="2"
            maxlength="200"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="instEditVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="instSaving"
          @click="submitInstEdit"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 管理端续费（直接延长周期，不走订单） -->
    <kit-modal
      v-model="renewVisible"
      :title="'续费 ' + (renewRow?.name || '')"
      width="420px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('续费周期')">
          <el-select v-model="renewForm.billing_cycle" style="width: 140px">
            <el-option :value="1" :label="$t('按月')" />
            <el-option :value="2" :label="$t('按季')" />
            <el-option :value="3" :label="$t('按半年')" />
            <el-option :value="4" :label="$t('按年')" />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('期数')">
          <el-input-number v-model="renewForm.periods" :min="1" :max="36" />
        </el-form-item>
        <el-form-item :label="$t('原因')">
          <el-input
            v-model="renewForm.reason"
            :placeholder="$t('如 线下收款补偿')"
          />
        </el-form-item>
      </el-form>
      <el-alert
        type="warning"
        :closable="false"
        :title="$t('管理端续费直接延长到期时间，不产生订单与扣费')"
      />
      <template #footer>
        <el-button @click="renewVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="renewing" @click="submitRenew">{{
          $t('确认续费')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useLive } from '@/utils/live';
  import { useI18n } from '#/admin/kit';
  import { useRouter } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListInstances,
    adminSuspendInstance,
    adminUnsuspendInstance,
    adminTerminateInstance,
    adminRenewInstance,
    adminUpdateInstance,
    fmtTime,
    expireHint,
    SI_STATUS
  } from '@/api/smart/finance';
  import {
    adminListInstanceHosts,
    PROVISION_STATUS,
    POWER_STATUS
  } from '@/api/smart/admin-instance';
  defineOptions({ name: 'AdminInstances' });

  const { t } = useI18n();
  const router = useRouter();
  const tableRef = ref<any>(null);
  const where = reactive<{
    status?: number;
    ip?: string;
    external_id?: string;
    provision_status?: string;
  }>({});
  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { columnKey: 'name', label: t('实例名称'), minWidth: 200, slot: 'name' },
    {
      prop: 'tenant_name',
      label: t('租户'),
      width: 120,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    {
      prop: 'product_name',
      label: t('商品'),
      width: 120,
      formatter: (r: any) => r.product_name || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    // 主机维度：IP / 渠道与开通状态来自 service_instance_hosts，按页批量补
    { columnKey: 'host', label: t('IP'), width: 170, slot: 'host' },
    {
      columnKey: 'provision',
      label: t('渠道 / 开通'),
      width: 150,
      slot: 'provision'
    },
    // 光看时间戳挑不出谁快到期了，与用户端实例列表同款倒计时标记
    {
      columnKey: 'expire_at',
      label: t('到期时间'),
      width: 235,
      slot: 'expire'
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 210,
      align: 'center',
      slot: 'action',
      fixed: 'right',
      showOverflowTooltip: false
    }
  ]);
  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      const res = await adminListInstances({ page, limit, ...where });
      const ids = (res.list || []).map((r: any) => r.id).filter(Boolean);
      if (ids.length) {
        try {
          const hosts = await adminListInstanceHosts(ids);
          for (const r of res.list as any[]) {
            r._host = hosts?.[String(r.id)] || null;
          }
        } catch {
          // 主机信息补不上不影响列表本身
        }
      }
      return res;
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  useLive(['instances', 'orders'], () => tableRef.value?.reload?.());
  const doSuspend = (r: any) =>
    adminSuspendInstance(r.id, '管理员操作')
      .then(() => {
        KitMessage.success(t('已暂停'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  const instEditVisible = ref(false);
  const instSaving = ref(false);
  const instEditRow = ref<any>(null);
  const instEditForm = reactive({ auto_renew: 0, remark: '' });
  const openInstEdit = (r: any) => {
    instEditRow.value = r;
    instEditForm.auto_renew = r.auto_renew || 0;
    instEditForm.remark = r.remark || '';
    instEditVisible.value = true;
  };
  const submitInstEdit = () => {
    instSaving.value = true;
    adminUpdateInstance(instEditRow.value.id, {
      auto_renew: instEditForm.auto_renew,
      remark: instEditForm.remark || undefined
    })
      .then(() => {
        instEditVisible.value = false;
        KitMessage.success(t('已保存'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
      .finally(() => (instSaving.value = false));
  };

  const renewVisible = ref(false);
  const renewing = ref(false);
  const renewRow = ref<any>(null);
  const renewForm = reactive({ billing_cycle: 1, periods: 1, reason: '' });
  const openRenew = (r: any) => {
    renewRow.value = r;
    renewForm.billing_cycle = r.billing_cycle || 1;
    renewForm.periods = 1;
    renewForm.reason = '';
    renewVisible.value = true;
  };
  const submitRenew = () => {
    renewing.value = true;
    adminRenewInstance(renewRow.value.id, {
      billing_cycle: renewForm.billing_cycle,
      periods: renewForm.periods,
      reason: renewForm.reason || undefined
    })
      .then(() => {
        renewVisible.value = false;
        KitMessage.success(t('已续费'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('续费失败')))
      .finally(() => (renewing.value = false));
  };

  const doUnsuspend = (r: any) =>
    adminUnsuspendInstance(r.id)
      .then(() => {
        KitMessage.success(t('已恢复'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  const doTerminate = (r: any) =>
    adminTerminateInstance(r.id, '管理员终止')
      .then(() => {
        KitMessage.success(t('已终止'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
</script>

<style lang="scss" scoped>
  .inst-host,
  .inst-prov {
    display: flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
  }
  .inst-ip {
    font-variant-numeric: tabular-nums;
  }
  .inst-expire {
    display: flex;
    align-items: center;
    gap: 6px;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
</style>
