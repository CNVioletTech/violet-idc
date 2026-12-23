<!-- 订单管理（smart 计费后端） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button type="primary" plain
        v-permission="'admin:orders:post'"
        @click="createVisible = true"
        >{{ $t('新建订单') }}</el-button
      >
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'columns', 'maximized']"
        cache-key="FinanceOrdersTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="ORDER_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.order_no"
              :placeholder="$t('订单号')"
              clearable
              style="width: 240px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <!-- 按用户 ID 查（需求 #11）：就是「租户」列名字下面的那个 ID；可以和订单号、状态一起筛 -->
            <el-input
              v-model="where.user_id"
              class="ord-user-id"
              :placeholder="$t('用户 ID')"
              clearable
              maxlength="18"
              :formatter="digitsOnly"
              :parser="digitsOnly"
              style="width: 120px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
          </el-space>
        </template>
        <!--
          手机上「操作」列不固定（固定了会盖掉半屏），要把表格划到最右头才点得到「详情」；
          所以手机上订单号本身可以点，直接打开订单详情。电脑上还是普通文字。
        -->
        <template #orderNo="{ row }">
          <a v-if="narrow" class="ord-no-link" @click="openDetail(row)">{{
            row.order_no
          }}</a>
          <template v-else>{{ row.order_no }}</template>
        </template>
        <!-- 租户：名字点了去用户详情，下面小字「ID n」（需求 #11） -->
        <template #tenant="{ row }">
          <TenantCell
            :name="row.tenant_name"
            :tenant-id="row.tenant_id"
            :user-id="row.user_id"
          />
        </template>
        <template #orderType="{ row }">
          <el-tag size="small" effect="plain">{{
            ORDER_TYPE[row.order_type] || row.order_type
          }}</el-tag>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(ORDER_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ ORDER_STATUS[row.status]?.text || row.status }}
          </el-tag>
          <el-tag
            v-if="fulfillmentOf(row)"
            size="small"
            effect="plain"
            style="margin-left: 4px"
            :type="fulfillmentOf(row)!.type as any"
          >
            {{ $t(fulfillmentOf(row)!.text) }}
          </el-tag>
          <!-- 客户传过付款凭证、在等财务确认：过了付款时限也先留着 -->
          <div
            v-if="voucherHold(row)"
            class="ord-hold"
            :title="voucherHold(row, t)!.text"
          >
            {{ $t('凭证待确认') }}
          </div>
        </template>
        <template #payable="{ row }">
          <span class="ord-payable" :class="{ 'is-due': row.status === 0 }">{{
            fmtMoney(row.payable_amount)
          }}</span>
          <!--
            外币订单：人民币是记账额，客户实际付的是原币。
            不显示原币的话，客服拿网关流水对不上这一单。
          -->
          <div v-if="isForeign(row)" class="ord-foreign">
            客户支付 {{ fmtForeign(row) }}
            <kit-text type="placeholder" size="xs">
              @{{ trimRate(row.exchange_rate) }}
            </kit-text>
          </div>
        </template>
        <template #action="{ row }">
          <el-link type="info" :underline="false" @click="openDetail(row)">{{
            $t('详情')
          }}</el-link>
          <template v-if="row.status === 0">
            <!-- 权限指令是整块移除，分隔线跟链接放一起才不会留下孤立的竖线 -->
            <span v-permission="'admin:orders::adjust:post'">
              <el-divider direction="vertical" />
              <el-link
                type="primary"
                :underline="false"
                @click="openAdjust(row)"
                >{{ $t('改价') }}</el-link
              >
            </span>
            <span v-permission="'admin:orders::pay-balance:post'">
              <el-divider direction="vertical" />
              <el-link
                type="warning"
                :underline="false"
                @click="payByBalance(row)"
                >{{ $t('余额扣款') }}</el-link
              >
            </span>
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="
                voucherHold(row)
                  ? $t(
                      '客户已提交付款凭证，请先核对钱到没到。取消后订单不可恢复，支付单会一起关闭，确认取消？'
                    )
                  : $t('取消后该订单不可恢复，确认取消？')
              "
              :width="voucherHold(row) ? 280 : 150"
              @confirm="cancelOrder(row)"
            >
              <template #reference>
                <el-link type="danger" :underline="false">{{
                  $t('取消')
                }}</el-link>
              </template>
            </el-popconfirm>
          </template>
        </template>
      </kit-pro-table>
    </kit-card>
    <OrderDetailModal
      v-model="detailVisible"
      :order="detailData"
      :loading="detailLoading"
      admin
    />
    <AdminCreateOrderModal v-model="createVisible" @done="reload" />
    <AdminAdjustOrderModal
      v-model="adjustVisible"
      :order="adjustRow"
      @done="reloadKeepPage"
    />
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import { useMediaQuery } from '@vueuse/core';
  import { useLive } from '@/utils/live';
  import { useI18n } from '#/admin/kit';
  import { listPublicCurrencies, type CurrencyRow } from '@/api/smart/currency';
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  import { KitMessage } from '#/admin/kit';
  import { voucherHold } from '#/console/voucher-hold';
  import { ElMessageBox } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listAdminOrders,
    adminGetOrder,
    cancelAdminOrder,
    adminPayOrderByBalance,
    fmtMoney,
    fmtTime,
    fulfillmentOf,
    ORDER_STATUS,
    ORDER_TYPE,
    type OrderInfo
  } from '@/api/smart/finance';
  import OrderDetailModal from '@/components/smart/OrderDetailModal.vue';
  import AdminCreateOrderModal from '@/components/smart/AdminCreateOrderModal.vue';
  import AdminAdjustOrderModal from '@/components/smart/AdminAdjustOrderModal.vue';
  import TenantCell from '@/components/smart/TenantCell.vue';
  import { digitsOnly } from '#/admin/instance-list';
  import { orderPayCheckFailed } from '#/admin/order-pay-check';

  defineOptions({ name: 'FinanceOrders' });

  const { t } = useI18n();
  loadCurrencies();

  /**
   * 记账金额恒为人民币；currency 非 CNY 时才有「客户实付原币」这回事。
   * foreign_amount 为 0 的老订单（多币种上线前）不显示，避免出现「支付 0.00 CNY」。
   */
  // 币种字典只为拿到小数位与符号；拉不到就按 2 位显示，不影响列表可用性
  const currencyMap = ref<Record<string, CurrencyRow>>({});
  listPublicCurrencies()
    .then((list) => {
      currencyMap.value = Object.fromEntries(list.map((c) => [c.code, c]));
    })
    .catch(() => void 0);

  const isForeign = (row: any) =>
    !!row?.currency && row.currency !== 'CNY' && Number(row.foreign_amount) > 0;

  /**
   * 原币金额按该币种的小数位显示：库里是 numeric(14,4)，
   * 直接显示会出现「20.0000 HKD」这种没人这么写钱的格式；日元还得是 0 位。
   */
  const fmtForeign = (row: any) => {
    const c = currencyMap.value[row.currency];
    const n = Number(row.foreign_amount || 0).toFixed(c?.decimals ?? 2);
    // 只带代码不带符号：管理端一页里可能同时出现多种币种，
    // 而 ¥ 既是人民币也是日元，符号在这儿制造歧义而不是消除歧义。
    return `${n} ${row.currency}`;
  };

  /** 汇率列是 numeric(20,8)，直接显示是一串零 */
  const trimRate = (r: any) => {
    const n = Number(r);
    return Number.isFinite(n) ? String(Number(n.toFixed(8))) : r;
  };

  const tableRef = ref<any>(null);
  // 地址上带 ?order_no= 时先按这个订单号筛（顶栏搜索点进来的）
  const route = useRoute();
  const where = reactive<{
    order_no?: string;
    status?: number;
    /** 按用户 ID 查：输入框里只留数字，所以是字符串 */
    user_id?: string;
  }>({
    order_no: (route.query.order_no as string) || undefined
  });

  /** 手机宽度（和公用表格取消固定列用的是同一个界线） */
  const narrow = useMediaQuery('(max-width: 768px)');

  // 列宽（2026-12 主人定）：电脑 1440 宽时九列要一屏放下，「创建时间」不能被固定的操作列挡住。
  // 1440 宽、侧栏展开时表格能用的宽度约 1120px，下面各列加起来 1106；更窄的屏照旧横向滚动。
  const columns = computed<Columns>(() => [
    { prop: 'order_no', label: t('订单号'), minWidth: 160, slot: 'orderNo' },
    {
      columnKey: 'tenant',
      label: t('租户'),
      minWidth: 104,
      slot: 'tenant',
      // 这一格是两行（名字 + ID），名字自己截断并带 title，不用表格的溢出提示
      showOverflowTooltip: false
    },
    {
      prop: 'product_name',
      label: t('商品'),
      minWidth: 112,
      formatter: (r: any) => r.product_name || '-'
    },
    {
      columnKey: 'orderType',
      label: t('类型'),
      slot: 'orderType',
      width: 64,
      align: 'center'
    },
    {
      columnKey: 'payable',
      prop: 'payable_amount',
      label: t('应付(元)'),
      width: 108,
      align: 'right',
      slot: 'payable'
    },
    {
      prop: 'paid_amount',
      label: t('已付(元)'),
      width: 88,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => fmtMoney(r.paid_amount)
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 100,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('创建时间'),
      width: 172,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 待支付一行有 详情/改价/余额扣款/取消 四个动作
      width: 208,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listAdminOrders({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  // 已经在这一页时又从顶栏搜了另一张订单
  watch(
    () => route.query.order_no,
    (no) => {
      if (!no) return;
      where.order_no = String(no);
      reload();
    }
  );
  /** 行内动作（改价/扣款/取消）后留在当前页 */
  const reloadKeepPage = () => tableRef.value?.reload?.();
  // 实时刷新保持当前页码，不跳回第一页
  useLive(['orders'], () => tableRef.value?.reload?.());
  const resetWhere = () => {
    where.order_no = undefined;
    where.status = undefined;
    where.user_id = undefined;
    reload();
  };

  const detailVisible = ref(false);
  const detailLoading = ref(false);
  const detailData = ref<any>(null);
  const openDetail = async (row: any) => {
    detailData.value = null;
    detailVisible.value = true;
    detailLoading.value = true;
    try {
      detailData.value = await adminGetOrder(row.id);
    } catch (e: any) {
      KitMessage.error(e.message || t('加载详情失败'));
    } finally {
      detailLoading.value = false;
    }
  };

  const cancelOrder = (row: any) => {
    cancelAdminOrder(row.id)
      .then(() => {
        KitMessage.success(t('已取消'));
        reloadKeepPage();
      })
      .catch((e: Error) => {
        // 2.6.3.1：其实已经付了（110007）/ 付款还在确认中（60712），见 admin/order-pay-check.ts
        if (orderPayCheckFailed(e, reloadKeepPage)) return;
        KitMessage.error(e.message || t('取消失败'));
      });
  };

  // ==================== 代客下单 / 改价 / 余额扣款 ====================
  const createVisible = ref(false);
  const adjustVisible = ref(false);
  const adjustRow = ref<OrderInfo | null>(null);
  const openAdjust = (row: any) => {
    adjustRow.value = row;
    adjustVisible.value = true;
  };

  /** 从客户余额直接扣掉应付：动的是客户的钱，二次确认里把金额和客户都摆出来 */
  const payByBalance = (row: any) => {
    ElMessageBox.confirm(
      t(
        '将从客户「{v1}」余额中扣除 {v2}{v3} 支付订单 {v4}，余额不足会失败。确认扣款？',
        {
          v1: row.tenant_name || `#${row.tenant_id}`,
          v2: curSymbol.value,
          v3: fmtMoney(row.payable_amount),
          v4: row.order_no
        }
      ),
      t('余额扣款'),
      { type: 'warning', draggable: true }
    )
      .then(() => adminPayOrderByBalance(row.id))
      .then(() => {
        KitMessage.success(t('扣款成功'));
        reloadKeepPage();
      })
      .catch((e: any) => {
        if (e === 'cancel' || e === 'close') return;
        // 2.6.3.1：已经付了（110007）/ 别的渠道还在确认中（60712）/ 待付金额刚变了（60710），见 admin/order-pay-check.ts
        if (orderPayCheckFailed(e, reloadKeepPage)) return;
        KitMessage.error(e?.message || t('扣款失败'));
      });
  };
</script>

<style lang="scss" scoped>
  // 待支付的应付金额是催收依据，突出显示
  .ord-no-link {
    color: hsl(var(--primary));
    cursor: pointer;
  }

  .ord-payable {
    font-variant-numeric: tabular-nums;
    &.is-due {
      font-weight: 600;
      color: var(--el-color-danger);
    }
  }

  .ord-hold {
    margin-top: 2px;
    font-size: 12px;
    line-height: 1.4;
    color: var(--el-color-warning);
  }

  // 原币是次要信息：客户实付看这里，记账仍以上面的人民币为准
  .ord-foreign {
    margin-top: 2px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }
</style>
