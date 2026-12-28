<script lang="ts" setup>
import type { Me, Tenant } from '#/api/account';
import type { AuthOptions, CaptchaPayload } from '#/api/auth';

import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue';

import { ElMessage } from 'element-plus';

import {
  getMe,
  getMyRole,
  getTenant,
  MEMBER_ROLE,
  sendTenantContactCode,
  updateTenant,
} from '#/api/account';
import { getAuthOptions } from '#/api/auth';
import {
  CONTACT_EMAIL_NEED_CODE,
  CONTACT_PHONE_NEED_CODE,
  errorCodeOf,
  isContactEmail,
  isContactMobile,
  isLandline,
  normalizeContactPhone,
  sameContactEmail,
  sameContactPhone,
  unverifiedOf,
  VERIFY_CODE_CHANNEL_UNAVAILABLE,
  VERIFY_CODE_INVALID,
} from '#/console/contact-verify';
import { t } from '#/console/i18n';
import { featureOn } from '#/console/site';
import { useTabPage } from '#/console/tab-cache';
import CaptchaBox from '#/views/_core/authentication/parts/captcha-box.vue';
import { useCountdown } from '#/views/_core/authentication/parts/use-countdown';

/**
 * 基本信息：账号概览 + 联系资料。
 * 联系手机 / 邮箱是接收通知用的（续费提醒、工单回复发到这里），
 * 和「安全设置」里用来登录、找回密码的登录手机 / 邮箱是两回事。
 *
 * 下面的常量表（REAL_NAME、MEMBER_ROLE）留着中文原文，显示的地方再包一层 t()。
 */
const loading = ref(true);
const me = ref<Me | null>(null);
const tenant = ref<null | Tenant>(null);
const options = ref<AuthOptions | null>(null);
const role = ref('owner');
const saving = ref(false);
const form = reactive({
  contact_email: '',
  contact_name: '',
  contact_phone: '',
  name: '',
});

/* ---------- 联系手机 / 联系邮箱验证码（丙路接口约定第 1 节） ---------- */
const phoneCode = ref('');
const emailCode = ref('');
const phoneCodeOpen = ref(false);
const emailCodeOpen = ref(false);
const phoneCodeErr = ref('');
const emailCodeErr = ref('');
const phoneNoCode = ref(false);
const emailNoCode = ref(false);
const phoneChannelOff = ref(false);
const emailChannelOff = ref(false);
const phoneCaptcha = ref<CaptchaPayload | null>(null);
const emailCaptcha = ref<CaptchaPayload | null>(null);
const phoneCaptchaRef = ref<InstanceType<typeof CaptchaBox>>();
const emailCaptchaRef = ref<InstanceType<typeof CaptchaBox>>();
const phoneCodeEl = ref<HTMLInputElement>();
const emailCodeEl = ref<HTMLInputElement>();
const cdPhone = useCountdown();
const cdEmail = useCountdown();

const needCaptcha = computed(() => Boolean(options.value?.captcha.send_code));
const codeMaxLen = computed(() => options.value?.code.length ?? 6);

const REAL_NAME: Record<number, { ok: boolean; text: string }> = {
  0: { ok: false, text: '未实名' },
  1: { ok: true, text: '已实名' },
  2: { ok: false, text: '审核中' },
  3: { ok: false, text: '未通过' },
};
const realName = computed(
  () => REAL_NAME[me.value?.real_name_status ?? 0] ?? REAL_NAME[0]!,
);
const initial = computed(() =>
  (me.value?.nickname || me.value?.username || '?').charAt(0).toUpperCase(),
);
/** 主账号和管理员子账号能改资料，财务和只读只能看 */
const canEdit = computed(
  () => role.value === 'owner' || role.value === 'admin',
);
const roleText = computed(() =>
  role.value === 'owner'
    ? t('主账号')
    : t('子账号（{role}）', {
        role: t(MEMBER_ROLE[role.value]?.text ?? role.value),
      }),
);

/** extra.contact_unverified 里记的未验证状态 */
const unverified = computed(() => unverifiedOf(tenant.value));
const phoneIsLandline = computed(() => isLandline(form.contact_phone));
const phoneIsMobile = computed(() => isContactMobile(form.contact_phone));
const emailValid = computed(() => isContactEmail(form.contact_email));

