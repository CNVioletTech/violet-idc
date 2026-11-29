<!-- 实例 SSL 证书自助页签（证书类渠道才有） -->
<template>
  <div>
    <div v-loading="sslLoading">
      <div style="margin-bottom: 12px">
        <el-button size="small" @click="loadSSL">{{ $t('刷新') }}</el-button>
        <el-button
          v-if="sslOrder && sslOrder.status === 'pending'"
          size="small"
          type="primary"
          :loading="sslVerifying"
          @click="doSSLVerify"
          >{{ $t('我已完成验证，立即校验') }}</el-button
        >
        <el-button
          v-if="sslOrder && sslOrder.status === 'issued'"
          size="small"
          type="success"
          @click="openSSLCert"
          >{{ $t('查看证书') }}</el-button
        >
        <el-button
          v-if="sslOrder && sslOrder.status === 'issued'"
          size="small"
          :loading="sslDownloading"
          @click="doSSLDownload"
          >{{ $t('下载证书包(zip)') }}</el-button
        >
      </div>
      <el-descriptions v-if="sslOrder" :column="2" border size="small">
        <el-descriptions-item :label="$t('证书状态')">
          <el-tag
            size="small"
            :type="(SSL_STATUS[sslOrder.status] || SSL_STATUS.unknown).type as any"
          >
            {{ $t((SSL_STATUS[sslOrder.status] || SSL_STATUS.unknown).text) }}
          </el-tag>
          <span
            v-if="sslOrder.raw_status"
            style="margin-left: 6px; color: var(--el-text-color-secondary)"
            >({{ sslOrder.raw_status }})</span
          >
        </el-descriptions-item>
        <el-descriptions-item :label="$t('渠道单号')">{{
          sslOrder.order_id || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('域名')">{{
          (sslOrder.domains || []).join(', ') || '-'
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('验证方式')">{{
          sslValidateText(sslOrder.validate)
        }}</el-descriptions-item>
        <el-descriptions-item :label="$t('证书到期')">{{
          sslOrder.expires_at || '-'
        }}</el-descriptions-item>
      </el-descriptions>
      <el-empty
        v-else-if="!sslLoading"
        :description="$t('暂无法获取证书订单，请稍后刷新')"
      />

      <template v-if="sslOrder && sslOrder.status === 'pending'">
        <el-alert
          type="info"
          :closable="false"
          show-icon
          style="margin: 14px 0 8px"
          :title="$t('请按以下信息完成域名验证（DNS 解析或上传验证文件），生效后点击「立即校验」。DNS 记录通常需要几分钟到一小时生效。')"
        />
        <el-table
          :data="sslChallengeRows"
          size="small"
          :empty-text="$t('暂无验证信息，请稍后刷新')"
        >
          <el-table-column :label="$t('项目')" prop="key" min-width="160" />
          <el-table-column :label="$t('值')" min-width="320">
            <template #default="{ row }">
              <code class="ssl-val">{{ row.value }}</code>
            </template>
          </el-table-column>
          <el-table-column :label="$t('操作')" width="80" align="center">
            <template #default="{ row }">
              <el-link
                type="primary"
                :underline="false"
                @click="copyText(row.value)"
                >{{ $t('复制') }}</el-link
              >
            </template>
          </el-table-column>
        </el-table>
      </template>
    </div>

    <el-dialog
      v-model="sslCertVisible"
      :title="$t('证书内容')"
      width="720px"
      append-to-body
    >
      <template v-if="sslCert">
        <div
          v-for="blk in sslCertBlocks"
          :key="blk.key"
          style="margin-bottom: 12px"
        >
          <div
            style="display: flex; justify-content: space-between; margin-bottom: 4px"
          >
            <b>{{ $t(blk.label) }}</b>
            <el-link
              type="primary"
              :underline="false"
              @click="copyText(blk.value)"
              >{{ $t('复制') }}</el-link
            >
          </div>
          <el-input
            :model-value="blk.value"
            type="textarea"
            :rows="6"
            readonly
            class="ssl-pem"
          />
        </div>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
  import { ref, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    SSL_STATUS,
    type VmOpsApi,
    type SSLOrder,
    type SSLCertificate
  } from '@/api/smart/vm-ops';
  import { useTabActivate } from './shared';

  defineOptions({ name: 'InstanceSslTab' });

  const props = withDefaults(
    defineProps<{
      instanceId: number;
      instanceName?: string;
      caps: Partial<Record<string, boolean>>;
      api: VmOpsApi;
      active?: boolean;
    }>(),
    { active: true }
  );
  defineEmits<{ (e: 'changed'): void }>();

  const { t } = useI18n();

  const sslOrder = ref<SSLOrder | null>(null);
  const sslChallenge = ref<Record<string, any> | null>(null);
  const sslLoading = ref(false);
  const sslVerifying = ref(false);
  const sslDownloading = ref(false);
  const sslCert = ref<SSLCertificate | null>(null);
  const sslCertVisible = ref(false);

  const sslValidateText = (v: string) =>
    ({ dns: t('DNS 解析验证'), file: t('文件验证'), email: t('邮箱验证') })[
      v
    ] ||
    v ||
    '-';

  /** 渠道的验证信息结构不固定，拍平成 key/value 行通用展示 */
  const flattenKV = (
    obj: any,
    prefix = '',
    out: { key: string; value: string }[] = []
  ) => {
    if (obj === null || obj === undefined) return out;
    if (Array.isArray(obj)) {
      obj.forEach((v, i) =>
        flattenKV(v, prefix ? `${prefix}[${i + 1}]` : `#${i + 1}`, out)
      );
      return out;
    }
    if (typeof obj === 'object') {
      for (const k of Object.keys(obj)) {
        flattenKV(obj[k], prefix ? `${prefix}.${k}` : k, out);
      }
      return out;
    }
    const v = String(obj).trim();
    if (v) out.push({ key: prefix, value: v });
    return out;
  };
  const sslChallengeRows = computed(() => flattenKV(sslChallenge.value));
  const sslCertBlocks = computed(() => {
    const c = sslCert.value;
    if (!c) return [];
    const blocks = [
      { key: 'certificate', label: '证书 (PEM)', value: c.certificate },
      { key: 'private_key', label: '私钥 (PEM)', value: c.private_key },
      { key: 'chain', label: '证书链', value: c.chain }
    ].filter((b) => b.value);
    if (!blocks.length) {
      // 字段名对不上时退回原始 JSON，至少不让用户空手而归
      blocks.push({
        key: 'raw',
        label: '原始数据',
        value: JSON.stringify(c.raw, null, 2)
      });
    }
    return blocks;
  });

  const loadSSL = () => {
    sslLoading.value = true;
    props.api
      .getSSLOrder(props.instanceId)
      .then(async (o) => {
        sslOrder.value = o;
        if (o.status === 'pending') {
          sslChallenge.value = await props.api
            .getSSLChallenge(props.instanceId)
            .catch(() => null);
        }
      })
      .catch((e: Error) => {
        sslOrder.value = null;
        KitMessage.error(e.message);
      })
      .finally(() => (sslLoading.value = false));
  };
  const doSSLVerify = () => {
    sslVerifying.value = true;
    props.api
      .verifySSL(props.instanceId)
      .then((o) => {
        sslOrder.value = o;
        if (o.status === 'issued') {
          KitMessage.success(t('验证通过，证书已签发'));
        } else {
          KitMessage.warning(t('验证尚未通过，请确认解析/文件已生效后再试'));
        }
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (sslVerifying.value = false));
  };
  const openSSLCert = () => {
    props.api
      .getSSLCertificate(props.instanceId)
      .then((c) => {
        sslCert.value = c;
        sslCertVisible.value = true;
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };
  const doSSLDownload = () => {
    sslDownloading.value = true;
    props.api
      .downloadSSLZip(props.instanceId)
      .then((blob) => {
        const url = URL.createObjectURL(blob);
        const a = document.createElement('a');
        a.href = url;
        a.download = `${props.instanceName || 'ssl'}-ssl.zip`;
        a.click();
        URL.revokeObjectURL(url);
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (sslDownloading.value = false));
  };
  const copyText = (v: string) => {
    navigator.clipboard
      ?.writeText(v)
      .then(() => KitMessage.success(t('已复制')))
      .catch(() => KitMessage.error(t('复制失败')));
  };

  useTabActivate(
    () => props.active,
    () => {
      if (!sslOrder.value) loadSSL();
    }
  );

  defineExpose({ reload: loadSSL });
</script>

<style lang="scss" scoped>
  .ssl-val {
    word-break: break-all;
    font-family: var(--el-font-family-mono, monospace);
    font-size: 12px;
  }
  .ssl-pem :deep(textarea) {
    font-family: var(--el-font-family-mono, monospace);
    font-size: 12px;
  }
</style>
