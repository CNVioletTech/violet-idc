<script lang="ts" setup>
import type { RealNameView } from '#/api/account';

import { computed, onMounted, reactive, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  getRealName,
  getTenant,
  refreshRealName,
  startRealName,
  submitRealName,
} from '#/api/account';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import { appUrl } from '#/utils/app-url';

/**
 * 实名认证：填姓名和证件号 → 跳到核验页面（刷脸或扫码）→ 回来后查结果。
 * 平台没开通在线核验时走人工审核：填个人或企业资料提交，平台在后台审核。
 */
const loading = ref(true);
const view = ref<null | RealNameView>(null);
const form = reactive({ name: '', no: '', provider: '' });
const busy = ref(false);
const checking = ref(false);

const status = computed(() => view.value?.real_name_status ?? 0);
const fee = computed(() => Number(view.value?.next_fee_amount ?? 0));
const ID_NO = /^\d{17}[\dX]$/i;
const problem = computed(() => {
  if (form.name.trim().length < 2) return '请填写证件上的姓名';
  if (!ID_NO.test(form.no.trim())) return '请填写 18 位身份证号';
  return '';
});

async function load() {
  loading.value = true;
  try {
    view.value = await getRealName();
    form.provider = view.value.providers?.[0]?.name ?? '';
  } catch {
    view.value = null;
  } finally {
    loading.value = false;
  }
}

