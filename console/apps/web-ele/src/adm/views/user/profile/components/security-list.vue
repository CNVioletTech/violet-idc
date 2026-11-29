<!-- 个人中心「账号安全」：登录密码、登录手机、登录邮箱（租户端）；登录密码、两步验证（管理端） -->
<template>
  <div>
    <template v-if="ctx.isTenant">
      <setting-row
        :icon="LockOutlined"
        :title="t('登录密码')"
        :status="
          s.hasPassword
            ? { text: t('已设置'), type: 'success' }
            : { text: t('未设置'), type: 'warning' }
        "
        :desc="
          s.hasPassword
            ? t('用于账号密码登录，建议定期更换')
            : t('你目前只能用验证码登录。设置密码后两种方式都能用')
        "
      >
        <el-button
          :type="s.hasPassword ? 'default' : 'primary'"
          @click="emit('action', 'password')"
        >
          {{ s.hasPassword ? t('修改') : t('设置') }}
        </el-button>
      </setting-row>
      <setting-row
        :icon="MobileOutlined"
        :title="t('登录手机')"
        :status="
          s.phone
            ? { text: t('已绑定'), type: 'success' }
            : { text: t('未绑定'), type: 'info' }
        "
        :desc="
          s.phone
            ? `${s.phone} · ${t('可用于短信验证码登录、找回密码')}`
            : t('绑定后可用短信验证码登录、找回密码')
        "
      >
        <el-button
          :type="!s.phone && !s.email ? 'primary' : 'default'"
          @click="emit('action', 'phone')"
        >
          {{ s.phone ? t('更换') : t('绑定') }}
        </el-button>
      </setting-row>
      <setting-row
        :icon="MailOutlined"
        :title="t('登录邮箱')"
        :status="
          s.email
            ? { text: t('已绑定'), type: 'success' }
            : { text: t('未绑定'), type: 'info' }
        "
        :desc="
          s.email
            ? `${s.email} · ${t('可用于邮件验证码登录、找回密码')}`
            : t('绑定后可用邮件验证码登录、找回密码')
        "
      >
        <el-button @click="emit('action', 'email')">
          {{ s.email ? t('更换') : t('绑定') }}
        </el-button>
      </setting-row>
    </template>

    <template v-else>
      <setting-row
        :icon="LockOutlined"
        :title="t('登录密码')"
        :status="{ text: t('已设置'), type: 'success' }"
        :desc="
          selfPasswordOff
            ? t('本站已关闭管理员自助修改密码，需要改密码请联系超级管理员重置')
            : t('用于登录管理后台，建议定期更换')
        "
      >
        <el-button
          :disabled="selfPasswordOff"
          @click="emit('action', 'password')"
        >
          {{ t('修改') }}
        </el-button>
      </setting-row>
      <setting-row
        :icon="ProtectOutlined"
        :title="t('两步验证')"
        :status="
          ctx.totpEnabled.value
            ? { text: t('已开启'), type: 'success' }
            : { text: t('未开启'), type: 'warning' }
        "
        :desc="
          ctx.totpEnabled.value
            ? t('登录时需要输入身份验证器中的 6 位动态码')
            : t('开启后，登录时除了密码还要输入身份验证器中的 6 位动态码')
        "
      >
        <el-button
          v-if="!ctx.totpEnabled.value"
          type="primary"
          @click="emit('action', 'totp')"
        >
          {{ t('开启') }}
        </el-button>
      </setting-row>
    </template>
  </div>
</template>

<script lang="ts" setup>
  import { computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import {
    LockOutlined,
    MobileOutlined,
    MailOutlined,
    ProtectOutlined
  } from '@/components/icons';
  import SettingRow from './setting-row.vue';
  import type { ProfileCtx } from './use-profile';

  const props = defineProps<{ ctx: ProfileCtx }>();
  const emit = defineEmits<{ (e: 'action', name: string): void }>();
  const { t } = useI18n();

  const s = computed(() => props.ctx.state);
  /** 后台把管理员自助改密关了（auth.admin_self_password） */
  const selfPasswordOff = computed(
    () => s.value.options?.admin?.self_password === false
  );
</script>
