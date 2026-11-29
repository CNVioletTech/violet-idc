<!-- 个人中心左栏顶部：账号概览（首字母头像、用户名、主 / 子账号 / 管理员、实名状态、ID） -->
<template>
  <kit-card :body-style="{ padding: 0 }" class="pf-ov-card">
    <div class="pf-ov">
      <div class="pf-ov-avatar">{{ initial }}</div>
      <div class="pf-ov-name">{{ name }}</div>
      <div class="pf-ov-tags">
        <el-tag
          v-for="tg in tags"
          :key="tg.text"
          :type="tg.type"
          effect="light"
          size="small"
          disable-transitions
        >
          {{ tg.text }}
        </el-tag>
      </div>
      <div class="pf-ov-meta">
        <span v-for="(m, i) in meta" :key="i">{{ m }}</span>
      </div>
    </div>
  </kit-card>
</template>

<script lang="ts" setup>
  import { computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { siteBrand } from '@/utils/site-brand';
  import { fmtTime, isRealNameVerified } from '@/api/smart/finance';
  import { ROLE_LABELS, type ProfileCtx } from './use-profile';

  const props = defineProps<{ ctx: ProfileCtx }>();
  const { t } = useI18n();

  const s = computed(() => props.ctx.state);
  const info = computed(() => props.ctx.info.value);
  const isTenant = props.ctx.isTenant;

  const name = computed(() =>
    isTenant
      ? s.value.username || info.value.username || t('用户')
      : info.value.nickname || info.value.username || t('管理员')
  );
  const initial = computed(() => (name.value[0] || 'U').toUpperCase());

  type TagType = 'primary' | 'success' | 'warning' | 'info' | 'danger';
  const tags = computed(() => {
    const list: { text: string; type: TagType }[] = [];
    if (!isTenant) {
      list.push({ text: t('管理员'), type: 'primary' });
      if (info.value.role) list.push({ text: info.value.role, type: 'info' });
      return list;
    }
    list.push(
      props.ctx.isOwner.value
        ? { text: t('主账号'), type: 'primary' }
        : { text: t('子账号'), type: 'info' }
    );
    if (siteBrand.features.realname && s.value.tenant.id) {
      const st = Number(s.value.tenant.real_name_status);
      if (isRealNameVerified(st))
        list.push({ text: t('已实名'), type: 'success' });
      else if (st === 2) list.push({ text: t('实名审核中'), type: 'warning' });
      else list.push({ text: t('未实名'), type: 'warning' });
    }
    return list;
  });

  const meta = computed(() => {
    if (!isTenant) {
      return [
        `ID ${info.value.userId ?? '-'}`,
        t('用户名 {v}', { v: info.value.username || '-' })
      ];
    }
    const tn = s.value.tenant;
    const out: string[] = [];
    if (props.ctx.isOwner.value) {
      if (tn.id) out.push(t('账户 ID {v}', { v: tn.id }));
      if (tn.name) out.push(t('账户 {v}', { v: tn.name }));
      if (tn.created_at)
        out.push(t('注册于 {v}', { v: fmtTime(tn.created_at) }));
    } else {
      if (tn.name)
        out.push(
          t('所属账户 {v}', {
            v: tn.id ? `${tn.name}（ID ${tn.id}）` : tn.name
          })
        );
      out.push(
        t('角色 {v}', { v: t(ROLE_LABELS[s.value.role] || s.value.role) })
      );
    }
    return out;
  });
</script>

<style lang="scss" scoped>
  .pf-ov-card {
    overflow: hidden;
  }

  .pf-ov {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    padding: 28px 20px 20px;
    text-align: center;
    background: linear-gradient(
      180deg,
      var(--el-color-primary-light-9) 0%,
      var(--el-bg-color-overlay) 70%
    );
  }

  .pf-ov-avatar {
    width: 72px;
    height: 72px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    font-size: 30px;
    font-weight: 600;
    color: #fff;
    background: var(--el-color-primary);
  }

  .pf-ov-name {
    max-width: 100%;
    font-size: 20px;
    font-weight: 600;
    color: var(--el-text-color-primary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .pf-ov-tags {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 6px;
  }

  .pf-ov-meta {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-size: 13px;
    color: var(--el-text-color-secondary);
    word-break: break-all;
  }
</style>