/** 当前输入和库里原值一致且在未验证标记里 */
const phoneUnverifiedNow = computed(
  () =>
    unverified.value.phone &&
    !phoneIsLandline.value &&
    sameContactPhone(form.contact_phone, tenant.value?.contact_phone ?? ''),
);
const emailUnverifiedNow = computed(
  () =>
    unverified.value.email &&
    sameContactEmail(form.contact_email, tenant.value?.contact_email ?? ''),
);
const phoneChanged = computed(
  () =>
    phoneIsMobile.value &&
    !sameContactPhone(form.contact_phone, tenant.value?.contact_phone ?? ''),
);
const emailChanged = computed(
  () =>
    emailValid.value &&
    !sameContactEmail(form.contact_email, tenant.value?.contact_email ?? ''),
);

/** 显示手机验证码框：改成了新手机号，或点开「验证」补验未验证手机号，或保存被 60060 拦下 */
const showPhoneVerify = computed(
  () =>
    canEdit.value &&
    phoneIsMobile.value &&
    !phoneNoCode.value &&
    (phoneCodeOpen.value || phoneChanged.value),
);
const showEmailVerify = computed(
  () =>
    canEdit.value &&
    emailValid.value &&
    !emailNoCode.value &&
    (emailCodeOpen.value || emailChanged.value),
);

const problems = computed(() => {
  const email = form.contact_email.trim();
  const phone = form.contact_phone.trim();
  return {
    email: email && !isContactEmail(email) ? t('邮箱格式不对') : '',
    name: form.name.trim() ? '' : t('名称不能为空'),
    phone:
      phone && !isContactMobile(phone) && !isLandline(phone)
        ? t('手机号或座机格式不对')
        : '',
  };
});
const valid = computed(() => Object.values(problems.value).every((p) => !p));

function resetVerifyState() {
  phoneCode.value = '';
  emailCode.value = '';
  phoneCodeOpen.value = false;
  emailCodeOpen.value = false;
  phoneCodeErr.value = '';
  emailCodeErr.value = '';
  phoneNoCode.value = false;
  emailNoCode.value = false;
  phoneChannelOff.value = false;
  emailChannelOff.value = false;
  phoneCaptcha.value = null;
  emailCaptcha.value = null;
}

function fill(d: null | Tenant) {
  form.name = d?.name ?? '';
  form.contact_name = d?.contact_name ?? '';
  form.contact_phone = d?.contact_phone ?? '';
  form.contact_email = d?.contact_email ?? '';
  resetVerifyState();
}

watch(
  () => form.contact_phone,
  () => {
    phoneCode.value = '';
    phoneCodeErr.value = '';
    phoneNoCode.value = false;
    phoneChannelOff.value = false;
    if (
      !phoneIsMobile.value ||
      (sameContactPhone(
        form.contact_phone,
        tenant.value?.contact_phone ?? '',
      ) &&
        !unverified.value.phone)
    ) {
      phoneCodeOpen.value = false;
    }
  },
);
watch(
  () => form.contact_email,
  () => {
    emailCode.value = '';
    emailCodeErr.value = '';
    emailNoCode.value = false;
    emailChannelOff.value = false;
    if (
      !emailValid.value ||
      (sameContactEmail(
        form.contact_email,
        tenant.value?.contact_email ?? '',
      ) &&
        !unverified.value.email)
    ) {
      emailCodeOpen.value = false;
    }
  },
);

