<script lang="ts" setup>
import type { Bill, InvoiceRequest, InvoiceTitle } from '#/api/billing';

import { computed, onDeactivated, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  cancelInvoiceRequest,
  createInvoiceRequest,
  deleteInvoiceTitle,
  INVOICE_REQ_STATUS,
  INVOICE_TYPE,
  listBills,
  listInvoiceRequests,
  listInvoiceTitles,
  saveInvoiceTitle,
} from '#/api/billing';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/**
 * 发票管理：按已支付的账单申请开票，管理发票抬头。
 * 账单只有按量、后付费的服务才出（还有管理员手工出的）；包年包月是付订单，不出账单，现在开不了票，页面上照实写。
 * 两个页签：开票记录、发票抬头。
 */
const tab = ref<'requests' | 'titles'>('requests');

/** 开票文件地址：只有 http(s) 开头的才当下载链接，别的按纯文本显示（不让别的协议的地址变成可点的链接） */
const fileLink = (url?: string) => {
  const v = (url ?? '').trim();
  return /^https?:\/\//i.test(v) ? v : '';
};

const { limit, load, loading, page, refresh, rows, total } =
  usePaged<InvoiceRequest>((p, l) => listInvoiceRequests(p, l));

const titles = ref<InvoiceTitle[]>([]);
const titlesLoading = ref(false);
/** quiet：页签切回来时悄悄重新取，不转圈，取不到就留着原来的 */
async function loadTitles(quiet = false) {
  if (!quiet) titlesLoading.value = true;
  try {
    titles.value = await listInvoiceTitles();
  } catch {
    if (!quiet) titles.value = [];
  } finally {
    titlesLoading.value = false;
  }
}

/* ---------- 申请开票 ---------- */
const applyOpen = ref(false);
const applyBusy = ref(false);
const paidBills = ref<Bill[]>([]);
const apply = reactive({ billId: 0, remark: '', titleId: 0, type: 1 });

async function openApply() {
  if (titles.value.length === 0) await loadTitles();
  if (titles.value.length === 0) {
    ElMessage.warning(t('先添加一个发票抬头'));
    tab.value = 'titles';
    openTitle();
    return;
  }
  try {
    const page = await listBills(1, 100, 1);
    paidBills.value = page.list;
  } catch {
    paidBills.value = [];
  }
  if (paidBills.value.length === 0) {
    ElMessage.info(
      t(
        '目前只支持按量、后付费的账单开票，你还没有已支付的账单。包年包月的订单要开票，请联系客服。',
      ),
    );
    return;
  }
  Object.assign(apply, {
    billId: paidBills.value[0]!.id,
    remark: '',
    titleId: (titles.value.find((x) => x.is_default) ?? titles.value[0]!).id,
    type: 1,
  });
  applyOpen.value = true;
}

const applyTitle = computed(() =>
  titles.value.find((x) => x.id === apply.titleId),
);

async function submitApply() {
  // 专票必须是企业抬头且带税号
  if (
    apply.type === 3 &&
    (applyTitle.value?.title_type !== 2 || !applyTitle.value?.tax_no)
  ) {
    ElMessage.warning(t('增值税专票需要企业抬头，并且填了税号'));
    return;
  }
  applyBusy.value = true;
  try {
    await createInvoiceRequest({
      fapiao_type: apply.type,
      invoice_id: apply.billId,
      remark: apply.remark.trim() || undefined,
      title_id: apply.titleId,
    });
    applyOpen.value = false;
    ElMessage.success(t('开票申请已提交'));
    tab.value = 'requests';
    load();
  } catch {
    /* 已提示 */
  } finally {
    applyBusy.value = false;
  }
}

