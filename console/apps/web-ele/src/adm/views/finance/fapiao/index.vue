<!-- 开票管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'maximized']"
        cache-key="AdminFapiaoTable"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="FAPIAO_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="where.fapiao_type"
              :placeholder="$t('类型')"
              clearable
              style="width: 120px"
              @change="reload"
            >
              <el-option
                v-for="(t, k) in FAPIAO_TYPE"
                :key="k"
                :label="t"
                :value="Number(k)"
              />
            </el-select>
            <el-input
              v-model="where.request_no"
              :placeholder="$t('申请单号')"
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
        <template #title="{ row }">
          <el-link type="primary" :underline="false" @click="showTitle(row)">{{
            titleOf(row)
          }}</el-link>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(FAPIAO_STATUS[row.status]?.type as any) || 'info'"
          >
            {{ FAPIAO_STATUS[row.status]?.text || row.status }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <template v-if="row.status === 1">
            <el-link
              type="primary"
              :underline="false"
              @click="openIssue(row)"
              >{{ $t('开票') }}</el-link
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
              v-if="fileLink(row.file_url)"
              type="primary"
              :underline="false"
              :href="fileLink(row.file_url)"
              rel="noopener noreferrer"
              target="_blank"
              >{{ $t('发票文件') }}</el-link
            >
            <!-- 库里历史的发票文件地址有不是 http(s) 的：只当文字显示，不做成能点的链接 -->
            <span
              v-else-if="fileText(row.file_url)"
              class="fp-file"
              :title="fileText(row.file_url)"
              >{{ fileText(row.file_url) }}</span
            >
            <span v-else-if="expressOf(row)" class="fp-express">{{
              expressOf(row)
            }}</span>
            <span v-else class="fp-muted">-</span>
          </template>
          <span v-else class="fp-muted">-</span>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 开票弹窗 -->
    <kit-modal v-model="issueVisible" :title="$t('开票')" width="480px">
      <el-alert
        :closable="false"
        type="info"
        style="margin-bottom: 12px"
        :title="`${current?.request_no || ''} · ${FAPIAO_TYPE[current?.fapiao_type || 1]} · ${curSymbol}${fmtMoney(current?.amount)}`"
      />
      <el-form label-width="90px">
        <template v-if="current?.fapiao_type === 1">
          <el-form-item :label="$t('发票文件')" required>
            <el-input
              v-model="issueForm.file_url"
              :placeholder="$t('电子发票 PDF 地址')"
            />
          </el-form-item>
        </template>
        <template v-else>
          <el-form-item :label="$t('快递公司')" required
            ><el-input v-model="issueForm.express_company"
          /></el-form-item>
          <el-form-item :label="$t('快递单号')" required
            ><el-input v-model="issueForm.express_no"
          /></el-form-item>
        </template>
        <el-form-item :label="$t('备注')"
          ><el-input v-model="issueForm.remark"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="issueVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="submitting" @click="submitIssue">{{
          $t('确认开票')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 驳回弹窗 -->
    <kit-modal v-model="rejectVisible" :title="$t('驳回申请')" width="440px">
      <el-input
        v-model="rejectReason"
        type="textarea"
        :rows="3"
        :placeholder="$t('驳回原因（用户可见）')"
      />
      <template #footer>
        <el-button @click="rejectVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="danger"
          :loading="submitting"
          :disabled="!rejectReason.trim()"
          @click="submitReject"
          >{{ $t('确认驳回') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 抬头详情 -->
    <kit-modal v-model="titleVisible" :title="$t('发票抬头')" width="440px">
      <el-descriptions :column="1" border size="small">
        <el-descriptions-item :label="$t('类型')">{{
          titleDetail.title_type === 2 ? t('企业') : t('个人')
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('抬头')">{{
          titleDetail.title
        }}</el-descriptions-item>
        <el-descriptions-item v-if="titleDetail.tax_no" :label="$t('税号')">{{
          titleDetail.tax_no
        }}</el-descriptions-item>
        <el-descriptions-item
          v-if="titleDetail.email"
          :label="$t('收票邮箱')"
          >{{ titleDetail.email }}</el-descriptions-item
        >
        <el-descriptions-item
          v-if="titleDetail.bank_name"
          :label="$t('开户银行')"
          >{{ titleDetail.bank_name }}</el-descriptions-item
        >
        <el-descriptions-item
          v-if="titleDetail.bank_account"
          :label="$t('银行账号')"
          >{{ titleDetail.bank_account }}</el-descriptions-item
        >
        <el-descriptions-item
          v-if="titleDetail.address"
          :label="$t('注册地址')"
          >{{ titleDetail.address }}</el-descriptions-item
        >
        <el-descriptions-item
          v-if="titleDetail.phone"
          :label="$t('注册电话')"
          >{{ titleDetail.phone }}</el-descriptions-item
        >
      </el-descriptions>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { showApprovalHint } from '#/admin/approval-hint';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListFapiaoRequests,
    adminIssueFapiao,
    adminRejectFapiao,
    FAPIAO_TYPE,
    FAPIAO_STATUS,
    type FapiaoRequestItem
  } from '@/api/smart/fapiao';
  import { fmtTime, fmtMoney } from '@/api/smart/finance';

  defineOptions({ name: 'AdminFapiao' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{
    status?: number;
    fapiao_type?: number;
    request_no?: string;
  }>({});
  const issueVisible = ref(false);
  const rejectVisible = ref(false);
  const titleVisible = ref(false);
  const submitting = ref(false);
  const current = ref<FapiaoRequestItem | null>(null);
  const issueForm = reactive<any>({
    file_url: '',
    express_company: '',
    express_no: '',
    remark: ''
  });
  const rejectReason = ref('');
  const titleDetail = reactive<any>({});

  const parseTitle = (row: FapiaoRequestItem) => {
    try {
      return JSON.parse(row.title_snapshot || '{}');
    } catch {
      return {};
    }
  };
  const titleOf = (row: FapiaoRequestItem) => parseTitle(row).title || '-';
  /**
   * 发票文件地址：只有 http:// / https:// 开头的才做成链接。现在后端写入时会校验协议，
   * 但库里历史的地址有别的写法（别的协议、相对路径、随手填的说明），那些按纯文字显示。
   */
  const fileText = (url?: string) => String(url ?? '').trim();
  const fileLink = (url?: string) =>
    /^https?:\/\//i.test(fileText(url)) ? fileText(url) : '';
  /** 纸质票没有可下载文件，用寄送信息代替 */
  const expressOf = (row: FapiaoRequestItem) =>
    [row.express_company, row.express_no].filter(Boolean).join(' ');
  const showTitle = (row: FapiaoRequestItem) => {
    Object.keys(titleDetail).forEach((k) => delete titleDetail[k]);
    Object.assign(titleDetail, parseTitle(row));
    titleVisible.value = true;
  };

  const columns = computed<Columns>(() => [
    { prop: 'request_no', label: t('申请单号'), minWidth: 160 },
    {
      prop: 'tenant_name',
      label: t('租户'),
      minWidth: 120,
      formatter: (r: any) => r.tenant_name || `#${r.tenant_id}`
    },
    { columnKey: 'title', label: t('抬头'), slot: 'title', minWidth: 160 },
    { prop: 'invoice_no', label: t('账单号'), minWidth: 145 },
    {
      prop: 'fapiao_type',
      label: t('类型'),
      width: 100,
      formatter: (r: any) => FAPIAO_TYPE[r.fapiao_type] || '-'
    },
    {
      prop: 'amount',
      label: t('金额'),
      width: 95,
      align: 'right',
      className: 'num-cell',
      formatter: (r: any) => `${curSymbol.value}${fmtMoney(r.amount)}`
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 88,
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
      width: 140,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListFapiaoRequests({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openIssue = (row: FapiaoRequestItem) => {
    current.value = row;
    Object.assign(issueForm, {
      file_url: '',
      express_company: '',
      express_no: '',
      remark: ''
    });
    issueVisible.value = true;
  };
  const submitIssue = () => {
    if (!current.value) return;
    submitting.value = true;
    adminIssueFapiao(current.value.id, { ...issueForm })
      .then(() => {
        KitMessage.success(t('已开票'));
        issueVisible.value = false;
        reload();
      })
      .catch((e: Error) => {
        // 配成多步审核时：说明要先在审批中心审完前面的步骤，并给入口
        if (showApprovalHint(e, 'fapiao', current.value?.id))
          issueVisible.value = false;
        else KitMessage.error(e.message);
      })
      .finally(() => (submitting.value = false));
  };
  const openReject = (row: FapiaoRequestItem) => {
    current.value = row;
    rejectReason.value = '';
    rejectVisible.value = true;
  };
  const submitReject = () => {
    if (!current.value) return;
    submitting.value = true;
    adminRejectFapiao(current.value.id, rejectReason.value.trim())
      .then(() => {
        KitMessage.success(t('已驳回'));
        rejectVisible.value = false;
        reload();
      })
      .catch((e: Error) => {
        if (showApprovalHint(e, 'fapiao', current.value?.id))
          rejectVisible.value = false;
        else KitMessage.error(e.message);
      })
      .finally(() => (submitting.value = false));
  };
</script>

<style lang="scss" scoped>
  .fp-express,
  .fp-file {
    color: var(--el-text-color-secondary);
  }

  /* 不是链接的发票文件地址：一行放不下就截断，鼠标停上去看全文 */
  .fp-file {
    display: inline-block;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: bottom;
  }

  .fp-muted {
    color: var(--el-text-color-placeholder);
  }
</style>
