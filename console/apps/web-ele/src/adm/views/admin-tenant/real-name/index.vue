<!--
  租户实名审批（smart 计费后端）

  这个页面补的是一个真实缺口：租户提交实名后后端把 real_name_status 置成 2（审核中），
  但管理端此前**没有任何审批入口**，状态永远停在那里。

  与「客户管理 → 实名审核」(/customer/reals) 不是一回事：那个是**用户级**实名
  (users/reals 表，布尔 r_status)，这个是**租户级**实名 (tenants.real_name_status)。

  状态方向：0未实名 1已实名 2审核中 3认证失败。
  （idl/hertz/tenant/tenant.proto 的注释把 1/2 写反了，前端一律走 enums.generated.ts）
-->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="tenant_id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size', 'columns', 'maximized']"
        cache-key="AdminRealNamePending"
      >
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.keyword"
              :placeholder="$t('租户名 / 企业名 / 联系电话')"
              clearable
              style="width: 220px"
              @keyup.enter="reload"
            />
            <el-button type="primary" @click="reload">{{ $t('查询') }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
            <kit-text type="placeholder" size="xs">
              {{ $t('列表与材料里的证件号已掩码；调取完整证件需单独授权且会留审计。') }}
            </kit-text>
          </el-space>
        </template>

        <template #tenant_type="{ row }">
          <el-tag size="small" effect="plain">
            {{ tenantTypeText(row.tenant_type) }}
          </el-tag>
        </template>

        <template #latest="{ row }">
          <template v-if="row.latest">
            <el-tag
              size="small"
              :type="realNameVerifyStatusTag(row.latest.status) as any"
              effect="plain"
            >
              {{ realNameVerifySourceText(row.latest.source) }} ·
              {{ realNameVerifyStatusText(row.latest.status) }}
            </el-tag>
          </template>
          <span v-else style="color: var(--el-text-color-placeholder)">
            {{ $t('未走渠道核验') }}
          </span>
        </template>

        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openDetail(row)">
            {{ $t('材料') }}
          </el-link>
          <el-divider direction="vertical" />
          <el-link
            type="success"
            :underline="false"
            @click="openReview(row, true)"
          >
            {{ $t('通过') }}
          </el-link>
          <el-divider direction="vertical" />
          <el-link
            type="danger"
            :underline="false"
            @click="openReview(row, false)"
          >
            {{ $t('驳回') }}
          </el-link>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 审批弹窗 -->
    <kit-modal
      v-model="reviewVisible"
      :title="reviewPass ? t('实名审批通过') : t('驳回实名申请')"
      width="460px"
    >
      <div style="margin-bottom: 12px">
        {{ $t('租户') }} <b>{{ currentRow?.tenant_name }}</b> （{{
          tenantTypeText(currentRow?.tenant_type)
        }}）
        <template v-if="reviewPass">
          {{ $t('，通过后该租户实名状态将变为「已实名」。') }}
        </template>
      </div>
      <div v-if="!reviewPass" style="margin-bottom: 6px">
        <span style="color: var(--el-color-danger)">*</span> {{ $t('驳回理由') }}
      </div>
      <el-input
        v-model="reviewReason"
        type="textarea"
        :rows="3"
        maxlength="200"
        show-word-limit
        :placeholder="
          reviewPass
            ? t('审批备注（可选）') : t('请填写驳回理由（必填，会展示给客户）')
        "
      />
      <kit-text
        v-if="!reviewPass"
        type="placeholder"
        size="xs"
        style="display: block; margin-top: 6px"
      >
        {{ $t('理由会直接回显给客户，请写清楚要改什么，否则客户不知道怎么补。') }}
      </kit-text>
      <template #footer>
        <el-button @click="reviewVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          :type="reviewPass ? 'primary' : 'danger'"
          :loading="reviewing"
          @click="submitReview"
        >
          确认{{ reviewPass ? t('通过') : t('驳回') }}
        </el-button>
      </template>
    </kit-modal>

    <!-- 提交材料 -->
    <kit-modal v-model="detailVisible" :title="$t('实名材料')" width="560px">
      <el-descriptions :column="1" border size="small">
        <el-descriptions-item :label="$t('租户')">
          {{ currentRow?.tenant_name }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('类型')">
          {{ tenantTypeText(currentRow?.tenant_type) }}
        </el-descriptions-item>
        <el-descriptions-item v-if="currentRow?.company_name" :label="$t('企业名称')">
          {{ currentRow.company_name }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('联系电话')">
          {{ currentRow?.contact_phone || '-' }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('联系邮箱')">
          {{ currentRow?.contact_email || '-' }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('提交时间')">
          {{ currentRow?.submitted_at || '-' }}
        </el-descriptions-item>
        <el-descriptions-item :label="$t('实名信息')">
          <pre class="rn-json">{{
            prettyJson(currentRow?.real_name_info)
          }}</pre>
        </el-descriptions-item>
        <el-descriptions-item :label="$t('扩展信息')">
          <pre class="rn-json">{{ prettyJson(currentRow?.extra) }}</pre>
        </el-descriptions-item>
        <el-descriptions-item v-if="currentRow?.latest" :label="$t('最近核验')">
          {{ realNameVerifySourceText(currentRow.latest.source) }} ·
          {{ realNameVerifyStatusText(currentRow.latest.status) }}
          <template v-if="currentRow.latest.cert_name">
            · {{ currentRow.latest.cert_name }}
          </template>
          <template v-if="currentRow.latest.cert_no_mask">
            {{ currentRow.latest.cert_no_mask }}
          </template>
          <template v-if="currentRow.latest.reason">
            · {{ currentRow.latest.reason }}
          </template>
        </el-descriptions-item>
      </el-descriptions>
      <kit-text type="placeholder" size="xs" style="display: block; margin-top: 8px">
        {{ $t('以上材料中的证件号已掩码；需要完整证件号请点「查看完整证件」，该操作会写审计日志。') }}
      </kit-text>
      <template #footer>
        <el-button
          v-permission="'admin:real-name:pending::full:get'"
          type="warning"
          plain
          :loading="fullLoading"
          @click="openFullCert"
        >
          {{ $t('查看完整证件') }}
        </el-button>
        <el-button @click="detailVisible = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>

    <!-- 调证：全量证件号。每次打开后端都会写一条审计日志，不做任何自动加载 -->
    <kit-modal v-model="fullVisible" :title="$t('完整证件信息（已留痕）')" width="560px">
      <kit-alert
        type="warning"
        :closable="false"
        show-icon
        :title="
          fullData
            ? t('本次查看已写入审计日志（#{id}），记录了操作人、时间与被查租户。请勿截图外传。', { id: fullData.audit_log_id })
            : t('本次查看会写入审计日志，记录操作人、时间与被查租户。请勿截图外传。')
        "
        style="margin-bottom: 12px"
      />
      <el-descriptions v-if="fullData" :column="1" border size="small">
        <el-descriptions-item :label="$t('租户')">
          {{ fullData.tenant_name || currentRow?.tenant_name }}
          （ID {{ fullData.tenant_id }}）
        </el-descriptions-item>
        <el-descriptions-item :label="$t('实名信息')">
          <pre class="rn-json">{{ prettyJson(fullData.real_name_info) }}</pre>
        </el-descriptions-item>
        <el-descriptions-item :label="$t('扩展信息')">
          <pre class="rn-json">{{ prettyJson(fullData.extra) }}</pre>
        </el-descriptions-item>
      </el-descriptions>
      <template #footer>
        <el-button @click="fullVisible = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListPendingRealName,
    adminApproveRealName,
    adminRejectRealName,
    adminGetPendingFullCert,
    tenantTypeText,
    realNameVerifyStatusText,
    realNameVerifyStatusTag,
    realNameVerifySourceText
  } from '@/api/smart/finance';

  defineOptions({ name: 'AdminRealName' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const where = reactive<{ keyword?: string }>({});

  const reviewVisible = ref(false);
  const reviewPass = ref(true);
  const reviewReason = ref('');
  const reviewing = ref(false);
  const detailVisible = ref(false);
  const currentRow = ref<any>(null);
  const fullVisible = ref(false);
  const fullLoading = ref(false);
  const fullData = ref<any>(null);

  /** 调证：只在点击时调一次（后端每次都写审计日志，绝不能放进自动加载） */
  const openFullCert = () => {
    const tid = Number(currentRow.value?.tenant_id);
    if (!tid) return;
    fullLoading.value = true;
    adminGetPendingFullCert(tid)
      .then((d) => {
        fullData.value = d;
        fullVisible.value = true;
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (fullLoading.value = false));
  };

  /** 后端把 real_name_info / extra 原样以 JSON 字符串返回，这里只做格式化展示 */
  const prettyJson = (raw?: string) => {
    if (!raw) return '-';
    try {
      return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
      return raw;
    }
  };

  const columns = computed<Columns>(() => [
    {
      prop: 'tenant_id',
      label: t('租户ID'),
      width: 90,
      align: 'center'
    },
    { prop: 'tenant_name', label: t('租户名称'), minWidth: 140 },
    {
      columnKey: 'tenant_type',
      label: t('类型'),
      slot: 'tenant_type',
      width: 80,
      align: 'center'
    },
    {
      prop: 'company_name',
      label: t('企业名称'),
      minWidth: 160,
      formatter: (r: any) => r.company_name || '-'
    },
    {
      prop: 'contact_phone',
      label: t('联系电话'),
      width: 130,
      formatter: (r: any) => r.contact_phone || '-'
    },
    {
      columnKey: 'latest',
      label: t('核验记录'),
      slot: 'latest',
      minWidth: 150
    },
    {
      prop: 'submitted_at',
      label: t('提交时间'),
      width: 165,
      formatter: (r: any) => r.submitted_at || '-'
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 170,
      align: 'center',
      slot: 'action'
    }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await adminListPendingRealName({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reload = () => tableRef.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.keyword = undefined;
    reload();
  };

  const openDetail = (row: any) => {
    currentRow.value = row;
    fullData.value = null;
    fullVisible.value = false;
    detailVisible.value = true;
  };

  const openReview = (row: any, pass: boolean) => {
    currentRow.value = row;
    reviewPass.value = pass;
    reviewReason.value = '';
    reviewVisible.value = true;
  };

  const submitReview = () => {
    if (!currentRow.value) return;
    // 后端驳回时 reason 必填（返回 60043），前端先拦一道给出明确提示
    if (!reviewPass.value && !reviewReason.value.trim()) {
      KitMessage.warning(t('请填写驳回理由'));
      return;
    }
    reviewing.value = true;
    const id = currentRow.value.tenant_id;
    const p = reviewPass.value
      ? adminApproveRealName(id, reviewReason.value.trim() || undefined)
      : adminRejectRealName(id, reviewReason.value.trim());
    p.then(() => {
      KitMessage.success(reviewPass.value ? t('已通过') : t('已驳回'));
      reviewVisible.value = false;
      reload();
    })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (reviewing.value = false));
  };
</script>

<style lang="scss" scoped>
  .rn-json {
    margin: 0;
    max-height: 180px;
    overflow: auto;
    font-size: 12px;
    line-height: 1.6;
    white-space: pre-wrap;
    word-break: break-all;
  }
</style>
