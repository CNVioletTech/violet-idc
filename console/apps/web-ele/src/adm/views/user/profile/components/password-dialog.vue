<!-- 修改登录密码 / 设置登录密码（无密码账号：验证码或第三方注册的）。原头像菜单里的「修改密码」并到这里 -->
<template>
  <el-dialog
    :model-value="modelValue"
    :title="hasPassword ? t('修改登录密码') : t('设置登录密码')"
    width="460px"
    append-to-body
    destroy-on-close
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <template v-if="!hasPassword">
      <el-alert
        :title="t('当前账号还没有登录密码')"
        type="info"
        :closable="false"
        show-icon
        :description="
          t(
            '你是通过验证码或第三方登录注册的。设置密码后也可以用账号密码登录，当前登录不受影响。'
          )
        "
        style="margin-bottom: 20px"
      />
      <set-password-form
        label-width="90px"
        @done="onSetDone"
        @leave="emit('bind')"
      />
    </template>
    <el-form
      v-else
      ref="formRef"
      :model="form"
      :rules="rules"
      label-position="top"
      @submit.prevent=""
    >
      <el-form-item :label="t('当前密码')" prop="oldPassword">
        <el-input v-model="form.oldPassword" show-password />
      </el-form-item>
      <el-form-item :label="t('新密码')" prop="newPassword">
        <el-input
          v-model="form.newPassword"
          show-password
          :placeholder="t('至少 8 位，包含字母和数字')"
        />
      </el-form-item>
      <el-form-item :label="t('确认新密码')" prop="confirmPassword">
        <el-input
          v-model="form.confirmPassword"
          show-password
          @keyup.enter="save"
        />
      </el-form-item>
    </el-form>
    <template v-if="hasPassword" #footer>
      <el-button @click="emit('update:modelValue', false)">
        {{ t('取消') }}
      </el-button>
      <el-button type="primary" :loading="loading" @click="save">
        {{ t('确定') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script lang="ts" setup>
  import { ref, reactive, computed } from 'vue';
  import type { FormInstance, FormRules } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import { useI18n } from '#/admin/kit';
  import { changeOwnPassword } from '@/api/smart/account';
  import { useAuthStore } from '#/store';
  import SetPasswordForm from './set-password-form.vue';

  defineProps<{ modelValue: boolean; hasPassword: boolean }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    /** 无密码账号设置成功 */
    (e: 'password-set'): void;
    /** 设置密码要先绑手机 / 邮箱：父级换成绑定弹窗 */
    (e: 'bind'): void;
  }>();
  const { t } = useI18n();

  const loading = ref(false);
  const formRef = ref<FormInstance | null>(null);
  const form = reactive({
    oldPassword: '',
    newPassword: '',
    confirmPassword: ''
  });
  const pwdMsg = computed(() => t('密码至少 8 位，且需同时包含字母和数字'));
  const rules = computed<FormRules>(() => ({
    oldPassword: [
      { required: true, message: t('请输入当前密码'), trigger: 'blur' }
    ],
    newPassword: [
      { required: true, message: t('请输入新密码'), trigger: 'blur' },
      { min: 8, message: pwdMsg.value, trigger: 'blur' },
      {
        pattern: /^(?=.*[A-Za-z])(?=.*\d)/,
        message: pwdMsg.value,
        trigger: 'blur'
      }
    ],
    confirmPassword: [
      { required: true, message: t('请再次输入新密码'), trigger: 'blur' },
      {
        validator: (_r: unknown, v: string, cb: (e?: Error) => void) =>
          v === form.newPassword
            ? cb()
            : cb(new Error(t('两次输入的密码不一致'))),
        trigger: 'blur'
      }
    ]
  }));

  const save = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      loading.value = true;
      // 管理端 / 租户端共用：changeOwnPassword 内部按登录身份选
      // PUT /v1/admin/password 或 PUT /v1/user/password
      changeOwnPassword(form.oldPassword, form.newPassword)
        .then(() => {
          KitMessage.success({
            message: t('密码修改成功，请重新登录'),
            plain: true
          });
          form.oldPassword = '';
          form.newPassword = '';
          form.confirmPassword = '';
          emit('update:modelValue', false);
          // 改完密码后端已经把当前登录作废了，留在页面上下一个请求就会被拒。
          // 等提示看清了再回登录页（管理后台回专属入口）。旧控制台 5ae806e 修过同一处
          setTimeout(() => useAuthStore().logout(false), 800);
        })
        .catch((e) => {
          KitMessage.error({ message: e.message, plain: true });
        })
        .finally(() => (loading.value = false));
    });
  };

  const onSetDone = () => {
    emit('password-set');
    emit('update:modelValue', false);
  };
</script>
