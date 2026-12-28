<!--
  开放供货 API — 平台侧视图。

  密钥是代理商自助创建的，平台此前对这条链路没有任何可见性：
  有哪些下游在对接、各自调多少、成交多少、谁在撞限流，一概不知，
  出问题只能翻数据库。这一页就是补那个可见性，外加能当场收紧限制。
-->
<template>
  <kit-page>
    <kit-tabs v-model="tab" :items="tabItems" />

    <!-- ============ 密钥 ============ -->
    <kit-card v-if="tab === 'keys'">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="$t('风控留空或填 0 表示不限制')"
        style="margin-bottom: 12px"
      >
        {{
          $t(
            '一把密钥若不限商品、不限金额，下游系统出 bug 或密钥泄露时损失没有上界。频率上限留 0 时按全局默认 300 次/分钟。'
          )
        }}
      </el-alert>

      <div style="margin-bottom: 10px">
        <el-button @click="loadKeys">{{ $t('刷新') }}</el-button>
      </div>

      <el-table :data="keys" v-loading="keysLoading" border>
        <el-table-column :label="$t('密钥')" min-width="230">
          <template #default="{ row }">
            <div style="font-family: monospace">{{ row.key_id }}</div>
            <kit-text type="placeholder" size="xs">{{
              row.name || '未命名'
            }}</kit-text>
          </template>
        </el-table-column>
        <el-table-column
          prop="tenant_name"
          :label="$t('所属代理商')"
          min-width="130"
        >
          <template #default="{ row }">{{
            row.tenant_name || t('租户 {v1}', { v1: row.tenant_id })
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('状态')" width="80" align="center">
          <template #default="{ row }">
            <el-tag :type="row.status === 1 ? 'success' : 'info'" size="small">
              {{ row.status === 1 ? t('启用') : t('停用') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('风控')" min-width="230">
          <template #default="{ row }">
            <div class="oa-limits">
              <span>{{
                $t('频率 {v1}/分', {
                  v1: row.rate_limit || $t('默认300')
                })
              }}</span>
              <span
                >{{ $t('商品') }}
                {{
                  row.product_scope?.length
                    ? row.product_scope.join(',')
                    : $t('不限')
                }}</span
              >
              <span>{{ $t('单笔') }} {{ amt(row.max_order_amount) }}</span>
              <span>{{ $t('单日') }} {{ amt(row.daily_amount_limit) }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column :label="$t('近 24h 调用')" width="120" align="right">
          <template #default="{ row }">
            {{ row.calls_24h }}
            <kit-text v-if="row.errors_24h > 0" type="danger" size="xs">
              （{{ row.errors_24h }} 失败）
            </kit-text>
          </template>
        </el-table-column>
        <el-table-column :label="$t('今日成交')" width="130" align="right">
          <template #default="{ row }">
            {{ curSymbol }}{{ Number(row.today_amount || 0).toFixed(2) }}
            <kit-text type="placeholder" size="xs"
              >{{ $t('{v1} 单', { v1: row.today_orders }) }}</kit-text
            >
          </template>
        </el-table-column>
        <el-table-column
          prop="last_used_at"
          :label="$t('最后调用')"
          width="160"
        >
          <template #default="{ row }">{{ row.last_used_at || '-' }}</template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          :width="locale === 'en' ? 250 : 170"
          align="center"
          :fixed="narrow ? false : 'right'">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              @click="openKeyEdit(row)"
              >{{ $t('风控') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link :underline="false" @click="openLogs(row)">{{
              $t('日志')
            }}</el-link>
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="
                row.status === 1
                  ? t('停用后该下游立即无法调用，确认？')
                  : t('确认启用？')
              "
              @confirm="toggleKey(row)"
            >
              <template #reference>
                <el-link
                  :type="row.status === 1 ? 'danger' : 'success'"
                  :underline="false"
                >
                  {{ row.status === 1 ? t('按钮:停用') : t('按钮:启用') }}
                </el-link>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <!-- ============ 对账单 ============ -->
    <kit-card v-if="tab === 'statements'">
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="$t('只有月结授信（credit）的代理商才有对账单')"
        style="margin-bottom: 12px"
      >
        {{
          $t(
            '预付模式先充值后进货，余额扣完就下不了单，不欠钱也就不需要对账。金额一律来自资金流水，不另起一套账；期末余额为负即欠款。'
          )
        }}
      </el-alert>

      <div
        style="
          margin-bottom: 10px;
          display: flex;
          gap: 8px;
          align-items: center;
        "
      >
        <el-date-picker
          v-model="period"
          type="month"
          value-format="YYYY-MM"
          :placeholder="$t('选择账期（不选则跑上月）')"
          style="width: 220px"
        />
        <el-button type="success" :loading="generating" @click="onGenerate">{{
          $t('补跑对账单')
        }}</el-button>
        <el-button @click="loadStatements">{{ $t('刷新') }}</el-button>
        <kit-text type="placeholder" size="xs">
          {{ $t('重跑只更新不新增；已结清的账单不会被覆盖') }}
        </kit-text>
      </div>

      <el-table :data="statements" v-loading="stLoading" border>
        <el-table-column
          prop="statement_no"
          :label="$t('对账单号')"
          min-width="160"
        />
        <el-table-column :label="$t('代理商')" min-width="130">
          <template #default="{ row }">{{
            row.tenant_name || t('租户 {v1}', { v1: row.tenant_id })
          }}</template>
        </el-table-column>
        <el-table-column
          prop="period"
          :label="$t('账期')"
          width="90"
          align="center"
        />
        <el-table-column :label="$t('期初')" width="110" align="right">
          <template #default="{ row }">{{
            money(row.opening_balance)
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('本期消费')" width="110" align="right">
          <template #default="{ row }">{{
            money(row.consumed_amount)
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('本期充值')" width="110" align="right">
          <template #default="{ row }">{{
            money(row.recharged_amount)
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('期末')" width="110" align="right">
          <template #default="{ row }">
            <span :class="{ 'oa-owing': Number(row.closing_balance) < 0 }">
              {{ money(row.closing_balance) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column :label="$t('应结')" width="110" align="right">
          <template #default="{ row }">
            <b v-if="Number(row.payable_amount) > 0" class="oa-owing">
              {{ money(row.payable_amount) }}
            </b>
            <kit-text v-else type="placeholder">-</kit-text>
          </template>
        </el-table-column>
        <el-table-column
          prop="order_count"
          :label="$t('笔数')"
          width="70"
          align="center"
        />
        <el-table-column :label="$t('状态')" width="90" align="center">
          <template #default="{ row }">
            <el-tag
              :type="row.status === 2 ? 'success' : 'warning'"
              size="small"
            >
              {{ row.status === 2 ? t('已结清') : t('待结算') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="100" align="center"
          :fixed="narrow ? false : 'right'">
          <template #default="{ row }">
            <el-popconfirm
              v-if="row.status === 1"
              :title="$t('确认代理商已付款到账？标记后不可撤销')"
              @confirm="onSettle(row)"
            >
              <template #reference>
                <el-link type="primary" :underline="false">{{
                  $t('标记结清')
                }}</el-link>
              </template>
            </el-popconfirm>
            <kit-text v-else type="placeholder" size="xs">{{
              row.settled_at
            }}</kit-text>
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <!-- 风控编辑 -->
    <kit-modal
      v-model="keyVis"
      :title="'风控 — ' + (editing?.key_id || '')"
      width="480px"
    >
      <el-form label-width="110px">
        <el-form-item :label="$t('频率上限')">
          <el-input-number v-model="keyForm.rate_limit" :min="0" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">
            {{ $t('次/分钟，0 = 默认 300') }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('可售商品')">
          <el-input
            v-model="keyForm.product_scope"
            :placeholder="$t('商品编号，支持逗号、分号或空格分隔；留空 = 不限制')"
          />
        </el-form-item>
        <el-form-item :label="$t('单笔上限')">
          <el-input
            v-model="keyForm.max_order_amount"
            :placeholder="$t('0 = 不限制')"
          >
            <template #prepend>{{ curSymbol }}</template>
          </el-input>
        </el-form-item>
        <el-form-item :label="$t('单日额度')">
          <el-input
            v-model="keyForm.daily_amount_limit"
            :placeholder="$t('0 = 不限制')"
          >
            <template #prepend>{{ curSymbol }}</template>
          </el-input>
          <kit-text type="placeholder" size="xs">
            {{ $t('按下单统计（下了不付也占额度），取消的订单会释放额度') }}
          </kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="keyVis = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="keySaving" @click="submitKey">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 调用日志 -->
    <kit-modal
      v-model="logVis"
      :title="'调用日志 — ' + (editing?.key_id || '')"
      width="900px"
    >
      <el-table :data="logs" v-loading="logLoading" border max-height="480">
        <el-table-column prop="created_at" :label="$t('时间')" width="160" />
        <el-table-column
          prop="method"
          :label="$t('方法')"
          width="70"
          align="center"
        />
        <el-table-column prop="path" :label="$t('接口')" min-width="230" />
        <el-table-column label="HTTP" width="80" align="center">
          <template #default="{ row }">
            <el-tag
              :type="row.status_code >= 400 ? 'danger' : 'success'"
              size="small"
            >
              {{ row.status_code }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('业务码')" width="90" align="center">
          <template #default="{ row }">{{ row.biz_code || '-' }}</template>
        </el-table-column>
        <el-table-column :label="$t('耗时')" width="80" align="right">
          <template #default="{ row }">{{ row.duration_ms }}ms</template>
        </el-table-column>
        <el-table-column prop="client_ip" :label="$t('来源 IP')" width="130" />
      </el-table>
      <kit-text type="placeholder" size="xs">
        {{
          $t('被限流拒掉的调用（HTTP 429）同样在内——排查「为什么被拒」先看这里')
        }}
      </kit-text>
      <template #footer>
        <el-button @click="logVis = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, onMounted } from 'vue';
  import { useMediaQuery } from '@vueuse/core';
  import { useI18n } from '#/admin/kit';
  import { locale } from '#/admin/kit/i18n';
  import { KitMessage } from '#/admin/kit';
  import {
    listOpenApiKeys,
    updateOpenApiKey,
    listOpenApiLogs,
    listStatements,
    generateStatements,
    settleStatement,
    type OpenApiKey,
    type OpenApiCallLog,
    type ResellerStatement
  } from '@/api/smart/openapi';
  import { normalizeAmountLimit, parseProductScope } from './scope';

  defineOptions({ name: 'OpsOpenApi' });

  const { t } = useI18n();

  // 操作列在电脑上固定在右边（表格比卡片宽时不会被挤出去看不见）；手机上不固定，免得占掉半屏
  const narrow = useMediaQuery('(max-width: 768px)');
  const tab = ref('keys');
  const tabItems = [
    { name: 'keys', label: t('密钥与调用') },
    { name: 'statements', label: t('月结对账单') }
  ];

  /** 0 在这些字段里表示"不限制"，直接显示 0 会被读成"额度为零" */
  const amt = (v: any) =>
    Number(v) > 0 ? `${curSymbol.value}${Number(v).toFixed(2)}` : t('不限');
  const money = (v: any) => `${curSymbol.value}${Number(v || 0).toFixed(2)}`;

  // ---- 密钥 ----
  const keys = ref<OpenApiKey[]>([]);
  const keysLoading = ref(false);
  const loadKeys = async () => {
    keysLoading.value = true;
    try {
      keys.value = (await listOpenApiKeys()).list;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      keysLoading.value = false;
    }
  };
  onMounted(loadKeys);

  const editing = ref<OpenApiKey | null>(null);
  const keyVis = ref(false);
  const keySaving = ref(false);
  const keyForm = reactive({
    rate_limit: 0,
    product_scope: '',
    max_order_amount: '0',
    daily_amount_limit: '0'
  });

  const openKeyEdit = (row: OpenApiKey) => {
    editing.value = row;
    Object.assign(keyForm, {
      rate_limit: row.rate_limit || 0,
      product_scope: (row.product_scope || []).join(','),
      max_order_amount: row.max_order_amount || '0',
      daily_amount_limit: row.daily_amount_limit || '0'
    });
    keyVis.value = true;
  };

  const submitKey = () => {
    if (!editing.value) return;
    // 半角/全角逗号、分号、空格都当分隔符；有一段不是正整数就报错不提交，免得悄悄变成「不限制」（weba3-06）
    const parsed = parseProductScope(keyForm.product_scope);
    if (!parsed.ok) {
      KitMessage.error(
        t('可售商品只能填正整数编号（支持逗号、分号、空格分隔），「{v1}」格式不对', {
          v1: parsed.invalid
        })
      );
      return;
    }
    const maxOrder = normalizeAmountLimit(keyForm.max_order_amount);
    const dailyLimit = normalizeAmountLimit(keyForm.daily_amount_limit);
    for (const [label, v] of [
      ['单笔上限', maxOrder],
      ['单日额度', dailyLimit]
    ] as const) {
      if (!(Number(v) >= 0)) {
        KitMessage.error(t('{v1}必须是不小于 0 的数字', { v1: label }));
        return;
      }
    }
    keySaving.value = true;
    updateOpenApiKey(editing.value.id, {
      rate_limit: keyForm.rate_limit,
      product_scope: parsed.ids,
      max_order_amount: maxOrder,
      daily_amount_limit: dailyLimit
    })
      .then(() => {
        KitMessage.success(t('已保存，下一次调用即生效'));
        keyVis.value = false;
        loadKeys();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (keySaving.value = false));
  };

  const toggleKey = (row: OpenApiKey) => {
    updateOpenApiKey(row.id, { status: row.status === 1 ? 2 : 1 })
      .then(() => {
        KitMessage.success(t('已更新'));
        loadKeys();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };

  // ---- 调用日志 ----
  const logVis = ref(false);
  const logLoading = ref(false);
  const logs = ref<OpenApiCallLog[]>([]);
  const openLogs = async (row: OpenApiKey) => {
    editing.value = row;
    logVis.value = true;
    logLoading.value = true;
    try {
      logs.value = (await listOpenApiLogs({ key_id: row.id, limit: 200 })).list;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      logLoading.value = false;
    }
  };

  // ---- 对账单 ----
  const statements = ref<ResellerStatement[]>([]);
  const stLoading = ref(false);
  const period = ref('');
  const generating = ref(false);

  const loadStatements = async () => {
    stLoading.value = true;
    try {
      statements.value = (await listStatements()).list;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      stLoading.value = false;
    }
  };
  onMounted(loadStatements);

  const onGenerate = () => {
    generating.value = true;
    generateStatements(period.value || undefined)
      .then((n) => {
        KitMessage.success(
          n > 0
            ? t('已生成/更新 {v1} 张对账单', { v1: n })
            : '没有需要出账的授信代理商'
        );
        loadStatements();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (generating.value = false));
  };

  const onSettle = (row: ResellerStatement) => {
    settleStatement(row.id)
      .then(() => {
        KitMessage.success(t('已标记结清'));
        loadStatements();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };
</script>

<style lang="scss" scoped>
  .oa-limits {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 12px;
    font-size: 12px;
    color: var(--el-text-color-regular);
  }

  // 欠款要一眼看见：这是要去催的钱
  .oa-owing {
    color: var(--el-color-danger);
    font-variant-numeric: tabular-nums;
  }
</style>
