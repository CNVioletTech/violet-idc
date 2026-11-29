<!--
  币种与汇率。

  记账本位币默认 CNY，可在本页「更换本位币」——账户余额、账单、对账全按本位币。
  它管的是「商品能用什么币种标价、客户实际付多少外币」。

  汇率按「1 单位外币 = 多少本位币」录入（文案随当前本位币变，别写死人民币：
  本位币换成 USD 的站，运营照"1 USD = 7.2 CNY"的方向填就反了），
  每次录入都是一条新记录而不是改旧值：
  订单锁的是下单当时的汇率，历史必须留着才解释得清旧单为什么折成那个数。
-->
<template>
  <kit-page>
    <kit-card>
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="t('记账本位币：{v1}', { v1: base })"
        style="margin-bottom: 12px"
      >
        <el-button
          size="small"
          type="warning"
          plain
          style="margin-bottom: 8px"
          @click="openBase"
        >
          {{ $t('更换本位币') }}
        </el-button>
        <div style="line-height: 1.7">
          {{
            $t(
              '账户余额、账单与对账口径一律按本位币 {v1}。外币只用于商品标价和收款：客户按外币下单，系统按',
              { v1: base }
            )
          }}<b>{{ $t('下单当时') }}</b
          >{{ $t('的汇率折算成本位币入账，汇率随订单存档。') }}
          <br />
          {{
            $t(
              '汇率方向：1 单位外币 = 多少 {v1}。例如本位币是 {v1} 时，人民币要填「1 CNY = 0.14 {v1}」而不是 7.2；跟随上游导入的商品也按这个方向把上游标价折成本位币。',
              { v1: base }
            )
          }}
          <br />
          {{
            $t(
              '启用一个币种前必须先录汇率，否则用该币种标价的商品会直接下不了单。'
            )
          }}
        </div>
      </el-alert>

      <div class="cur-toolbar">
        <el-button type="success" @click="openCurrency()">{{
          $t('新增币种')
        }}</el-button>
        <el-button @click="load">{{ $t('刷新') }}</el-button>
        <el-button type="primary" plain :loading="syncing" @click="doSync">{{
          $t('立即同步汇率')
        }}</el-button>
        <span class="cur-auto">
          <el-switch
            :model-value="autoDaily"
            :loading="autoSaving"
            @change="(v: any) => toggleAuto(!!v)"
          />
          <kit-text type="placeholder" size="sm">{{
            $t(
              '每日自动更新（每天 05:15，数据源 exchangerate-api，已启用与未启用币种都会更新）'
            )
          }}</kit-text>
        </span>
      </div>

      <el-table :data="list" v-loading="loading" border>
        <el-table-column prop="code" :label="$t('代码')" width="130">
          <template #default="{ row }">
            {{ row.code }}
            <el-tag
              v-if="row.is_base"
              type="warning"
              size="small"
              style="margin-left: 4px"
            >
              {{ $t('本位币') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="name" :label="$t('名称')" min-width="110" />
        <el-table-column
          prop="symbol"
          :label="$t('符号')"
          width="70"
          align="center"
        />
        <el-table-column
          prop="decimals"
          :label="$t('小数位')"
          width="80"
          align="center"
        />
        <el-table-column :label="$t('当前汇率')" min-width="180">
          <template #default="{ row }">
            <template v-if="row.is_base">
              <kit-text type="placeholder">{{ $t('本位币，恒为 1') }}</kit-text>
            </template>
            <template v-else-if="row.rate">
              1 {{ row.code }} = {{ trimRate(row.rate) }} {{ base }}
              <kit-text type="placeholder" size="xs" style="margin-left: 6px">
                {{ row.rate_at }}
              </kit-text>
            </template>
            <el-tag v-else type="danger" size="small">{{
              $t('未录汇率')
            }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('状态')" width="100" align="center">
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'" size="small">
              {{ row.enabled ? t('启用') : t('停用') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="230" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              @click="openCurrency(row)"
              >{{ $t('编辑') }}</el-link
            >
            <template v-if="!row.is_base">
              <el-divider direction="vertical" />
              <el-link
                type="warning"
                :underline="false"
                @click="openRate(row)"
                >{{ $t('录汇率') }}</el-link
              >
              <el-divider direction="vertical" />
              <el-link :underline="false" @click="openHistory(row)">{{
                $t('历史')
              }}</el-link>
            </template>
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <!-- 币种编辑 -->
    <kit-modal
      v-model="curVis"
      :title="curForm.id ? t('编辑币种') : t('新增币种')"
      width="420px"
    >
      <el-form
        ref="curRef"
        :model="curForm"
        :rules="curRules"
        label-width="90px"
      >
        <el-form-item :label="$t('代码')" prop="code">
          <el-input
            v-model="curForm.code"
            :disabled="!!curForm.id"
            :placeholder="$t('ISO 4217，如 USD')"
          />
        </el-form-item>
        <el-form-item :label="$t('名称')" prop="name">
          <el-input v-model="curForm.name" :placeholder="$t('如 美元')" />
        </el-form-item>
        <el-form-item :label="$t('符号')">
          <el-input v-model="curForm.symbol" :placeholder="$t('如 $')" />
        </el-form-item>
        <el-form-item :label="$t('小数位')">
          <el-input-number v-model="curForm.decimals" :min="0" :max="8" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('日元填 0')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('排序')">
          <el-input-number v-model="curForm.sort" :min="0" />
        </el-form-item>
        <el-form-item :label="$t('启用')">
          <el-switch v-model="curForm.enabled" :disabled="curForm.is_base" />
          <kit-text
            v-if="curForm.is_base"
            type="placeholder"
            size="xs"
            style="margin-left: 8px"
          >
            {{ $t('本位币不可停用') }}
          </kit-text>
          <kit-text
            v-else-if="curForm.enabled && !curForm.rate"
            type="danger"
            size="xs"
            style="margin-left: 8px"
          >
            {{ $t('该币种还没有汇率，启用后用它标价的商品会下不了单') }}
          </kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="curVis = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="curSaving"
          @click="submitCurrency"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 录汇率 -->
    <kit-modal
      v-model="rateVis"
      :title="'录入汇率 — ' + (rateRow?.code || '')"
      width="420px"
    >
      <el-form
        ref="rateRef"
        :model="rateForm"
        :rules="rateRules"
        label-width="90px"
      >
        <el-form-item :label="$t('汇率')" prop="rate">
          <el-input
            v-model="rateForm.rate"
            :placeholder="
              $t('1 单位 {v1} 折合多少 {v2}', { v1: rateRow?.code, v2: base })
            "
          >
            <template #prepend>1 {{ rateRow?.code }} =</template>
            <template #append>{{ base }}</template>
          </el-input>
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="rateForm.remark"
            :placeholder="$t('如 参考 8/19 中行中间价')"
          />
        </el-form-item>
      </el-form>
      <kit-text type="placeholder" size="sm">
        {{
          $t(
            '立即生效，只影响此后创建的订单；已存在的订单按各自锁定的汇率结算，不受影响。'
          )
        }}
      </kit-text>
      <template #footer>
        <el-button @click="rateVis = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="rateSaving" @click="submitRate">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 汇率历史 -->
    <kit-modal
      v-model="histVis"
      :title="'汇率历史 — ' + (rateRow?.code || '')"
      width="620px"
    >
      <el-table :data="history" v-loading="histLoading" border max-height="420">
        <el-table-column
          prop="effective_at"
          :label="$t('生效时间')"
          width="170"
        />
        <el-table-column :label="$t('汇率')" min-width="150">
          <template #default="{ row }">
            1 {{ row.code }} = {{ trimRate(row.rate) }} {{ base }}
          </template>
        </el-table-column>
        <el-table-column
          prop="source"
          :label="$t('来源')"
          width="90"
          align="center"
        />
        <el-table-column prop="remark" :label="$t('备注')" min-width="140">
          <template #default="{ row }">{{ row.remark || '-' }}</template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="histVis = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>
    <kit-modal
      v-model="baseVisible"
      :title="$t('更换记账本位币')"
      width="560px"
    >
      <el-form label-width="110px">
        <el-form-item :label="$t('新本位币')">
          <el-select
            v-model="baseForm.code"
            style="width: 100%"
            @change="loadBasePreview"
          >
            <el-option
              v-for="c in baseCandidates"
              :key="c.code"
              :value="c.code"
              :label="c.code + ' ' + c.name"
            />
          </el-select>
          <kit-text type="placeholder" size="xs">{{
            $t('只能选已启用的币种；停用的先去启用')
          }}</kit-text>
        </el-form-item>
        <template v-if="basePreview">
          <el-alert
            :type="basePreview.has_money ? 'warning' : 'info'"
            :closable="false"
            show-icon
            style="margin-bottom: 12px"
            :title="
              basePreview.has_money
                ? t(
                    '已有 {a} 个账户有余额、{o} 张订单：余额会按下面的汇率换成新币；历史订单、账单、流水里的数字不动',
                    {
                      a: basePreview.accounts_with_balance,
                      o: basePreview.orders
                    }
                  )
                : $t('还没有账务数据，直接切换即可')
            "
          />
          <el-form-item
            v-if="basePreview.has_money"
            :label="$t('折算汇率')"
            required
          >
            <el-input v-model="baseForm.rate" style="width: 220px">
              <template #prepend>1 {{ base }} =</template>
              <template #append>{{ baseForm.code }}</template>
            </el-input>
            <kit-text type="placeholder" size="xs">{{
              $t('按当前汇率倒算的建议值已填入，可改')
            }}</kit-text>
          </el-form-item>
        </template>
      </el-form>
      <template #footer>
        <el-button @click="baseVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="baseSaving"
          :disabled="!baseForm.code"
          @click="submitBase"
          >{{ $t('确认更换') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import {
    listCurrencies,
    saveCurrency,
    saveExchangeRate,
    listRateHistory,
    type CurrencyRow,
    type ExchangeRateRow,
    syncExchangeRates,
    getRateAutoSync,
    setRateAutoSync,
    previewBaseCurrency,
    setBaseCurrency
  } from '@/api/smart/currency';

  defineOptions({ name: 'FinanceCurrency' });

  const { t } = useI18n();

  const loading = ref(false);
  const list = ref<CurrencyRow[]>([]);
  const base = ref('CNY');

  /** 库里汇率是 numeric(20,8)，直接显示是 7.25000000 这种一串零 */
  const trimRate = (r: string) => {
    if (!r) return '';
    const n = Number(r);
    return Number.isFinite(n) ? String(Number(n.toFixed(8))) : r;
  };

  // ==================== 更换本位币 ====================
  const baseVisible = ref(false);
  const baseSaving = ref(false);
  const baseForm = reactive({ code: '', rate: '' });
  const basePreview = ref<any>(null);
  const baseCandidates = computed(() =>
    list.value.filter((c) => c.enabled && !c.is_base)
  );
  const openBase = () => {
    Object.assign(baseForm, { code: '', rate: '' });
    basePreview.value = null;
    baseVisible.value = true;
  };
  // 换了目标币种就把汇率清掉重新建议：USD 的汇率留给 EUR 用，换本位币又不可逆
  const loadBasePreview = async () => {
    if (!baseForm.code) return;
    baseForm.rate = '';
    basePreview.value = null;
    try {
      basePreview.value = await previewBaseCurrency(baseForm.code);
      if (basePreview.value?.suggested_rate)
        baseForm.rate = basePreview.value.suggested_rate;
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };
  const submitBase = async () => {
    if (!baseForm.code) return;
    if (basePreview.value?.has_money && !(Number(baseForm.rate) > 0)) {
      KitMessage.error(t('已有账务数据，必须填写折算汇率'));
      return;
    }
    baseSaving.value = true;
    try {
      await setBaseCurrency(baseForm.code, baseForm.rate || undefined);
      KitMessage.success(t('本位币已更换，请通知同事刷新页面'));
      baseVisible.value = false;
      await load();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      baseSaving.value = false;
    }
  };

  const load = async () => {
    loading.value = true;
    try {
      const d = await listCurrencies();
      list.value = d.list;
      base.value = d.base;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };
  // ==================== 汇率自动同步 ====================
  const syncing = ref(false);
  const autoDaily = ref(false);
  const autoSaving = ref(false);
  const loadAuto = () =>
    getRateAutoSync()
      .then((v) => (autoDaily.value = v))
      .catch(() => {});
  const doSync = async () => {
    syncing.value = true;
    try {
      const r = await syncExchangeRates();
      const parts: string[] = [];
      if (r.updated.length) parts.push(`已更新 ${r.updated.join('/')}`);
      if (r.skipped.length) parts.push(`${r.skipped.length} 个币种无变化`);
      if (r.missing.length) parts.push(`汇率源缺少 ${r.missing.join('/')}`);
      KitMessage.success(parts.join('；') || t('已同步'));
      load();
    } catch (e: any) {
      KitMessage.error(e.message || t('同步失败'));
    } finally {
      syncing.value = false;
    }
  };
  const toggleAuto = (v: boolean) => {
    autoSaving.value = true;
    setRateAutoSync(v)
      .then(() => (autoDaily.value = v))
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (autoSaving.value = false));
  };

  onMounted(() => {
    load();
    loadAuto();
  });

  // ---- 币种编辑 ----
  const curVis = ref(false);
  const curSaving = ref(false);
  const curRef = ref<FormInstance>();
  const curForm = reactive<any>({
    id: 0,
    code: '',
    name: '',
    symbol: '',
    decimals: 2,
    sort: 0,
    enabled: true,
    is_base: false,
    rate: ''
  });
  const curRules: FormRules = {
    code: [{ required: true, message: t('输入币种代码'), trigger: 'blur' }],
    name: [{ required: true, message: t('输入币种名称'), trigger: 'blur' }]
  };
  const openCurrency = (row?: CurrencyRow) => {
    Object.assign(curForm, {
      id: row?.id ?? 0,
      code: row?.code ?? '',
      name: row?.name ?? '',
      symbol: row?.symbol ?? '',
      decimals: row?.decimals ?? 2,
      sort: row?.sort ?? 0,
      enabled: row?.enabled ?? true,
      is_base: row?.is_base ?? false,
      rate: row?.rate ?? ''
    });
    curVis.value = true;
  };
  const submitCurrency = () =>
    curRef.value?.validate?.((ok) => {
      if (!ok) return;
      curSaving.value = true;
      saveCurrency({
        code: curForm.code,
        name: curForm.name,
        symbol: curForm.symbol,
        decimals: curForm.decimals,
        sort: curForm.sort,
        enabled: curForm.enabled
      })
        .then(() => {
          KitMessage.success(t('已保存'));
          curVis.value = false;
          load();
        })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (curSaving.value = false));
    });

  // ---- 录汇率 ----
  const rateVis = ref(false);
  const rateSaving = ref(false);
  const rateRef = ref<FormInstance>();
  const rateRow = ref<CurrencyRow | null>(null);
  const rateForm = reactive({ rate: '', remark: '' });
  const rateRules: FormRules = {
    rate: [
      { required: true, message: t('输入汇率'), trigger: 'blur' },
      {
        validator: (_r: any, v: string, cb: any) =>
          Number(v) > 0 ? cb() : cb(new Error('汇率必须大于 0')),
        trigger: 'blur'
      }
    ]
  };
  const openRate = (row: CurrencyRow) => {
    rateRow.value = row;
    rateForm.rate = row.rate ? trimRate(row.rate) : '';
    rateForm.remark = '';
    rateVis.value = true;
  };
  const submitRate = () =>
    rateRef.value?.validate?.((ok) => {
      if (!ok || !rateRow.value) return;
      rateSaving.value = true;
      saveExchangeRate({
        code: rateRow.value.code,
        rate: rateForm.rate,
        remark: rateForm.remark || undefined
      })
        .then(() => {
          KitMessage.success(t('汇率已生效'));
          rateVis.value = false;
          load();
        })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (rateSaving.value = false));
    });

  // ---- 历史 ----
  const histVis = ref(false);
  const histLoading = ref(false);
  const history = ref<ExchangeRateRow[]>([]);
  const openHistory = async (row: CurrencyRow) => {
    rateRow.value = row;
    histVis.value = true;
    histLoading.value = true;
    try {
      history.value = await listRateHistory(row.code);
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      histLoading.value = false;
    }
  };
</script>

<style scoped>
  .cur-toolbar {
    margin-bottom: 10px;
    display: flex;
    align-items: center;
    gap: 4px;
    flex-wrap: wrap;
  }
  .cur-auto {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    margin-left: 12px;
  }
</style>
