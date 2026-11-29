<script lang="ts" setup>
import type { Me, Tenant } from '#/api/account';

import { computed, onMounted, reactive, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  getMe,
  getMyRole,
  getTenant,
  MEMBER_ROLE,
  updateTenant,
} from '#/api/account';
import { featureOn } from '#/console/site';

/**
 * 基本信息：账号概览 + 联系资料。
 * 联系手机 / 邮箱是接收通知用的（续费提醒、工单回复发到这里），
 * 和「安全设置」里用来登录、找回密码的登录手机 / 邮箱是两回事。
 */
const loading = ref(true);
const me = ref<Me | null>(null);
const tenant = ref<null | Tenant>(null);
const role = ref('owner');
const saving = ref(false);
const form = reactive({
  contact_email: '',
  contact_name: '',
  contact_phone: '',
  name: '',
});

const REAL_NAME: Record<number, { ok: boolean; text: string }> = {
  0: { ok: false, text: '未实名' },
  1: { ok: true, text: '已实名' },
  2: { ok: false, text: '审核中' },
  3: { ok: false, text: '未通过' },
};
const realName = computed(
  () => REAL_NAME[me.value?.real_name_status ?? 0] ?? REAL_NAME[0]!,
);
const initial = computed(() =>
  (me.value?.nickname || me.value?.username || '?').charAt(0).toUpperCase(),
);
/** 主账号和管理员子账号能改资料，财务和只读只能看 */
const canEdit = computed(
  () => role.value === 'owner' || role.value === 'admin',
);
const roleText = computed(() =>
  role.value === 'owner'
    ? '主账号'
    : `子账号（${MEMBER_ROLE[role.value]?.text ?? role.value}）`,
);

const EMAIL = /^[\w.%+-]+@[\w.-]+\.[a-z]{2,}$/i;
const PHONE = /^(?:1[3-9]\d{9}|\+\d{8,15})$/;
const problems = computed(() => ({
  email:
    form.contact_email.trim() && !EMAIL.test(form.contact_email.trim())
      ? '邮箱格式不对'
      : '',
  name: form.name.trim() ? '' : '名称不能为空',
  phone:
    form.contact_phone.trim() &&
    !PHONE.test(form.contact_phone.replaceAll(/[\s-]/g, ''))
      ? '手机号格式不对'
      : '',
}));
const valid = computed(() => Object.values(problems.value).every((p) => !p));

function fill(t: null | Tenant) {
  form.name = t?.name ?? '';
  form.contact_name = t?.contact_name ?? '';
  form.contact_phone = t?.contact_phone ?? '';
  form.contact_email = t?.contact_email ?? '';
}

async function load() {
  loading.value = true;
  const [m, t, r] = await Promise.allSettled([
    getMe(),
    getTenant(),
    getMyRole(),
  ]);
  me.value = m.status === 'fulfilled' ? m.value : null;
  tenant.value = t.status === 'fulfilled' ? t.value : null;
  role.value = r.status === 'fulfilled' ? r.value : 'owner';
  fill(tenant.value);
  loading.value = false;
}

async function save() {
  if (!valid.value) return;
  saving.value = true;
  try {
    await updateTenant({
      contact_email: form.contact_email.trim(),
      contact_name: form.contact_name.trim(),
      contact_phone: form.contact_phone.replaceAll(/[\s-]/g, ''),
      name: form.name.trim(),
    });
    ElMessage.success('资料已保存');
    tenant.value = await getTenant();
    fill(tenant.value);
  } catch {
    /* 已提示 */
  } finally {
    saving.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head"><h1>基本信息</h1></header>

    <section class="sc-card pf-top">
      <span class="pf-avatar">{{ initial }}</span>
      <div class="pf-grow">
        <div class="pf-name">{{ me?.nickname || me?.username }}</div>
        <div class="sc-muted sc-small">
          账号 {{ me?.username }}，ID {{ me?.user_id }}，{{ roleText }}
        </div>
      </div>
      <template v-if="featureOn('realname')">
        <span :class="realName.ok ? 'st-ok' : 'st-todo'">{{
          realName.text
        }}</span>
        <RouterLink
          v-if="!realName.ok"
          class="sc-btn sc-btn--sm"
          to="/account/realname"
        >
          去实名
        </RouterLink>
      </template>
    </section>

    <section class="sc-card pg-sec">
      <h2>联系资料</h2>
      <form class="pad" @submit.prevent="save">
        <div class="fm-row">
          <label for="pf-name">名称</label>
          <div>
            <input
              id="pf-name"
              v-model="form.name"
              class="fm-input"
              :disabled="!canEdit"
              maxlength="60"
            />
            <p v-if="problems.name" class="fm-err">{{ problems.name }}</p>
            <p v-else class="fm-hint">显示在订单、账单和发票抬头的默认值里。</p>
          </div>
        </div>
        <div class="fm-row">
          <label for="pf-contact">联系人</label>
          <input
            id="pf-contact"
            v-model="form.contact_name"
            class="fm-input"
            :disabled="!canEdit"
            maxlength="30"
          />
        </div>
        <div class="fm-row">
          <label for="pf-phone">联系手机</label>
          <div>
            <input
              id="pf-phone"
              v-model="form.contact_phone"
              class="fm-input"
              :disabled="!canEdit"
              inputmode="tel"
            />
            <p v-if="problems.phone" class="fm-err">{{ problems.phone }}</p>
            <p v-else class="fm-hint">到期提醒、欠费通知的短信发到这里。</p>
          </div>
        </div>
        <div class="fm-row">
          <label for="pf-email">联系邮箱</label>
          <div>
            <input
              id="pf-email"
              v-model="form.contact_email"
              class="fm-input"
              :disabled="!canEdit"
              inputmode="email"
            />
            <p v-if="problems.email" class="fm-err">{{ problems.email }}</p>
            <p v-else class="fm-hint">
              账单、工单回复的邮件发到这里。登录用的手机和邮箱在
              <RouterLink class="sc-link" to="/account/security"
                >安全设置</RouterLink
              >
              里改。
            </p>
          </div>
        </div>
        <div class="fm-row">
          <span></span>
          <div>
            <button
              v-if="canEdit"
              class="sc-btn sc-btn--pri"
              :disabled="saving || !valid"
              type="submit"
            >
              保存
            </button>
            <p v-else class="fm-hint">你的角色不能修改资料，请联系主账号。</p>
          </div>
        </div>
      </form>
    </section>
  </div>
</template>

<style scoped>
.pf-top {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 16px;
  margin-bottom: 12px;
}

.pf-avatar {
  display: grid;
  flex: none;
  place-items: center;
  width: 48px;
  height: 48px;
  font-size: 20px;
  font-weight: 600;
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 12%);
  border-radius: 50%;
}

.pf-grow {
  flex: 1;
  min-width: 0;
}

.pf-name {
  font-size: 16px;
  font-weight: 600;
}
</style>
