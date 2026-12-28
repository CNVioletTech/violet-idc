<script lang="ts" setup>
import type { RealNameView } from '#/api/account';
import type { AuthOptions, CaptchaPayload } from '#/api/auth';
import type { ScanResult } from '#/console/pay-action';

import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue';

import { ElMessage } from 'element-plus';

import {
  getRealName,
  getTenant,
  refreshRealName,
  sendTenantContactCode,
  startRealName,
  submitRealName,
} from '#/api/account';
import { getAuthOptions } from '#/api/auth';
import { money } from '#/api/shop';
import {
  errorCodeOf,
  sameContactPhone,
  unverifiedOf,
  VERIFY_CODE_CHANNEL_UNAVAILABLE,
  VERIFY_CODE_INVALID,
} from '#/console/contact-verify';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { appUrl } from '#/utils/app-url';
import { isMobileDevice, isWechatBrowser } from '#/utils/device';
import CaptchaBox from '#/views/_core/authentication/parts/captcha-box.vue';
import { useCountdown } from '#/views/_core/authentication/parts/use-countdown';
import ScanBox from '#/views/billing/parts/scan-box.vue';

/**
 * 实名认证：填姓名和证件号 → 去核验（刷脸）→ 查结果。
 * 平台没开通在线核验时走人工审核：填个人或企业资料提交，平台在后台审核。
 *
 * 核验地址（支付宝身份认证）只能在支付宝应用里打开，所以分设备
 * （和后端约好的）：
 *  - 手机：整页跳过去，支付宝会拉起应用，刷完脸跳回这一页再查结果；
 *  - 电脑：跳过去打不开（电脑上没有支付宝应用）。不跳，把地址画成二维码让手机支付宝扫，
 *    每 5 秒向核验方查一次结果（只是查询，不收费），有结果了页面跟着变；
 *  - 手机微信里：微信会拦下支付宝的页面。发起一次核验算一次（免费次数、收费都按发起算），
 *    所以先不发起，提示换到浏览器里打开。
 * 上面这些只对支付宝这个核验渠道（现在唯一的一家）；以后接了别的渠道，在约定出来之前照旧整页跳过去。
 */
const loading = ref(true);
const view = ref<null | RealNameView>(null);
const form = reactive({ name: '', no: '', provider: '' });
const busy = ref(false);
const checking = ref(false);
/** 是不是手机：手机上跳到核验页面，电脑上出二维码 */
const mobile = isMobileDevice();
/** 选的核验渠道是不是支付宝（没有渠道列表的老后端只有支付宝这一家） */
const viaAlipay = computed(
  () => form.provider === '' || /alipay/i.test(form.provider),
);
/** 电脑上用支付宝核验：出二维码，不跳 */
const byScan = computed(() => !mobile && viaAlipay.value);
/** 手机微信里用支付宝核验：核验页面会被微信拦下，打不开 */
const blockedInWechat = computed(
  () => mobile && isWechatBrowser() && viaAlipay.value,
);
const WECHAT_TIP =
  '微信里打不开支付宝的核验页面。请点右上角「···」选择「在浏览器打开」，再来核验。';
/** 电脑上正在扫码核验：二维码里的核验地址；空 = 还在填表单 */
const scan = ref<null | { content: string }>(null);

