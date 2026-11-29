<!-- 管理员开启两步验证（TOTP）。原头像菜单里的「两步验证」并到个人中心这里 -->
<template>
  <el-dialog
    :model-value="modelValue"
    :title="t('开启两步验证')"
    width="440px"
    append-to-body
    destroy-on-close
    @open="init"
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <div v-loading="loading" class="totp-body">
      <template v-if="setup">
        <p class="totp-tip">
          {{
            t(
              '用身份验证器（Google Authenticator、Microsoft Authenticator 等）扫描二维码，再输入它显示的 6 位动态码。'
            )
          }}
        </p>
        <div class="totp-qr-wrap">
          <kit-qr-code-svg
            :size="168"
            :margin="2"
            :value="setup.qrCodeUrl"
            class="totp-qr"
          />
          <div class="totp-secret">
            {{ t('扫不了码？手动输入密钥：') }}<code>{{ setup.secret }}</code>
          </div>
        </div>
        <el-input
          v-model="code"
          maxlength="6"
          :placeholder="t('6 位动态验证码')"
          style="margin-top: 14px"
          @keyup.enter="submit"
        />
      </template>
      <el-alert
        v-else-if="boundMsg"
        type="success"
        :closable="false"
        show-icon
        :title="boundMsg"
      />
    </div>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">
        {{ t('取消') }}
      </el-button>
      <el-button
        v-if="setup"
        type="primary"
        :loading="verifying"
        @click="submit"
      >
        {{ t('完成绑定') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script lang="ts" setup>
  import { ref } from 'vue';
  import { KitMessage } from '#/admin/kit';
  import { useI18n } from '#/admin/kit';
  import { setupTotp, verifyTotp } from '@/api/smart/admin-system';

  defineProps<{ modelValue: boolean }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'done'): void;
  }>();
  const { t } = useI18n();

  const loading = ref(false);
  const verifying = ref(false);
  const setup = ref<{ secret: string; qrCodeUrl: string } | null>(null);
  const boundMsg = ref('');
  const code = ref('');

  const init = async () => {
    setup.value = null;
    boundMsg.value = '';
    code.value = '';
    loading.value = true;
    try {
      setup.value = await setupTotp();
    } catch (e: any) {
      // 已绑定时后端拒绝生成新密钥，按已开启状态展示
      boundMsg.value = e.message || t('该账号已开启两步验证');
      emit('done');
    } finally {
      loading.value = false;
    }
  };

  const submit = () => {
    if (!/^\d{6}$/.test(code.value)) {
      KitMessage.warning(t('请输入 6 位数字动态码'));
      return;
    }
    verifying.value = true;
    verifyTotp(code.value)
      .then(() => {
        KitMessage.success(t('两步验证已开启，下次登录需输入动态码'));
        emit('done');
        emit('update:modelValue', false);
      })
      .catch((e: Error) => KitMessage.error(e.message || t('绑定失败')))
      .finally(() => (verifying.value = false));
  };
</script>

<style lang="scss" scoped>
  .totp-body {
    min-height: 120px;
  }

  .totp-tip {
    margin: 0 0 14px;
    font-size: 13px;
    line-height: 1.6;
    color: var(--el-text-color-secondary);
  }

  .totp-qr-wrap {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 10px;
    text-align: center;
  }

  .totp-qr {
    padding: 6px;
    border-radius: 6px;
    background: #fff;
    border: 1px solid var(--el-border-color);
  }

  .totp-secret {
    font-size: 13px;
    color: var(--el-text-color-secondary);

    code {
      font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
      color: var(--el-text-color-primary);
      word-break: break-all;
    }
  }
</style>
