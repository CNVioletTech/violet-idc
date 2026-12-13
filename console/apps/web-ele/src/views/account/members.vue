<script lang="ts" setup>
import type { Member } from '#/api/account';

import { computed, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  createMember,
  deleteMember,
  getMyRole,
  listMembers,
  MEMBER_ROLE,
  updateMemberRole,
} from '#/api/account';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 子账号与权限：给同事开独立的登录账号，按角色限制能做什么。只有主账号和管理员能管理。
 * 角色名和说明（api/account.ts 的 MEMBER_ROLE）留着中文原文，显示的地方包 t()。
 */
const loading = ref(true);
const role = ref('owner');
const members = ref<Member[]>([]);
const canManage = computed(
  () => role.value === 'owner' || role.value === 'admin',
);
const ROLES = Object.keys(MEMBER_ROLE);

const dialog = ref(false);
const busy = ref(false);
const form = reactive({
  nickname: '',
  password: '',
  role: 'readonly',
  username: '',
});

const problem = computed(() => {
  if (!/^\w{4,32}$/.test(form.username.trim()))
    return t('登录名要 4 到 32 位，只能用字母、数字和下划线');
  if (form.password.length < 8) return t('密码至少 8 位');
  if (!/[a-z]/i.test(form.password) || !/\d/.test(form.password))
    return t('密码要同时有字母和数字');
  return '';
});

async function load() {
  loading.value = true;
  role.value = await getMyRole();
  if (canManage.value) {
    try {
      members.value = await listMembers();
    } catch {
      members.value = [];
    }
  }
  loading.value = false;
}

/** 切回页签时悄悄重取一遍（不转圈，取不到就留着原来的） */
async function refresh() {
  try {
    role.value = await getMyRole();
    if (canManage.value) members.value = await listMembers();
  } catch {
    /* 留着原来的 */
  }
}

function openAdd() {
  Object.assign(form, {
    nickname: '',
    password: '',
    role: 'readonly',
    username: '',
  });
  dialog.value = true;
}

async function submit() {
  if (problem.value) {
    ElMessage.warning(problem.value);
    return;
  }
  busy.value = true;
  try {
    await createMember({
      nickname: form.nickname.trim() || undefined,
      password: form.password,
      role: form.role,
      username: form.username.trim(),
    });
    dialog.value = false;
    ElMessage.success(t('子账号已创建，把登录名和密码告诉对方即可'));
    load();
  } catch {
    /* 登录名已被占用等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

async function changeRole(m: Member, next: string) {
  if (next === m.role) return;
  try {
    await updateMemberRole(m.id, next);
    m.role = next;
    ElMessage.success(
      t('{name} 的角色已改为{role}', {
        name: m.username,
        role: t(MEMBER_ROLE[next]?.text ?? next),
      }),
    );
  } catch {
    /* 已提示 */
  }
}

