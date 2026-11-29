<!-- OAuth2 授权同意页：第三方应用携 client_id 等参数跳转至此，登录用户确认后回跳 -->
<template>
  <div class="oauth-wrapper">
    <kit-card shadow="always" class="oauth-card">
      <div v-loading="loading" style="min-height: 200px">
        <template v-if="app">
          <div class="oauth-head">
            <el-avatar :size="56" :src="app.icon || undefined" shape="square">
              {{ (app.name || '?').slice(0, 1) }}
            </el-avatar>
            <div>
              <div class="oauth-title">{{ app.name }}</div>
              <kit-text type="placeholder" size="sm">请求访问你的账号</kit-text>
            </div>
          </div>
          <kit-text v-if="app.description" type="secondary" size="sm" style="display: block; margin: 12px 0">
            {{ app.description }}
          </kit-text>
          <div class="oauth-scopes">
            <div class="oauth-scopes-title">授权后该应用将获得以下权限：</div>
            <ul>
              <li v-for="s in scopeList" :key="s">{{ SCOPE_DESC[s] || s }}</li>
            </ul>
          </div>
          <el-alert
            v-if="isAdminMode"
            type="warning"
            :closable="false"
            title="当前以管理员身份登录，授权需要用户账号，请退出后用用户账号登录"
            style="margin-bottom: 10px"
          />
          <el-alert
            type="info"
            :closable="false"
            :title="`授权后将跳转回 ${redirectHost}`"
            style="margin-bottom: 16px"
          />
          <div class="oauth-actions">
            <el-button size="large" :loading="acting === 'deny'" @click="decide(false)">拒绝</el-button>
            <el-button size="large" type="primary" :loading="acting === 'approve'" @click="decide(true)">
              同意授权
            </el-button>
          </div>
        </template>
        <el-result
          v-else-if="!loading"
          icon="error"
          title="无效的授权请求"
          :sub-title="errMsg || '缺少必要参数或应用不存在'"
        >
          <template #extra>
            <el-button @click="router.push('/')">返回首页</el-button>
          </template>
        </el-result>
      </div>
    </kit-card>
  </div>
</template>

<script setup lang="ts">
  import { getLoginMode } from '@/utils/login-mode';
  import { ref, computed, onMounted } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import {
    getAuthorizeInfo,
    approveAuthorize,
    type AuthorizeParams,
    type OAuthAppInfo
  } from '@/api/smart/oauth';

  defineOptions({ name: 'OAuthAuthorize' });

  const route = useRoute();
  const router = useRouter();

  const loading = ref(false);
  const acting = ref<'' | 'approve' | 'deny'>('');
  const app = ref<OAuthAppInfo | null>(null);
  const scope = ref('');
  const errMsg = ref('');

  const isAdminMode = getLoginMode() === 'admin';

  const SCOPE_DESC: Record<string, string> = {
    openid: '获取你的用户标识',
    profile: '读取你的昵称与头像',
    email: '读取你的邮箱地址',
    phone: '读取你的手机号'
  };

  const params = computed<AuthorizeParams>(() => ({
    client_id: String(route.query.client_id || ''),
    redirect_uri: String(route.query.redirect_uri || ''),
    response_type: String(route.query.response_type || 'code'),
    scope: (route.query.scope as string) || undefined,
    state: (route.query.state as string) || undefined,
    code_challenge: (route.query.code_challenge as string) || undefined,
    code_challenge_method: (route.query.code_challenge_method as string) || undefined
  }));

  const scopeList = computed(() =>
    (scope.value || params.value.scope || 'profile').split(/[\s,]+/).filter(Boolean)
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
      errMsg.value = '缺少 client_id 或 redirect_uri 参数';
      return;
    }
    loading.value = true;
    try {
      const d = await getAuthorizeInfo(params.value);
      app.value = d.app;
      scope.value = d.scope || '';
    } catch (e: any) {
      errMsg.value = e.message || '';
    } finally {
      loading.value = false;
    }
  });

  const decide = (approved: boolean) => {
    acting.value = approved ? 'approve' : 'deny';
    approveAuthorize(params.value, approved)
      .then((redirectUrl) => {
        // 携 code(或 access_denied) 回跳第三方
        window.location.href = redirectUrl;
      })
      .catch((e: Error) => {
        KitMessage.error(e.message || '操作失败');
        acting.value = '';
      });
  };
</script>

<style lang="scss" scoped>
  .oauth-wrapper {
    min-height: 100vh;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 20px;
    box-sizing: border-box;
    background: var(--el-fill-color-lighter);
  }
  .oauth-card {
    width: 440px;
    max-width: 100%;
  }
  .oauth-head {
    display: flex;
    align-items: center;
    gap: 14px;
  }
  .oauth-title {
    font-size: 18px;
    font-weight: 600;
  }
  .oauth-scopes {
    margin: 8px 0 16px;
    padding: 12px 16px;
    border-radius: 8px;
    background: var(--el-fill-color-light);
    font-size: 13px;

    .oauth-scopes-title {
      color: var(--el-text-color-secondary);
      margin-bottom: 6px;
    }
    ul {
      margin: 0;
      padding-left: 18px;
      li { line-height: 1.9; }
    }
  }
  .oauth-actions {
    display: flex;
    justify-content: flex-end;
    gap: 10px;
  }
</style>
