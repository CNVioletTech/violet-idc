<!-- 个人中心「最近登录记录」：本人最近 20 次；失败不显示具体原因，后台代登录标成「平台代登录」 -->
<template>
  <div v-loading="loading" class="pf-logs">
    <el-empty
      v-if="!loading && !list.length"
      :description="error || t('暂无登录记录')"
      :image-size="64"
    />
    <template v-else>
      <table class="pf-logs-table">
        <thead>
          <tr>
            <th>{{ t('时间') }}</th>
            <th>IP</th>
            <th>{{ t('方式') }}</th>
            <th>{{ t('系统 · 浏览器') }}</th>
            <th>{{ t('结果') }}</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(r, i) in list" :key="i">
            <td class="is-mono">{{ fmtTime(r.created_at) }}</td>
            <td class="is-mono">{{ r.ip }}</td>
            <td><login-way :type="r.login_type" /></td>
            <td>{{ deviceText(r) }}</td>
            <td><login-result :ok="r.result !== 2" /></td>
          </tr>
        </tbody>
      </table>
      <div class="pf-logs-list">
        <div v-for="(r, i) in list" :key="i" class="pf-logs-item">
          <div class="pf-logs-item-a">
            <span class="is-mono">{{ fmtTime(r.created_at) }}</span>
            <login-result :ok="r.result !== 2" />
          </div>
          <div class="pf-logs-item-b">
            {{ r.ip }} ·
            <login-way :type="r.login_type" />
            · {{ deviceText(r) }}
          </div>
        </div>
      </div>
      <div class="pf-logs-foot">
        {{ footText }}
        <el-button link type="primary" @click="emit('change-password')">
          {{ t('修改密码') }}
        </el-button>
      </div>
    </template>
  </div>
</template>

<script lang="ts" setup>
  import { ref, h, computed, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { ElTag, ElTooltip } from 'element-plus';
  import { getMyLoginRecords, type OwnLoginRecord } from '@/api/smart/account';
  import { fmtTime } from '@/api/smart/finance';
  import type { ProfileCtx } from './use-profile';

  const props = defineProps<{ ctx: ProfileCtx }>();
  const emit = defineEmits<{ (e: 'change-password'): void }>();
  const { t } = useI18n();

  const list = ref<OwnLoginRecord[]>([]);
  const loading = ref(false);
  const error = ref('');

  const load = async () => {
    loading.value = true;
    error.value = '';
    try {
      list.value = await getMyLoginRecords();
    } catch (e: any) {
      error.value = e.message || t('加载失败');
    } finally {
      loading.value = false;
    }
  };
  onMounted(load);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) load();
    activatedOnce = true;
  });

  /** 拼成一句再显示：分段插值会在中文标点前后留出空格 */
  const footText = computed(
    () =>
      t('有不认识的登录记录？请立即修改密码') +
      (props.ctx.isTenant ? t('，并联系客服') : '') +
      t('。失败记录不显示具体原因。')
  );

  const deviceText = (r: OwnLoginRecord) =>
    [r.os, r.browser].filter(Boolean).join(' · ') || '—';

  const WAYS: Record<number, string> = {
    0: '密码登录',
    1: '密码 + 两步验证',
    2: '第三方登录',
    4: '验证码登录',
    5: '注册'
  };
  /** 登录方式；后台「以该客户登录」单独标出来，客户能一眼看出哪些会话不是自己开的 */
  const LoginWay = (p: { type: number }) =>
    p.type === 3
      ? h(
          ElTooltip,
          {
            content: t('平台工作人员通过后台以你的身份登录，用于协助处理问题'),
            placement: 'top'
          },
          () =>
            h(
              ElTag,
              { type: 'warning', size: 'small', disableTransitions: true },
              () => t('平台代登录')
            )
        )
      : h('span', t(WAYS[p.type] ?? '其它'));
  LoginWay.props = ['type'];

  const LoginResult = (p: { ok: boolean }) =>
    h('span', { class: ['pf-logs-res', p.ok ? 'is-ok' : 'is-fail'] }, [
      h('i'),
      p.ok ? t('成功') : t('失败')
    ]);
  LoginResult.props = ['ok'];
</script>

<style lang="scss" scoped>
  .pf-logs {
    min-height: 120px;
  }

  .pf-logs-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 13px;

    th {
      padding: 10px 16px;
      text-align: left;
      font-weight: 500;
      white-space: nowrap;
      color: var(--el-text-color-secondary);
      background: var(--el-fill-color-light);
    }

    td {
      padding: 11px 16px;
      white-space: nowrap;
      color: var(--el-text-color-regular);
      border-top: 1px solid var(--el-border-color-lighter);
    }
  }

  .is-mono {
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 12.5px;
  }

  :deep(.pf-logs-res) {
    display: inline-flex;
    align-items: center;
    gap: 6px;

    i {
      width: 6px;
      height: 6px;
      border-radius: 50%;
      background: var(--el-color-success);
    }

    &.is-fail {
      color: var(--el-color-danger);

      i {
        background: var(--el-color-danger);
      }
    }
  }

  .pf-logs-list {
    display: none;
  }

  .pf-logs-item {
    padding: 12px 16px;

    & + & {
      border-top: 1px solid var(--el-border-color-lighter);
    }
  }

  .pf-logs-item-a {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    color: var(--el-text-color-primary);
  }

  .pf-logs-item-b {
    margin-top: 4px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  .pf-logs-foot {
    padding: 12px 20px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    border-top: 1px solid var(--el-border-color-lighter);

    .el-button {
      font-size: 12px;
      vertical-align: baseline;
    }
  }

  @media screen and (max-width: 900px) {
    .pf-logs-table {
      display: none;
    }

    .pf-logs-list {
      display: block;
    }
  }
</style>
