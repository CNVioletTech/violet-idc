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
        <el-form-item :label="t('联系电话')" prop="contact_phone">
          <div class="up-contact-row">
            <el-input
              v-model="form.contact_phone"
              :maxlength="32"
              :disabled="loading"
              :placeholder="t('用于紧急联系与通知短信')"
            />
            <el-tag
              v-if="phoneUnverifiedNow"
              type="warning"
              size="small"
              effect="plain"
            >
              {{ t('未验证') }}
            </el-tag>
            <el-button
              v-if="phoneUnverifiedNow"
              size="small"
              data-verify="sms"
              :disabled="cdPhone.sending.value || cdPhone.seconds.value > 0"
              @click="startVerify('sms')"
            >
              {{ t('验证') }}
            </el-button>
          </div>
          <div v-if="phoneIsLandline" class="up-form-help">
            {{ t('座机收不到短信通知') }}
          </div>
          <div v-else-if="phoneUnverifiedNow" class="up-form-help">
            {{ t('未验证的联系手机不会收到通知，通知会发到登录手机。') }}
          </div>
          <div v-else class="up-form-help">
            {{
              t('续费、到期、工单回复等通知发到这里；和「登录手机」互不影响')
            }}
          </div>
          <div v-if="showPhoneVerify" class="up-verify">
            <captcha-box
              v-if="needCaptcha && authOptions"
              ref="phoneCaptchaRef"
              v-model="phoneCaptcha"
              :config="authOptions.captcha"
            />
            <div class="up-code-row">
              <el-input
                ref="phoneCodeRef"
                v-model="phoneCode"
                data-code-input="sms"
                :maxlength="authOptions?.code.length ?? 6"
                :placeholder="t('请输入短信验证码')"
              />
              <el-button
                data-send="sms"
                :disabled="cdPhone.seconds.value > 0"
                :loading="cdPhone.sending.value"
                @click="sendCode('sms')"
              >
                {{
                  cdPhone.seconds.value > 0
                    ? t('{n}s 后可重发', { n: cdPhone.seconds.value })
                    : t('获取验证码')
                }}
              </el-button>
            </div>
            <div v-if="phoneCodeErr" class="up-code-err">
              {{ phoneCodeErr }}
            </div>
            <div v-else-if="phoneChannelOff" class="up-form-help">
              {{
                t('该验证渠道暂未启用，可以直接保存（保存后会标为未验证）。')
              }}
            </div>
          </div>
        </el-form-item>
        <el-form-item :label="t('联系邮箱')" prop="contact_email">
          <div class="up-contact-row">
            <el-input
              v-model="form.contact_email"
              :maxlength="128"
              :disabled="loading"
              :placeholder="t('用于接收账单与通知邮件')"
            />
            <el-tag
              v-if="emailUnverifiedNow"
              type="warning"
              size="small"
              effect="plain"
            >
              {{ t('未验证') }}
            </el-tag>
            <el-button
              v-if="emailUnverifiedNow"
              size="small"
              data-verify="email"
              :disabled="cdEmail.sending.value || cdEmail.seconds.value > 0"
              @click="startVerify('email')"
            >
              {{ t('验证') }}
            </el-button>
          </div>
          <div v-if="emailUnverifiedNow" class="up-form-help">
            {{ t('未验证的联系邮箱不会收到通知，通知会发到登录邮箱。') }}
          </div>
          <div v-else class="up-form-help">{{ t('同上，接收邮件通知') }}</div>
          <div v-if="showEmailVerify" class="up-verify">
            <captcha-box
              v-if="needCaptcha && authOptions"
              ref="emailCaptchaRef"
              v-model="emailCaptcha"
              :config="authOptions.captcha"
            />
            <div class="up-code-row">
              <el-input
                ref="emailCodeRef"
                v-model="emailCode"
                data-code-input="email"
                :maxlength="authOptions?.code.length ?? 6"
                :placeholder="t('请输入验证码')"
              />
              <el-button
                data-send="email"
                :disabled="cdEmail.seconds.value > 0"
                :loading="cdEmail.sending.value"
                @click="sendCode('email')"
              >
                {{
                  cdEmail.seconds.value > 0
                    ? t('{n}s 后可重发', { n: cdEmail.seconds.value })
                    : t('获取验证码')
                }}
              </el-button>
            </div>
            <div v-if="emailCodeErr" class="up-code-err">
              {{ emailCodeErr }}
            </div>
            <div v-else-if="emailChannelOff" class="up-form-help">
              {{
                t('该验证渠道暂未启用，可以直接保存（保存后会标为未验证）。')
              }}
            </div>
          </div>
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
      <!-- 自己的资料没取到：表单是空的，存上去会把邮箱、手机、备注清掉，所以不能保存 -->
      <load-gate-notice
        :failed="adminGate.failed.value"
        :reason="adminGate.error.value"
        @retry="loadAdmin"
      />
      <div class="up-form-grid">
        <el-form-item :label="t('昵称')" prop="nickname">
          <el-input
            :disabled="!adminGate.canSave.value"
            :maxlength="50"
            v-model="adminForm.nickname"
            :placeholder="t('顶栏显示的名字')"
          />
        </el-form-item>
        <el-form-item :label="t('邮箱地址')" prop="email">
          <el-input
            :disabled="!adminGate.canSave.value"
            :maxlength="100"
            v-model="adminForm.email"
            :placeholder="t('用于接收通知')"
          />
        </el-form-item>
        <el-form-item :label="t('手机号')" prop="phone">
          <el-input
            :disabled="!adminGate.canSave.value"
            :maxlength="20"
            v-model="adminForm.phone"
            placeholder="-"
          />
        </el-form-item>
        <el-form-item :label="t('备注')" class="is-full">
          <el-input
            :disabled="!adminGate.canSave.value"
            type="textarea"
            :rows="3"
            :maxlength="200"
            v-model="adminForm.notes"
            placeholder="-"
          />
        </el-form-item>
      </div>
      <el-form-item class="up-form-submit">
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!adminGate.canSave.value"
          @click="submitAdmin"
        >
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
  import { ref, reactive, computed, nextTick, watch, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import {
    CONTACT_EMAIL_NEED_CODE,
    CONTACT_PHONE_NEED_CODE,
    errorCodeOf,
    isContactEmail,
    isContactMobile,
    isLandline,
    normalizeContactPhone,
    sameContactEmail,
    sameContactPhone,
    unverifiedOf,
    VERIFY_CODE_CHANNEL_UNAVAILABLE,
    VERIFY_CODE_INVALID
  } from '#/console/contact-verify';
  import { createLoadGate, sameValue } from '#/utils/load-gate';
  import CaptchaBox from '@/components/smart/captcha/CaptchaBox.vue';
  import { useSendCode } from '@/components/smart/captcha/use-send-code';
  import {
    getAuthOptions,
    type AuthOptions,
    type CaptchaPayload
  } from '@/api/smart/auth-extra';
  import { getLoginMode } from '@/utils/login-mode';
  import {
    getMyTenant,
    sendTenantContactCode,
    updateMyTenant
  } from '@/api/smart/market';
  import { updateAdminProfile } from '@/api/smart/admin-entry';
  import { useUserStore } from '@/store/modules/user';

  defineProps<{
    /** 外面已有的资料。表单不照它填：租户端、管理端都是自己取一次完整的（它可能只有登录时的那几项） */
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
  const tenantRaw = ref<Record<string, any> | null>(null);
  const authOptions = ref<AuthOptions | null>(null);

  /* ---------- 联系手机 / 邮箱验证码（丙路接口约定第 1 节） ---------- */
  const phoneCode = ref('');
  const emailCode = ref('');
  const phoneCodeOpen = ref(false);
  const emailCodeOpen = ref(false);
  const phoneCodeErr = ref('');
  const emailCodeErr = ref('');
  const phoneNoCode = ref(false);
  const emailNoCode = ref(false);
  const phoneChannelOff = ref(false);
  const emailChannelOff = ref(false);
  const phoneCaptcha = ref<CaptchaPayload | null>(null);
  const emailCaptcha = ref<CaptchaPayload | null>(null);
  const phoneCaptchaRef = ref<InstanceType<typeof CaptchaBox> | null>(null);
  const emailCaptchaRef = ref<InstanceType<typeof CaptchaBox> | null>(null);
  const phoneCodeRef = ref<{ focus?: () => void } | null>(null);
  const emailCodeRef = ref<{ focus?: () => void } | null>(null);
  const cdPhone = useSendCode(60);
  const cdEmail = useSendCode(60);

  const needCaptcha = computed(() => !!authOptions.value?.captcha.send_code);
  const unverified = computed(() => unverifiedOf(tenantRaw.value));
  const phoneIsLandline = computed(() => isLandline(form.contact_phone));
  const phoneIsMobile = computed(() => isContactMobile(form.contact_phone));
  const emailValid = computed(() => isContactEmail(form.contact_email));
  const phoneUnverifiedNow = computed(
    () =>
      unverified.value.phone &&
      !phoneIsLandline.value &&
      sameContactPhone(form.contact_phone, tenantRaw.value?.contact_phone || '')
  );
  const emailUnverifiedNow = computed(
    () =>
      unverified.value.email &&
      sameContactEmail(form.contact_email, tenantRaw.value?.contact_email || '')
  );
  const phoneChanged = computed(
    () =>
      phoneIsMobile.value &&
      !sameContactPhone(
        form.contact_phone,
        tenantRaw.value?.contact_phone || ''
      )
  );
  const emailChanged = computed(
    () =>
      emailValid.value &&
      !sameContactEmail(
        form.contact_email,
        tenantRaw.value?.contact_email || ''
      )
  );
  const showPhoneVerify = computed(
    () =>
      phoneIsMobile.value &&
      !phoneNoCode.value &&
      (phoneCodeOpen.value || phoneChanged.value)
  );
  const showEmailVerify = computed(
    () =>
      emailValid.value &&
      !emailNoCode.value &&
      (emailCodeOpen.value || emailChanged.value)
  );

  const resetVerifyState = () => {
    phoneCode.value = '';
    emailCode.value = '';
    phoneCodeOpen.value = false;
    emailCodeOpen.value = false;
    phoneCodeErr.value = '';
    emailCodeErr.value = '';
    phoneNoCode.value = false;
    emailNoCode.value = false;
    phoneChannelOff.value = false;
    emailChannelOff.value = false;
    phoneCaptcha.value = null;
    emailCaptcha.value = null;
  };

  watch(
    () => form.contact_phone,
    () => {
      phoneCode.value = '';
      phoneCodeErr.value = '';
      phoneNoCode.value = false;
      phoneChannelOff.value = false;
      if (
        !phoneIsMobile.value ||
        (sameContactPhone(
          form.contact_phone,
          tenantRaw.value?.contact_phone || ''
        ) &&
          !unverified.value.phone)
      ) {
        phoneCodeOpen.value = false;
      }
    }
  );
  watch(
    () => form.contact_email,
    () => {
      emailCode.value = '';
      emailCodeErr.value = '';
      emailNoCode.value = false;
      emailChannelOff.value = false;
      if (
        !emailValid.value ||
        (sameContactEmail(
          form.contact_email,
          tenantRaw.value?.contact_email || ''
        ) &&
          !unverified.value.email)
      ) {
        emailCodeOpen.value = false;
      }
    }
  );

  const rules: FormRules = {
    name: [{ required: true, message: t('请输入账户名称'), trigger: 'blur' }],
    contact_email: [
      { type: 'email', message: t('邮箱格式不正确'), trigger: 'blur' }
    ],
    contact_phone: [
      {
        validator: (_r: unknown, v: string, cb: (e?: Error) => void) => {
          const s = (v || '').trim();
          if (!s || isContactMobile(s) || isLandline(s)) return cb();
          cb(new Error(t('电话格式不正确')));
        },
        trigger: 'blur'
      }
    ]
  };

  const sendCode = async (channel: 'email' | 'sms') => {
    const isEmail = channel === 'email';
    const target = isEmail
      ? form.contact_email.trim()
      : normalizeContactPhone(form.contact_phone);
    if (isEmail ? !isContactEmail(target) : !isContactMobile(target)) {
      KitMessage.error(
        isEmail ? t('邮箱格式不正确') : t('手机号格式不正确')
      );
      return;
    }
    const captcha = isEmail ? emailCaptcha.value : phoneCaptcha.value;
    if (needCaptcha.value && !captcha) {
      KitMessage.error(t('请先完成人机验证'));
      return;
    }
    const cd = isEmail ? cdEmail : cdPhone;
    const codeErr = isEmail ? emailCodeErr : phoneCodeErr;
    const boxOpen = isEmail ? emailCodeOpen : phoneCodeOpen;
    const noCode = isEmail ? emailNoCode : phoneNoCode;
    const chOff = isEmail ? emailChannelOff : phoneChannelOff;
    const codeRef = isEmail ? emailCodeRef : phoneCodeRef;
    codeErr.value = '';
    boxOpen.value = true;
    let sent = false;
    try {
      let need = true;
      const ok = await cd.send(async () => {
        sent = true;
        const r = await sendTenantContactCode({
          channel,
          target,
          captcha: captcha ?? undefined
        });
        need = r.need_code;
        if (!need) return 0;
        return authOptions.value?.code.interval ?? 60;
      });
      if (!ok) return;
      if (!need) {
        cd.stop();
        noCode.value = true;
        boxOpen.value = false;
        KitMessage.info(t('无需验证，可以直接保存'));
        return;
      }
      KitMessage.success(t('验证码已发送'));
      await nextTick();
      codeRef.value?.focus?.();
    } catch (e: any) {
      if (errorCodeOf(e) === VERIFY_CODE_CHANNEL_UNAVAILABLE) {
        chOff.value = true;
        KitMessage.info(
          e.message || t('该验证渠道暂未启用，可以直接保存（保存后会标为未验证）。')
        );
      } else {
        KitMessage.error(e.message || t('发送失败'));
      }
    } finally {
      if (sent) (isEmail ? emailCaptchaRef : phoneCaptchaRef).value?.refresh?.();
    }
  };

  const startVerify = async (channel: 'email' | 'sms') => {
    const isEmail = channel === 'email';
    (isEmail ? emailCodeOpen : phoneCodeOpen).value = true;
    (isEmail ? emailCodeErr : phoneCodeErr).value = '';
    await nextTick();
    if (needCaptcha.value) {
      (isEmail ? emailCodeRef : phoneCodeRef).value?.focus?.();
      return;
    }
    await sendCode(channel);
  };

  const load = () => {
    loading.value = true;
    Promise.all([
      getMyTenant(),
      getAuthOptions().catch(() => null)
    ])
      .then(([d, opt]: [any, AuthOptions | null]) => {
        tenantRaw.value = d || null;
        authOptions.value = opt;
        Object.assign(form, {
          name: d?.name || '',
          contact_name: d?.contact_name || '',
          contact_email: d?.contact_email || '',
          contact_phone: d?.contact_phone || '',
          address: d?.address || ''
        });
        resetVerifyState();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (loading.value = false));
  };

  const submit = () => {
    formRef.value?.validate?.(async (valid) => {
      if (!valid) return;
      phoneCodeErr.value = '';
      emailCodeErr.value = '';
      const sentEmailCode = emailCode.value.trim();
      const sentPhoneCode = phoneCode.value.trim();
      saving.value = true;
      try {
        await updateMyTenant({
          ...form,
          contact_email: form.contact_email.trim(),
          contact_phone: normalizeContactPhone(form.contact_phone),
          ...(sentEmailCode ? { contact_email_code: sentEmailCode } : {}),
          ...(sentPhoneCode ? { contact_phone_code: sentPhoneCode } : {})
        });
        KitMessage.success(t('已保存'));
        // 顶栏昵称显示的是租户名称，改名后同步进 store，不用刷新页面
        userStore.setInfo({
          ...(userStore.info as any),
          nickname: form.name || (userStore.info as any)?.nickname
        });
        load();
        emit('done');
      } catch (e: any) {
        const code = errorCodeOf(e);
        if (code === CONTACT_EMAIL_NEED_CODE) {
          emailNoCode.value = false;
          emailCodeOpen.value = true;
          emailCodeErr.value = e.message || t('请先获取并填写邮箱验证码');
          await nextTick();
          emailCodeRef.value?.focus?.();
        } else if (code === CONTACT_PHONE_NEED_CODE) {
          phoneNoCode.value = false;
          phoneCodeOpen.value = true;
          phoneCodeErr.value = e.message || t('请先获取并填写短信验证码');
          await nextTick();
          phoneCodeRef.value?.focus?.();
        } else if (code === VERIFY_CODE_INVALID) {
          const msg = e.message || t('验证码错误或已过期');
          if (sentEmailCode && !sentPhoneCode) {
            emailCodeOpen.value = true;
            emailCodeErr.value = msg;
            await nextTick();
            emailCodeRef.value?.focus?.();
          } else if (sentPhoneCode && !sentEmailCode) {
            phoneCodeOpen.value = true;
            phoneCodeErr.value = msg;
            await nextTick();
            phoneCodeRef.value?.focus?.();
          } else {
            if (sentEmailCode || emailCodeOpen.value) {
              emailCodeOpen.value = true;
              emailCodeErr.value = msg;
            }
            if (sentPhoneCode || phoneCodeOpen.value) {
              phoneCodeOpen.value = true;
              phoneCodeErr.value = msg;
            }
          }
        } else {
          KitMessage.error(e.message || t('保存失败'));
        }
      } finally {
        saving.value = false;
      }
    });
  };

  // ---- 管理端自助资料 ----
  /*
   * 自己的资料「先取到，才能存」（utils/load-gate.ts）。
   * 以前表单是照外面传进来的资料填的：完整资料没取到时（取数失败被悄悄吞掉）只有昵称，
   * 邮箱、手机、备注是空的，点保存就把这三项清掉。现在表单自己取一次，没取到不能保存。
   * 保存接口是整份覆盖（邮箱、手机、备注没带或带空都是清空），所以取到以后四项一起交；一项没改就不发请求。
   */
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
  const adminGate = createLoadGate<Record<string, any>>({
    onBlocked: () => KitMessage.error(t('数据没取到，不能保存'))
  });
  /** 整理成交给后端的样子：取回来的原值和表单现在的值都过这一遍，才比得出改没改 */
  const adminBody = (x?: Record<string, any> | null) => ({
    nickname: x?.nickname || '',
    email: x?.email || '',
    phone: x?.phone || '',
    introduction: x?.notes || ''
  });
  /** 表单是照哪一份资料填的 */
  let adminBase = adminBody(null);
  const loadAdmin = async () => {
    const r = await adminGate.load(() => userStore.fetchUserInfo());
    if (r.status !== 'ok') return;
    adminBase = adminBody(r.data);
    Object.assign(adminForm, {
      nickname: adminBase.nickname,
      email: adminBase.email,
      phone: adminBase.phone,
      notes: adminBase.introduction
    });
  };
  const submitAdmin = () => {
    // 没取到自己的资料就不发请求：按钮禁用是给人看的，这一行才是保险
    if (!adminGate.assertReady()) return;
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      const body = adminBody(adminForm);
      if (sameValue(adminBase, body)) {
        KitMessage.info(t('没有改动，不用保存'));
        return;
      }
      saving.value = true;
      updateAdminProfile(body)
        .then(() => loadAdmin())
        .then(() => {
          KitMessage.success(t('已保存'));
          emit('done');
        })
        .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
        .finally(() => (saving.value = false));
    });
  };

  onMounted(() => {
    if (isTenant) load();
    else loadAdmin();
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

  .up-contact-row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;

    :deep(.el-input) {
      flex: 1;
    }
  }

  .up-verify {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-top: 8px;
  }

  .up-code-row {
    width: 100%;
    display: flex;
    gap: 8px;

    :deep(.el-input) {
      flex: 1;
    }
  }

  .up-code-err {
    font-size: 12px;
    line-height: 1.5;
    color: var(--el-color-danger);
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
