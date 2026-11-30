<script lang="ts" setup>
import type { AuthOptions, CaptchaPayload, Channel } from '#/api/auth';

import { computed, reactive, ref, watch } from 'vue';

import { ElDialog, ElMessage } from 'element-plus';

import {
  bindContact,
  getAuthOptions,
  initPassword,
  isEmail,
  isPhone,
  passwordProblem,
  sendBindCode,
  sendInitPasswordCode,
} from '#/api/auth';
import CaptchaBox from '#/views/_core/authentication/parts/captcha-box.vue';
import { useCountdown } from '#/views/_core/authentication/parts/use-countdown';

/**
 * 账号安全里要收验证码的两件事，共用一个弹窗：
 *  - sms / email：绑定或更换登录手机、登录邮箱（验证码发到新的手机或邮箱）；
 *  - password：首次设置登录密码（验证码发到已绑定的手机或邮箱）。
 */
const props = defineProps<{ kind: 'email' | 'password' | 'sms' }>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>({ default: false });

const options = ref<AuthOptions | null>(null);
const form = reactive({ again: '', code: '', password: '', target: '' });
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();
const cd = useCountdown();
const busy = ref(false);
/** 首次设密码时，验证码实际发到了哪个渠道 */
const sentVia = ref('');

const isPassword = computed(() => props.kind === 'password');
const channel = computed(() => props.kind as Channel);
const label = computed(() => (props.kind === 'email' ? '邮箱' : '手机号'));
const title = computed(() =>
  isPassword.value ? '设置登录密码' : `绑定登录${label.value}`,
);
const needCaptcha = computed(() => Boolean(options.value?.captcha.send_code));

function targetProblem() {
  if (isPassword.value) return '';
  const t = form.target.trim();
  if (!t) return `请输入新的${label.value}`;
  if (props.kind === 'email' ? !isEmail(t) : !isPhone(t))
    return `${label.value}格式不对`;
  return '';
}

async function sendCode() {
  const p = targetProblem();
  if (p) return ElMessage.warning(p);
  if (needCaptcha.value && !captcha.value)
    return ElMessage.warning('请先完成人机验证');
  const ok = await cd.run(async () => {
    if (isPassword.value) {
      sentVia.value = await sendInitPasswordCode({ captcha: captcha.value });
    } else {
      await sendBindCode({
        captcha: captcha.value,
        channel: channel.value,
        target: form.target.trim(),
      });
    }
  });
  if (ok) ElMessage.success('验证码已发送');
  if (needCaptcha.value) captchaRef.value?.refresh();
}

async function submit() {
  const p =
    targetProblem() ||
    (form.code.trim() ? '' : '请输入验证码') ||
    (isPassword.value
      ? passwordProblem(form.password) ||
        (form.again === form.password ? '' : '两次输入的密码不一致')
      : '');
  if (p) return ElMessage.warning(p);
  busy.value = true;
  try {
    if (isPassword.value) {
      await initPassword({
        channel: (sentVia.value as Channel) || undefined,
        code: form.code.trim(),
        new_password: form.password,
      });
      ElMessage.success('登录密码已设置');
    } else {
      await bindContact({
        channel: channel.value,
        code: form.code.trim(),
        target: form.target.trim(),
      });
      ElMessage.success(`登录${label.value}已绑定`);
    }
    resetAll();
    open.value = false;
    emit('done');
  } catch {
    /* 验证码不对等原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

/** 清掉上一次的号码、验证码、密码、发码渠道和倒计时 */
function resetAll() {
  Object.assign(form, { again: '', code: '', password: '', target: '' });
  sentVia.value = '';
  cd.stop();
}

// 弹窗 destroy-on-close 只销毁 DOM，这里的状态和倒计时一直在（手机、邮箱、设密码共用这一个）。
// 换了一种打开：全部清掉，否则手机那边的倒计时会锁住邮箱的「发送验证码」。
// 同一种关了再开：号码、验证码和发到了哪个渠道都留着（可能正等着验证码），只清密码框。
// 人机验证框是重建的，旧票据作废。
let lastKind = props.kind;
watch(open, async (v) => {
  if (!v) return;
  if (props.kind === lastKind) Object.assign(form, { again: '', password: '' });
  else resetAll();
  lastKind = props.kind;
  captcha.value = null;
  options.value = await getAuthOptions();
});
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    destroy-on-close
    :title="title"
    width="460px"
  >
    <form v-if="options" class="cd" @submit.prevent="submit">
      <p v-if="isPassword" class="sc-muted sc-small cd-tip">
        验证码会发到你已经绑定的登录手机或登录邮箱。
      </p>
      <label v-else class="cd-field">
        <span>新的{{ label }}</span>
        <input
          v-model="form.target"
          class="fm-input"
          :inputmode="kind === 'email' ? 'email' : 'tel'"
        />
      </label>

      <div v-if="needCaptcha" class="cd-field">
        <span>人机验证</span>
        <CaptchaBox
          ref="captchaRef"
          v-model="captcha"
          :config="options.captcha"
        />
      </div>

      <label class="cd-field">
        <span>验证码</span>
        <span class="cd-code">
          <input
            v-model="form.code"
            autocomplete="one-time-code"
            class="fm-input"
            inputmode="numeric"
            :maxlength="options.code.length"
          />
          <button
            class="sc-btn"
            :disabled="cd.sending.value || cd.seconds.value > 0"
            type="button"
            @click="sendCode"
          >
            {{
              cd.seconds.value > 0
                ? `${cd.seconds.value} 秒后重发`
                : '发送验证码'
            }}
          </button>
        </span>
      </label>

      <template v-if="isPassword">
        <label class="cd-field">
          <span>登录密码</span>
          <input
            v-model="form.password"
            autocomplete="new-password"
            class="fm-input"
            placeholder="至少 8 位，同时有字母和数字"
            type="password"
          />
        </label>
        <label class="cd-field">
          <span>再输一次</span>
          <input
            v-model="form.again"
            autocomplete="new-password"
            class="fm-input"
            type="password"
          />
        </label>
      </template>

      <div class="fm-foot">
        <button class="sc-btn" type="button" @click="open = false">取消</button>
        <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
          确定
        </button>
      </div>
    </form>
  </ElDialog>
</template>

<style scoped>
.cd {
  font-size: 14px;
}

.cd-tip {
  margin-bottom: 14px;
}

.cd-field {
  display: block;
  margin-bottom: 14px;
}

.cd-field > span:first-child {
  display: block;
  margin-bottom: 6px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.cd-code {
  display: flex;
  gap: 8px;
}

.cd-code .sc-btn {
  flex: none;
  justify-content: center;
  min-width: 112px;
  height: 34px;
}
</style>