async function submit() {
  if (problem.value) {
    ElMessage.warning(problem.value);
    return;
  }
  busy.value = true;
  try {
    const back = appUrl('/account/realname');
    const r = await startRealName({
      cert_name: form.name.trim(),
      cert_no: form.no.trim().toUpperCase(),
      provider: form.provider || undefined,
      return_url: back,
    });
    if (r?.certify_url) window.location.href = r.certify_url;
    else await load();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/* ---------- 人工审核 ---------- */
const manual = reactive({
  company: '',
  contact: '',
  idCard: '',
  legalPerson: '',
  license: '',
  name: '',
  phone: '',
  type: 'person' as 'company' | 'person',
});
const PHONE = /^1\d{10}$/;
const manualProblem = computed(() => {
  if (manual.type === 'person') {
    if (manual.name.trim().length < 2) return '请填写证件上的姓名';
    if (!ID_NO.test(manual.idCard.trim())) return '请填写 18 位身份证号';
  } else {
    if (manual.company.trim().length < 2) return '请填写营业执照上的企业名称';
    if (!/^[\dA-Z]{15,18}$/i.test(manual.license.trim()))
      return '请填写统一社会信用代码';
    if (manual.legalPerson.trim().length < 2) return '请填写法定代表人姓名';
    if (manual.contact.trim().length < 2) return '请填写联系人姓名';
  }
  if (!PHONE.test(manual.phone.trim())) return '请填写 11 位手机号';
  return '';
});

async function submitManual() {
  if (manualProblem.value) {
    ElMessage.warning(manualProblem.value);
    return;
  }
  busy.value = true;
  try {
    const phone = manual.phone.trim();
    await submitRealName(
      manual.type === 'person'
        ? {
            idCard: manual.idCard.trim().toUpperCase(),
            name: manual.name.trim(),
            phone,
            type: 'person',
          }
        : {
            company: manual.company.trim(),
            contact: manual.contact.trim(),
            legalPerson: manual.legalPerson.trim(),
            license: manual.license.trim().toUpperCase(),
            phone,
            type: 'company',
          },
    );
    ElMessage.success('已提交，等待审核');
  } catch {
    /* 已认证、审核中等情况请求层会提示，下面刷新成最新状态 */
  } finally {
    busy.value = false;
  }
  await load();
}

/** 核验是在别的页面完成的：回来后主动查一次结果 */
async function check() {
  checking.value = true;
  try {
    await refreshRealName();
  } catch {
    /* 查不到就按现有状态显示 */
  }
  await load();
  checking.value = false;
}

onMounted(async () => {
  await load();
  if (!view.value) return;
  if (view.value.plugin_available) {
    if (status.value === 2 || view.value.latest?.status === 1) check();
    return;
  }
  // 人工审核：把账号资料里已有的联系人带进表单
  try {
    const t = await getTenant();
    manual.contact = t.contact_name ?? '';
    manual.phone = t.contact_phone ?? '';
    manual.company = t.company_name ?? '';
  } catch {
    /* 带不出来就让客户自己填 */
  }
});
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head"><h1>实名认证</h1></header>

    <section v-if="status === 1" class="sc-card rn-done">
      <img :src="iconUrl('icons-feature-6')" alt="" />
      <div>
        <h2>已完成实名认证</h2>
        <p class="sc-muted">
          {{ view?.latest?.cert_name }} {{ view?.latest?.cert_no_mask }}
        </p>
      </div>
    </section>

    <template v-else-if="view">
      <p v-if="status === 2 && !view.plugin_available" class="rn-note">
        资料已提交，正在审核，一般 1 个工作日内完成。结果会通过站内消息通知你。
      </p>
      <p v-else-if="status === 2" class="rn-note">
        认证正在核验中。如果你已经在核验页面完成了操作，
        <button
          class="sc-link"
          :disabled="checking"
          type="button"
          @click="check"
        >
          点这里刷新结果</button
        >。
      </p>
      <p v-else-if="status === 3" class="rn-note rn-fail">
        上次认证没有通过{{
          view.latest?.reason ? `：${view.latest.reason}` : ''
        }}。请核对信息后重新提交。
      </p>

      <section v-if="view.plugin_available" class="sc-card pg-sec">
        <h2>个人实名</h2>
        <form class="pad" @submit.prevent="submit">
          <div class="fm-row">
            <label for="rn-name">姓名</label>
            <input
              id="rn-name"
              v-model="form.name"
              autocomplete="off"
              class="fm-input"
              maxlength="30"
            />
          </div>
          <div class="fm-row">
            <label for="rn-no">身份证号</label>
            <div>
              <input
                id="rn-no"
                v-model="form.no"
                autocomplete="off"
                class="fm-input"
                maxlength="18"
              />
              <p class="fm-hint">
                只用于实名核验，页面上之后只显示打了码的号码。
              </p>
            </div>
          </div>
          <div v-if="(view.providers?.length ?? 0) > 1" class="fm-row">
            <span class="fm-label">核验方式</span>
            <div class="fm-seg">
              <button
                v-for="p in view.providers"
                :key="p.name"
                :class="{ on: form.provider === p.name }"
                type="button"
                @click="form.provider = p.name"
              >
                {{ p.title }}
              </button>
            </div>
          </div>
          <div class="fm-row">
            <span></span>
            <div>
              <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
                {{ fee > 0 ? `去核验（收费 ¥${money(fee)}）` : '去核验' }}
              </button>
              <p class="fm-hint">
                提交后会跳到核验页面，按提示刷脸或扫码，完成后自动回到这里。
                <template v-if="fee > 0"
                  >免费次数已用完，这次核验从余额扣费。</template
                >
              </p>
            </div>
          </div>
        </form>
      </section>

      <section v-else-if="status !== 2" class="sc-card pg-sec">
        <h2>提交实名资料</h2>
        <form class="pad" @submit.prevent="submitManual">
          <div class="fm-row">
            <span class="fm-label">认证类型</span>
            <div class="fm-seg">
              <button
                :class="{ on: manual.type === 'person' }"
                type="button"
                @click="manual.type = 'person'"
              >
                个人
              </button>
              <button
                :class="{ on: manual.type === 'company' }"
                type="button"
                @click="manual.type = 'company'"
              >
                企业
              </button>
            </div>
          </div>
          <template v-if="manual.type === 'person'">
            <div class="fm-row">
              <label for="rm-name">姓名</label>
              <input
                id="rm-name"
                v-model="manual.name"
                autocomplete="off"
                class="fm-input"
                maxlength="30"
              />
            </div>
            <div class="fm-row">
              <label for="rm-id">身份证号</label>
              <input
                id="rm-id"
                v-model="manual.idCard"
                autocomplete="off"
                class="fm-input"
                maxlength="18"
              />
            </div>
          </template>
          <template v-else>
            <div class="fm-row">
              <label for="rm-co">企业名称</label>
              <input
                id="rm-co"
                v-model="manual.company"
                autocomplete="off"
                class="fm-input"
                maxlength="80"
              />
            </div>
            <div class="fm-row">
              <label for="rm-lic">统一社会信用代码</label>
              <input
                id="rm-lic"
                v-model="manual.license"
                autocomplete="off"
                class="fm-input"
                maxlength="18"
              />
            </div>
            <div class="fm-row">
              <label for="rm-legal">法定代表人</label>
              <input
                id="rm-legal"
                v-model="manual.legalPerson"
                autocomplete="off"
                class="fm-input"
                maxlength="30"
              />
            </div>
            <div class="fm-row">
              <label for="rm-contact">联系人</label>
              <input
                id="rm-contact"
                v-model="manual.contact"
                autocomplete="off"
                class="fm-input"
                maxlength="30"
              />
            </div>
          </template>
          <div class="fm-row">
            <label for="rm-phone">手机号</label>
            <input
              id="rm-phone"
              v-model="manual.phone"
              class="fm-input"
              inputmode="tel"
              maxlength="11"
            />
          </div>
          <div class="fm-row">
            <span></span>
            <div>
              <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
                提交审核
              </button>
              <p class="fm-hint">提交后由平台人工审核，资料只用于实名认证。</p>
            </div>
          </div>
        </form>
      </section>
    </template>
  </div>
</template>

<style scoped>
.rn-done {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 20px;
}

.rn-done img {
  width: 64px;
  height: 64px;
  object-fit: contain;
}

.rn-done h2 {
  font-size: 16px;
  font-weight: 600;
  color: #18794e;
}

.rn-note {
  padding: 10px 12px;
  margin-bottom: 12px;
  font-size: 13px;
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 8%);
  border-radius: 6px;
}

.rn-fail {
  color: #c62f2f;
  background: #fdecec;
}
</style>