async function sendCode(channel: 'email' | 'sms') {
  const isEmail = channel === 'email';
  const target = isEmail
    ? form.contact_email.trim()
    : normalizeContactPhone(form.contact_phone);
  if (isEmail ? !isContactEmail(target) : !isContactMobile(target)) {
    ElMessage.warning(isEmail ? t('邮箱格式不对') : t('手机号格式不对'));
    return;
  }
  const captcha = isEmail ? emailCaptcha.value : phoneCaptcha.value;
  if (needCaptcha.value && !captcha) {
    ElMessage.warning(t('请先完成人机验证'));
    return;
  }
  const cd = isEmail ? cdEmail : cdPhone;
  const codeErr = isEmail ? emailCodeErr : phoneCodeErr;
  const boxOpen = isEmail ? emailCodeOpen : phoneCodeOpen;
  const noCode = isEmail ? emailNoCode : phoneNoCode;
  const chOff = isEmail ? emailChannelOff : phoneChannelOff;
  const codeEl = isEmail ? emailCodeEl : phoneCodeEl;
  codeErr.value = '';
  boxOpen.value = true;

  let need = true;
  let unavailable = false;
  let unavailableMsg = '';
  const ok = await cd.run(async () => {
    try {
      const r = await sendTenantContactCode({ captcha, channel, target });
      need = r.need_code;
      if (!need) return 0;
      return options.value?.code.interval ?? 60;
    } catch (error: any) {
      if (errorCodeOf(error) === VERIFY_CODE_CHANNEL_UNAVAILABLE) {
        unavailable = true;
        unavailableMsg = error?.message || '';
        return 0;
      }
      throw error;
    }
  });
  if (needCaptcha.value)
    (isEmail ? emailCaptchaRef : phoneCaptchaRef).value?.refresh();

  if (unavailable) {
    // 未真正发码，清掉 useCountdown(0 -> fallback 60s) 启动的倒计时，免得换号或重试被锁 60 秒
    cd.stop();
    chOff.value = true;
    ElMessage.info(
      unavailableMsg
        ? t('{msg}，可以直接保存（保存后会标为未验证）', {
            msg: unavailableMsg,
          })
        : t('该验证渠道暂未启用，可以直接保存（保存后会标为未验证）'),
    );
    return;
  }
  if (!ok) return;
  if (!need) {
    // 后端告知无需验证、未发短信/邮件，清掉倒计时，免得客户换填新号时被锁 60 秒
    cd.stop();
    noCode.value = true;
    boxOpen.value = false;
    ElMessage.info(t('无需验证，可以直接保存'));
    return;
  }
  ElMessage.success(t('验证码已发送'));
  await nextTick();
  codeEl.value?.focus();
}

/** 点「验证」补验未验证的联系方式 */
async function startVerify(channel: 'email' | 'sms') {
  const isEmail = channel === 'email';
  (isEmail ? emailCodeOpen : phoneCodeOpen).value = true;
  (isEmail ? emailCodeErr : phoneCodeErr).value = '';
  await nextTick();
  if (needCaptcha.value) {
    (isEmail ? emailCodeEl : phoneCodeEl).value?.focus();
    return;
  }
  await sendCode(channel);
}

async function load() {
  loading.value = true;
  const [m, d, r, opt] = await Promise.allSettled([
    getMe(),
    getTenant(),
    getMyRole(),
    getAuthOptions(),
  ]);
  me.value = m.status === 'fulfilled' ? m.value : null;
  tenant.value = d.status === 'fulfilled' ? d.value : null;
  role.value = r.status === 'fulfilled' ? r.value : 'owner';
  options.value = opt.status === 'fulfilled' ? opt.value : null;
  fill(tenant.value);
  loading.value = false;
}

async function save() {
  if (!valid.value) return;
  phoneCodeErr.value = '';
  emailCodeErr.value = '';
  const sentEmailCode = emailCode.value.trim();
  const sentPhoneCode = phoneCode.value.trim();
  saving.value = true;
  try {
    await updateTenant({
      contact_email: form.contact_email.trim(),
      contact_name: form.contact_name.trim(),
      contact_phone: normalizeContactPhone(form.contact_phone),
      name: form.name.trim(),
      ...(sentEmailCode ? { contact_email_code: sentEmailCode } : {}),
      ...(sentPhoneCode ? { contact_phone_code: sentPhoneCode } : {}),
    });
    ElMessage.success(t('资料已保存'));
    tenant.value = await getTenant();
    fill(tenant.value);
  } catch (error: any) {
    const code = errorCodeOf(error);
    const message = String(error?.message ?? '').trim();
    switch (code) {
      case CONTACT_EMAIL_NEED_CODE: {
        emailNoCode.value = false;
        emailCodeOpen.value = true;
        emailCodeErr.value = message || t('请先获取并填写邮箱验证码');
        await nextTick();
        emailCodeEl.value?.focus();

        break;
      }
      case CONTACT_PHONE_NEED_CODE: {
        phoneNoCode.value = false;
        phoneCodeOpen.value = true;
        phoneCodeErr.value = message || t('请先获取并填写短信验证码');
        await nextTick();
        phoneCodeEl.value?.focus();

        break;
      }
      case VERIFY_CODE_INVALID: {
        const errText = message || t('验证码错误或已过期');
        if (sentEmailCode && !sentPhoneCode) {
          emailCodeOpen.value = true;
          emailCodeErr.value = errText;
          await nextTick();
          emailCodeEl.value?.focus();
        } else if (sentPhoneCode && !sentEmailCode) {
          phoneCodeOpen.value = true;
          phoneCodeErr.value = errText;
          await nextTick();
          phoneCodeEl.value?.focus();
        } else {
          if (sentEmailCode || emailCodeOpen.value) {
            emailCodeOpen.value = true;
            emailCodeErr.value = errText;
          }
          if (sentPhoneCode || phoneCodeOpen.value) {
            phoneCodeOpen.value = true;
            phoneCodeErr.value = errText;
          }
        }

        break;
      }
      // No default
    }
  } finally {
    saving.value = false;
  }
}

