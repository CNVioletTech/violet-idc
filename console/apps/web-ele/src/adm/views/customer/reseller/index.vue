<!-- 代理商管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <el-tabs v-model="tab">
        <el-tab-pane :label="$t('代理商')" name="resellers" />
        <el-tab-pane :label="$t('代理等级')" name="levels" />
      </el-tabs>

      <!-- 代理商 -->
      <template v-if="tab === 'resellers'">
        <kit-pro-table
          ref="tableRef"
          row-key="id"
          :columns="columns"
          :datasource="datasource"
          :show-overflow-tooltip="true"
          :tools="['size']"
          cache-key="AdminResellersTable"
        >
          <template #toolbar>
            <el-select
              v-model="where.status"
              :placeholder="$t('状态')"
              clearable
              style="width: 120px"
              @change="reload"
            >
              <el-option
                v-for="(s, k) in RS_STATUS"
                :key="k"
                :label="s.text"
                :value="Number(k)"
              />
            </el-select>
          </template>
          <template #status="{ row }">
            <el-tag
              size="small"
              :type="(RS_STATUS[row.status]?.type as any) || 'info'"
              >{{ RS_STATUS[row.status]?.text || row.status }}</el-tag
            >
          </template>
          <template #company="{ row }">
            <el-link type="primary" :underline="false" @click="showInfo(row)">{{
              companyName(row)
            }}</el-link>
          </template>
          <template #action="{ row }">
            <template v-if="row.status === 1">
              <el-link
                type="primary"
                :underline="false"
                @click="openApprove(row)"
                >{{ $t('通过') }}</el-link
              >
              <el-divider direction="vertical" />
              <el-link
                type="danger"
                :underline="false"
                @click="openReject(row)"
                >{{ $t('驳回') }}</el-link
              >
            </template>
            <template v-else-if="row.status === 2">
              <el-link
                type="primary"
                :underline="false"
                @click="openSettle(row)"
                >{{ $t('结算') }}</el-link
              >
              <el-divider direction="vertical" />
              <el-popconfirm
                :title="$t('确认停用该代理？')"
                @confirm="disable(row)"
              >
                <template #reference
                  ><el-link type="danger" :underline="false">{{
                    $t('按钮:停用')
                  }}</el-link></template
                >
              </el-popconfirm>
            </template>
            <span v-else>-</span>
          </template>
        </kit-pro-table>
      </template>

      <!-- 代理等级 -->
      <template v-else>
        <el-space style="margin-bottom: 10px">
          <el-button type="success" @click="openLevel()">{{
            $t('新建等级')
          }}</el-button>
        </el-space>
        <el-table
          :data="levels"
          v-loading="levelsLoading"
          border
          class="rs-level-table"
        >
          <el-table-column
            prop="name"
            :label="$t('名称')"
            min-width="120"
            show-overflow-tooltip
          />
          <el-table-column :label="$t('采购折扣')" width="110" align="center">
            <template #default="{ row }">
              <span class="num-cell rs-strong">{{
                (Number(row.discount) * 10).toFixed(1)
              }}</span>
              {{ $t('折') }}
            </template>
          </el-table-column>
          <el-table-column :label="$t('状态')" width="90" align="center">
            <template #default="{ row }"
              ><el-tag
                size="small"
                :type="row.status === 1 ? 'success' : 'info'"
                >{{ row.status === 1 ? t('启用') : t('停用') }}</el-tag
              ></template
            >
          </el-table-column>
          <el-table-column
            prop="remark"
            :label="$t('备注')"
            min-width="140"
            show-overflow-tooltip
            :formatter="(r: any) => r.remark || '-'"
          />
          <el-table-column :label="$t('操作')" width="190" align="center">
            <template #default="{ row }">
              <el-link
                type="primary"
                :underline="false"
                @click="openLevel(row)"
                >{{ $t('编辑') }}</el-link
              >
              <el-divider direction="vertical" />
              <el-link
                type="primary"
                :underline="false"
                @click="openDiscount(row)"
                >{{ $t('商品折扣') }}</el-link
              >
              <el-divider direction="vertical" />
              <el-popconfirm
                :title="t('确认删除等级「{v1}」？', { v1: row.name })"
                width="230"
                @confirm="removeLevel(row)"
              >
                <template #reference
                  ><el-link type="danger" :underline="false">{{
                    $t('删除')
                  }}</el-link></template
                >
              </el-popconfirm>
            </template>
          </el-table-column>
          <template #empty>
            <el-empty
              :image-size="60"
              :description="$t('还没有代理等级，点击「新建等级」配置采购折扣')"
            />
          </template>
        </el-table>
      </template>
    </kit-card>

    <!-- 结算模式与授信额度 -->
    <kit-modal v-model="settleVisible" :title="$t('结算方式')" width="460px">
      <el-form label-width="100px">
        <el-form-item :label="$t('结算模式')">
          <el-radio-group v-model="settleForm.settle_mode">
            <el-radio-button value="prepaid">{{
              $t('预付扣余额')
            }}</el-radio-button>
            <el-radio-button value="credit">{{
              $t('月结授信')
            }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item
          v-if="settleForm.settle_mode === 'credit'"
          :label="$t('授信额度')"
        >
          <el-input v-model="settleForm.credit_limit" placeholder="0">
            <template #prepend>{{ curSymbol }}</template>
          </el-input>
          <kit-text type="placeholder" size="xs">
            {{
              $t(
                '余额可透支到该额度，撞上后照样下不了单；调整立即生效，不用等下个账期'
              )
            }}
          </kit-text>
        </el-form-item>
        <el-alert
          v-else
          type="info"
          :closable="false"
          :title="$t('预付模式：先充值后进货，余额不足直接拒绝下单，不赊账')"
        />
      </el-form>
      <template #footer>
        <el-button @click="settleVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="settleSaving"
          @click="submitSettle"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 审批弹窗 -->
    <kit-modal
      v-model="approveVisible"
      :title="$t('通过代理申请')"
      width="420px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('代理等级')" required>
          <el-select
            v-model="approveLevelId"
            style="width: 100%"
            :placeholder="$t('选择等级')"
          >
            <el-option
              v-for="l in levels.filter((x) => x.status === 1)"
              :key="l.id"
              :value="l.id"
              :label="
                t('{v1}（{v2}折）', {
                  v1: l.name,
                  v2: (Number(l.discount) * 10).toFixed(1)
                })
              "
            />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="approveVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :disabled="!approveLevelId"
          @click="approve"
          >{{ $t('确认通过') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 驳回弹窗 -->
    <kit-modal v-model="rejectVisible" :title="$t('驳回申请')" width="420px">
      <el-input
        v-model="rejectReason"
        type="textarea"
        :rows="3"
        :placeholder="$t('驳回原因（申请人可见）')"
      />
      <template #footer>
        <el-button @click="rejectVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="danger"
          :disabled="!rejectReason.trim()"
          @click="reject"
          >{{ $t('确认驳回') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 等级编辑 -->
    <kit-modal
      v-model="levelVisible"
      :title="levelForm.id ? t('编辑等级') : t('新建等级')"
      width="420px"
    >
      <el-form label-width="100px">
        <el-form-item :label="$t('名称')" required
          ><el-input v-model="levelForm.name" :placeholder="$t('如: 金牌')"
        /></el-form-item>
        <el-form-item :label="$t('采购折扣(折)')" required>
          <el-input-number
            v-model="levelForm.discountZhe"
            :min="1"
            :max="10"
            :precision="1"
            :step="0.5"
          />
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="levelForm.status">
            <el-radio-button :value="1">{{ $t('启用') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('停用') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('备注')"
          ><el-input v-model="levelForm.remark"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="levelVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :disabled="!levelForm.name.trim()"
          @click="saveLevel"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 公司资料 -->
    <kit-modal v-model="infoVisible" :title="$t('申请资料')" width="420px">
      <el-descriptions :column="1" border size="small">
        <el-descriptions-item :label="$t('公司名称')">{{
          info.company_name || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('联系人')">{{
          info.contact || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('联系电话')">{{
          info.phone || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('业务说明')">{{
          info.description || '-'
        }}</el-descriptions-item>
      </el-descriptions>
    </kit-modal>
    <level-discount-modal
      v-model="discountVisible"
      :kind="2"
      :level="discountLevel"
    />
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, watch, onMounted, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import { pageList, fmtTime } from '@/api/smart/finance';
  import { setResellerSettle } from '@/api/smart/openapi';
  import LevelDiscountModal from '../components/level-discount-modal.vue';

  defineOptions({ name: 'AdminReseller' });

  const { t } = useI18n();

  const RS_STATUS: Record<number, { text: string; type: string }> = {
    1: { text: '申请中', type: 'warning' },
    2: { text: '已通过', type: 'success' },
    3: { text: '已驳回', type: 'danger' },
    4: { text: '已停用', type: 'info' }
  };

  const tab = ref('resellers');
  const tableRef = ref<any>(null);
  const where = reactive<{ status?: number }>({});
  const levels = ref<any[]>([]);
  /** 商品/分类专属折扣弹窗 */
  const discountVisible = ref(false);
  const discountLevel = ref<any>(null);
  const openDiscount = (row: any) => {
    discountLevel.value = row;
    discountVisible.value = true;
  };
  const levelsLoading = ref(false);
  const current = ref<any>(null);
  // ---- 结算模式与授信额度 ----
  const settleVisible = ref(false);
  const settleSaving = ref(false);
  const settleRow = ref<any>(null);
  const settleForm = reactive<any>({
    settle_mode: 'prepaid',
    credit_limit: '0'
  });
  const openSettle = (row: any) => {
    settleRow.value = row;
    settleForm.settle_mode = row.settle_mode || 'prepaid';
    settleForm.credit_limit = String(row.credit_limit ?? '0');
    settleVisible.value = true;
  };
  const submitSettle = () => {
    if (!settleRow.value) return;
    if (!(Number(settleForm.credit_limit) >= 0)) {
      KitMessage.error(t('授信额度必须是不小于 0 的数字'));
      return;
    }
    settleSaving.value = true;
    setResellerSettle(settleRow.value.id, {
      settle_mode: settleForm.settle_mode,
      credit_limit: String(settleForm.credit_limit)
    })
      .then(() => {
        KitMessage.success(t('已保存'));
        settleVisible.value = false;
        reload?.();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (settleSaving.value = false));
  };

  const approveVisible = ref(false);
  const approveLevelId = ref<number | undefined>(undefined);
  const rejectVisible = ref(false);
  const rejectReason = ref('');
  const levelVisible = ref(false);
  const levelForm = reactive<any>({
    id: 0,
    name: '',
    discountZhe: 8.5,
    status: 1,
    remark: ''
  });
  const infoVisible = ref(false);
  const info = reactive<any>({});

  const columns = computed<Columns>(() => [
    { prop: 'reseller_no', label: t('代理编号'), width: 155 },
    {
      prop: 'tenant_name',
      label: t('租户'),
      width: 130,
      formatter: (r: any) => r.tenant_name || r.tenant_id
    },
    {
      columnKey: 'company',
      label: t('公司/资料'),
      slot: 'company',
      minWidth: 140
    },
    {
      prop: 'level_name',
      label: t('等级'),
      width: 100,
      formatter: (r: any) => r.level_name || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('申请时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 120,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await pageList('/v1/admin/resellers', { page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const parseInfo = (row: any) => {
    try {
      return JSON.parse(row.company_info || '{}');
    } catch {
      return {};
    }
  };
  const companyName = (row: any) => parseInfo(row).company_name || t('查看');
  const showInfo = (row: any) => {
    Object.keys(info).forEach((k) => delete info[k]);
    Object.assign(info, parseInfo(row));
    infoVisible.value = true;
  };

  const loadLevels = async () => {
    levelsLoading.value = true;
    try {
      const r = await request.get<ApiResult<any>>('/v1/admin/reseller-levels');
      levels.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } catch {
      /* 忽略 */
    } finally {
      levelsLoading.value = false;
    }
  };

  const openApprove = (row: any) => {
    current.value = row;
    approveLevelId.value = levels.value.find((l) => l.status === 1)?.id;
    approveVisible.value = true;
  };
  const approve = async () => {
    const r = await request.post<ApiResult<any>>(
      `/v1/admin/resellers/${current.value.id}/approve`,
      { level_id: approveLevelId.value }
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已通过'));
      approveVisible.value = false;
      reload();
    } else KitMessage.error(r.data.message);
  };
  const openReject = (row: any) => {
    current.value = row;
    rejectReason.value = '';
    rejectVisible.value = true;
  };
  const reject = async () => {
    const r = await request.post<ApiResult<any>>(
      `/v1/admin/resellers/${current.value.id}/reject`,
      { reason: rejectReason.value.trim() }
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已驳回'));
      rejectVisible.value = false;
      reload();
    } else KitMessage.error(r.data.message);
  };
  const disable = async (row: any) => {
    const r = await request.post<ApiResult<any>>(
      `/v1/admin/resellers/${row.id}/disable`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已停用'));
      reload();
    } else KitMessage.error(r.data.message);
  };

  const openLevel = (row?: any) => {
    if (row)
      Object.assign(levelForm, {
        id: row.id,
        name: row.name,
        discountZhe: Number(row.discount) * 10,
        status: row.status,
        remark: row.remark
      });
    else
      Object.assign(levelForm, {
        id: 0,
        name: '',
        discountZhe: 8.5,
        status: 1,
        remark: ''
      });
    levelVisible.value = true;
  };
  const saveLevel = async () => {
    const body = {
      id: levelForm.id || undefined,
      name: levelForm.name,
      discount: (levelForm.discountZhe / 10).toFixed(4),
      status: levelForm.status,
      remark: levelForm.remark
    };
    const r = await request.post<ApiResult<any>>(
      '/v1/admin/reseller-levels',
      body
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已保存'));
      levelVisible.value = false;
      loadLevels();
    } else KitMessage.error(r.data.message);
  };
  const removeLevel = async (row: any) => {
    const r = await request.delete<ApiResult<any>>(
      `/v1/admin/reseller-levels/${row.id}`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已删除'));
      loadLevels();
    } else KitMessage.error(r.data.message);
  };

  watch(tab, (v) => {
    if (v === 'levels') loadLevels();
  });
  onMounted(loadLevels);
</script>

<style lang="scss" scoped>
  // 卡片是 flex-table 容器，表格默认会被压缩导致行被裁掉，这里禁止收缩改由卡片滚动
  .rs-level-table {
    flex: none;
  }
  .rs-strong {
    font-size: 15px;
    font-weight: 600;
    color: var(--el-color-primary);
  }
</style>
