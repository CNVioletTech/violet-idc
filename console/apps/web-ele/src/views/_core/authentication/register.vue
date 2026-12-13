<script lang="ts" setup>
import type { AuthOptions, CaptchaPayload, Channel } from '#/api/auth';

import { computed, onMounted, reactive, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  getAuthOptions,
  isEmail,
  isPhone,
  passwordProblem,
  sendAuthCode,
} from '#/api/auth';
import { t } from '#/console/i18n';
import { readBack } from '#/console/mode';
import { useAuthStore } from '#/store';

import CaptchaBox from './parts/captcha-box.vue';
import { useCountdown } from './parts/use-countdown';

import './parts/auth.css';

defineOptions({ name: 'Register' });

/**
 * 注册。要不要填邮箱、手机号由后台决定（都不要 / 必填其一 / 都必填 / 二选一），
 * 填了就要收验证码。注册成功直接登录。
 */
const authStore = useAuthStore();
/**
 * 推广码 / 渠道码：从注册链接的 ?ref= 带进来，页面上不让客户自己填。
 * 注册（包括验证码登录时自动注册）时交给后端，由后端判断它是推广人还是渠道。
 */
const route = useRoute();
const refCode = String(route.query.ref ?? '')
  .trim()
  .slice(0, 64);
/**
 * 从官网页面过来的（?back=，见 console/mode.ts 的 readBack）：登录 / 注册成功后整页回到那一页，
 * 不进控制台；和 redirect 同时有时以它为准。不合格的当没有。
 */
const back = readBack(route.query.back);
const afterLogin = back ? () => window.location.assign(back) : undefined;
/**
 * 登录页和注册页之间来回切时要带着走的参数：推广码，和「登录后回到哪一页」
 * （从访客选购页过来的人，注册完也要回到刚才那一页；从官网页面过来的回官网那一页）。
 */
const carry = {
  ...(refCode ? { ref: refCode } : {}),
  ...(route.query.redirect ? { redirect: route.query.redirect } : {}),
  ...(back ? { back } : {}),
};

const options = ref<AuthOptions | null>(null);
const form = reactive({
  again: '',
  agree: false,
  email: '',
  emailCode: '',
  password: '',
  phone: '',
  smsCode: '',
  username: '',
});
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();
const emailCd = useCountdown();
const smsCd = useCountdown();
/**
 * 这张表单里短信验证码已经成功发到的手机号，没发过是空串（需求表 #9）。
 * 只在后台开着「发验证码要人机验证」时记：那样这条短信本身就是做过人机验证才发出来的，
 * 注册时就不用再做一遍（见下面的 captchaDoneBySms）。手机号改了就对不上，不算数。
 */
const smsSentTo = ref('');

/* ---------- 注册表单的草稿（需求表 #9） ---------- */

/**
 * 客户填到一半刷新了页面、或者切到登录页再回来，填过的内容不能没了。
 * 放在 sessionStorage 里：只在当前标签页有效，关掉标签页就没了，不长期留在这台电脑上。
 * 存的字段（整条 JSON 放在这一个键下）：用户名 username、邮箱 email、邮箱验证码 emailCode、
 * 手机号 phone、短信验证码 smsCode、是否勾选协议 agree、短信已发到的号码 smsSentTo。
 * 密码和「再输一次密码」不存：明文密码不落到浏览器存储里，回来重输一遍。
 * 注册成功后整条删掉。
 */
const DRAFT_KEY = 'smart_register_draft';

interface RegisterDraft {
  agree: boolean;
  email: string;
  emailCode: string;
  phone: string;
  smsCode: string;
  smsSentTo: string;
  username: string;
}

function readDraft(): Partial<RegisterDraft> {
  try {
    const d = JSON.parse(sessionStorage.getItem(DRAFT_KEY) || 'null');
    return d && typeof d === 'object' ? d : {};
  } catch {
    // 隐私模式不让读、内容被改坏了：当作没有草稿，从空表单开始
    return {};
  }
}