async function cancel(r: InvoiceRequest) {
  try {
    await ElMessageBox.confirm(
      t('撤销开票申请 {no}？', { no: r.request_no }),
      t('撤销申请'),
      {
        cancelButtonText: t('不撤销'),
        confirmButtonText: t('撤销'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await cancelInvoiceRequest(r.id);
    ElMessage.success(t('申请已撤销'));
    load();
  } catch {
    /* 已提示 */
  }
}

/* ---------- 抬头 ---------- */
const titleOpen = ref(false);
const titleBusy = ref(false);
const blank = () => ({
  address: '',
  bank_account: '',
  bank_name: '',
  email: '',
  id: 0,
  is_default: false,
  phone: '',
  tax_no: '',
  title: '',
  title_type: 2,
});
const title = reactive<InvoiceTitle>(blank());

function openTitle(one?: InvoiceTitle) {
  Object.assign(title, one ? { ...one } : blank());
  titleOpen.value = true;
}

const titleProblem = computed(() => {
  if (!title.title.trim()) return t('请填写抬头名称');
  if (
    title.title_type === 2 &&
    !/^[\dA-Z]{15,20}$/.test(title.tax_no.trim().toUpperCase())
  )
    return t('企业抬头要填 15 到 20 位的纳税人识别号');
  if (
    title.email.trim() &&
    !/^[\w.%+-]+@[\w.-]+\.[a-z]{2,}$/i.test(title.email.trim())
  )
    return t('邮箱格式不对');
  return '';
});

async function submitTitle() {
  if (titleProblem.value) {
    ElMessage.warning(titleProblem.value);
    return;
  }
  titleBusy.value = true;
  try {
    const payload: Partial<InvoiceTitle> = {
      ...title,
      tax_no: title.tax_no.trim().toUpperCase(),
      title: title.title.trim(),
    };
    if (!title.id) delete payload.id;
    await saveInvoiceTitle(payload);
    titleOpen.value = false;
    ElMessage.success(t('抬头已保存'));
    loadTitles();
  } catch {
    /* 已提示 */
  } finally {
    titleBusy.value = false;
  }
}

async function removeTitle(one: InvoiceTitle) {
  try {
    await ElMessageBox.confirm(
      t('删除抬头「{title}」？', { title: one.title }),
      t('删除抬头'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await deleteInvoiceTitle(one.id);
    loadTitles();
  } catch {
    /* 已提示 */
  }
}

onMounted(() => {
  load();
  loadTitles();
});

// 页签缓存：切回来时悄悄重新取开票记录和抬头（停在哪个页签、翻到第几页不动）
useTabPage(() => {
  refresh();
  loadTitles(true);
});
// 弹窗是挂在 body 上的：页面被缓存到后台时收起来，不留在别的页签上面
onDeactivated(() => {
  applyOpen.value = false;
  titleOpen.value = false;
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('发票管理') }}</h1>
      <span class="sp"></span>
      <button class="sc-btn sc-btn--pri" type="button" @click="openApply">
        {{ t('申请开票') }}
      </button>
    </header>

    <section class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          :aria-selected="tab === 'requests'"
          :class="{ on: tab === 'requests' }"
          role="tab"
          type="button"
          @click="tab = 'requests'"
        >
          {{ t('开票记录') }}
        </button>
        <button
          :aria-selected="tab === 'titles'"
          :class="{ on: tab === 'titles' }"
          role="tab"
          type="button"
          @click="tab = 'titles'"
        >
          {{ t('发票抬头') }} {{ titles.length }}
        </button>
      </div>

      <div v-show="tab === 'requests'" v-loading="loading">
        <div v-if="rows.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 820px">
            <thead>
              <tr>
                <th>{{ t('申请号') }}</th>
                <th>{{ t('账单') }}</th>
                <th>{{ t('类型') }}</th>
                <th>{{ t('抬头') }}</th>
                <th class="is-right">{{ t('金额') }}</th>
                <th>{{ t('状态') }}</th>
                <th class="is-right">{{ t('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="r in rows" :key="r.id">
                <td class="c-main">
                  <span class="sc-mono">{{ r.request_no }}</span>
                  <div class="sc-muted sc-small">
                    {{ fmtDate(r.created_at, true) }}
                  </div>
                </td>
                <td class="sc-mono" :data-label="t('账单')">
                  <span>{{ r.invoice_no }}</span>
                </td>
                <td :data-label="t('类型')">
                  <span>{{ t(INVOICE_TYPE[r.fapiao_type] ?? '发票') }}</span>
                </td>
                <td :data-label="t('抬头')">
                  <span>{{ r.title_snapshot }}</span>
                </td>
                <td class="is-right pg-money" :data-label="t('金额')">
                  <span>¥{{ money(r.amount) }}</span>
                </td>
                <td class="iv-state" :data-label="t('状态')">
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${INVOICE_REQ_STATUS[r.status]?.kind ?? 'plain'}`"
                  >
                    {{ t(INVOICE_REQ_STATUS[r.status]?.text ?? '未知') }}
                  </span>
                  <div
                    v-if="r.status === 3 && r.reject_reason"
                    class="sc-small sc-muted"
                  >
                    {{ r.reject_reason }}
                  </div>
                </td>
                <td v-if="r.status === 1 || r.status === 2" class="c-ops">
                  <div class="pg-acts">
                    <a
                      v-if="r.status === 2 && fileLink(r.file_url)"
                      class="sc-link"
                      :href="fileLink(r.file_url)"
                      rel="noopener"
                      target="_blank"
                    >
                      {{ t('下载') }}
                    </a>
                    <span
                      v-else-if="r.status === 2 && r.file_url"
                      class="sc-small sc-muted pg-file"
                    >
                      {{ r.file_url }}
                    </span>
                    <button
                      v-if="r.status === 1"
                      class="sc-link"
                      type="button"
                      @click="cancel(r)"
                    >
                      {{ t('撤销') }}
                    </button>
                  </div>
                </td>
                <td v-else class="iv-noop"></td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!loading" class="pg-empty">
          <img :src="iconUrl('icons-promo-5')" alt="" />
          <p>{{ t('还没有开票记录') }}</p>
          <p class="sc-small">
            {{
              t(
                '目前只支持按量、后付费的账单开票：账单支付之后，可以按账单申请开票。包年包月的订单要开票，请联系客服。',
              )
            }}
          </p>
        </div>
        <Pager v-model:page="page" :limit="limit" :total="total" />
      </div>

      <div v-show="tab === 'titles'" v-loading="titlesLoading">
        <div v-if="titles.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 720px">
            <thead>
              <tr>
                <th>{{ t('抬头') }}</th>
                <th>{{ t('类型') }}</th>
                <th>{{ t('税号') }}</th>
                <th>{{ t('收票邮箱') }}</th>
                <th class="is-right">{{ t('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="x in titles" :key="x.id">
                <td class="c-main">
                  {{ x.title }}
                  <span v-if="x.is_default" class="sc-hint sc-hint--auto">{{
                    t('默认')
                  }}</span>
                </td>
                <td :data-label="t('类型')">
                  <span>{{ x.title_type === 2 ? t('企业') : t('个人') }}</span>
                </td>
                <td class="sc-mono" :data-label="t('税号')">
                  <span>{{ x.tax_no }}</span>
                </td>
                <td :data-label="t('收票邮箱')">
                  <span>{{ x.email }}</span>
                </td>
                <td class="c-ops">
                  <div class="pg-acts">
                    <button class="sc-link" type="button" @click="openTitle(x)">
                      {{ t('编辑') }}
                    </button>
                    <button
                      class="sc-link"
                      type="button"
                      @click="removeTitle(x)"
                    >
                      {{ t('删除') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!titlesLoading" class="pg-empty">
          <p>{{ t('还没有发票抬头') }}</p>
        </div>
        <div class="iv-add">
          <button class="sc-btn" type="button" @click="openTitle()">
            {{ t('添加抬头') }}
          </button>
        </div>
      </div>
    </section>

    <ElDialog
      v-model="applyOpen"
      append-to-body
      :title="t('申请开票')"
      width="520px"
    >
      <form @submit.prevent="submitApply">
        <div class="fm-row iv-form">
          <label for="iv-bill">{{ t('开票账单') }}</label>
          <select id="iv-bill" v-model="apply.billId" class="fm-input">
            <option v-for="b in paidBills" :key="b.id" :value="b.id">
              {{ b.invoice_no }}，¥{{ money(b.paid_amount || b.total_amount) }}
            </option>
          </select>
        </div>
        <div class="fm-row iv-form">
          <label for="iv-title">{{ t('发票抬头') }}</label>
          <select id="iv-title" v-model="apply.titleId" class="fm-input">
            <option v-for="x in titles" :key="x.id" :value="x.id">
              {{ x.title }}
            </option>
          </select>
        </div>
        <div class="fm-row iv-form">
          <span class="fm-label">{{ t('发票类型') }}</span>
          <div class="fm-seg">
            <button
              v-for="k in [1, 2, 3]"
              :key="k"
              :class="{ on: apply.type === k }"
              type="button"
              @click="apply.type = k"
            >
              {{ t(INVOICE_TYPE[k] ?? '') }}
            </button>
          </div>
        </div>
        <div class="fm-row iv-form">
          <label for="iv-remark">{{ t('备注') }}</label>
          <input
            id="iv-remark"
            v-model="apply.remark"
            class="fm-input"
            maxlength="100"
            :placeholder="t('选填')"
          />
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="applyOpen = false">
            {{ t('取消') }}
          </button>
          <button
            class="sc-btn sc-btn--pri"
            :disabled="applyBusy"
            type="submit"
          >
            {{ t('提交申请') }}
          </button>
        </div>
      </form>
    </ElDialog>

    <ElDialog
      v-model="titleOpen"
      append-to-body
      :title="title.id ? t('编辑抬头') : t('添加抬头')"
      width="520px"
    >
      <form @submit.prevent="submitTitle">
        <div class="fm-row iv-form">
          <span class="fm-label">{{ t('类型') }}</span>
          <div class="fm-seg">
            <button
              :class="{ on: title.title_type === 2 }"
              type="button"
              @click="title.title_type = 2"
            >
              {{ t('企业') }}
            </button>
            <button
              :class="{ on: title.title_type === 1 }"
              type="button"
              @click="title.title_type = 1"
            >
              {{ t('个人') }}
            </button>
          </div>
        </div>
        <div class="fm-row iv-form">
          <label for="it-title">{{ t('抬头名称') }}</label>
          <input
            id="it-title"
            v-model="title.title"
            class="fm-input"
            maxlength="80"
          />
        </div>
        <template v-if="title.title_type === 2">
          <div class="fm-row iv-form">
            <label for="it-tax">{{ t('税号') }}</label>
            <input
              id="it-tax"
              v-model="title.tax_no"
              class="fm-input"
              maxlength="20"
            />
          </div>
          <div class="fm-row iv-form">
            <label for="it-bank">{{ t('开户行') }}</label>
            <input
              id="it-bank"
              v-model="title.bank_name"
              class="fm-input"
              :placeholder="t('专票需要')"
            />
          </div>
          <div class="fm-row iv-form">
            <label for="it-acct">{{ t('银行账号') }}</label>
            <input
              id="it-acct"
              v-model="title.bank_account"
              class="fm-input"
              :placeholder="t('专票需要')"
            />
          </div>
          <div class="fm-row iv-form">
            <label for="it-addr">{{ t('注册地址') }}</label>
            <input
              id="it-addr"
              v-model="title.address"
              class="fm-input"
              :placeholder="t('专票需要')"
            />
          </div>
          <div class="fm-row iv-form">
            <label for="it-phone">{{ t('注册电话') }}</label>
            <input
              id="it-phone"
              v-model="title.phone"
              class="fm-input"
              :placeholder="t('专票需要')"
            />
          </div>
        </template>
        <div class="fm-row iv-form">
          <label for="it-email">{{ t('收票邮箱') }}</label>
          <input
            id="it-email"
            v-model="title.email"
            class="fm-input"
            inputmode="email"
            :placeholder="t('电子发票发到这里')"
          />
        </div>
        <div class="fm-row iv-form">
          <span class="fm-label">{{ t('默认抬头') }}</span>
          <button
            :aria-checked="title.is_default"
            :aria-label="t('设为默认抬头')"
            class="sc-switch"
            :class="{ on: title.is_default }"
            role="switch"
            style="margin-top: 6px"
            type="button"
            @click="title.is_default = !title.is_default"
          ></button>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="titleOpen = false">
            {{ t('取消') }}
          </button>
          <button
            class="sc-btn sc-btn--pri"
            :disabled="titleBusy"
            type="submit"
          >
            {{ t('保存') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
.pg-file {
  word-break: break-all;
}

.iv-form {
  grid-template-columns: 84px 1fr;
}

/* 英文标签比中文长（Registered address） */
:global(html[lang^='en'] .iv-form) {
  grid-template-columns: 136px 1fr;
}

.iv-add {
  padding: 12px 16px;
  border-top: 1px solid var(--sc-split);
}

@media (width <= 640px) {
  .iv-form,
  :global(html[lang^='en'] .iv-form) {
    grid-template-columns: 1fr;
  }

  .pg .sc-cards td.iv-noop {
    display: none;
  }

  .sc-cards td.iv-state > .sc-hint {
    justify-self: start;
  }
}
</style>