async function remove(m: Member) {
  try {
    await ElMessageBox.confirm(
      t('删除子账号「{name}」？删除后这个账号不能再登录。', {
        name: m.username,
      }),
      t('删除子账号'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await deleteMember(m.id);
    ElMessage.success(t('子账号已删除'));
    load();
  } catch {
    /* 已提示 */
  }
}

onMounted(load);
useTabPage(refresh);
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>{{ t('子账号与权限') }}</h1>
      <span class="sp"></span>
      <button
        v-if="canManage"
        class="sc-btn sc-btn--pri"
        type="button"
        @click="openAdd"
      >
        {{ t('添加子账号') }}
      </button>
    </header>

    <section v-if="!canManage && !loading" class="sc-card pg-empty">
      <p>{{ t('只有主账号和管理员可以管理子账号') }}</p>
      <p class="sc-small">
        {{
          t('你现在的角色是{role}。', {
            role: t(MEMBER_ROLE[role]?.text ?? role),
          })
        }}
      </p>
    </section>

    <template v-else-if="!loading">
      <div class="sc-card mb-roles">
        <div v-for="r in ROLES" :key="r">
          <b>{{ t(MEMBER_ROLE[r]!.text) }}</b>
          <span class="sc-muted sc-small">{{ t(MEMBER_ROLE[r]!.desc) }}</span>
        </div>
      </div>

      <section class="sc-card pg-card">
        <div v-if="members.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 640px">
            <thead>
              <tr>
                <th>{{ t('登录名') }}</th>
                <th>{{ t('备注名') }}</th>
                <th>{{ t('角色') }}</th>
                <th>{{ t('创建时间') }}</th>
                <th class="is-right">{{ t('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="m in members" :key="m.id">
                <td class="sc-mono c-main">{{ m.username }}</td>
                <td :data-label="t('备注名')">
                  <span>{{ m.nickname || t('无') }}</span>
                </td>
                <td :data-label="t('角色')">
                  <select
                    :aria-label="t('{name} 的角色', { name: m.username })"
                    class="mb-select"
                    :value="m.role"
                    @change="
                      changeRole(m, ($event.target as HTMLSelectElement).value)
                    "
                  >
                    <option v-for="r in ROLES" :key="r" :value="r">
                      {{ t(MEMBER_ROLE[r]!.text) }}
                    </option>
                  </select>
                </td>
                <td :data-label="t('创建时间')">
                  <span>{{ fmtDate(m.created_at, true) }}</span>
                </td>
                <td class="c-ops">
                  <div class="pg-acts">
                    <button class="sc-link" type="button" @click="remove(m)">
                      {{ t('删除') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="pg-empty">
          <img :src="iconUrl('icons-feature-6')" alt="" />
          <p>{{ t('还没有子账号') }}</p>
          <p class="sc-small">
            {{ t('给财务、运维同事各开一个账号，不用共用主账号的密码。') }}
          </p>
          <button class="sc-btn sc-btn--pri" type="button" @click="openAdd">
            {{ t('添加子账号') }}
          </button>
        </div>
      </section>
    </template>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="t('添加子账号')"
      width="460px"
    >
      <form @submit.prevent="submit">
        <div class="fm-row mb-form">
          <label for="mb-user">{{ t('登录名') }}</label>
          <div>
            <input
              id="mb-user"
              v-model="form.username"
              autocomplete="off"
              class="fm-input"
              maxlength="32"
            />
            <p class="fm-hint">
              {{ t('4 到 32 位，字母、数字、下划线。创建后不能改。') }}
            </p>
          </div>
        </div>
        <div class="fm-row mb-form">
          <label for="mb-pass">{{ t('初始密码') }}</label>
          <div>
            <input
              id="mb-pass"
              v-model="form.password"
              autocomplete="new-password"
              class="fm-input"
              type="password"
            />
            <p class="fm-hint">{{ t('至少 8 位，同时有字母和数字。') }}</p>
          </div>
        </div>
        <div class="fm-row mb-form">
          <label for="mb-nick">{{ t('备注名') }}</label>
          <input
            id="mb-nick"
            v-model="form.nickname"
            class="fm-input"
            maxlength="30"
            :placeholder="t('选填，如 财务小王')"
          />
        </div>
        <div class="fm-row mb-form">
          <span class="fm-label">{{ t('角色') }}</span>
          <div>
            <div class="fm-seg">
              <button
                v-for="r in ROLES"
                :key="r"
                :class="{ on: form.role === r }"
                type="button"
                @click="form.role = r"
              >
                {{ t(MEMBER_ROLE[r]!.text) }}
              </button>
            </div>
            <p class="fm-hint">{{ t(MEMBER_ROLE[form.role]?.desc ?? '') }}</p>
          </div>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('创建') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
/* 三种角色的说明：一张白卡片里并排三格，格子之间一条竖线，没有底色 */
.mb-roles {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  padding: 16px 0;
  margin-bottom: 16px;
}

.mb-roles > div {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 0 24px;
  border-left: 1px solid var(--sc-split);
}

.mb-roles > div:first-child {
  border-left: 0;
}

.mb-roles b {
  font-weight: 600;
}

.mb-select {
  height: 32px;
  padding: 0 8px;
  color: inherit;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
}

.mb-form {
  grid-template-columns: 84px 1fr;
}

html[lang^='en'] .mb-form {
  grid-template-columns: 1fr;
  gap: 4px;
}

@media (width <= 720px) {
  .mb-roles {
    grid-template-columns: 1fr;
    padding: 4px 16px;
  }

  .mb-roles > div {
    padding: 10px 0;
    border-top: 1px solid var(--sc-split);
    border-left: 0;
  }

  .mb-roles > div:first-child {
    border-top: 0;
  }

  .mb-select {
    justify-self: start;
  }
}

@media (width <= 640px) {
  .mb-form {
    grid-template-columns: 1fr;
  }
}
</style>
