<script lang="ts" setup>
import type { AuthOptions, CaptchaPayload, Channel } from '#/api/auth';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  getAuthOptions,
  isEmail,
  isPhone,
  passwordProblem,
  resetPassword,
  sendAuthCode,
} from '#/api/auth';

import CaptchaBox from './parts/captcha-box.vue';
import { useCountdown } from './parts/use-countdown';

import './parts/auth.css';

defineOptions({ name: 'ForgetPassword' });

/** 找回密码：给账号绑定的手机或邮箱发验证码，验证后设置新密码 */
const router = useRouter();
const options = ref<AuthOptions | null>(null);
const form = reactive({ again: '', code: '', password: '', target: '' });
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();
const cd = useCountdown();
const busy = ref(false);

const bySms = computed(() => Boolean(options.value?.reset?.sms));
const byEmail = computed(() => Boolean(options.value?.reset?.email));
const channel = computed<Channel>(() => {
  if (bySms.value && !byEmail.value) return 'sms';
  if (byEmail.value && !bySms.value) return 'email';
  return form.target.includes('@') ? 'email' : 'sms';
});
const label = computed(() => {
  if (bySms.value && byEmail.value) return '手机号或邮箱';
  return byEmail.value ? '邮箱' : '手机号';
});
const needCaptcha = computed(() => Boolean(options.value?.captcha.send_code));

function targetProblem() {
  const t = form.target.trim();
  if (!t) return `请输入账号绑定的${label.value}`;
  if (channel.value === 'email' ? !isEmail(t) : !isPhone(t))
    return `${label.value}格式不对`;
  return '';
}

async function sendCode() {
  const p = targetProblem();
  if (p) return ElMessage.warning(p);
  if (needCaptcha.value && !captcha.value)
    return ElMessage.warning('请先完成人机验证');
  const ok = await cd.run(() =>
    sendAuthCode({
      captcha: captcha.value,
      channel: channel.value,
      scene: 'reset',
      target: form.target.trim(),
    }),
  );
  if (ok) ElMessage.success('验证码已发送');
  if (needCaptcha.value) captchaRef.value?.refresh();
}

async function submit() {
  const p =
    targetProblem() ||
    (form.code.trim() ? '' : '请输入验证码') ||
    passwordProblem(form.password) ||
    (form.again === form.password ? '' : '两次输入的新密码不一致');
  if (p) return ElMessage.warning(p);
  busy.value = true;
  try {
    await resetPassword({
      channel: channel.value,
      code: form.code.trim(),
      new_password: form.password,
      target: form.target.trim(),
    });
    ElMessage.success('密码已重置，请用新密码登录');
    router.push('/auth/login');
  } catch {
    /* 验证码不对等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

onMounted(async () => {
  options.value = await getAuthOptions();
});
</script>

<template>
  <form class="af" @submit.prevent="submit">
    <h2>找回密码</h2>
    <p class="af-sub">用账号绑定的{{ label }}收验证码，然后设置新密码</p>

    <template v-if="options">
      <p v-if="!bySms && !byEmail" class="af-block">
        这个站点没有开通自助找回密码，请联系客服重置。
      </p>

      <template v-else>
        <label class="af-field">
          <span>{{ label }}</span>
          <input
            v-model="form.target"
            autocomplete="username"
            class="fm-input"
          />
        </label>
        <div v-if="needCaptcha" class="af-field">
          <span>人机验证</span>
          <CaptchaBox
            ref="captchaRef"
            v-model="captcha"
            :config="options.captcha"
          />
        </div>
        <label class="af-field">
          <span>验证码</span>
          <span class="af-code">
            <input
              v-model="form.code"
              autocomplete="one-time-code"
              class="fm-input"
              inputmode="numeric"
              :maxlength="options.code.length"
            />
            <button
              class="sc-btn"
              :disabled="cd.sending.value || cd.seconds.value > 0"
              type="button"
              @click="sendCode"
            >
              {{
                cd.seconds.value > 0
                  ? `${cd.seconds.value} 秒后重发`
                  : '发送验证码'
              }}
            </button>
          </span>
        </label>
        <label class="af-field">
          <span>新密码</span>
          <input
            v-model="form.password"
            autocomplete="new-password"
            class="fm-input"
            placeholder="至少 8 位，同时有字母和数字"
            type="password"
          />
        </label>
        <label class="af-field">
          <span>再输一次新密码</span>
          <input
            v-model="form.again"
            autocomplete="new-password"
            class="fm-input"
            type="password"
          />
        </label>
        <button
          class="sc-btn sc-btn--pri af-submit"
          :disabled="busy"
          type="submit"
        >
          重置密码
        </button>
      </template>

      <div class="af-links">
        <RouterLink to="/auth/login">想起来了，去登录</RouterLink>
      </div>
    </template>
  </form>
</template>
