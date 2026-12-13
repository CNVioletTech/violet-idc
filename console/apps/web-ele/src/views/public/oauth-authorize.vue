<script lang="ts" setup>
import type { AuthorizeParams, OAuthApp } from '#/api/account-extra';

import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { approveAuthorize, getAuthorizeInfo } from '#/api/account-extra';
import { t } from '#/console/i18n';
import { isAdminMode } from '#/console/mode';

/**
 * 第三方应用授权确认页：别的系统用本站账号登录时带着 client_id 等参数跳到这里，登录着的用户点同意或拒绝后跳回去。
 *
 * 不在控制台外壳里，客户和管理员的标签页都可能打开；管理员的标签页上用户端的公共样式不生效，
 * 所以样子全写在自己的 scoped 样式里，两种身份打开是同一个样子。
 */
const route = useRoute();
const router = useRouter();

const loading = ref(false);
const acting = ref<'' | 'approve' | 'deny'>('');
const app = ref<null | OAuthApp>(null);
const scope = ref('');
const errMsg = ref('');

const admin = isAdminMode();

/** 权限的说明；没收录的权限名原样显示 */
const SCOPE_DESC: Record<string, string> = {
  email: '读取你的邮箱地址',
  openid: '获取你的用户标识',
  phone: '读取你的手机号',
  profile: '读取你的昵称与头像',
};

const text = (v: unknown) => (typeof v === 'string' && v ? v : undefined);

const params = computed<AuthorizeParams>(() => ({
  client_id: String(route.query.client_id || ''),
  code_challenge: text(route.query.code_challenge),
  code_challenge_method: text(route.query.code_challenge_method),
  redirect_uri: String(route.query.redirect_uri || ''),
  response_type: String(route.query.response_type || 'code'),
  scope: text(route.query.scope),
  state: text(route.query.state),
}));

const scopeList = computed(() =>
  (scope.value || params.value.scope || 'profile')
    .split(/[\s,]+/)
    .filter(Boolean),
);

const redirectHost = computed(() => {
  try {
    return new URL(params.value.redirect_uri).host;
  } catch {
    return params.value.redirect_uri || '-';
  }
});

onMounted(async () => {
  if (!params.value.client_id || !params.value.redirect_uri) {
    errMsg.value = t('缺少 client_id 或 redirect_uri 参数');
    return;
  }
  loading.value = true;
  try {
    const d = await getAuthorizeInfo(params.value);
    app.value = d.app;
    scope.value = d.scope || '';
  } catch (error) {
    // 后端给的原因（比如「无效的客户端」）写在页面上
    errMsg.value = error instanceof Error ? error.message : '';
  } finally {
    loading.value = false;
  }
});

async function decide(approved: boolean) {
  if (acting.value) return;
  acting.value = approved ? 'approve' : 'deny';
  try {
    const url = await approveAuthorize(params.value, approved);
    if (!url) throw new Error('no redirect');
    // 带着授权码（或「用户拒绝」）跳回第三方
    window.location.href = url;
  } catch {
    /* 原因已由请求层提示；留在这一页可以再点 */
    acting.value = '';
  }
}
</script>

<template>
  <div class="oa-page">
    <main class="oa-card">
      <p v-if="loading" class="oa-loading">{{ t('加载中…') }}</p>

      <template v-else-if="app">
        <div class="oa-head">
          <img v-if="app.icon" alt="" class="oa-icon" :src="app.icon" />
          <span v-else aria-hidden="true" class="oa-icon">
            {{ (app.name || '?').slice(0, 1) }}
          </span>
          <div>
            <h1>{{ app.name }}</h1>
            <p>{{ t('请求访问你的账号') }}</p>
          </div>
        </div>
        <p v-if="app.description" class="oa-desc">{{ app.description }}</p>

        <div class="oa-scopes">
          <p>{{ t('授权后该应用将获得以下权限：') }}</p>
          <ul>
            <li v-for="s in scopeList" :key="s">
              {{ SCOPE_DESC[s] ? t(SCOPE_DESC[s]!) : s }}
            </li>
          </ul>
        </div>

        <p v-if="admin" class="oa-note oa-note--warn">
          {{
            t(
              '当前以管理员身份登录，授权需要用户账号，请退出后用用户账号登录',
            )
          }}
        </p>
        <p class="oa-note">
          {{ t('授权后将跳转回 {host}', { host: redirectHost }) }}
        </p>

        <div class="oa-actions">
          <button
            class="oa-btn"
            :disabled="!!acting"
            type="button"
            @click="decide(false)"
          >
            {{ t('拒绝') }}
          </button>
          <button
            class="oa-btn oa-btn--pri"
            :disabled="!!acting"
            type="button"
            @click="decide(true)"
          >
            {{ t('同意授权') }}
          </button>
        </div>
      </template>

      <div v-else class="oa-bad">
        <span aria-hidden="true" class="oa-bad-mark">!</span>
        <h1>{{ t('无效的授权请求') }}</h1>
        <p>{{ errMsg || t('缺少必要参数或应用不存在') }}</p>
        <button class="oa-btn" type="button" @click="router.push('/')">
          {{ t('返回首页') }}
        </button>
      </div>
    </main>
  </div>
