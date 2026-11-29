<!-- 设置登录密码：给验证码登录自动注册 / 第三方登录建的无密码账号用。
     验证码发到账号已绑定的手机号或邮箱；设置成功不会退出当前登录。
     个人中心「设置登录密码」页签与顶栏「修改密码」弹窗共用。 -->
<template>
  <div v-loading="loading">
    <el-alert
      v-if="!loading && !me.phone && !me.email"
      type="warning"
      :closable="false"
      show-icon
      title="请先绑定手机号或邮箱"
    >
      <template #default>
        <div>设置登录密码需要先验证你的手机号或邮箱。</div>
        <el-link
          type="primary"
          underline="never"
          style="margin-top: 6px"
          @click="goBind"
          >去绑定</el-link
        >
      </template>
    </el-alert>
    <el-form
      v-else-if="!loading"
      ref="formRef"
      :model="form"
      :rules="rules"
      :label-width="labelWidth"
      @submit.prevent=""
    >
      <el-form-item label="验证方式">
        <el-radio-group v-model="form.channel">
          <el-radio v-if="me.phone" value="sms" :disabled="!smsOK"
            >手机 {{ me.phone }}</el-radio
          >
          <el-radio v-if="me.email" value="email" :disabled="!emailOK"
            >邮箱 {{ me.email }}</el-radio
          >
        </el-radio-group>
        <div v-if="!channelOK" class="spf-help">
          该渠道的通知插件尚未启用，暂时无法发送验证码，请联系客服
        </div>
      </el-form-item>
      <el-form-item v-if="options?.captcha.send_code" label="人机验证">
        <captcha-box
          ref="captchaRef"
          v-model="captcha"
          :config="options.captcha"
        />
      </el-form-item>
      <el-form-item label="验证码" prop="code">
        <div class="spf-code-group">
          <el-input
            v-model="form.code"
            clearable
            :maxlength="8"
            placeholder="请输入验证码"
          />
          <el-button
            :disabled="cd.seconds.value > 0 || !channelOK"
            :loading="cd.sending.value"
            @click="sendCode"
          >
            {{
              cd.seconds.value > 0
                ? `${cd.seconds.value}s 后重发`
                : '发送验证码'
            }}
          </el-button>
        </div>
      </el-form-item>
      <el-form-item label="新密码" prop="password">
        <el-input
          v-model="form.password"
          type="password"
          show-password
          :maxlength="64"
          placeholder="至少 8 位，含字母和数字"
        />
      </el-form-item>
      <el-form-item label="确认密码" prop="password2">
        <el-input
          v-model="form.password2"
          type="password"
          show-password
          :maxlength="64"
          placeholder="请再次输入新密码"
        />
      </el-form-item>
      <el-form-item>
        <el-button type="primary" :loading="saving" @click="save">
          设置密码
        </el-button>
      </el-form-item>
    </el-form>
  </div>
</template>

<script lang="ts" setup>
  import { ref, reactive, computed, onMounted } from 'vue';
  import type { FormInstance, FormRules } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import CaptchaBox from '@/components/smart/captcha/CaptchaBox.vue';
  import { useSendCode } from '@/components/smart/captcha/use-send-code';
  import {
    getAuthOptions,
    getMyContact,
    type AuthOptions,
    type CaptchaPayload
  } from '@/api/smart/auth-extra';
  import { sendInitPasswordCode, initOwnPassword } from '@/api/smart/account';

  withDefaults(defineProps<{ labelWidth?: string }>(), {
    labelWidth: '100px'
  });
  const emit = defineEmits<{
    /** 设置成功 */
    (e: 'done'): void;
    /** 要先去绑定手机号 / 邮箱：父级关掉本弹窗、打开绑定弹窗 */
    (e: 'leave'): void;
  }>();

  const loading = ref(true);
  const saving = ref(false);
  const options = ref<AuthOptions | null>(null);
  /** 已绑定的手机号 / 邮箱（后端已脱敏，只用来展示） */
  const me = reactive({ phone: '', email: '' });
  const formRef = ref<FormInstance | null>(null);
  const form = reactive({
    channel: 'sms' as 'sms' | 'email',
    code: '',
    password: '',
    password2: ''
  });
  const captcha = ref<CaptchaPayload | null>(null);
  const captchaRef = ref<InstanceType<typeof CaptchaBox> | null>(null);
  const cd = useSendCode(60);

  const smsOK = computed(() => !!options.value?.register.sms_available);
  const emailOK = computed(() => !!options.value?.register.email_available);
  const channelOK = computed(() =>
    form.channel === 'sms' ? smsOK.value : emailOK.value
  );

  const rules = reactive<FormRules>({
    code: [{ required: true, message: '请输入验证码', trigger: 'blur' }],
    password: [
      { required: true, message: '请输入新密码', trigger: 'blur' },
      {
        pattern: /^(?=.*[A-Za-z])(?=.*\d)\S{8,64}$/,
        message: '密码至少 8 位，且需同时包含字母和数字',
        trigger: 'blur'
      }
    ],
    password2: [
      { required: true, message: '请再次输入新密码', trigger: 'blur' },
      {
        validator: (_r: unknown, v: string, cb: (e?: Error) => void) =>
          v === form.password ? cb() : cb(new Error('两次输入的密码不一致')),
        trigger: 'blur'
      }
    ]
  });

  /** 没绑手机 / 邮箱就收不到验证码：交给个人中心打开绑定弹窗 */
  const goBind = () => emit('leave');

  onMounted(async () => {
    try {
      const [o, m] = await Promise.all([getAuthOptions(), getMyContact()]);
      options.value = o;
      me.phone = m.phone;
      me.email = m.email;
      // 默认选一个能发的：优先短信
      if (!(me.phone && o.register.sms_available) && me.email) {
        form.channel = 'email';
      }
    } catch (e: any) {
      KitMessage.error({ message: e.message || '加载失败', plain: true });
    } finally {
      loading.value = false;
    }
  });

  const sendCode = async () => {
    if (options.value?.captcha.send_code && !captcha.value) {
      KitMessage.error({ message: '请先完成人机验证', plain: true });
      return;
    }
    try {
      await cd.send(async () => {
        await sendInitPasswordCode({
          channel: form.channel,
          ...(captcha.value ?? {})
        });
        return options.value?.code.interval ?? 60;
      });
      KitMessage.success({
        message:
          form.channel === 'sms' ? '验证码已发送到手机' : '验证码已发送到邮箱',
        plain: true
      });
    } catch (e: any) {
      KitMessage.error({ message: e.message || '发送失败', plain: true });
    } finally {
      captchaRef.value?.refresh();
    }
  };

  const save = () => {
    formRef.value?.validate?.(async (valid) => {
      if (!valid) return;
      saving.value = true;
      try {
        await initOwnPassword({
          channel: form.channel,
          code: form.code.trim(),
          new_password: form.password
        });
        KitMessage.success({
          message: '登录密码已设置，以后也可以用账号密码登录',
          plain: true
        });
        cd.stop();
        emit('done');
      } catch (e: any) {
        KitMessage.error({ message: e.message || '设置失败', plain: true });
      } finally {
        saving.value = false;
      }
    });
  };
</script>

<style lang="scss" scoped>
  .spf-code-group {
    width: 100%;
    display: flex;
    gap: 8px;

    :deep(.el-input) {
      flex: 1;
    }
  }

  .spf-help {
    width: 100%;
    font-size: 12px;
    color: var(--el-color-warning);
  }
</style>
