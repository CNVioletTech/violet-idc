<script lang="ts" setup>
import type { AuthOptions, CaptchaPayload } from '#/api/auth';

import { computed, onMounted, reactive, ref } from 'vue';
import { useRoute } from 'vue-router';

import { resetAllStores } from '@vben/stores';

import { ElMessage } from 'element-plus';

import { ADMIN_LANGS, locale, switchAdminLang, t } from '#/admin/kit/i18n';
import { getAuthOptions } from '#/api/auth';
import { ApiError } from '#/api/request';
import { setAdminEntry } from '#/console/mode';
import { loadSite, site } from '#/console/site';
import { useAuthStore } from '#/store';

import CaptchaBox from './parts/captcha-box.vue';

import './parts/auth.css';

/**
 * 管理员登录。只能从专属入口 /e/<入口码> 进来：入口码随登录请求送到后端校验，
 * 这里不做任何判断（前端的判断拦不住人）。
 * 开了两步验证的账号，第一次提交后后端会要动态码，这时才显示动态码输入框。
 */
const route = useRoute();
const authStore = useAuthStore();

setAdminEntry(String(route.params.entry ?? ''));

const options = ref<AuthOptions | null>(null);
const form = reactive({ password: '', totp: '', username: '' });
const needTotp = ref(false);
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();

/** 后端的「管理员登录要不要人机验证」开关 */
const needCaptcha = computed(() =>
  Boolean((options.value?.captcha as any)?.admin_login),
);

/** 需要动态码 / 动态码不对 */
const TOTP_CODES = new Set([30_033, 30_034]);

async function submit() {
  if (!form.username.trim() || !form.password)
    return ElMessage.warning(t('请输入账号和密码'));
  if (needTotp.value && !/^\d{6}$/.test(form.totp.trim())) {
    return ElMessage.warning(t('请输入 6 位动态码'));
  }
  if (needCaptcha.value && !captcha.value)
    return ElMessage.warning(t('请先完成人机验证'));
  try {
    // 这个标签页之前可能以客户身份登录过，菜单和路由是按客户生成的，先清掉
    resetAllStores();
    await authStore.authLogin({
      password: form.password,
      totpCode: needTotp.value ? form.totp.trim() : undefined,
      username: form.username.trim(),
      via: 'admin',
      ...captcha.value,
    });
  } catch (error) {
    if (error instanceof ApiError && TOTP_CODES.has(error.code))
      needTotp.value = true;
    ElMessage.error((error as Error)?.message || t('登录失败，请稍后再试'));
    // 人机验证的结果是一次性的，失败后换一道
    if (needCaptcha.value) captchaRef.value?.refresh();
  }
}

onMounted(async () => {
  loadSite();
  options.value = await getAuthOptions();
});
</script>

<template>
  <div class="al">
    <form class="al-card af" @submit.prevent="submit">
      <div class="al-brand">
        <img v-if="site.logo" :src="site.logo" alt="" />
        <b>{{ site.name || t('管理后台') }}</b>
        <span>{{ t('管理后台') }}</span>
      </div>
      <h2>{{ t('管理员登录') }}</h2>
      <p class="af-sub">
        {{ t('这个入口只给平台管理员使用，请不要外传。') }}
      </p>

      <label class="af-field">
        <span>{{ t('管理员账号') }}</span>
        <input
          v-model="form.username"
          autocomplete="username"
          class="fm-input"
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
      <label v-if="needTotp" class="af-field">
        <span>{{ t('动态码') }}</span>
        <input
          v-model="form.totp"
          autocomplete="one-time-code"
          class="fm-input"
          inputmode="numeric"
          maxlength="6"
          :placeholder="t('验证器 App 里的 6 位数字')"
        />
      </label>
      <div v-if="options && needCaptcha" class="af-field">
        <span>{{ t('人机验证') }}</span>
        <CaptchaBox
          ref="captchaRef"
          v-model="captcha"
          :config="options.captcha"
        />
      </div>

      <button
        class="sc-btn sc-btn--pri af-submit"
        :disabled="authStore.loginLoading"
        type="submit"
      >
        {{ authStore.loginLoading ? t('正在登录…') : t('登录') }}
      </button>

      <!-- 管理后台可以用英文；选的语言记在这台电脑上，登录后的界面跟着走 -->
      <p class="al-lang">
        <button
          v-for="l in ADMIN_LANGS"
          :key="l.key"
          :class="{ on: locale === l.key }"
          type="button"
          @click="locale === l.key || switchAdminLang(l.key)"
        >
          {{ l.text }}
        </button>
      </p>
    </form>
  </div>
</template>

<style scoped>
.al {
  display: grid;
  place-items: center;
  min-height: 100vh;
  padding: 24px 16px;
  background: hsl(var(--background-deep));
}

.al-card {
  width: 100%;
  max-width: 400px;
  padding: 32px 32px 28px;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 12px;
}

.al-brand {
  display: flex;
  gap: 8px;
  align-items: center;
  margin-bottom: 24px;
  font-size: 15px;
}

.al-brand img {
  width: auto;
  height: 24px;
}

.al-brand span {
  padding: 1px 8px;
  font-size: 12px;
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 10%);
  border-radius: 4px;
}

.al-card h2 {
  font-size: 22px;
}

.al-lang {
  display: flex;
  gap: 4px;
  justify-content: center;
  margin-top: 18px;
  font-size: 12px;
}

.al-lang button {
  padding: 2px 8px;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.al-lang button.on {
  color: hsl(var(--foreground));
  cursor: default;
  background: hsl(var(--muted));
}
</style>
