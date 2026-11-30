<!-- 绑定 / 更换登录手机或登录邮箱（验证码校验）。不会动租户资料里的「联系手机 / 联系邮箱」 -->
<template>
  <el-dialog
    :model-value="modelValue"
    :title="title"
    width="460px"
    append-to-body
    destroy-on-close
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <el-alert
      v-if="options && !channelAvailable"
      type="warning"
      :closable="false"
      show-icon
      :title="t('该渠道的通知插件尚未启用，暂时无法发送验证码')"
      style="margin-bottom: 16px"
    />
    <p v-if="current" class="pf-dlg-current">
      {{ t('当前绑定：{v}', { v: current }) }}
    </p>
    <el-form
      ref="formRef"
      :model="form"
      :rules="rules"
      label-position="top"
      @submit.prevent=""
    >
      <el-form-item :label="isSms ? t('手机号') : t('邮箱')" prop="target">
        <el-input
          v-model="form.target"
          clearable
          :placeholder="isSms ? t('请输入手机号') : t('请输入邮箱')"
        />
      </el-form-item>
      <el-form-item v-if="options?.captcha.send_code" :label="t('人机验证')">
        <captcha-box
          ref="captchaRef"
          v-model="captcha"
          :config="options.captcha"
        />
      </el-form-item>
      <el-form-item :label="t('验证码')" prop="code">
        <div class="pf-dlg-code">
          <el-input
            v-model="form.code"
            clearable
            :maxlength="8"
            :placeholder="t('请输入验证码')"
            @keyup.enter="bind"
          />
          <el-button
            :disabled="cd.seconds.value > 0 || !channelAvailable"
            :loading="cd.sending.value"
            @click="sendCode"
          >
            {{
              cd.seconds.value > 0
                ? t('{n}s 后可重发', { n: cd.seconds.value })
                : t('获取验证码')
            }}
          </el-button>
        </div>
      </el-form-item>
    </el-form>
    <p class="pf-dlg-note">
      {{
        isSms
          ? t('登录手机用于短信验证码登录和找回密码，不会修改「联系手机」。')
          : t('登录邮箱用于邮件验证码登录和找回密码，不会修改「联系邮箱」。')
      }}
    </p>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">
        {{ t('取消') }}
      </el-button>
      <el-button type="primary" :loading="binding" @click="bind">
        {{ t('确定') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script lang="ts" setup>
  import { ref, reactive, computed, watch } from 'vue';
  import type { FormInstance, FormRules } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import { useI18n } from '#/admin/kit';
  import CaptchaBox from '@/components/smart/captcha/CaptchaBox.vue';
  import { useSendCode } from '@/components/smart/captcha/use-send-code';
  import {
    sendBindCode,
    bindContact,
    looksLikeEmail,
    looksLikePhone,
    type AuthOptions,
    type CaptchaPayload
  } from '@/api/smart/auth-extra';

  const props = defineProps<{
    modelValue: boolean;
    channel: 'sms' | 'email';
    /** 当前已绑定的（已脱敏），没绑为空 */
    current?: string;
    options: AuthOptions | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'done'): void;
  }>();
  const { t } = useI18n();

  const isSms = computed(() => props.channel === 'sms');
  const title = computed(() => {
    if (isSms.value)
      return props.current ? t('更换登录手机') : t('绑定登录手机');
    return props.current ? t('更换登录邮箱') : t('绑定登录邮箱');
  });
  const channelAvailable = computed(() =>
    isSms.value
      ? !!props.options?.register.sms_available
      : !!props.options?.register.email_available
  );

  const binding = ref(false);
  const formRef = ref<FormInstance | null>(null);
  const form = reactive({ target: '', code: '' });
  const captcha = ref<CaptchaPayload | null>(null);
  const captchaRef = ref<InstanceType<typeof CaptchaBox> | null>(null);
  const cd = useSendCode(60);

  // 这个组件在个人中心常驻、手机和邮箱共用一个实例，destroy-on-close 只销毁弹窗 DOM，
  // 不会清这里的状态：换个渠道打开时要清掉上次填的号码、验证码和倒计时，
  // 否则邮箱框里还是刚才的手机号，倒计时也会锁住邮箱的「获取验证码」。
  // 同一渠道关了再开保留输入（可能正等着验证码），但人机验证框是重建的，旧票据作废。
  const resetState = () => {
    form.target = '';
    form.code = '';
    cd.stop();
  };
  let lastChannel = props.channel;
  watch(
    () => props.modelValue,
    (open) => {
      if (!open) return;
      captcha.value = null;
      if (props.channel !== lastChannel) resetState();
      lastChannel = props.channel;
    }
  );

  const rules = computed<FormRules>(() => ({
    target: [
      {
        validator: (_r: unknown, v: string, cb: (e?: Error) => void) => {
          if (!v)
            return cb(
              new Error(isSms.value ? t('请输入手机号') : t('请输入邮箱'))
            );
          const ok = isSms.value ? looksLikePhone(v) : looksLikeEmail(v);
          cb(
            ok
              ? undefined
              : new Error(
                  isSms.value ? t('手机号格式不正确') : t('邮箱格式不正确')
                )
          );
        },
        trigger: 'blur'
      }
    ],
    code: [{ required: true, message: t('请输入验证码'), trigger: 'blur' }]
  }));

  const sendCode = async () => {
    const valid = await formRef.value
      ?.validateField?.('target')
      .catch(() => false);
    if (valid === false) return;
    if (props.options?.captcha.send_code && !captcha.value) {
      KitMessage.error(t('请先完成人机验证'));
      return;
    }
    try {
      await cd.send(async () => {
        await sendBindCode({
          channel: props.channel,
          target: form.target.trim(),
          captcha: captcha.value ?? undefined
        });
        return props.options?.code.interval ?? 60;
      });
      KitMessage.success(t('验证码已发送'));
    } catch (e: any) {
      KitMessage.error(e.message || t('发送失败'));
    } finally {
      captchaRef.value?.refresh();
    }
  };

  const bind = () => {
    formRef.value?.validate?.(async (valid) => {
      if (!valid) return;
      binding.value = true;
      try {
        await bindContact({
          channel: props.channel,
          target: form.target.trim(),
          code: form.code.trim()
        });
        KitMessage.success(t('绑定成功'));
        resetState();
        emit('done');
        emit('update:modelValue', false);
      } catch (e: any) {
        KitMessage.error(e.message || t('绑定失败'));
      } finally {
        binding.value = false;
      }
    });
  };
</script>

<style lang="scss" scoped>
  .pf-dlg-current {
    margin: 0 0 14px;
    font-size: 13px;
    color: var(--el-text-color-secondary);
  }

  .pf-dlg-code {
    width: 100%;
    display: flex;
    gap: 8px;

    .el-input {
      flex: 1;
    }

    .el-button {
      flex: none;
      min-width: 108px;
    }
  }

  .pf-dlg-note {
    margin: 0;
    font-size: 12px;
    line-height: 1.6;
    color: var(--el-text-color-secondary);
  }
</style>
