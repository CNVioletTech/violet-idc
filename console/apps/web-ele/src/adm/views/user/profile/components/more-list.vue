<!-- 个人中心「实名与通知」（只有租户端）：实名认证状态、通知偏好入口 -->
<template>
  <div>
    <setting-row
      v-if="siteBrand.features.realname"
      :icon="IdcardOutlined"
      :title="t('实名认证')"
      :status="rnStatus"
      :desc="rnDesc"
    >
      <el-button
        v-if="ctx.isOwner.value || verified"
        :type="verified ? 'default' : 'primary'"
        @click="push('/finance/account')"
      >
        {{
          verified
            ? t('查看')
            : tenant.real_name_status === 2
              ? t('查看进度')
              : t('去认证')
        }}
      </el-button>
    </setting-row>
    <setting-row
      :icon="BellOutlined"
      :title="t('通知偏好')"
      :desc="t('选择续费提醒、到期提醒、工单回复、余额预警等通知的接收方式')"
    >
      <el-button link type="primary" @click="push('/account/notify-prefs')">
        {{ t('去设置') }}
        <el-icon class="el-icon--right"><ArrowRightOutlined /></el-icon>
      </el-button>
    </setting-row>
  </div>
</template>

<script lang="ts" setup>
  import { computed } from 'vue';
  import { useRouter } from 'vue-router';
  import { useI18n } from '#/admin/kit';
  import {
    IdcardOutlined,
    BellOutlined,
    ArrowRightOutlined
  } from '@/components/icons';
  import { siteBrand } from '@/utils/site-brand';
  import { isRealNameVerified } from '@/api/smart/finance';
  import SettingRow from './setting-row.vue';
  import type { ProfileCtx } from './use-profile';

  const props = defineProps<{ ctx: ProfileCtx }>();
  const { t } = useI18n();
  const { push } = useRouter();

  const tenant = computed(() => props.ctx.state.tenant);
  const verified = computed(() =>
    isRealNameVerified(tenant.value.real_name_status)
  );
  const isCompany = computed(() => Number(tenant.value.tenant_type) === 2);

  type TagType = 'primary' | 'success' | 'warning' | 'info' | 'danger';
  const rnStatus = computed<{ text: string; type: TagType }>(() => {
    const st = Number(tenant.value.real_name_status);
    if (st === 1) return { text: t('已实名'), type: 'success' };
    if (st === 2) return { text: t('审核中'), type: 'warning' };
    if (st === 3) return { text: t('认证失败'), type: 'danger' };
    return { text: t('未实名'), type: 'warning' };
  });

  /** 姓名脱敏：保留首字，其余打星（企业名不打） */
  const maskName = (s: string) =>
    !s
      ? ''
      : isCompany.value
        ? s
        : s[0] + '*'.repeat(Math.max(1, s.length - 1));

  const rnDesc = computed(() => {
    if (!verified.value) {
      if (!props.ctx.isOwner.value) return t('实名认证由主账号完成');
      if (Number(tenant.value.real_name_status) === 2)
        return t('资料已提交，正在审核');
      return t('部分产品购买前需要完成实名认证');
    }
    const info: Record<string, any> = tenant.value.real_name_info || {};
    const cert = props.ctx.state.latestCert;
    const kind = isCompany.value ? t('企业认证') : t('个人认证');
    const nm = isCompany.value
      ? info.company_name || tenant.value.company_name || ''
      : maskName(
          info.real_name || cert?.cert_name || tenant.value.contact_name || ''
        );
    // 后端落库前已把证件号换成掩码，这里拿到的就是 37****15 这种
    const no = isCompany.value
      ? info.business_license || tenant.value.business_license || ''
      : info.id_card || cert?.cert_no_mask || '';
    return [kind, nm, no].filter(Boolean).join(' · ');
  });
</script>