function writeDraft(d: RegisterDraft) {
  try {
    sessionStorage.setItem(DRAFT_KEY, JSON.stringify(d));
  } catch {
    // 隐私模式不让写、存满了：存不下就算了，不影响这次注册
  }
}

function clearDraft() {
  try {
    sessionStorage.removeItem(DRAFT_KEY);
  } catch {
    // 同上：删不掉也不影响注册结果
  }
}

/** 进页面时把上次填的内容填回去。存的东西可能被改过，只认类型对的 */
function restoreDraft() {
  const d = readDraft();
  const text = (v: unknown) => (typeof v === 'string' ? v : '');
  form.username = text(d.username);
  form.email = text(d.email);
  form.emailCode = text(d.emailCode);
  form.phone = text(d.phone);
  form.smsCode = text(d.smsCode);
  form.agree = d.agree === true;
  smsSentTo.value = text(d.smsSentTo);
}

restoreDraft();

/** 注册成功以后不再存：成功后可能还停在这一页（比如等着整页跳回官网），别把刚删掉的草稿又写回去 */
let registered = false;
watch(
  (): RegisterDraft => ({
    agree: form.agree,
    email: form.email,
    emailCode: form.emailCode,
    phone: form.phone,
    smsCode: form.smsCode,
    smsSentTo: smsSentTo.value,
    username: form.username,
  }),
  (d) => {
    if (!registered) writeDraft(d);
  },
);

const need = computed(() => options.value?.register.require || 'none');
const emailRequired = computed(() => ['both', 'email'].includes(need.value));
const phoneRequired = computed(() => ['both', 'phone'].includes(need.value));
const showEmail = computed(
  () =>
    options.value?.register.email_available ||
    emailRequired.value ||
    need.value === 'either',
);
const showPhone = computed(
  () =>
    options.value?.register.sms_available ||
    phoneRequired.value ||
    need.value === 'either',
);
const needCaptcha = computed(
  () =>
    Boolean(options.value?.captcha.register) ||
    (Boolean(options.value?.captcha.send_code) &&
      (showEmail.value || showPhone.value)),
);
/**
 * 短信验证码已经发到现在填的这个手机号，而且发码那一步做过人机验证
 * （后台开着「发验证码要人机验证」，手机号和发码时一样）。
 */
const smsSentHere = computed(() => {
  const phone = form.phone.trim();
  return (
    Boolean(options.value?.captcha.send_code) &&
    showPhone.value &&
    phone !== '' &&
    phone === smsSentTo.value
  );
});
/**
 * 注册这一步可以不再做人机验证：发短信时已经做过了，手机号没改，短信验证码也填了。
 * 以前发完短信人机验证就被换掉，客户填完短信码点注册又被要求重做一遍（需求表 #9）。
 * 后端（POST /v1/auth/register）对「带了手机号和短信验证码、并且发码要人机验证」的注册不再查人机验证，
 * 短信验证码照样核验，核不过注册失败。邮箱验证码不算，后端只认短信。
 */
const captchaDoneBySms = computed(
  () => smsSentHere.value && form.smsCode.trim() !== '',
);
/**
 * 人机验证框旁边的一句提示：告诉客户注册时不用再做了。框还得留着，重发短信、发邮箱验证码时要用。
 * 注册本来就不要人机验证（只有发码要）时不用提示。
 */
const showSmsCaptchaHint = computed(
  () => smsSentHere.value && Boolean(options.value?.captcha.register),
);
const agreements = computed(() => options.value?.agreements ?? []);
const mustAgree = computed(
  () => agreements.value.length > 0 || options.value?.agreement_required,
);

