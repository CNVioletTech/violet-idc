<template>
  <el-form
    ref="formRef"
    :model="isTenant ? form : adminForm"
    :rules="isTenant ? rules : adminRules"
    label-position="top"
    class="up-form"
    @submit.prevent=""
  >
    <!-- 租户资料是团队级的：子账号只有「管理员」角色能改（与后端 memberRoleAllows 一致），
         其它角色只读展示，免得填完一遍再被后端拒绝 -->
    <template v-if="isTenant && readonly">
      <dl class="up-form-ro">
        <div>
          <dt>{{ t('账户名称') }}</dt>
          <dd>{{ form.name || '-' }}</dd>
        </div>
        <div>
          <dt>{{ t('联系人') }}</dt>
          <dd>{{ form.contact_name || '-' }}</dd>
        </div>
        <div>
          <dt>{{ t('联系手机（接收通知）') }}</dt>
          <dd>{{ form.contact_phone || '-' }}</dd>
        </div>
        <div>
          <dt>{{ t('联系邮箱（接收通知）') }}</dt>
          <dd>{{ form.contact_email || '-' }}</dd>
        </div>
        <div class="is-full">
          <dt>{{ t('联系地址') }}</dt>
          <dd>{{ form.address || '-' }}</dd>
        </div>
      </dl>
      <div class="up-form-ro-note">
        {{
          t(
            '你的角色不能修改账户资料，需要主账号或「管理员」角色的子账号修改。'
          )
        }}
      </div>
    </template>
    <template v-else-if="isTenant">
      <div class="up-form-grid">
        <el-form-item :label="t('账户名称')" prop="name">
          <el-input
            v-model="form.name"
            :maxlength="100"
            :disabled="loading"
            :placeholder="t('账户 / 团队名称')"
          />
        </el-form-item>
        <el-form-item :label="t('联系人')" prop="contact_name">
          <el-input
            v-model="form.contact_name"
            :maxlength="50"
            :disabled="loading"
            :placeholder="t('联系人姓名')"
          />
        </el-form-item>
        <el-form-item :label="t('联系手机')" prop="contact_phone">
          <el-input
            v-model="form.contact_phone"
            :maxlength="32"
            :disabled="loading"
            :placeholder="t('用于紧急联系与通知短信')"
          />
          <div class="up-form-help">
            {{
              t('续费、到期、工单回复等通知发到这里；和「登录手机」互不影响')
            }}
          </div>
        </el-form-item>
        <el-form-item :label="t('联系邮箱')" prop="contact_email">
          <el-input
            v-model="form.contact_email"
            :maxlength="128"
            :disabled="loading"
            :placeholder="t('用于接收账单与通知邮件')"
          />
          <div class="up-form-help">{{ t('同上，接收邮件通知') }}</div>
        </el-form-item>
        <el-form-item :label="t('联系地址')" prop="address" class="is-full">
          <el-input
            v-model="form.address"
            :maxlength="200"
            :disabled="loading"
            :placeholder="t('联系地址（可选）')"
          />
        </el-form-item>
      </div>
      <el-form-item class="up-form-submit">
        <el-button type="primary" :loading="saving" @click="submit">
          {{ t('保存') }}
        </el-button>
      </el-form-item>
    </template>
    <template v-else>
      <div class="up-form-grid">
        <el-form-item :label="t('昵称')" prop="nickname">
          <el-input
            :disabled="loading"
            :maxlength="50"
            v-model="adminForm.nickname"
            :placeholder="t('顶栏显示的名字')"
          />
        </el-form-item>
        <el-form-item :label="t('邮箱地址')" prop="email">
          <el-input
            :disabled="loading"
            :maxlength="100"
            v-model="adminForm.email"
            :placeholder="t('用于接收通知')"
          />
        </el-form-item>
        <el-form-item :label="t('手机号')" prop="phone">
          <el-input
            :disabled="loading"
            :maxlength="20"
            v-model="adminForm.phone"
            placeholder="-"
          />
        </el-form-item>
        <el-form-item :label="t('备注')" class="is-full">
          <el-input
            :disabled="loading"
            type="textarea"
            :rows="3"
            :maxlength="200"
            v-model="adminForm.notes"
            placeholder="-"
          />
        </el-form-item>
      </div>
      <el-form-item class="up-form-submit">
        <el-button type="primary" :loading="saving" @click="submitAdmin">
          {{ t('保存') }}
        </el-button>
      </el-form-item>
    </template>
  </el-form>
</template>

