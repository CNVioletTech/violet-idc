<!-- 渠道码（管理端）：推广渠道的专用码 + 每个码带来的绑定 / 下单 / 实付看板 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <el-alert type="info" :closable="false" style="margin-bottom: 10px">
        <template #title>
          {{
            $t(
              '客户在注册链接、结算页的优惠券码框或「兑换优惠券」里填写渠道码，就归到这个渠道；一个客户只绑一个码，先填的算'
            )
          }}
        </template>
        <div class="ch-tip">
          {{
            $t(
              '仅限还没付过款的新客户；已有推广人的客户不能再绑。渠道码不产生返佣。挂了优惠券模板的码，绑定时自动发一张券。'
            )
          }}
          <br />
          {{ $t('注册链接') }}：<code
            >{{ registerLink('') }}<b>{{ $t('渠道码') }}</b></code
          >
        </div>
      </el-alert>
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :pagination="false"
        :tools="['reload', 'size']"
        cache-key="AdminChannelCodesTable"
      >
        <template #toolbar>
          <el-button type="success" @click="openEdit()">{{
            $t('新建渠道码')
          }}</el-button>
        </template>
        <template #code="{ row }">
          <span class="ch-code">{{ row.code }}</span>
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 6px"
            @click="copy(registerLink(row.code))"
            >{{ $t('复制注册链接') }}</el-link
          >
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">{{
            row.status === 1 ? t('启用') : t('停用')
          }}</el-tag>
        </template>
        <template #coupon="{ row }">
          <span v-if="row.coupon_template_id">{{
            row.coupon_template_name || '#' + row.coupon_template_id
          }}</span>
          <kit-text v-else type="placeholder">{{ $t('不发券') }}</kit-text>
        </template>
        <template #amount="{ row }">
          <span class="num-cell">{{ curSymbol }}{{ row.totals.amount }}</span>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openStats(row)">{{
            $t('统计')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{
            $t('编辑')
          }}</el-link>
          <el-divider direction="vertical" />
          <el-popconfirm
            :title="
              row.totals.bound > 0
                ? t('已有客户绑定，不能删除，可以改成停用')
                : t('确认删除该渠道码？')
            "
            @confirm="doDelete(row)"
          >
            <template #reference>
              <el-link type="danger" :underline="false">{{
                $t('删除')
              }}</el-link>
            </template>
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 新建 / 编辑 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑渠道码') : t('新建渠道码')"
      width="560px"
    >
      <el-form label-width="100px">
        <el-form-item :label="$t('渠道码')" required>
          <el-input
            v-model="form.code"
            :disabled="!!form.id"
            maxlength="32"
            :placeholder="$t('如 DOUYIN-DM，4-32 位字母、数字、- 或 _')"
            @input="form.code = form.code.toUpperCase()"
          />
          <kit-text v-if="form.id" type="placeholder" size="xs">{{
            $t('建好后不能改码：已经发出去的码会失效，统计也会对不上')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('渠道名称')" required>
          <el-input
            v-model="form.name"
            maxlength="64"
            :placeholder="$t('如 抖音私信')"
          />
        </el-form-item>
        <el-form-item :label="$t('绑码发券')">
          <el-select
            v-model="form.coupon_template_id"
            filterable
            style="width: 100%"
          >
            <el-option :value="0" :label="t('不发券')" />
            <el-option
              v-for="tp in templates"
              :key="tp.id"
              :value="tp.id"
              :label="tp.name"
            />
          </el-select>
          <kit-text type="placeholder" size="xs">{{
            $t(
              '折扣多少、有效期多久在「优惠券」里的模板上设；券在下单支付时核销'
            )
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('启用') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('停用') }}</el-radio-button>
          </el-radio-group>
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('停用后不能再绑新客户，已绑的照常统计')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="form.remark"
            type="textarea"
            :rows="2"
            maxlength="500"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!canSave"
          @click="submit"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 统计 -->
    <kit-drawer
      v-model="statsVisible"
      :title="statsRow ? `${statsRow.name}（${statsRow.code}）` : ''"
      :size="820"
    >
      <div class="ch-range">
        <el-date-picker
          v-model="range"
          type="daterange"
          value-format="YYYY-MM-DD"
          :clearable="false"
          :disabled-date="disabledDate"
          range-separator="~"
          style="width: 260px"
          @change="loadStats"
        />
        <kit-text type="placeholder" size="xs">{{
          $t('北京时间，最长 90 天')
        }}</kit-text>
      </div>
      <div v-loading="statsLoading" class="ch-cards">
        <div class="ch-card">
          <div class="ch-card__label">{{ $t('绑定客户') }}</div>
          <div class="ch-card__value">{{ stats?.totals.bound ?? '-' }}</div>
        </div>
        <div class="ch-card">
          <div class="ch-card__label">{{ $t('下单客户') }}</div>
          <div class="ch-card__value">
            {{ stats?.totals.paid_tenants ?? '-' }}
          </div>
        </div>
        <div class="ch-card">
          <div class="ch-card__label">{{ $t('订单数') }}</div>
          <div class="ch-card__value">{{ stats?.totals.orders ?? '-' }}</div>
        </div>
        <div class="ch-card">
          <div class="ch-card__label">{{ $t('实付金额') }}</div>
          <div class="ch-card__value">
            {{ curSymbol }}{{ stats?.totals.amount ?? '0.00' }}
          </div>
        </div>
      </div>
      <kit-text type="placeholder" size="xs" class="ch-note">{{
        $t(
          '上面四个数：区间内绑码的那批客户，订单和金额算到现在；下面按天：绑定按绑定日，订单和金额按支付日。金额扣退款、不含赠送余额；内部/测试账号和代理商不计入。'
        )
      }}</kit-text>

      <el-tabs v-model="statsTab" style="margin-top: 8px">
        <el-tab-pane :label="$t('按天')" name="daily">
          <el-table :data="dailyDesc" size="small" max-height="420">
            <el-table-column prop="date" :label="$t('日期')" width="120" />
            <el-table-column prop="bound" :label="$t('新绑定')" align="right" />
            <el-table-column
              prop="orders"
              :label="$t('订单数')"
              align="right"
            />
            <el-table-column :label="$t('实付金额')" align="right">
              <template #default="{ row }">
                <span class="num-cell">{{ curSymbol }}{{ row.amount }}</span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
        <el-tab-pane :label="$t('绑定的客户')" name="bindings">
          <el-table
            v-loading="bindLoading"
            :data="bindings"
            size="small"
            max-height="420"
          >
            <el-table-column :label="$t('客户')" min-width="150">
              <template #default="{ row }">
                <router-link :to="`/customer/tenants/${row.tenant_id}`">{{
                  row.tenant_name || row.username || '#' + row.tenant_id
                }}</router-link>
                <el-tag
                  v-if="row.excluded"
                  size="small"
                  type="info"
                  effect="plain"
                  style="margin-left: 4px"
                  >{{ $t('不计入') }}</el-tag
                >
              </template>
            </el-table-column>
            <el-table-column :label="$t('填码位置')" width="96">
              <template #default="{ row }">{{
                sourceLabel(row.source)
              }}</template>
            </el-table-column>
            <el-table-column
              prop="bound_at"
              :label="$t('绑定时间')"
              width="150"
            />
            <el-table-column :label="$t('优惠券')" width="90">
              <template #default="{ row }">{{
                couponLabel(row.coupon_status)
              }}</template>
            </el-table-column>
            <el-table-column
              prop="orders"
              :label="$t('订单数')"
              width="70"
              align="right"
            />
            <el-table-column :label="$t('实付金额')" width="110" align="right">
              <template #default="{ row }">
                <span class="num-cell">{{ curSymbol }}{{ row.amount }}</span>
              </template>
            </el-table-column>
          </el-table>
          <el-pagination
            v-if="bindTotal > bindLimit"
            v-model:current-page="bindPage"
            :page-size="bindLimit"
            :total="bindTotal"
            layout="prev, pager, next, total"
            small
            style="margin-top: 8px; justify-content: flex-end"
            @current-change="loadBindings"
          />
        </el-tab-pane>
      </el-tabs>
    </kit-drawer>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listChannelCodes,
    createChannelCode,
    updateChannelCode,
    deleteChannelCode,
    getChannelStats,
    listChannelBindings
  } from '@/api/smart/channel';
  import type {
    ChannelCode,
    ChannelStats,
    ChannelBinding
  } from '@/api/smart/channel';
  import { adminListCouponTemplates } from '@/api/smart/admin-catalog';
  import { curSymbol, loadCurrencies } from '@/utils/currency';

  defineOptions({ name: 'AdminChannelCodes' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const templates = ref<{ id: number; name: string }[]>([]);

  const columns = computed<Columns>(() => [
    { columnKey: 'code', label: t('渠道码'), slot: 'code', minWidth: 210 },
    { prop: 'name', label: t('渠道名称'), minWidth: 120 },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 80,
      align: 'center'
    },
    {
      columnKey: 'coupon',
      label: t('绑码发券'),
      slot: 'coupon',
      minWidth: 120
    },
    {
      prop: 'totals.bound',
      label: t('绑定客户'),
      width: 90,
      align: 'right',
      formatter: (r: ChannelCode) => String(r.totals.bound)
    },
    {
      prop: 'totals.paid_tenants',
      label: t('下单客户'),
      width: 90,
      align: 'right',
      formatter: (r: ChannelCode) => String(r.totals.paid_tenants)
    },
    {
      prop: 'totals.orders',
      label: t('订单数'),
      width: 80,
      align: 'right',
      formatter: (r: ChannelCode) => String(r.totals.orders)
    },
    {
      columnKey: 'amount',
      label: t('实付金额'),
      slot: 'amount',
      width: 120,
      align: 'right'
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 150,
      align: 'center',
      slot: 'action',
      fixed: 'right'
    }
  ]);

  const datasource: DatasourceFunction = async () => {
    try {
      const d = await listChannelCodes();
      return { list: d.list ?? [], count: d.list?.length ?? 0 };
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.();

  const registerLink = (c: string) =>
    `${location.origin}${import.meta.env.BASE_URL}register?ref=${encodeURIComponent(c)}`;
  const copy = async (s: string) => {
    try {
      await navigator.clipboard.writeText(s);
      KitMessage.success(t('已复制'));
    } catch {
      KitMessage.info(s);
    }
  };

  // ---------- 新建 / 编辑 ----------
  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive({
    id: 0,
    code: '',
    name: '',
    status: 1,
    coupon_template_id: 0,
    remark: ''
  });
  const canSave = computed(
    () =>
      form.name.trim() !== '' &&
      (form.id > 0 || /^[A-Z0-9_-]{4,32}$/.test(form.code.trim()))
  );
  // 下拉只列启用的模板；正在编辑的码挂的模板若已停用，单独补一项标明，
  // 否则选框只剩一个裸数字（后端对没换的模板不再校验启用状态，照样能保存）。
  const loadTemplates = (keep?: ChannelCode) =>
    adminListCouponTemplates({ page: 1, limit: 200 })
      .then((d: any) => {
        const list: { id: number; name: string }[] = (d.list || []).filter(
          (x: any) => x.status === 1
        );
        const keepId = keep?.coupon_template_id || 0;
        if (keepId && !list.some((x) => x.id === keepId)) {
          list.push({
            id: keepId,
            name: `${keep?.coupon_template_name || `#${keepId}`}（${t('已停用')}）`
          });
        }
        templates.value = list;
      })
      .catch(() => {});
  const openEdit = (row?: ChannelCode) => {
    Object.assign(
      form,
      row
        ? {
            id: row.id,
            code: row.code,
            name: row.name,
            status: row.status,
            coupon_template_id: row.coupon_template_id,
            remark: row.remark
          }
        : {
            id: 0,
            code: '',
            name: '',
            status: 1,
            coupon_template_id: 0,
            remark: ''
          }
    );
    loadTemplates(row);
    editVisible.value = true;
  };
  const submit = async () => {
    saving.value = true;
    const body = {
      name: form.name.trim(),
      status: form.status,
      coupon_template_id: form.coupon_template_id || 0,
      remark: form.remark
    };
    try {
      if (form.id) await updateChannelCode(form.id, body);
      else await createChannelCode({ ...body, code: form.code.trim() });
      KitMessage.success(t('已保存'));
      editVisible.value = false;
      reload();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };
  const doDelete = async (row: ChannelCode) => {
    try {
      await deleteChannelCode(row.id);
      KitMessage.success(t('已删除'));
      reload();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };

  // ---------- 统计 ----------
  const statsVisible = ref(false);
  const statsRow = ref<ChannelCode | null>(null);
  const statsTab = ref('daily');
  const stats = ref<ChannelStats | null>(null);
  const statsLoading = ref(false);
  const range = ref<string[]>([]);

  const bjToday = () =>
    new Date(Date.now() + 8 * 3600 * 1000).toISOString().slice(0, 10);
  const shiftDays = (d: string, n: number) => {
    const x = new Date(d + 'T00:00:00Z');
    x.setUTCDate(x.getUTCDate() + n);
    return x.toISOString().slice(0, 10);
  };
  const disabledDate = (d: Date) => d.getTime() > Date.now() + 86400000;

  const dailyDesc = computed(() =>
    (stats.value?.daily ?? []).slice().reverse()
  );

  const loadStats = async () => {
    if (!statsRow.value) return;
    const [from, to] = range.value;
    if (from && to && shiftDays(from, 89) < to) {
      KitMessage.warning(t('最长 90 天'));
      return;
    }
    statsLoading.value = true;
    try {
      stats.value = await getChannelStats(statsRow.value.id, from, to);
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      statsLoading.value = false;
    }
  };

  const bindings = ref<ChannelBinding[]>([]);
  const bindLoading = ref(false);
  const bindPage = ref(1);
  const bindTotal = ref(0);
  const bindLimit = 20;
  const loadBindings = async () => {
    if (!statsRow.value) return;
    bindLoading.value = true;
    try {
      const d = await listChannelBindings(
        statsRow.value.id,
        bindPage.value,
        bindLimit
      );
      bindings.value = d.list ?? [];
      bindTotal.value = d.count ?? 0;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      bindLoading.value = false;
    }
  };

  const openStats = (row: ChannelCode) => {
    statsRow.value = row;
    stats.value = null;
    statsTab.value = 'daily';
    const to = bjToday();
    range.value = [shiftDays(to, -29), to];
    bindPage.value = 1;
    statsVisible.value = true;
    loadStats();
    loadBindings();
  };

  const sourceLabel = (s: string) =>
    ({
      register: t('注册链接'),
      order: t('下单结算'),
      redeem: t('兑换优惠券')
    })[s] || s;
  const couponLabel = (st: number) =>
    ({ 1: t('未使用'), 2: t('已使用'), 3: t('已过期'), 4: t('已作废') })[st] ||
    '-';

  onMounted(() => loadCurrencies());
</script>

<style lang="scss" scoped>
  .ch-tip {
    margin-top: 4px;
    line-height: 1.7;
    code {
      padding: 0 4px;
      border-radius: 3px;
      background: var(--el-fill-color-light);
      font-size: 12px;
    }
  }
  .ch-code {
    font-family: var(--el-font-family-mono, ui-monospace, monospace);
    font-weight: 600;
    letter-spacing: 0.5px;
  }
  .ch-range {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 12px;
  }
  .ch-cards {
    display: grid;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 10px;
  }
  .ch-card {
    padding: 12px 14px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    &__label {
      font-size: 12px;
      color: var(--el-text-color-secondary);
    }
    &__value {
      margin-top: 4px;
      font-size: 20px;
      font-weight: 600;
      font-variant-numeric: tabular-nums;
    }
  }
  .ch-note {
    display: block;
    margin-top: 8px;
    line-height: 1.6;
  }
</style>