function problem() {
  const u = form.username.trim();
  if (u.length < 3 || u.length > 64) return '用户名要 3 到 64 位';
  const pp = passwordProblem(form.password);
  if (pp) return pp;
  if (form.again !== form.password) return '两次输入的密码不一致';
  const email = form.email.trim();
  const phone = form.phone.trim();
  if (showEmail.value) {
    if (!email && emailRequired.value) return '请输入邮箱';
    if (email && !isEmail(email)) return '邮箱格式不对';
    if (email && !form.emailCode.trim()) return '请输入邮箱验证码';
  }
  if (showPhone.value) {
    if (!phone && phoneRequired.value) return '请输入手机号';
    if (phone && !isPhone(phone)) return '手机号格式不对';
    if (phone && !form.smsCode.trim()) return '请输入短信验证码';
  }
  if (need.value === 'either' && !email && !phone)
    return '邮箱和手机号至少填一个';
  if (mustAgree.value && !form.agree) return '请先阅读并同意用户协议';
  if (
    options.value?.captcha.register &&
    !captchaDoneBySms.value &&
    !captcha.value
  )
    return '请先完成人机验证';
  return '';
}

async function sendCode(channel: Channel) {
  const target = (channel === 'email' ? form.email : form.phone).trim();
  if (!target)
    return ElMessage.warning(
      channel === 'email' ? t('请先填写邮箱') : t('请先填写手机号'),
    );
  if (channel === 'email' ? !isEmail(target) : !isPhone(target))
    return ElMessage.warning(
      channel === 'email' ? t('邮箱格式不对') : t('手机号格式不对'),
    );
  if (options.value?.captcha.send_code && !captcha.value)
    return ElMessage.warning(t('请先完成人机验证'));
  const cd = channel === 'email' ? emailCd : smsCd;
  const ok = await cd.run(() =>
    sendAuthCode({
      captcha: captcha.value,
      channel,
      scene: 'register',
      target,
    }),
  );
  if (ok) {
    ElMessage.success(t('验证码已发送'));
    // 记下短信发到了哪个号：这次发码做过人机验证，注册时就不用再做（见 captchaDoneBySms）
    if (channel === 'sms' && options.value?.captcha.send_code)
      smsSentTo.value = target;
  }
  // 人机验证是一次性的，发码用掉了就换新的（再发验证码时要用）
  if (options.value?.captcha.send_code) captchaRef.value?.refresh();
}

async function submit() {
  const p = problem();
  if (p) return ElMessage.warning(t(p));
  const body: Record<string, unknown> = {
    password: form.password,
    username: form.username.trim(),
    via: 'register',
  };
  if (mustAgree.value) body.agree = true;
  if (refCode) body.ref = refCode;
  if (showEmail.value && form.email.trim()) {
    body.email = form.email.trim();
    body.email_code = form.emailCode.trim();
  }
  if (showPhone.value && form.phone.trim()) {
    body.phone = form.phone.trim();
    body.sms_code = form.smsCode.trim();
  }
  // 发短信时已经做过人机验证的，不再带人机验证字段（后端这种情况也不查）
  const withCaptcha =
    Boolean(options.value?.captcha.register) && !captchaDoneBySms.value;
  if (withCaptcha) Object.assign(body, captcha.value);
  try {
    // 失败（用户名被占用、验证码不对……）会抛出来，原因已由请求层提示
    await authStore.authLogin(body, afterLogin);
  } catch {
    // 带上去的人机验证已经用掉了，换一道新的；没带的还能接着用，不动它
    if (withCaptcha) captchaRef.value?.refresh();
    return;
  }
  // 注册成功：草稿删掉。这时可能已经跳进控制台（这个页面已卸载），或者正要整页跳回官网
  registered = true;
  clearDraft();
}

onMounted(async () => {
  options.value = await getAuthOptions();
});
</script>