const status = computed(() => view.value?.real_name_status ?? 0);
const fee = computed(() => Number(view.value?.next_fee_amount ?? 0));
const ID_NO = /^\d{17}[\dX]$/i;
const problem = computed(() => {
  if (form.name.trim().length < 2) return t('请填写证件上的姓名');
  if (!ID_NO.test(form.no.trim())) return t('请填写 18 位身份证号');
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
  if (blockedInWechat.value) {
    ElMessage.warning(t(WECHAT_TIP));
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
    if (!r?.certify_url) await load();
    // 电脑：不跳，出二维码让手机支付宝扫
    else if (byScan.value) scan.value = { content: r.certify_url };
    // 手机（以及别的核验渠道）：跳到核验页面，手机上支付宝会拉起应用
    else window.location.href = r.certify_url;
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/**
 * 电脑上扫码核验时查一次结果：通过了、没通过，还是还没做完。
 * 先向核验方查（回来的是这张核验单）；查不了——没有进行中的核验单（手机上刷完脸跳回手机浏览器，
 * 那边已经把结果查出来了）或者核验方暂时不通——就看账号现在的实名状态。
 */
async function checkCertify(): Promise<ScanResult> {
  try {
    const v = await refreshRealName();
    if (v?.status === 2) return 'done';
    return v?.status === 3 ? 'closed' : 'pending';
  } catch {
    const now = await getRealName();
    if (now.real_name_status === 1) return 'done';
    return now.real_name_status === 3 ? 'closed' : 'pending';
  }
}

/** 核验有结果了（通过或没通过）：收起二维码，按最新状态显示 */
async function certified() {
  scan.value = null;
  await load();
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
/** 资料里已验证的联系手机号：新填的号和它不一样时旁边给可选「获取验证码」（丙路约定 1.4） */
const verifiedPhone = ref('');
const authOptions = ref<AuthOptions | null>(null);
const phoneCode = ref('');
const showPhoneCode = ref(false);
const phoneCodeErr = ref('');
const phoneNoCode = ref(false);
const phoneCaptcha = ref<CaptchaPayload | null>(null);
const phoneCaptchaRef = ref<InstanceType<typeof CaptchaBox>>();
const phoneCodeEl = ref<HTMLInputElement>();
const cdPhone = useCountdown();

const needCaptcha = computed(() =>
  Boolean(authOptions.value?.captcha.send_code),
);
const canOptionalVerifyPhone = computed(() => {
  const p = manual.phone.trim();
  if (!PHONE.test(p) || phoneNoCode.value) return false;
  return !verifiedPhone.value || !sameContactPhone(p, verifiedPhone.value);
});

watch(
  () => manual.phone,
  () => {
    phoneCode.value = '';
    phoneCodeErr.value = '';
    phoneNoCode.value = false;
    if (!PHONE.test(manual.phone.trim())) showPhoneCode.value = false;
  },
);

async function sendManualPhoneCode() {
  const target = manual.phone.trim();
  if (!PHONE.test(target)) {
    ElMessage.warning(t('请填写 11 位手机号'));
    return;
  }
  if (needCaptcha.value && !phoneCaptcha.value) {
    showPhoneCode.value = true;
    ElMessage.warning(t('请先完成人机验证'));
    return;
  }
  phoneCodeErr.value = '';
  let need = true;
  let unavailable = false;
  let unavailableMsg = '';
  const ok = await cdPhone.run(async () => {
    try {
      const r = await sendTenantContactCode({
        captcha: phoneCaptcha.value,
        channel: 'sms',
        target,
      });
      need = r.need_code;
      if (!need) return 0;
      return authOptions.value?.code.interval ?? 60;
    } catch (error: any) {
      if (errorCodeOf(error) === VERIFY_CODE_CHANNEL_UNAVAILABLE) {
        unavailable = true;
        unavailableMsg = error?.message || '';
        return 0;
      }
      throw error;
    }
  });
  if (needCaptcha.value) phoneCaptchaRef.value?.refresh();
  if (unavailable) {
    // 渠道未启用、未发短信，清掉 useCountdown 兜底倒计时
    cdPhone.stop();
    ElMessage.info(
      unavailableMsg
        ? t('{msg}，可以直接提交审核，但短信通知不会发到这个号', {
            msg: unavailableMsg,
          })
        : t('短信验证暂未启用，可以直接提交审核，但短信通知不会发到这个号'),
    );
    return;
  }
  if (!ok) return;
  if (!need) {
    // 无需验证、未发短信，清掉倒计时，免得改填另一个手机号时被锁 60 秒
    cdPhone.stop();
    phoneNoCode.value = true;
    showPhoneCode.value = false;
    ElMessage.info(t('这个手机号无需验证，可以直接提交'));
    return;
  }
  showPhoneCode.value = true;
  ElMessage.success(t('验证码已发送'));
  await nextTick();
  phoneCodeEl.value?.focus();
}

const manualProblem = computed(() => {
  if (manual.type === 'person') {
    if (manual.name.trim().length < 2) return t('请填写证件上的姓名');
    if (!ID_NO.test(manual.idCard.trim())) return t('请填写 18 位身份证号');
  } else {
    if (manual.company.trim().length < 2)
      return t('请填写营业执照上的企业名称');
    if (!/^[\dA-Z]{15,18}$/i.test(manual.license.trim()))
      return t('请填写统一社会信用代码');
    if (manual.legalPerson.trim().length < 2) return t('请填写法定代表人姓名');
    if (manual.contact.trim().length < 2) return t('请填写联系人姓名');
  }
  if (!PHONE.test(manual.phone.trim())) return t('请填写 11 位手机号');
  return '';
});

async function submitManual() {
  if (manualProblem.value) {
    ElMessage.warning(manualProblem.value);
    return;
  }
  phoneCodeErr.value = '';
  busy.value = true;
  try {
    const phone = manual.phone.trim();
    const code = phoneCode.value.trim();
    await submitRealName(
      manual.type === 'person'
        ? {
            ...(code ? { contact_phone_code: code } : {}),
            idCard: manual.idCard.trim().toUpperCase(),
            name: manual.name.trim(),
            phone,
            type: 'person',
          }
        : {
            company: manual.company.trim(),
            contact: manual.contact.trim(),
            ...(code ? { contact_phone_code: code } : {}),
            legalPerson: manual.legalPerson.trim(),
            license: manual.license.trim().toUpperCase(),
            phone,
            type: 'company',
          },
    );
    phoneCode.value = '';
    showPhoneCode.value = false;
    ElMessage.success(t('已提交，等待审核'));
  } catch (error: any) {
    if (errorCodeOf(error) === VERIFY_CODE_INVALID) {
      phoneCodeErr.value = error?.message || t('验证码错误或已过期');
      showPhoneCode.value = true;
      await nextTick();
      phoneCodeEl.value?.focus();
      return;
    }
    /* 已实名、审核中等情况请求层会提示，下面刷新成最新状态 */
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
    const [d, opt] = await Promise.all([
      getTenant(),
      getAuthOptions().catch(() => null),
    ]);
    authOptions.value = opt;
    manual.contact = d.contact_name ?? '';
    manual.phone = d.contact_phone ?? '';
    manual.company = d.company_name ?? '';
    verifiedPhone.value = unverifiedOf(d).phone ? '' : (d.contact_phone ?? '');
  } catch {
    /* 带不出来就让客户自己填 */
  }
});

// 切回页签时悄悄看一眼实名状态（审核可能出结果了）：只换状态，填了一半的表单不动。
// 正在出码核验、正在提交时不查：扫码框自己每 5 秒在查，页面缓存着时它也照常查
useTabPage(async () => {
  if (scan.value || busy.value || checking.value) return;
  try {
    view.value = await getRealName();
  } catch {
    /* 留着原来的 */
  }
});
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>{{ t('实名认证') }}</h1>
    </header>

    <section v-if="status === 1" class="sc-card rn-done">
      <img :src="iconUrl('icons-feature-6')" alt="" />
      <div>
        <h2>{{ t('已完成实名认证') }}</h2>
        <p class="sc-muted">
          {{ view?.latest?.cert_name }} {{ view?.latest?.cert_no_mask }}
        </p>
      </div>
    </section>

    <template v-else-if="view">
      <p v-if="status === 2 && !view.plugin_available" class="sc-alert">
        {{
          t(
            '资料已提交，正在审核，一般 1 个工作日内完成。结果会通过站内消息通知你。',
          )
        }}
      </p>
      <p v-else-if="status === 2" class="sc-alert">
        {{
          t('认证正在核验中。如果你已经在核验页面完成了操作，可以刷新结果。')
        }}
        <button
          class="sc-link"
          :disabled="checking"
          type="button"
          @click="check"
        >
          {{ t('点这里刷新结果') }}
        </button>
      </p>
      <p v-else-if="status === 3" class="sc-alert sc-alert--err">
        {{
          view.latest?.reason
            ? t('上次认证没有通过：{reason}。请核对信息后重新提交。', {
                reason: view.latest.reason,
              })
            : t('上次认证没有通过。请核对信息后重新提交。')
        }}
      </p>

      <section v-if="view.plugin_available && scan" class="sc-card pg-sec">
        <h2>{{ t('个人实名') }}</h2>
        <ScanBox
          class="rn-scan"
          :check="checkCertify"
          :confirm-text="t('我已完成认证')"
          :content="scan.content"
          :interval="5000"
          :lines="[
            t('打开手机支付宝，用「扫一扫」扫上面的二维码，按提示完成刷脸。'),
            t('核验要在手机支付宝里做，电脑浏览器打不开核验页面。'),
          ]"
          :max-polls="120"
          :pending-text="
            t(
              '还没有查到核验结果。在手机上刷完脸一般几秒钟就有结果，请稍等再查。',
            )
          "
          :title="t('用手机支付宝扫码核验')"
          :waiting-text="t('核验完成后本页会自动更新，不用手动刷新。')"
          @closed="certified"
          @done="certified"
        >
          <button class="sc-btn" type="button" @click="scan = null">
            {{ t('返回修改') }}
          </button>
        </ScanBox>
      </section>

      <section v-else-if="view.plugin_available" class="sc-card pg-sec">
        <h2>{{ t('个人实名') }}</h2>
        <p v-if="blockedInWechat" class="sc-alert sc-alert--warn rn-wx">
          {{ t(WECHAT_TIP) }}
        </p>
        <form class="pad" @submit.prevent="submit">
          <div class="fm-row">
            <label for="rn-name">{{ t('姓名') }}</label>
            <input
              id="rn-name"
              v-model="form.name"
              autocomplete="off"
              class="fm-input"
              maxlength="30"
            />
          </div>
          <div class="fm-row">
            <label for="rn-no">{{ t('身份证号') }}</label>
            <div>
              <input
                id="rn-no"
                v-model="form.no"
                autocomplete="off"
                class="fm-input"
                maxlength="18"
              />
              <p class="fm-hint">
                {{ t('只用于实名核验，页面上之后只显示打了码的号码。') }}
              </p>
            </div>
          </div>
          <div v-if="(view.providers?.length ?? 0) > 1" class="fm-row">
            <span class="fm-label">{{ t('核验方式') }}</span>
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
                {{
                  fee > 0
                    ? t('去核验（收费 ¥{fee}）', { fee: money(fee) })
                    : t('去核验')
                }}
              </button>
              <p class="fm-hint">
                <template v-if="byScan">
                  {{
                    t(
                      '提交后这里会出一个二维码，用手机支付宝扫码、按提示刷脸，完成后本页自动更新。',
                    )
                  }}
                </template>
                <template v-else-if="!blockedInWechat">
                  {{
                    t(
                      '提交后会跳到核验页面，按提示刷脸或扫码，完成后自动回到这里。',
                    )
                  }}
                </template>
                <template v-if="fee > 0">
                  {{ t('免费次数已用完，这次核验从余额扣费。') }}
                </template>
              </p>
            </div>
          </div>
        </form>
      </section>

      <section v-else-if="status !== 2" class="sc-card pg-sec">
        <h2>{{ t('提交实名资料') }}</h2>
        <form class="pad" @submit.prevent="submitManual">
          <div class="fm-row">
            <span class="fm-label">{{ t('认证类型') }}</span>
            <div class="fm-seg">
              <button
                :class="{ on: manual.type === 'person' }"
                type="button"
                @click="manual.type = 'person'"
              >
                {{ t('个人') }}
              </button>
              <button
                :class="{ on: manual.type === 'company' }"
                type="button"
                @click="manual.type = 'company'"
              >
                {{ t('企业') }}
              </button>
            </div>
          </div>
          <template v-if="manual.type === 'person'">
            <div class="fm-row">
              <label for="rm-name">{{ t('姓名') }}</label>
              <input
                id="rm-name"
                v-model="manual.name"
                autocomplete="off"
                class="fm-input"
                maxlength="30"
              />
            </div>
            <div class="fm-row">
              <label for="rm-id">{{ t('身份证号') }}</label>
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
              <label for="rm-co">{{ t('企业名称') }}</label>
              <input
                id="rm-co"
                v-model="manual.company"
                autocomplete="off"
                class="fm-input"
                maxlength="80"
              />
            </div>
            <div class="fm-row">
              <label for="rm-lic">{{ t('统一社会信用代码') }}</label>
              <input
                id="rm-lic"
                v-model="manual.license"
                autocomplete="off"
                class="fm-input"
                maxlength="18"
              />
            </div>
            <div class="fm-row">
              <label for="rm-legal">{{ t('法定代表人') }}</label>
              <input
                id="rm-legal"
                v-model="manual.legalPerson"
                autocomplete="off"
                class="fm-input"
                maxlength="30"
              />
            </div>
            <div class="fm-row">
              <label for="rm-contact">{{ t('联系人') }}</label>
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
            <label for="rm-phone">{{ t('手机号') }}</label>
            <div>
              <div class="rn-phone-row">
                <input
                  id="rm-phone"
                  v-model="manual.phone"
                  class="fm-input"
                  inputmode="tel"
                  maxlength="11"
                />
                <button
                  v-if="canOptionalVerifyPhone"
                  class="sc-btn sc-btn--sm"
                  data-send="sms"
                  :disabled="cdPhone.sending.value || cdPhone.seconds.value > 0"
                  type="button"
                  @click="sendManualPhoneCode"
                >
                  {{
                    cdPhone.seconds.value > 0
                      ? t('{n} 秒后重发', { n: cdPhone.seconds.value })
                      : t('获取验证码')
                  }}
                </button>
              </div>
              <p v-if="canOptionalVerifyPhone" class="fm-hint">
                {{ t('不验证也能提交，但短信通知不会发到这个号。') }}
              </p>
              <div
                v-if="canOptionalVerifyPhone && (showPhoneCode || needCaptcha)"
                class="rn-code-wrap"
              >
                <CaptchaBox
                  v-if="needCaptcha && authOptions && showPhoneCode"
                  ref="phoneCaptchaRef"
                  v-model="phoneCaptcha"
                  :config="authOptions.captcha"
                />
                <input
                  v-if="showPhoneCode"
                  id="rm-phone-code"
                  ref="phoneCodeEl"
                  v-model="phoneCode"
                  :aria-label="t('短信验证码')"
                  autocomplete="one-time-code"
                  class="fm-input rn-code-input"
                  inputmode="numeric"
                  :maxlength="authOptions?.code.length ?? 6"
                  :placeholder="t('输入短信验证码（选填）')"
                />
                <p v-if="phoneCodeErr" class="fm-err" role="alert">
                  {{ phoneCodeErr }}
                </p>
              </div>
            </div>
          </div>
          <div class="fm-row">
            <span></span>
            <div>
              <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
                {{ t('提交审核') }}
              </button>
              <p class="fm-hint">
                {{ t('提交后由平台人工审核，资料只用于实名认证。') }}
              </p>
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
  padding: 24px;
}

.rn-done img {
  width: 64px;
  height: 64px;
  object-fit: contain;
}

.rn-done h2 {
  font-size: 16px;
  font-weight: 600;
  color: var(--sc-ok);
}

.rn-wx {
  margin: 16px 24px 0;
}

.rn-scan {
  padding: 20px 16px 24px;
}

.pg-sec > .pad {
  padding: 24px;
}

.rn-phone-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.rn-phone-row .fm-input {
  flex: 1 1 200px;
}

.rn-code-wrap {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 8px;
}

.rn-code-input {
  width: 200px;
  max-width: 100%;
}

@media (width <= 640px) {
  .rn-done,
  .pg-sec > .pad {
    padding: 16px;
  }

  .rn-wx {
    margin: 12px 16px 0;
  }
}
</style>
