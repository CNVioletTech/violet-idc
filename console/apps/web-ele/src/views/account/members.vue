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
import { iconUrl } from '#/console/lines';
import { fmtDate } from '#/views/instance/parts/shared';

/** 子账号与权限：给同事开独立的登录账号，按角色限制能做什么。只有主账号和管理员能管理 */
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
    return '登录名要 4 到 32 位，只能用字母、数字和下划线';
  if (form.password.length < 8) return '密码至少 8 位';
  if (!/[a-z]/i.test(form.password) || !/\d/.test(form.password))
    return '密码要同时有字母和数字';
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
    ElMessage.success('子账号已创建，把登录名和密码告诉对方即可');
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
    ElMessage.success(`${m.username} 的角色已改为${MEMBER_ROLE[next]?.text}`);
  } catch {
    /* 已提示 */
  }
}

async function remove(m: Member) {
  try {
    await ElMessageBox.confirm(
      `删除子账号「${m.username}」？删除后这个账号不能再登录。`,
      '删除子账号',
      { cancelButtonText: '取消', confirmButtonText: '删除', type: 'warning' },
    );
  } catch {
    return;
  }
  try {
    await deleteMember(m.id);
    ElMessage.success('子账号已删除');
    load();
  } catch {
    /* 已提示 */
  }
}

onMounted(load);
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>子账号与权限</h1>
      <span class="sp"></span>
      <button
        v-if="canManage"
        class="sc-btn sc-btn--pri"
        type="button"
        @click="openAdd"
      >
        添加子账号
      </button>
    </header>

    <section v-if="!canManage && !loading" class="sc-card pg-empty">
      <p>只有主账号和管理员可以管理子账号</p>
      <p class="sc-small">
        你现在的角色是{{ MEMBER_ROLE[role]?.text ?? role }}。
      </p>
    </section>

    <template v-else-if="!loading">
      <div class="mb-roles">
        <div v-for="r in ROLES" :key="r" class="sc-card">
          <b>{{ MEMBER_ROLE[r]!.text }}</b>
          <span class="sc-muted sc-small">{{ MEMBER_ROLE[r]!.desc }}</span>
        </div>
      </div>

      <section class="sc-card pg-card">
        <div v-if="members.length > 0" class="pg-scroll">
          <table class="sc-table" style="min-width: 640px">
            <thead>
              <tr>
                <th>登录名</th>
                <th>备注名</th>
                <th>角色</th>
                <th>创建时间</th>
                <th class="is-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="m in members" :key="m.id">
                <td class="sc-mono">{{ m.username }}</td>
                <td>{{ m.nickname || '无' }}</td>
                <td>
                  <select
                    :aria-label="`${m.username} 的角色`"
                    class="mb-select"
                    :value="m.role"
                    @change="
                      changeRole(m, ($event.target as HTMLSelectElement).value)
                    "
                  >
                    <option v-for="r in ROLES" :key="r" :value="r">
                      {{ MEMBER_ROLE[r]!.text }}
                    </option>
                  </select>
                </td>
                <td>{{ fmtDate(m.created_at, true) }}</td>
                <td>
                  <div class="pg-acts">
                    <button class="sc-link" type="button" @click="remove(m)">
                      删除
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="pg-empty">
          <img :src="iconUrl('icons-feature-6')" alt="" />
          <p>还没有子账号</p>
          <p class="sc-small">
            给财务、运维同事各开一个账号，不用共用主账号的密码。
          </p>
          <button class="sc-btn sc-btn--pri" type="button" @click="openAdd">
            添加子账号
          </button>
        </div>
      </section>
    </template>

    <ElDialog v-model="dialog" append-to-body title="添加子账号" width="460px">
      <form @submit.prevent="submit">
        <div class="fm-row mb-form">
          <label for="mb-user">登录名</label>
          <div>
            <input
              id="mb-user"
              v-model="form.username"
              autocomplete="off"
              class="fm-input"
              maxlength="32"
            />
            <p class="fm-hint">
              4 到 32 位，字母、数字、下划线。创建后不能改。
            </p>
          </div>
        </div>
        <div class="fm-row mb-form">
          <label for="mb-pass">初始密码</label>
          <div>
            <input
              id="mb-pass"
              v-model="form.password"
              autocomplete="new-password"
              class="fm-input"
              type="password"
            />
            <p class="fm-hint">至少 8 位，同时有字母和数字。</p>
          </div>
        </div>
        <div class="fm-row mb-form">
          <label for="mb-nick">备注名</label>
          <input
            id="mb-nick"
            v-model="form.nickname"
            class="fm-input"
            maxlength="30"
            placeholder="选填，如 财务小王"
          />
        </div>
        <div class="fm-row mb-form">
          <span class="fm-label">角色</span>
          <div>
            <div class="fm-seg">
              <button
                v-for="r in ROLES"
                :key="r"
                :class="{ on: form.role === r }"
                type="button"
                @click="form.role = r"
              >
                {{ MEMBER_ROLE[r]!.text }}
              </button>
            </div>
            <p class="fm-hint">{{ MEMBER_ROLE[form.role]?.desc }}</p>
          </div>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            取消
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            创建
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
.mb-roles {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.mb-roles > div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 12px 16px;
}

.mb-roles b {
  font-weight: 600;
}

.mb-select {
  height: 30px;
  padding: 0 8px;
  color: inherit;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.mb-form {
  grid-template-columns: 84px 1fr;
}

@media (width <= 720px) {
  .mb-roles {
    grid-template-columns: 1fr;
  }
}
</style>
