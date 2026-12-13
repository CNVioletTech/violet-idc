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
import { t } from '#/console/i18n';

import CaptchaBox from './parts/captcha-box.vue';
import { TARGET_TEXT, targetKind } from './parts/target-text';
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
/** 输入框的叫法和它的几句提示（parts/target-text.ts），留中文原文，显示时包 t() */
const targetText = computed(
  () => TARGET_TEXT[targetKind(bySms.value, byEmail.value)],
);
const needCaptcha = computed(() => Boolean(options.value?.captcha.send_code));

function targetProblem() {
  const target = form.target.trim();
  if (!target) return targetText.value.boundNeed;
  if (channel.value === 'email' ? !isEmail(target) : !isPhone(target))
    return targetText.value.bad;
  return '';
}

async function sendCode() {
  const p = targetProblem();
  if (p) return ElMessage.warning(t(p));
  if (needCaptcha.value && !captcha.value)
    return ElMessage.warning(t('请先完成人机验证'));
  const ok = await cd.run(() =>
    sendAuthCode({
      captcha: captcha.value,
      channel: channel.value,
      scene: 'reset',
      target: form.target.trim(),
    }),
  );
  if (ok) ElMessage.success(t('验证码已发送'));
  if (needCaptcha.value) captchaRef.value?.refresh();
}

async function submit() {
  const p =
    targetProblem() ||
    (form.code.trim() ? '' : '请输入验证码') ||
    passwordProblem(form.password) ||
    (form.again === form.password ? '' : '两次输入的新密码不一致');
  if (p) return ElMessage.warning(t(p));
  busy.value = true;
  try {
    await resetPassword({
      channel: channel.value,
      code: form.code.trim(),
      new_password: form.password,
      target: form.target.trim(),
    });
    ElMessage.success(t('密码已重置，请用新密码登录'));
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
    <h2>{{ t('找回密码') }}</h2>
    <p class="af-sub">{{ t(targetText.boundSub) }}</p>

    <template v-if="options">
      <p v-if="!bySms && !byEmail" class="af-block">
        {{ t('这个站点没有开通自助找回密码，请联系客服重置。') }}
      </p>

      <template v-else>
        <label class="af-field">
          <span>{{ t(targetText.label) }}</span>
          <input
            v-model="form.target"
            autocomplete="username"
            class="fm-input"
          />
        </label>
        <div v-if="needCaptcha" class="af-field">
          <span>{{ t('人机验证') }}</span>
          <CaptchaBox
            ref="captchaRef"
            v-model="captcha"
            :config="options.captcha"
          />
        </div>
        <label class="af-field">
          <span>{{ t('验证码') }}</span>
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
                  ? t('{n} 秒后重发', { n: cd.seconds.value })
                  : t('发送验证码')
              }}
            </button>
          </span>
        </label>
        <label class="af-field">
          <span>{{ t('新密码') }}</span>
          <input
            v-model="form.password"
            autocomplete="new-password"
            class="fm-input"
            :placeholder="t('至少 8 位，同时有字母和数字')"
            type="password"
          />
        </label>
        <label class="af-field">
          <span>{{ t('再输一次新密码') }}</span>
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
          {{ t('重置密码') }}
        </button>
      </template>

      <div class="af-links">
        <RouterLink to="/auth/login">{{ t('想起来了，去登录') }}</RouterLink>
      </div>
    </template>
  </form>
</template>
