<script lang="ts" setup>
import type { AuthOptions, CaptchaPayload, Channel } from '#/api/auth';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute } from 'vue-router';

import { preferences } from '@vben/preferences';

import { ElMessage } from 'element-plus';

import { getAuthOptions, isEmail, isPhone, sendAuthCode } from '#/api/auth';
import { t } from '#/console/i18n';
import { readBack } from '#/console/mode';
import { site } from '#/console/site';
import { useAuthStore } from '#/store';

import CaptchaBox from './parts/captcha-box.vue';
import { TARGET_TEXT, targetKind } from './parts/target-text';
import { useCountdown } from './parts/use-countdown';

import './parts/auth.css';

defineOptions({ name: 'Login' });

/**
 * 登录：密码登录和验证码登录两个页签，后台只开了一种就不显示页签。
 * 人机验证按后台配置出现在登录或发验证码这一步。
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
const mode = ref<'code' | 'password'>('password');
const form = reactive({ code: '', password: '', target: '', username: '' });
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();
const countdown = useCountdown();

const name = computed(() => site.name || preferences.app.name);
const canPassword = computed(() => options.value?.login.password !== false);
const canCode = computed(() =>
  Boolean(options.value?.login.sms_code || options.value?.login.email_code),
);
/** 验证码登录填的是手机号还是邮箱：按后台开了哪种、用户输入像哪种来定 */
const channel = computed<Channel>(() => {
  const o = options.value?.login;
  if (o?.sms_code && !o.email_code) return 'sms';
  if (o?.email_code && !o.sms_code) return 'email';
  return form.target.includes('@') ? 'email' : 'sms';
});
/** 输入框的叫法和它的几句提示（parts/target-text.ts），留中文原文，显示时包 t() */
const targetText = computed(() => {
  const o = options.value?.login;
  return TARGET_TEXT[targetKind(o?.sms_code, o?.email_code)];
});
/** 这一步要不要人机验证：密码登录看 login；验证码登录看发码那一步 */
const needCaptcha = computed(() =>
  mode.value === 'password'
    ? Boolean(options.value?.captcha.login)
    : Boolean(options.value?.captcha.send_code),
);

function targetProblem() {
  const target = form.target.trim();
  if (!target) return targetText.value.need;
  if (channel.value === 'email' ? !isEmail(target) : !isPhone(target))
    return targetText.value.bad;
  return '';
}

async function sendCode() {
  const p = targetProblem();
  if (p) return ElMessage.warning(t(p));
  if (needCaptcha.value && !captcha.value)
    return ElMessage.warning(t('请先完成人机验证'));
  const ok = await countdown.run(() =>
    sendAuthCode({
      captcha: captcha.value,
      channel: channel.value,
      scene: 'login',
      target: form.target.trim(),
    }),
  );
  if (ok) ElMessage.success(t('验证码已发送'));
  // 人机验证是一次性的，发完就换新的
  if (needCaptcha.value) captchaRef.value?.refresh();
}

async function submit() {
  try {
    if (mode.value === 'password') {
      if (!form.username.trim()) return ElMessage.warning(t('请输入账号'));
      if (!form.password) return ElMessage.warning(t('请输入密码'));
      if (needCaptcha.value && !captcha.value)
        return ElMessage.warning(t('请先完成人机验证'));
      await authStore.authLogin(
        {
          password: form.password,
          username: form.username.trim(),
          ...captcha.value,
        },
        afterLogin,
      );
    } else {
      const p = targetProblem();
      if (p) return ElMessage.warning(t(p));
      if (!form.code.trim()) return ElMessage.warning(t('请输入验证码'));
      await authStore.authLogin(
        {
          channel: channel.value,
          code: form.code.trim(),
          target: form.target.trim(),
          via: 'code',
          // 这个手机号 / 邮箱还没注册时后端会顺便注册，推广码要一起带上
          ...(refCode ? { ref: refCode } : {}),
        },
        afterLogin,
      );
    }
  } catch {
    // 失败原因已由请求层提示
    if (mode.value === 'password') captchaRef.value?.refresh();
  }
}

function setMode(m: 'code' | 'password') {
  mode.value = m;
  captcha.value = null;
}

onMounted(async () => {
  options.value = await getAuthOptions();
  if (!canPassword.value && canCode.value) mode.value = 'code';
});
</script>

<template>
  <form class="af" @submit.prevent="submit">
    <h2>{{ t('登录{name}', { name }) }}</h2>
    <p class="af-sub">{{ t('登录后管理你的云服务器、订单和账单') }}</p>

    <p v-if="site.loginNotice" class="af-notice">{{ site.loginNotice }}</p>

    <template v-if="options">
      <div v-if="canPassword && canCode" class="af-tabs" role="tablist">
        <button
          :aria-selected="mode === 'password'"
          :class="{ on: mode === 'password' }"
          role="tab"
          type="button"
          @click="setMode('password')"
        >
          {{ t('密码登录') }}
        </button>
        <button
          :aria-selected="mode === 'code'"
          :class="{ on: mode === 'code' }"
          role="tab"
          type="button"
          @click="setMode('code')"
        >
          {{ t('验证码登录') }}
        </button>
      </div>

      <p v-if="!canPassword && !canCode" class="af-block">
        {{ t('这个站点暂时没有开放登录方式，请联系客服。') }}
      </p>

      <template v-else-if="mode === 'password'">
        <label class="af-field">
          <span>{{ t('账号') }}</span>
          <input
            v-model="form.username"
            autocomplete="username"
            class="fm-input"
            :placeholder="t('用户名 / 手机号 / 邮箱')"
          />
        </label>
        <label class="af-field">
          <span>{{ t('密码') }}</span>
          <input
            v-model="form.password"
            autocomplete="current-password"
            class="fm-input"
            type="password"
          />
        </label>
      </template>

      <template v-else>
        <label class="af-field">
          <span>{{ t(targetText.label) }}</span>
          <input
            v-model="form.target"
            autocomplete="username"
            class="fm-input"
          />
        </label>
      </template>

      <div v-if="needCaptcha && (canPassword || canCode)" class="af-field">
        <span>{{ t('人机验证') }}</span>
        <CaptchaBox
          :key="mode"
          ref="captchaRef"
          v-model="captcha"
          :config="options.captcha"
        />
      </div>

      <label v-if="mode === 'code' && canCode" class="af-field">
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
            :disabled="countdown.sending.value || countdown.seconds.value > 0"
            type="button"
            @click="sendCode"
          >
            {{
              countdown.seconds.value > 0
                ? t('{n} 秒后重发', { n: countdown.seconds.value })
                : t('发送验证码')
            }}
          </button>
        </span>
      </label>

      <button
        v-if="canPassword || canCode"
        class="sc-btn sc-btn--pri af-submit"
        :disabled="authStore.loginLoading"
        type="submit"
      >
        {{ authStore.loginLoading ? t('正在登录…') : t('登录') }}
      </button>

      <div class="af-links">
        <RouterLink
          v-if="options.reset?.email || options.reset?.sms"
          to="/auth/forget-password"
        >
          {{ t('忘记密码') }}
        </RouterLink>
        <span v-else></span>
        <RouterLink
          v-if="options.register.enabled"
          :to="{ path: '/auth/register', query: carry }"
          >{{ t('注册账号') }}</RouterLink
        >
      </div>
    </template>
  </form>
</template>
