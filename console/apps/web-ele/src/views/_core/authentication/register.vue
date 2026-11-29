<script lang="ts" setup>
import type { AuthOptions, CaptchaPayload, Channel } from '#/api/auth';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  getAuthOptions,
  isEmail,
  isPhone,
  passwordProblem,
  sendAuthCode,
} from '#/api/auth';
import { readBack } from '#/console/mode';
import { useAuthStore } from '#/store';

import CaptchaBox from './parts/captcha-box.vue';
import { useCountdown } from './parts/use-countdown';

import './parts/auth.css';

defineOptions({ name: 'Register' });

/**
 * 注册。要不要填邮箱、手机号由后台决定（都不要 / 必填其一 / 都必填 / 二选一），
 * 填了就要收验证码。注册成功直接登录。
 */
const authStore = useAuthStore();
/**
 * 推广码 / 渠道码：从注册链接的 ?ref= 带进来，页面上不让客户自己填。
 * 注册（包括验证码登录时自动注册）时交给后端，由后端判断它是推广人还是渠道。
 */
const route = useRoute();
const refCode = String(route.query.ref ?? '')
  .trim()
  .slice(0, 64);
/**
 * 从官网页面过来的（?back=，见 console/mode.ts 的 readBack）：登录 / 注册成功后整页回到那一页，
 * 不进控制台；和 redirect 同时有时以它为准。不合格的当没有。
 */
const back = readBack(route.query.back);
const afterLogin = back ? () => window.location.assign(back) : undefined;
/**
 * 登录页和注册页之间来回切时要带着走的参数：推广码，和「登录后回到哪一页」
 * （从访客选购页过来的人，注册完也要回到刚才那一页；从官网页面过来的回官网那一页）。
 */
const carry = {
  ...(refCode ? { ref: refCode } : {}),
  ...(route.query.redirect ? { redirect: route.query.redirect } : {}),
  ...(back ? { back } : {}),
};

const options = ref<AuthOptions | null>(null);
const form = reactive({
  again: '',
  agree: false,
  email: '',
  emailCode: '',
  password: '',
  phone: '',
  smsCode: '',
  username: '',
});
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();
const emailCd = useCountdown();
const smsCd = useCountdown();

const need = computed(() => options.value?.register.require || 'none');
const emailRequired = computed(() => ['both', 'email'].includes(need.value));
const phoneRequired = computed(() => ['both', 'phone'].includes(need.value));
const showEmail = computed(
  () =>
    options.value?.register.email_available ||
    emailRequired.value ||
    need.value === 'either',
);
const showPhone = computed(
  () =>
    options.value?.register.sms_available ||
    phoneRequired.value ||
    need.value === 'either',
);
const needCaptcha = computed(
  () =>
    Boolean(options.value?.captcha.register) ||
    (Boolean(options.value?.captcha.send_code) &&
      (showEmail.value || showPhone.value)),
);
const agreements = computed(() => options.value?.agreements ?? []);
const mustAgree = computed(
  () => agreements.value.length > 0 || options.value?.agreement_required,
);

function problem() {
  const u = form.username.trim();
  if (u.length < 3 || u.length > 64) return '用户名要 3 到 64 位';
  const pp = passwordProblem(form.password);
  if (pp) return pp;
  if (form.again !== form.password) return '两次输入的密码不一致';
  const email = form.email.trim();
  const phone = form.phone.trim();
  if (showEmail.value) {
    if (!email && emailRequired.value) return '请输入邮箱';
    if (email && !isEmail(email)) return '邮箱格式不对';
    if (email && !form.emailCode.trim()) return '请输入邮箱验证码';
  }
  if (showPhone.value) {
    if (!phone && phoneRequired.value) return '请输入手机号';
    if (phone && !isPhone(phone)) return '手机号格式不对';
    if (phone && !form.smsCode.trim()) return '请输入短信验证码';
  }
  if (need.value === 'either' && !email && !phone)
    return '邮箱和手机号至少填一个';
  if (mustAgree.value && !form.agree) return '请先阅读并同意用户协议';
  if (options.value?.captcha.register && !captcha.value)
    return '请先完成人机验证';
  return '';
}

async function sendCode(channel: Channel) {
  const target = (channel === 'email' ? form.email : form.phone).trim();
  if (!target)
    return ElMessage.warning(
      channel === 'email' ? '请先填写邮箱' : '请先填写手机号',
    );
  if (channel === 'email' ? !isEmail(target) : !isPhone(target))
    return ElMessage.warning(
      channel === 'email' ? '邮箱格式不对' : '手机号格式不对',
    );
  if (options.value?.captcha.send_code && !captcha.value)
    return ElMessage.warning('请先完成人机验证');
  const cd = channel === 'email' ? emailCd : smsCd;
  const ok = await cd.run(() =>
    sendAuthCode({
      captcha: captcha.value,
      channel,
      scene: 'register',
      target,
    }),
  );
  if (ok) ElMessage.success('验证码已发送');
  if (options.value?.captcha.send_code) captchaRef.value?.refresh();
}

