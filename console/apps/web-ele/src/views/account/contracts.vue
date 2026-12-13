<script lang="ts" setup>
import type { Contract } from '#/api/account-extra';

import { onDeactivated, onMounted, ref } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import {
  CONTRACT_STATUS,
  getContract,
  listContracts,
  signContract,
} from '#/api/account-extra';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';
import { alt } from '#/views/public/alt';

/**
 * 我的合同：订单付款成功后自动生成，在这里看全文、在线点一下签署（后端记下签署时间、IP 和浏览器）。
 */
const { limit, load, loading, page, refresh, rows, total } = usePaged<Contract>(
  (p, l) => listContracts(p, l),
);

const dialog = ref(false);
const current = ref<Contract | null>(null);
const signing = ref(false);

async function open(row: Contract) {
  try {
    current.value = await getContract(row.id);
    dialog.value = true;
  } catch {
    /* 已提示 */
  }
}

async function sign() {
  if (!current.value || signing.value) return;
  signing.value = true;
  try {
    await signContract(current.value.id);
    ElMessage.success(t('合同已签署'));
    dialog.value = false;
    load();
  } catch {
    /* 已提示 */
  } finally {
    signing.value = false;
  }
}

onMounted(load);
// 页签缓存：切回来时悄悄重取当前页（可能新生成了合同）。这一页不看地址，不会跟着别的页签乱取数
useTabPage(refresh);
// 弹窗挂在 body 上：页面被缓存到后台时收起来
onDeactivated(() => {
  dialog.value = false;
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('我的合同') }}</h1>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('合同编号') }}</th>
              <th>{{ alt('doc', '标题') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('生成时间') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in rows" :key="c.id">
              <td class="sc-mono c-main">{{ c.contract_no }}</td>
              <td :data-label="alt('doc', '标题')">
                <span>{{ c.title }}</span>
              </td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="`sc-hint--${CONTRACT_STATUS[c.status]?.kind ?? 'plain'}`"
                >
                  {{
                    CONTRACT_STATUS[c.status]
                      ? t(CONTRACT_STATUS[c.status]!.text)
                      : c.status
                  }}
                </span>
              </td>
              <td :data-label="t('生成时间')">
                <span>{{ fmtDate(c.created_at, true) || '-' }}</span>
              </td>
              <td class="c-ops">
                <div class="pg-acts">
                  <button class="sc-link" type="button" @click="open(c)">
                    {{ c.status === 0 ? t('查看并签署') : t('查看') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img alt="" :src="iconUrl('icons-promo-6')" />
        <p>{{ t('还没有合同') }}</p>
        <p class="sc-small">{{ t('订单付款成功后会自动生成合同。') }}</p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="current?.title"
      width="680px"
    >
      <div class="ct-body">{{ current?.content }}</div>
      <p v-if="current?.status === 1" class="ct-signed">
        {{
          t('已于 {time} 签署（IP {ip}）', {
            ip: current?.sign_ip ?? '',
            time: fmtDate(current?.signed_at, true) || '-',
          })
        }}
      </p>
      <template #footer>
        <button class="sc-btn" type="button" @click="dialog = false">
          {{ t('关闭') }}
        </button>
        <button
          v-if="current?.status === 0"
          class="sc-btn sc-btn--pri ct-sign"
          :disabled="signing"
          type="button"
          @click="sign"
        >
          {{ t('同意并签署') }}
        </button>
      </template>
    </ElDialog>
  </div>
</template>

<style scoped>
.ct-body {
  max-height: 55vh;
  padding: 16px 20px;
  overflow-y: auto;
  line-height: 1.8;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.ct-signed {
  margin-top: 10px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ct-sign {
  margin-left: 8px;
}
</style>