/**
 * 切回页签时悄悄看一眼会变的两样：实名状态、自己的角色。
 * 表单不重新填：客户可能改了一半还没保存。
 */
async function refresh() {
  const [m, r] = await Promise.allSettled([getMe(), getMyRole()]);
  if (m.status === 'fulfilled') me.value = m.value;
  if (r.status === 'fulfilled') role.value = r.value;
}

onMounted(load);
useTabPage(refresh);
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>{{ t('基本信息') }}</h1>
    </header>

    <section class="sc-card pf-top">
      <span class="pf-avatar">{{ initial }}</span>
      <div class="pf-grow">
        <div class="pf-name">{{ me?.nickname || me?.username }}</div>
        <div class="sc-muted sc-small">
          {{
            t('账号 {name}，ID {id}，{role}', {
              id: me?.user_id ?? '',
              name: me?.username ?? '',
              role: roleText,
            })
          }}
        </div>
      </div>
      <template v-if="featureOn('realname')">
        <span :class="realName.ok ? 'st-ok' : 'st-todo'">{{
          t(realName.text)
        }}</span>
        <RouterLink
          v-if="!realName.ok"
          class="sc-btn sc-btn--sm"
          to="/account/realname"
        >
          {{ t('去实名') }}
        </RouterLink>
      </template>
    </section>

    <section class="sc-card pg-sec">
      <h2>{{ t('联系资料') }}</h2>
      <form class="pad" @submit.prevent="save">
        <div class="fm-row">
          <label for="pf-name">{{ t('名称') }}</label>
          <div>
            <input
              id="pf-name"
              v-model="form.name"
              class="fm-input"
              :disabled="!canEdit"
              maxlength="60"
            />
            <p v-if="problems.name" class="fm-err">{{ problems.name }}</p>
            <p v-else class="fm-hint">
              {{ t('显示在订单、账单和发票抬头的默认值里。') }}
            </p>
          </div>
        </div>
        <div class="fm-row">
          <label for="pf-contact">{{ t('联系人') }}</label>
          <input
            id="pf-contact"
            v-model="form.contact_name"
            class="fm-input"
            :disabled="!canEdit"
            maxlength="30"
          />
        </div>
        <div class="fm-row">
          <label for="pf-phone">{{ t('联系电话') }}</label>
          <div>
            <div class="pf-inline">
              <input
                id="pf-phone"
                v-model="form.contact_phone"
                class="fm-input"
                :disabled="!canEdit"
                inputmode="tel"
              />
              <span v-if="phoneUnverifiedNow" class="sc-hint sc-hint--soon">
                {{ t('未验证') }}
              </span>
              <button
                v-if="canEdit && phoneUnverifiedNow"
                class="sc-btn sc-btn--sm"
                data-verify="sms"
                type="button"
                @click="startVerify('sms')"
              >
                {{ t('验证') }}
              </button>
            </div>
            <p v-if="problems.phone" class="fm-err">{{ problems.phone }}</p>
            <p v-else-if="phoneIsLandline" class="fm-hint">
              {{ t('座机收不到短信通知。') }}
            </p>
            <p v-else-if="phoneUnverifiedNow" class="fm-hint">
              {{ t('未验证的联系手机不会收到通知，通知会发到登录手机。') }}
            </p>
            <p v-else class="fm-hint">
              {{ t('到期提醒、欠费通知的短信发到这里；也可填座机。') }}
            </p>

            <div v-if="showPhoneVerify" class="pf-verify">
              <CaptchaBox
                v-if="needCaptcha && options"
                ref="phoneCaptchaRef"
                v-model="phoneCaptcha"
                :config="options.captcha"
              />
              <div class="pf-code-row">
                <input
                  id="pf-phone-code"
                  ref="phoneCodeEl"
                  v-model="phoneCode"
                  :aria-label="t('短信验证码')"
                  autocomplete="one-time-code"
                  class="fm-input pf-code-input"
                  inputmode="numeric"
                  :maxlength="codeMaxLen"
                  :placeholder="t('输入短信验证码')"
                />
                <button
                  class="sc-btn sc-btn--sm"
                  data-send="sms"
                  :disabled="cdPhone.sending.value || cdPhone.seconds.value > 0"
                  type="button"
                  @click="sendCode('sms')"
                >
                  {{
                    cdPhone.seconds.value > 0
                      ? t('{n} 秒后重发', { n: cdPhone.seconds.value })
                      : t('获取验证码')
                  }}
                </button>
              </div>
              <p v-if="phoneCodeErr" class="fm-err" role="alert">
                {{ phoneCodeErr }}
              </p>
              <p v-else-if="phoneChannelOff" class="fm-hint">
                {{
                  t('该验证渠道暂未启用，可以直接保存（保存后会标为未验证）。')
                }}
              </p>
            </div>
          </div>
        </div>
        <div class="fm-row">
          <label for="pf-email">{{ t('联系邮箱') }}</label>
          <div>
            <div class="pf-inline">
              <input
                id="pf-email"
                v-model="form.contact_email"
                class="fm-input"
                :disabled="!canEdit"
                inputmode="email"
              />
              <span v-if="emailUnverifiedNow" class="sc-hint sc-hint--soon">
                {{ t('未验证') }}
              </span>
              <button
                v-if="canEdit && emailUnverifiedNow"
                class="sc-btn sc-btn--sm"
                data-verify="email"
                type="button"
                @click="startVerify('email')"
              >
                {{ t('验证') }}
              </button>
            </div>
            <p v-if="problems.email" class="fm-err">{{ problems.email }}</p>
            <p v-else-if="emailUnverifiedNow" class="fm-hint">
              {{ t('未验证的联系邮箱不会收到通知，通知会发到登录邮箱。') }}
            </p>
            <p v-else class="fm-hint">
              {{ t('账单、工单回复的邮件发到这里。') }}
              <RouterLink class="sc-link" to="/account/security">
                {{ t('登录用的手机和邮箱在「安全设置」里改') }}
              </RouterLink>
            </p>

            <div v-if="showEmailVerify" class="pf-verify">
              <CaptchaBox
                v-if="needCaptcha && options"
                ref="emailCaptchaRef"
                v-model="emailCaptcha"
                :config="options.captcha"
              />
              <div class="pf-code-row">
                <input
                  id="pf-email-code"
                  ref="emailCodeEl"
                  v-model="emailCode"
                  :aria-label="t('邮箱验证码')"
                  autocomplete="one-time-code"
                  class="fm-input pf-code-input"
                  inputmode="numeric"
                  :maxlength="codeMaxLen"
                  :placeholder="t('输入邮箱验证码')"
                />
                <button
                  class="sc-btn sc-btn--sm"
                  data-send="email"
                  :disabled="cdEmail.sending.value || cdEmail.seconds.value > 0"
                  type="button"
                  @click="sendCode('email')"
                >
                  {{
                    cdEmail.seconds.value > 0
                      ? t('{n} 秒后重发', { n: cdEmail.seconds.value })
                      : t('获取验证码')
                  }}
                </button>
              </div>
              <p v-if="emailCodeErr" class="fm-err" role="alert">
                {{ emailCodeErr }}
              </p>
              <p v-else-if="emailChannelOff" class="fm-hint">
                {{
                  t('该验证渠道暂未启用，可以直接保存（保存后会标为未验证）。')
                }}
              </p>
            </div>
          </div>
        </div>
        <div class="fm-row">
          <span></span>
          <div>
            <button
              v-if="canEdit"
              class="sc-btn sc-btn--pri"
              :disabled="saving || !valid"
              type="submit"
            >
              {{ t('保存') }}
            </button>
            <p v-else class="fm-hint">
              {{ t('你的角色不能修改资料，请联系主账号。') }}
            </p>
          </div>
        </div>
      </form>
    </section>
  </div>
</template>

<style scoped>
.pf-top {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  align-items: center;
  padding: 16px 24px;
  margin-bottom: 16px;
}

.pf-avatar {
  display: grid;
  flex: none;
  place-items: center;
  width: 48px;
  height: 48px;
  font-size: 20px;
  font-weight: 600;
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 10%);
  border-radius: 50%;
}

.pf-grow {
  flex: 1;
  min-width: 0;
}

.pf-name {
  font-size: 16px;
  font-weight: 600;
}

.pg-sec > .pad {
  padding: 24px;
}

.pf-inline {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.pf-inline .fm-input {
  flex: 1 1 220px;
}

.pf-verify {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 8px;
}

.pf-code-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.pf-code-input {
  width: 180px;
  max-width: 100%;
}

@media (width <= 640px) {
  .pf-top,
  .pg-sec > .pad {
    padding: 16px;
  }
}
</style>