<template>
  <form class="af" @submit.prevent="submit">
    <h2>{{ t('注册账号') }}</h2>
    <p class="af-sub">{{ t('注册后直接进入控制台') }}</p>
    <p v-if="refCode" class="af-notice">
      {{ t('推广码 {code} 已自动填入', { code: refCode }) }}
    </p>

    <template v-if="options">
      <p v-if="!options.register.enabled" class="af-block">
        {{ t('这个站点没有开放自助注册，请联系客服开通账号。') }}
      </p>

      <template v-else>
        <label class="af-field">
          <span>{{ t('用户名') }}</span>
          <input
            v-model="form.username"
            autocomplete="username"
            class="fm-input"
            maxlength="64"
          />
        </label>
        <label class="af-field">
          <span>{{ t('密码') }}</span>
          <input
            v-model="form.password"
            autocomplete="new-password"
            class="fm-input"
            :placeholder="t('至少 8 位，同时有字母和数字')"
            type="password"
          />
        </label>
        <label class="af-field">
          <span>{{ t('再输一次密码') }}</span>
          <input
            v-model="form.again"
            autocomplete="new-password"
            class="fm-input"
            type="password"
          />
        </label>

        <template v-if="showEmail">
          <label class="af-field">
            <span
              >{{ t('邮箱') }}<i v-if="!emailRequired">{{ t('选填') }}</i></span
            >
            <input
              v-model="form.email"
              autocomplete="email"
              class="fm-input"
              inputmode="email"
            />
          </label>
        </template>
        <template v-if="showPhone">
          <label class="af-field">
            <span
              >{{ t('手机号')
              }}<i v-if="!phoneRequired">{{ t('选填') }}</i></span
            >
            <input
              v-model="form.phone"
              autocomplete="tel"
              class="fm-input"
              inputmode="tel"
            />
          </label>
        </template>

        <div v-if="needCaptcha" class="af-field">
          <span>{{ t('人机验证') }}</span>
          <CaptchaBox
            ref="captchaRef"
            v-model="captcha"
            :config="options.captcha"
          />
          <p v-if="showSmsCaptchaHint" class="fm-hint">
            {{
              t(
                '短信验证码已发送，注册时不用再做人机验证；再发验证码时才需要。',
              )
            }}
          </p>
        </div>

        <label v-if="showEmail && form.email.trim()" class="af-field">
          <span>{{ t('邮箱验证码') }}</span>
          <span class="af-code">
            <input
              v-model="form.emailCode"
              autocomplete="off"
              class="fm-input"
              inputmode="numeric"
              :maxlength="options.code.length"
            />
            <button
              class="sc-btn"
              :disabled="emailCd.sending.value || emailCd.seconds.value > 0"
              type="button"
              @click="sendCode('email')"
            >
              {{
                emailCd.seconds.value > 0
                  ? t('{n} 秒后重发', { n: emailCd.seconds.value })
                  : t('发送验证码')
              }}
            </button>
          </span>
        </label>
        <label v-if="showPhone && form.phone.trim()" class="af-field">
          <span>{{ t('短信验证码') }}</span>
          <span class="af-code">
            <input
              v-model="form.smsCode"
              autocomplete="one-time-code"
              class="fm-input"
              inputmode="numeric"
              :maxlength="options.code.length"
            />
            <button
              class="sc-btn"
              :disabled="smsCd.sending.value || smsCd.seconds.value > 0"
              type="button"
              @click="sendCode('sms')"
            >
              {{
                smsCd.seconds.value > 0
                  ? t('{n} 秒后重发', { n: smsCd.seconds.value })
                  : t('发送验证码')
              }}
            </button>
          </span>
        </label>

        <label v-if="mustAgree" class="af-agree">
          <input v-model="form.agree" type="checkbox" />
          <span>
            {{ t('我已阅读并同意')
            }}<template v-for="a in agreements" :key="a.id">{{
              t('《{title}》', { title: a.title })
            }}</template
            ><template v-if="agreements.length === 0">{{
              t('用户协议')
            }}</template>
          </span>
        </label>

        <button
          class="sc-btn sc-btn--pri af-submit"
          :disabled="authStore.loginLoading"
          type="submit"
        >
          {{ authStore.loginLoading ? t('正在注册…') : t('注册') }}
        </button>
      </template>

      <div class="af-links">
        <RouterLink :to="{ path: '/auth/login', query: carry }">
          {{ t('已有账号，去登录') }}
        </RouterLink>
      </div>
    </template>
  </form>
</template>
