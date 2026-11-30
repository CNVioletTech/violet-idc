<!--
  个人中心（用户端主账号 / 子账号、管理员共用）。

  双栏：左栏固定（账号概览、安全检查、目录），右栏按区块排——
  基本资料、账号安全、实名与通知（仅用户端）、最近登录记录。
  原来右上角头像菜单里的「修改密码」「两步验证」都并到「账号安全」里了。

  兼容老链接：?type=account 打开改密 / 设置密码弹窗，?type=contact 滚到账号安全，
  ?type=notify 跳到「账户中心 › 通知偏好」。
-->
<template>
  <kit-page :multi-card="false">
    <div class="pf">
      <aside class="pf-side">
        <profile-overview :ctx="ctx" />
        <security-check :ctx="ctx" @action="onAction" />
        <kit-card class="pf-nav" :body-style="{ padding: '6px' }">
          <a
            v-for="n in nav"
            :key="n.id"
            class="pf-nav-item"
            @click="scrollTo(n.id)"
          >
            <el-icon><ArrowRightOutlined /></el-icon>
            {{ n.label }}
          </a>
        </kit-card>
      </aside>

      <main class="pf-main">
        <kit-card id="pf-base" :body-style="{ padding: 0 }">
          <template #header>
            <section-head
              :title="t('基本资料')"
              :sub="
                ctx.isTenant
                  ? t('账户资料与接收通知的联系方式')
                  : t('管理员个人资料')
              "
            />
          </template>
          <user-form
            :data="ctx.info.value"
            :readonly="ctx.isTenant && state.loaded && !ctx.canEditTenant.value"
            @done="ctx.reloadTenant()"
          />
        </kit-card>

        <kit-card id="pf-security" :body-style="{ padding: 0 }">
          <template #header>
            <section-head
              :title="t('账号安全')"
              :sub="
                ctx.isTenant ? t('登录方式与找回密码') : t('登录密码与两步验证')
              "
            />
          </template>
          <security-list :ctx="ctx" @action="onAction" />
        </kit-card>

        <kit-card v-if="ctx.isTenant" id="pf-more" :body-style="{ padding: 0 }">
          <template #header>
            <section-head :title="t('实名与通知')" />
          </template>
          <more-list :ctx="ctx" />
        </kit-card>

        <kit-card id="pf-logins" :body-style="{ padding: 0 }">
          <template #header>
            <section-head
              :title="t('最近登录记录')"
              :sub="t('仅显示本账号最近 20 次')"
            />
          </template>
          <login-records :ctx="ctx" @change-password="onAction('password')" />
        </kit-card>
      </main>
    </div>

    <password-dialog
      v-model="dlg.password"
      :has-password="state.hasPassword"
      @password-set="state.hasPassword = true"
      @bind="onAction('contact')"
    />
    <contact-dialog
      v-if="ctx.isTenant"
      v-model="dlg.contact"
      :channel="contactChannel"
      :current="contactChannel === 'sms' ? state.phone : state.email"
      :options="state.options"
      @done="ctx.reloadContact()"
    />
    <totp-dialog
      v-if="!ctx.isTenant"
      v-model="dlg.totp"
      @done="userStore.fetchUserInfo()"
    />
  </kit-page>
</template>

