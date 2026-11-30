<!-- 个人中心左栏「安全检查」：缺什么列什么，点一下就去补；全齐了显示「全部完成」 -->
<template>
  <kit-card :body-style="{ padding: '6px 0' }">
    <template #header>
      <div class="pf-chk-head">
        <span>{{ t('安全检查') }}</span>
        <span class="pf-chk-sum">
          {{ missing ? t('{n} 项待完善', { n: missing }) : t('全部完成') }}
        </span>
      </div>
    </template>
    <div
      v-for="it in items"
      :key="it.key"
      class="pf-chk-item"
      :class="{ 'is-todo': !it.ok }"
      @click="!it.ok && emit('action', it.action)"
    >
      <el-icon class="pf-chk-icon" :class="it.ok ? 'is-ok' : 'is-no'">
        <CheckCircleFilled v-if="it.ok" />
        <ExclamationCircleFilled v-else />
      </el-icon>
      <span class="pf-chk-name">{{ it.label }}</span>
      <el-button v-if="!it.ok" link type="primary" size="small">
        {{ it.actionLabel }}
      </el-button>
      <span v-else class="pf-chk-done">{{ t('已完成') }}</span>
    </div>
  </kit-card>
</template>

<script lang="ts" setup>
  import { computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import {
    CheckCircleFilled,
    ExclamationCircleFilled
  } from '@/components/icons';
  import { siteBrand } from '@/utils/site-brand';
  import { isRealNameVerified } from '@/api/smart/finance';
  import type { ProfileCtx } from './use-profile';

  const props = defineProps<{ ctx: ProfileCtx }>();
  const emit = defineEmits<{ (e: 'action', name: string): void }>();
  const { t } = useI18n();

  const items = computed(() => {
    const s = props.ctx.state;
    if (!props.ctx.isTenant) {
      return [
        {
          key: 'pwd',
          label: t('登录密码'),
          ok: true,
          action: 'password',
          actionLabel: ''
        },
        {
          key: 'totp',
          label: t('两步验证'),
          ok: props.ctx.totpEnabled.value,
          action: 'totp',
          actionLabel: t('去开启')
        }
      ];
    }
    const list = [
      {
        key: 'pwd',
        label: t('登录密码'),
        ok: s.hasPassword,
        action: 'password',
        actionLabel: t('去设置')
      },
      {
        key: 'contact',
        label: t('登录手机或邮箱'),
        ok: !!(s.phone || s.email),
        action: 'contact',
        actionLabel: t('去绑定')
      }
    ];
    // 实名只有主账号能做；站点关了实名功能就不提
    if (props.ctx.isOwner.value && siteBrand.features.realname) {
      list.push({
        key: 'real',
        label: t('实名认证'),
        ok: isRealNameVerified(s.tenant.real_name_status),
        action: 'realname',
        actionLabel: t('去认证')
      });
    }
    return list;
  });

  const missing = computed(() => items.value.filter((i) => !i.ok).length);
</script>

<style lang="scss" scoped>
  .pf-chk-head {
    display: flex;
    align-items: baseline;
    gap: 10px;
  }

  .pf-chk-sum {
    font-size: 12px;
    font-weight: normal;
    color: var(--el-text-color-secondary);
  }

  .pf-chk-item {
    display: flex;
    align-items: center;
    gap: 10px;
    padding: 9px 20px;
    font-size: 13px;
    color: var(--el-text-color-regular);

    &.is-todo {
      cursor: pointer;

      &:hover {
        background: var(--el-fill-color-light);
      }
    }
  }

  .pf-chk-icon {
    font-size: 16px;

    &.is-ok {
      color: var(--el-color-success);
    }

    &.is-no {
      color: var(--el-color-warning);
    }
  }

  .pf-chk-name {
    flex: 1;
  }

  .pf-chk-done {
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
</style>