<script lang="ts" setup>
  // 租户端：走 PUT /v1/tenant（UpdateMyTenant，后端带冻结/注销保护），
  // 可改 名称/联系人/邮箱/电话/地址 —— 与「账户与实名」页的编辑弹窗同一接口。
  // 管理端：PUT /v1/admin/profile（adminentry.UpdateProfile），可改 昵称/邮箱/手机/备注，
  // 免菜单权限；改完重新拉一次自己的信息，顶栏昵称同步。
  import { ref, reactive, watch, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import { getLoginMode } from '@/utils/login-mode';
  import { getMyTenant, updateMyTenant } from '@/api/smart/market';
  import { updateAdminProfile } from '@/api/smart/admin-entry';
  import { useUserStore } from '@/store/modules/user';

  const props = defineProps<{
    data: Record<string, any>;
    /** 租户端子账号没有改资料的权限：只读展示 */
    readonly?: boolean;
  }>();
  const { t } = useI18n();
  const emit = defineEmits<{ (e: 'done'): void }>();

  const isTenant = getLoginMode() === 'user';
  const userStore = useUserStore();

  const formRef = ref<FormInstance>();
  const loading = ref(false);
  const saving = ref(false);

  const form = reactive({
    name: '',
    contact_name: '',
    contact_email: '',
    contact_phone: '',
    address: ''
  });

  const rules: FormRules = {
    name: [{ required: true, message: t('请输入账户名称'), trigger: 'blur' }],
    contact_email: [
      { type: 'email', message: t('邮箱格式不正确'), trigger: 'blur' }
    ],
    contact_phone: [
      {
        pattern: /^[\d+\-() ]{5,32}$/,
        message: t('电话格式不正确'),
        trigger: 'blur'
      }
    ]
  };

  const load = () => {
    loading.value = true;
    getMyTenant()
      .then((t: any) => {
        Object.assign(form, {
          name: t?.name || '',
          contact_name: t?.contact_name || '',
          contact_email: t?.contact_email || '',
          contact_phone: t?.contact_phone || '',
          address: t?.address || ''
        });
      })
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (loading.value = false));
  };

  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      updateMyTenant({ ...form })
        .then(() => {
          KitMessage.success(t('已保存'));
          // 顶栏昵称显示的是租户名称，改名后同步进 store，不用刷新页面
          userStore.setInfo({
            ...(userStore.info as any),
            nickname: form.name || (userStore.info as any)?.nickname
          });
          emit('done');
        })
        .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
        .finally(() => (saving.value = false));
    });
  };

  // ---- 管理端自助资料 ----
  const adminForm = reactive({ nickname: '', email: '', phone: '', notes: '' });
  const adminRules: FormRules = {
    email: [{ type: 'email', message: t('邮箱格式不正确'), trigger: 'blur' }],
    phone: [
      {
        pattern: /^[\d+\-() ]{5,20}$/,
        message: t('手机号格式不正确'),
        trigger: 'blur'
      }
    ]
  };
  const submitAdmin = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      updateAdminProfile({
        nickname: adminForm.nickname,
        email: adminForm.email,
        phone: adminForm.phone,
        introduction: adminForm.notes
      })
        .then(() => userStore.fetchUserInfo())
        .then(() => {
          KitMessage.success(t('已保存'));
          emit('done');
        })
        .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
        .finally(() => (saving.value = false));
    });
  };
  watch(
    () => props.data,
    (val) => {
      if (val) {
        adminForm.nickname = val.nickname || '';
        adminForm.email = val.email || '';
        adminForm.phone = val.phone || '';
        adminForm.notes = val.notes || '';
      }
    },
    { immediate: true }
  );

  onMounted(() => {
    if (isTenant) load();
  });
</script>

<style lang="scss" scoped>
  .up-form {
    padding: 20px 20px 2px;
  }

  .up-form-help {
    margin-top: 4px;
    font-size: 12px;
    line-height: 1.6;
    color: var(--el-text-color-secondary);
  }

  .up-form-ro {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px 24px;
    margin: 0 0 4px;

    .is-full {
      grid-column: 1 / -1;
    }

    dt {
      margin-bottom: 4px;
      font-size: 12px;
      color: var(--el-text-color-secondary);
    }

    dd {
      margin: 0;
      color: var(--el-text-color-primary);
      word-break: break-all;
    }
  }

  .up-form-ro-note {
    margin: 16px 0 18px;
    padding-top: 14px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    border-top: 1px dashed var(--el-border-color-lighter);
  }
  .up-form-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    column-gap: 24px;

    .is-full {
      grid-column: 1 / -1;
    }
  }
  .up-form-submit {
    margin-bottom: 14px;

    :deep(.el-button) {
      min-width: 112px;
    }
  }
  .up-form :deep(.el-form-item__label) {
    font-weight: 600;
    color: var(--el-text-color-primary);
    margin-bottom: 6px;
  }

  @media screen and (max-width: 640px) {
    .up-form-grid,
    .up-form-ro {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