<script lang="ts" setup>
  import {
    reactive,
    ref,
    computed,
    h,
    onMounted,
    onActivated,
    watch,
    nextTick
  } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import { useI18n } from '#/admin/kit';
  import { ArrowRightOutlined } from '@/components/icons';
  import { useUserStore } from '@/store/modules/user';
  import { useProfile } from './components/use-profile';
  import ProfileOverview from './components/profile-overview.vue';
  import SecurityCheck from './components/security-check.vue';
  import SecurityList from './components/security-list.vue';
  import MoreList from './components/more-list.vue';
  import LoginRecords from './components/login-records.vue';
  import UserForm from './components/user-form.vue';
  import PasswordDialog from './components/password-dialog.vue';
  import ContactDialog from './components/contact-dialog.vue';
  import TotpDialog from './components/totp-dialog.vue';

  defineOptions({ name: 'UserProfile' });

  const { t } = useI18n();
  const route = useRoute();
  const { push, replace } = useRouter();
  const userStore = useUserStore();

  const ctx = useProfile();
  const state = ctx.state;

  /** 区块标题：标题 + 一行灰字说明 */
  const SectionHead = (p: { title: string; sub?: string }) =>
    h('div', { class: 'pf-head' }, [
      h('span', { class: 'pf-head-title' }, p.title),
      p.sub ? h('span', { class: 'pf-head-sub' }, p.sub) : null
    ]);
  SectionHead.props = ['title', 'sub'];

  const nav = computed(() => {
    const list = [
      { id: 'pf-base', label: t('基本资料') },
      { id: 'pf-security', label: t('账号安全') }
    ];
    if (ctx.isTenant) list.push({ id: 'pf-more', label: t('实名与通知') });
    list.push({ id: 'pf-logins', label: t('最近登录记录') });
    return list;
  });
  const scrollTo = (id: string) =>
    document
      .getElementById(id)
      ?.scrollIntoView({ behavior: 'smooth', block: 'start' });

  /* ---------- 弹窗 ---------- */
  const dlg = reactive({ password: false, contact: false, totp: false });
  const contactChannel = ref<'sms' | 'email'>('sms');

  const onAction = (name: string) => {
    switch (name) {
      case 'password':
        dlg.contact = false;
        dlg.password = true;
        break;
      case 'phone':
      case 'email':
        dlg.password = false;
        contactChannel.value = name === 'phone' ? 'sms' : 'email';
        dlg.contact = true;
        break;
      case 'contact': {
        // 「绑定手机或邮箱」：站点没开短信、只开了邮箱时直接打开邮箱绑定，
        // 不然弹出来的手机绑定框发不了验证码
        const reg = state.options?.register;
        onAction(
          reg && !reg.sms_available && reg.email_available ? 'email' : 'phone'
        );
        break;
      }
      case 'totp':
        dlg.totp = true;
        break;
      case 'realname':
        push('/finance/account');
        break;
    }
  };

  /* ---------- 加载 ---------- */
  onMounted(async () => {
    await ctx.load();
    handleQuery();
  });
  // keep-alive 页签切回来重拉（在账户与实名页做完认证回来要能看到）
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) ctx.load();
    activatedOnce = true;
  });
  // 管理员资料保存后 store 会刷新，用户名 / 手机等跟着变
  watch(
    () => userStore.info,
    () => {
      if (!ctx.isTenant) ctx.reloadContact();
    }
  );

  /** 老链接 ?type=xxx（原来的页签名） */
  const handleQuery = () => {
    const type = [route.query.type].flat()[0];
    if (!type) return;
    if (type === 'notify') {
      replace('/account/notify-prefs');
      return;
    }
    if (type === 'account') onAction('password');
    if (type === 'contact' || type === 'account') {
      nextTick(() => scrollTo('pf-security'));
    }
  };
</script>

<style lang="scss" scoped>
  .pf {
    display: grid;
    grid-template-columns: 300px minmax(0, 1fr);
    gap: 16px;
    align-items: start;
    max-width: 1200px;
    margin: 0 auto;
  }

  .pf-side {
    position: sticky;
    top: 16px;
    display: flex;
    flex-direction: column;
    gap: 16px;

    :deep(.kit-card) {
      margin-bottom: 0;
    }
  }

  .pf-main {
    display: flex;
    flex-direction: column;
    gap: 16px;
    min-width: 0;

    :deep(.kit-card) {
      margin-bottom: 0;
      scroll-margin-top: 16px;
    }
  }

  :deep(.pf-head) {
    display: flex;
    align-items: baseline;
    flex-wrap: wrap;
    gap: 4px 10px;
  }

  :deep(.pf-head-sub) {
    font-size: 12px;
    font-weight: normal;
    color: var(--el-text-color-secondary);
  }

  .pf-nav-item {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 12px;
    border-radius: 6px;
    font-size: 13px;
    color: var(--el-text-color-regular);
    cursor: pointer;
    text-decoration: none;

    &:hover {
      color: var(--el-color-primary);
      background: var(--el-fill-color-light);
    }
  }

  @media screen and (max-width: 992px) {
    .pf {
      grid-template-columns: minmax(0, 1fr);
    }

    .pf-side {
      position: static;
    }

    .pf-nav {
      display: none;
    }
  }
</style>