</template>

<style scoped>
/* 颜色都写在这一页自己身上，不靠外面的主题变量：客户和管理员的标签页打开是同一个样子 */
.oa-page {
  --oa-text: rgb(0 0 0 / 88%);
  --oa-text-2: rgb(0 0 0 / 55%);
  --oa-line: #d9d9d9;
  --oa-primary: hsl(var(--primary, 228 82% 55%));

  box-sizing: border-box;
  display: flex;
  align-items: center;
  justify-content: center;
  min-height: 100vh;
  padding: 20px 16px;
  font-size: 14px;
  line-height: 1.5715;
  color: var(--oa-text);
  background: #f5f5f5;
}

.oa-card {
  box-sizing: border-box;
  width: 440px;
  max-width: 100%;
  min-height: 200px;
  padding: 24px;
  background: #fff;
  border-radius: 2px;
  box-shadow:
    0 1px 2px 0 rgb(0 0 0 / 3%),
    0 1px 6px -1px rgb(0 0 0 / 2%),
    0 2px 4px 0 rgb(0 0 0 / 2%);
}

.oa-loading {
  padding: 64px 0;
  color: var(--oa-text-2);
  text-align: center;
}

.oa-head {
  display: flex;
  gap: 14px;
  align-items: center;
}

.oa-icon {
  display: grid;
  flex: none;
  place-items: center;
  width: 56px;
  height: 56px;
  font-size: 24px;
  color: #fff;
  object-fit: cover;
  background: rgb(0 0 0 / 25%);
  border-radius: 2px;
}

.oa-head h1 {
  margin: 0;
  font-size: 18px;
  font-weight: 600;
  overflow-wrap: anywhere;
}

.oa-head p {
  margin: 0;
  font-size: 13px;
  color: var(--oa-text-2);
}

.oa-desc {
  margin: 12px 0 0;
  font-size: 13px;
  color: var(--oa-text-2);
  overflow-wrap: anywhere;
}

.oa-scopes {
  padding: 12px 16px;
  margin: 16px 0;
  font-size: 13px;
  border: 1px solid #f0f0f0;
  border-radius: 2px;
}

.oa-scopes p {
  margin: 0 0 6px;
  color: var(--oa-text-2);
}

.oa-scopes ul {
  padding-left: 18px;
  margin: 0;
  list-style: disc;
}

.oa-scopes li {
  line-height: 1.9;
}

.oa-note {
  padding: 8px 12px;
  margin: 0 0 10px;
  overflow-wrap: anywhere;
  background: #e6f4ff;
  border: 1px solid #91caff;
  border-radius: 2px;
}

.oa-note--warn {
  background: #fffbe6;
  border-color: #ffe58f;
}

.oa-actions {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 16px;
}

.oa-btn {
  height: 40px;
  padding: 0 16px;
  font-size: 16px;
  color: var(--oa-text);
  cursor: pointer;
  background: #fff;
  border: 1px solid var(--oa-line);
  border-radius: 2px;
  box-shadow: 0 2px 0 rgb(0 0 0 / 2%);
  transition:
    color 0.2s,
    border-color 0.2s,
    opacity 0.2s;
}

.oa-btn:hover:not(:disabled) {
  color: var(--oa-primary);
  border-color: var(--oa-primary);
}

.oa-btn--pri,
.oa-btn--pri:hover:not(:disabled) {
  color: #fff;
  background: var(--oa-primary);
  border-color: var(--oa-primary);
}

.oa-btn--pri:hover:not(:disabled) {
  opacity: 0.85;
}

.oa-btn:disabled {
  cursor: not-allowed;
  opacity: 0.55;
}

.oa-bad {
  padding: 16px 0 8px;
  text-align: center;
}

.oa-bad-mark {
  display: inline-grid;
  place-items: center;
  width: 56px;
  height: 56px;
  font-size: 30px;
  font-weight: 600;
  color: #fff;
  background: #ff4d4f;
  border-radius: 50%;
}

.oa-bad h1 {
  margin: 16px 0 4px;
  font-size: 20px;
  font-weight: 600;
}

.oa-bad p {
  margin: 0 0 20px;
  color: var(--oa-text-2);
  overflow-wrap: anywhere;
}

@media (width <= 480px) {
  .oa-actions {
    flex-direction: column-reverse;
  }
}
</style>