async function submit() {
  const p = problem();
  if (p) return ElMessage.warning(p);
  const body: Record<string, unknown> = {
    password: form.password,
    username: form.username.trim(),
    via: 'register',
  };
  if (mustAgree.value) body.agree = true;
  if (refCode) body.ref = refCode;
  if (showEmail.value && form.email.trim()) {
    body.email = form.email.trim();
    body.email_code = form.emailCode.trim();
  }
  if (showPhone.value && form.phone.trim()) {
    body.phone = form.phone.trim();
    body.sms_code = form.smsCode.trim();
  }
  if (options.value?.captcha.register) Object.assign(body, captcha.value);
  try {
    await authStore.authLogin(body, afterLogin);
  } catch {
    captchaRef.value?.refresh();
  }
}

onMounted(async () => {
  options.value = await getAuthOptions();
});
</script>

<template>
  <form class="af" @submit.prevent="submit">
    <h2>注册账号</h2>
    <p class="af-sub">注册后直接进入控制台</p>
    <p v-if="refCode" class="af-notice">推广码 {{ refCode }} 已自动填入</p>

    <template v-if="options">
      <p v-if="!options.register.enabled" class="af-block">
        这个站点没有开放自助注册，请联系客服开通账号。
      </p>

      <template v-else>
        <label class="af-field">
          <span>用户名</span>
          <input
            v-model="form.username"
            autocomplete="username"
            class="fm-input"
            maxlength="64"
          />
        </label>
        <label class="af-field">
          <span>密码</span>
          <input
            v-model="form.password"
            autocomplete="new-password"
            class="fm-input"
            placeholder="至少 8 位，同时有字母和数字"
            type="password"
          />
        </label>
        <label class="af-field">
          <span>再输一次密码</span>
          <input
            v-model="form.again"
            autocomplete="new-password"
            class="fm-input"
            type="password"
          />
        </label>

        <template v-if="showEmail">
          <label class="af-field">
            <span>邮箱<i v-if="!emailRequired">选填</i></span>
            <input
              v-model="form.email"
              autocomplete="email"
              class="fm-input"
              inputmode="email"
            />
          </label>
        </template>
        <template v-if="showPhone">
          <label class="af-field">
            <span>手机号<i v-if="!phoneRequired">选填</i></span>
            <input
              v-model="form.phone"
              autocomplete="tel"
              class="fm-input"
              inputmode="tel"
            />
          </label>
        </template>

        <div v-if="needCaptcha" class="af-field">
          <span>人机验证</span>
          <CaptchaBox
            ref="captchaRef"
            v-model="captcha"
            :config="options.captcha"
          />
        </div>

        <label v-if="showEmail && form.email.trim()" class="af-field">
          <span>邮箱验证码</span>
          <span class="af-code">
            <input
              v-model="form.emailCode"
              autocomplete="off"
              class="fm-input"
              inputmode="numeric"
              :maxlength="options.code.length"
            />
            <button
              class="sc-btn"
              :disabled="emailCd.sending.value || emailCd.seconds.value > 0"
              type="button"
              @click="sendCode('email')"
            >
              {{
                emailCd.seconds.value > 0
                  ? `${emailCd.seconds.value} 秒后重发`
                  : '发送验证码'
              }}
            </button>
          </span>
        </label>
        <label v-if="showPhone && form.phone.trim()" class="af-field">
          <span>短信验证码</span>
          <span class="af-code">
            <input
              v-model="form.smsCode"
              autocomplete="one-time-code"
              class="fm-input"
              inputmode="numeric"
              :maxlength="options.code.length"
            />
            <button
              class="sc-btn"
              :disabled="smsCd.sending.value || smsCd.seconds.value > 0"
              type="button"
              @click="sendCode('sms')"
            >
              {{
                smsCd.seconds.value > 0
                  ? `${smsCd.seconds.value} 秒后重发`
                  : '发送验证码'
              }}
            </button>
          </span>
        </label>

        <label v-if="mustAgree" class="af-agree">
          <input v-model="form.agree" type="checkbox" />
          <span>
            我已阅读并同意<template v-for="a in agreements" :key="a.id"
              >《{{ a.title }}》</template
            ><template v-if="agreements.length === 0">用户协议</template>
          </span>
        </label>

        <button
          class="sc-btn sc-btn--pri af-submit"
          :disabled="authStore.loginLoading"
          type="submit"
        >
          {{ authStore.loginLoading ? '正在注册…' : '注册' }}
        </button>
      </template>

      <div class="af-links">
        <RouterLink :to="{ path: '/auth/login', query: carry }">
          已有账号，去登录
        </RouterLink>
      </div>
    </template>
  </form>
</template>
