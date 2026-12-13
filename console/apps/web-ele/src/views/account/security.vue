<script lang="ts" setup>
import type { LoginRecord, Me } from '#/api/account';

import { computed, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import { changePassword, getMe, listLoginRecords } from '#/api/account';
import { t } from '#/console/i18n';
import { useTabPage } from '#/console/tab-cache';
import { useAuthStore } from '#/store';
import { fmtDate } from '#/views/instance/parts/shared';

import ContactDialog from './contact-dialog.vue';

/**
 * 安全设置：登录密码、登录手机、登录邮箱，以及最近的登录记录。
 * 有密码的可以直接改密码；没有密码的（验证码注册、第三方登录来的）先收验证码再设置。
 * 绑定、更换登录手机和登录邮箱要给新的手机或邮箱发验证码。
 */
const authStore = useAuthStore();
const loading = ref(true);
const me = ref<Me | null>(null);
const records = ref<LoginRecord[]>([]);

const dialog = ref(false);
const contactOpen = ref(false);
const contactKind = ref<'email' | 'password' | 'sms'>('sms');
function openContact(kind: 'email' | 'password' | 'sms') {
  contactKind.value = kind;
  contactOpen.value = true;
}
async function reloadMe() {
  try {
    me.value = await getMe();
  } catch {
    /* 保持原样 */
  }
}
const busy = ref(false);
const form = reactive({ again: '', next: '', old: '' });

const problem = computed(() => {
  if (!form.old) return t('请输入当前密码');
  if (form.next.length < 8) return t('新密码至少 8 位');
  if (!/[a-z]/i.test(form.next) || !/\d/.test(form.next))
    return t('新密码要同时有字母和数字');
  if (form.next === form.old) return t('新密码不能和当前密码一样');
  if (form.again !== form.next) return t('两次输入的新密码不一致');
  return '';
});

function openDialog() {
  Object.assign(form, { again: '', next: '', old: '' });
  dialog.value = true;
}

async function submit() {
  if (problem.value) {
    ElMessage.warning(problem.value);
    return;
  }
  busy.value = true;
  try {
    await changePassword(form.old, form.next);
    dialog.value = false;
    // 改完密码后端会立刻让当前登录失效。留在页面上的话，后面的请求一个个报错却不会跳登录页，
    // 所以这里主动退出，回登录页用新密码重新登录
    ElMessage.success(t('密码已修改，请用新密码重新登录'));
    setTimeout(() => authStore.logout(false), 800);
  } catch {
    /* 当前密码不对等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

/** 取值见后端 login_audit_service（login_records.login_type）。留着中文原文，显示时包 t() */
const LOGIN_TYPE: Record<number, string> = {
  0: '密码',
  1: '密码 + 两步验证',
  2: '第三方登录',
  3: '平台代登录',
  4: '验证码',
  5: '注册',
};

onMounted(async () => {
  const [m, r] = await Promise.allSettled([getMe(), listLoginRecords()]);
  me.value = m.status === 'fulfilled' ? m.value : null;
  records.value = r.status === 'fulfilled' ? r.value : [];
  loading.value = false;
});

// 切回页签时悄悄重取：登录记录、绑定的手机邮箱可能变了。取不到就留着原来的；开着的弹窗不动
useTabPage(async () => {
  const [m, r] = await Promise.allSettled([getMe(), listLoginRecords()]);
  if (m.status === 'fulfilled') me.value = m.value;
  if (r.status === 'fulfilled') records.value = r.value;
});
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>{{ t('安全设置') }}</h1>
    </header>

    <section class="sc-card pg-sec">
      <h2>{{ t('账号保护') }}</h2>
      <div>
        <div class="st-row">
          <div>
            <b>{{ t('登录密码') }}</b>
            <div class="st-desc">
              {{ t('定期更换，不要和别的网站用同一个。') }}
            </div>
          </div>
          <span :class="me?.has_password ? 'st-ok' : 'st-todo'">
            {{ me?.has_password ? t('已设置') : t('未设置') }}
          </span>
          <button
            v-if="me?.has_password"
            class="sc-btn sc-btn--sm"
            type="button"
            @click="openDialog"
          >
            {{ t('修改') }}
          </button>
          <button
            v-else
            class="sc-btn sc-btn--sm"
            type="button"
            @click="openContact('password')"
          >
            {{ t('设置') }}
          </button>
        </div>
        <div class="st-row">
          <div>
            <b>{{ t('登录手机') }}</b>
            <div class="st-desc">{{ t('用于验证码登录和找回密码。') }}</div>
          </div>
          <span :class="me?.phone ? 'st-ok' : 'st-todo'">{{
            me?.phone || t('未绑定')
          }}</span>
          <button
            class="sc-btn sc-btn--sm"
            type="button"
            @click="openContact('sms')"
          >
            {{ me?.phone ? t('更换') : t('绑定') }}
          </button>
        </div>
        <div class="st-row">
          <div>
            <b>{{ t('登录邮箱') }}</b>
            <div class="st-desc">{{ t('用于验证码登录和找回密码。') }}</div>
          </div>
          <span :class="me?.email ? 'st-ok' : 'st-todo'">{{
            me?.email || t('未绑定')
          }}</span>
          <button
            class="sc-btn sc-btn--sm"
            type="button"
            @click="openContact('email')"
          >
            {{ me?.email ? t('更换') : t('绑定') }}
          </button>
        </div>
      </div>
    </section>

    <section class="sc-card pg-sec">
      <h2>{{ t('最近登录') }}</h2>
      <div v-if="records.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 680px">
          <thead>
            <tr>
              <th>{{ t('时间') }}</th>
              <th>{{ t('结果') }}</th>
              <th>{{ t('方式') }}</th>
              <th>IP</th>
              <th>{{ t('设备') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, i) in records" :key="i">
              <td class="c-main">{{ fmtDate(r.created_at, true) }}</td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="r.result === 1 ? 'sc-hint--auto' : 'sc-hint--expired'"
                >
                  {{ r.result === 1 ? t('成功') : t('失败') }}
                </span>
              </td>
              <td :data-label="t('方式')">
                <span>{{ t(LOGIN_TYPE[r.login_type] ?? '其他') }}</span>
              </td>
              <td class="sc-mono" data-label="IP">
                <span>{{ r.ip }}</span>
              </td>
              <td :data-label="t('设备')">
                <span>{{
                  [r.os, r.browser].filter(Boolean).join(t('，')) || t('未知')
                }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">{{ t('还没有登录记录。') }}</p>
      <p class="sec-note">
        {{ t('只显示最近 20 次。看到不是你本人的登录，请马上修改密码。') }}
      </p>
    </section>

    <ContactDialog v-model="contactOpen" :kind="contactKind" @done="reloadMe" />

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="t('修改登录密码')"
      width="440px"
    >
      <form @submit.prevent="submit">
        <div class="fm-row sec-form">
          <label for="pw-old">{{ t('当前密码') }}</label>
          <input
            id="pw-old"
            v-model="form.old"
            autocomplete="current-password"
            class="fm-input"
            type="password"
          />
        </div>
        <div class="fm-row sec-form">
          <label for="pw-new">{{ t('新密码') }}</label>
          <div>
            <input
              id="pw-new"
              v-model="form.next"
              autocomplete="new-password"
              class="fm-input"
              type="password"
            />
            <p class="fm-hint">{{ t('至少 8 位，同时有字母和数字。') }}</p>
          </div>
        </div>
        <div class="fm-row sec-form">
          <label for="pw-again">{{ t('再输一次') }}</label>
          <input
            id="pw-again"
            v-model="form.again"
            autocomplete="new-password"
            class="fm-input"
            type="password"
          />
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('修改密码') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
.sec-note {
  padding: 10px 16px 14px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.sec-form {
  grid-template-columns: 84px 1fr;
}

/* 英文标签长（Current password）：弹窗里标签放到输入框上面 */
html[lang^='en'] .sec-form {
  grid-template-columns: 1fr;
  gap: 4px;
}

@media (width <= 640px) {
  .sec-form {
    grid-template-columns: 1fr;
  }

  .sec-note {
    border-top: 1px solid var(--sc-split);
  }
}
</style>
