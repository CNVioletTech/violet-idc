<script lang="ts" setup>
import type { Filing } from '#/api/account-extra';

import { onDeactivated, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  createFiling,
  FILING_STATUS,
  listFilings,
  submitFiling,
  updateFiling,
} from '#/api/account-extra';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';
import { alt } from '#/views/public/alt';

/**
 * 备案申请：草稿 → 提交 → 审核中 → 已备案 / 已驳回。草稿和被驳回的可以改、可以（重新）提交。
 */
const { limit, load, loading, page, refresh, rows, total } = usePaged<Filing>(
  (p, l) => listFilings(p, l),
);

/** 草稿和被驳回的才能改、能提交 */
const editable = (f: Filing) => f.status === 0 || f.status === 4;

const dialog = ref(false);
const saving = ref(false);
const form = reactive({
  contact_name: '',
  contact_phone: '',
  domain: '',
  id: 0,
  org_name: '',
  org_type: 1,
});
const errors = reactive({ domain: '', org_name: '' });

function openEdit(row?: Filing) {
  Object.assign(form, {
    contact_name: row?.contact_name || '',
    contact_phone: row?.contact_phone || '',
    domain: row?.domain ?? '',
    id: row?.id ?? 0,
    org_name: row?.org_name ?? '',
    org_type: row?.org_type ?? 1,
  });
  errors.domain = '';
  errors.org_name = '';
  dialog.value = true;
}

async function save() {
  errors.domain = form.domain.trim() ? '' : '请输入域名';
  errors.org_name = form.org_name.trim() ? '' : '请输入主体名称';
  if (errors.domain || errors.org_name || saving.value) return;
  saving.value = true;
  const body = {
    contact_name: form.contact_name.trim(),
    contact_phone: form.contact_phone.trim(),
    domain: form.domain.trim(),
    org_name: form.org_name.trim(),
    org_type: form.org_type,
  };
  try {
    await (form.id ? updateFiling(form.id, body) : createFiling(body));
    ElMessage.success(t('已保存'));
    dialog.value = false;
    load();
  } catch {
    /* 已提示 */
  } finally {
    saving.value = false;
  }
}

async function submit(row: Filing) {
  try {
    await ElMessageBox.confirm(
      t('提交后进入平台审核流程，确认提交？'),
      t('提交备案申请'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('提交'),
        type: 'info',
      },
    );
  } catch {
    return;
  }
  try {
    await submitFiling(row.id);
    ElMessage.success(t('已提交审核'));
    load();
  } catch {
    /* 已提示 */
  }
}

onMounted(load);
// 页签缓存：切回来时悄悄重取列表（审核结果会变）；开着的弹窗里填了一半的内容不动——
// 弹窗是模态的，开着的时候点不到页签栏；按浏览器后退离开时才收起来
useTabPage(refresh);
onDeactivated(() => {
  dialog.value = false;
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('备案申请') }}</h1>
      <span class="sp"></span>
      <button class="sc-btn sc-btn--pri" type="button" @click="openEdit()">
        {{ t('新建备案申请') }}
      </button>
    </header>

    <section v-loading="loading" class="sc-card pg-card">
      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 860px">
          <thead>
            <tr>
              <th>{{ alt('icp', '域名') }}</th>
              <th>{{ t('主体') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('备案号') }}</th>
              <th>{{ t('审核备注') }}</th>
              <th>{{ t('创建时间') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="f in rows" :key="f.id">
              <td class="c-main">{{ f.domain }}</td>
              <td :data-label="t('主体')">
                <span>
                  {{
                    t('{name}（{type}）', {
                      name: f.org_name,
                      type: f.org_type === 2 ? t('企业') : t('个人'),
                    })
                  }}
                </span>
              </td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="`sc-hint--${FILING_STATUS[f.status]?.kind ?? 'plain'}`"
                >
                  {{
                    FILING_STATUS[f.status]
                      ? t(FILING_STATUS[f.status]!.text)
                      : f.status
                  }}
                </span>
              </td>
              <td :data-label="t('备案号')">
                <span>{{ f.filing_no || '-' }}</span>
              </td>
              <td :data-label="t('审核备注')">
                <span>{{ f.remark || '-' }}</span>
              </td>
              <td :data-label="t('创建时间')">
                <span>{{ fmtDate(f.created_at, true) || '-' }}</span>
              </td>
              <td class="c-ops">
                <div v-if="editable(f)" class="pg-acts">
                  <button class="sc-link" type="button" @click="openEdit(f)">
                    {{ t('编辑') }}
                  </button>
                  <button class="sc-link" type="button" @click="submit(f)">
                    {{ t('提交') }}
                  </button>
                </div>
                <!-- 不能改的：这一格写备案号，没有就写审核备注（旧页面就是这样） -->
                <span v-else class="sc-muted">
                  {{ f.filing_no || f.remark || '-' }}
                </span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else-if="!loading" class="pg-empty">
        <img alt="" :src="iconUrl('icons-promo-6')" />
        <p>{{ t('还没有备案申请') }}</p>
        <p class="sc-small">
          {{ t('新建后先存成草稿，确认无误再提交给平台审核。') }}
        </p>
      </div>

      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="form.id ? t('编辑备案申请') : t('新建备案申请')"
      width="520px"
    >
      <form class="ic-form" @submit.prevent="save">
        <div class="fm-row">
          <label for="ic-domain">{{ t('备案域名') }}</label>
          <div>
            <input
              id="ic-domain"
              v-model="form.domain"
              class="fm-input"
              placeholder="example.com"
            />
            <p v-if="errors.domain" class="fm-err">{{ t(errors.domain) }}</p>
          </div>
        </div>
        <div class="fm-row">
          <span class="fm-label">{{ t('主体类型') }}</span>
          <div class="fm-seg">
            <button
              :class="{ on: form.org_type === 1 }"
              type="button"
              @click="form.org_type = 1"
            >
              {{ t('个人') }}
            </button>
            <button
              :class="{ on: form.org_type === 2 }"
              type="button"
              @click="form.org_type = 2"
            >
              {{ t('企业') }}
            </button>
          </div>
        </div>
        <div class="fm-row">
          <label for="ic-org">{{ t('主体名称') }}</label>
          <div>
            <input
              id="ic-org"
              v-model="form.org_name"
              class="fm-input"
              :placeholder="
                form.org_type === 2
                  ? t('营业执照上的公司名称')
                  : t('身份证姓名')
              "
            />
            <p v-if="errors.org_name" class="fm-err">
              {{ t(errors.org_name) }}
            </p>
          </div>
        </div>
        <div class="fm-row">
          <label for="ic-contact">{{ t('联系人') }}</label>
          <input id="ic-contact" v-model="form.contact_name" class="fm-input" />
        </div>
        <div class="fm-row">
          <label for="ic-phone">{{ t('联系电话') }}</label>
          <input id="ic-phone" v-model="form.contact_phone" class="fm-input" />
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="saving" type="submit">
            {{ t('保存') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
.ic-form .fm-row {
  grid-template-columns: 96px minmax(0, 1fr);
}

.ic-form .fm-row:last-of-type {
  margin-bottom: 0;
}

:global(html[lang^='en'] .ic-form .fm-row) {
  grid-template-columns: 1fr;
  gap: 4px;
}

@media (width <= 640px) {
  .ic-form .fm-row {
    grid-template-columns: 1fr;
    gap: 4px;
  }
}
</style>
