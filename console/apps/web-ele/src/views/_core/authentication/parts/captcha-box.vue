<script lang="ts" setup>
import type {
  CaptchaChallenge,
  CaptchaConfig,
  CaptchaPayload,
} from '#/api/auth';

import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue';

import { getCaptchaChallenge } from '#/api/auth';
import { locale, t } from '#/console/i18n';

/**
 * 人机验证。按后台配置渲染其中一种：
 *  - 后端出题：图形 / 算术题是「图片加输入框」；点选题是在图上按提示顺序点；
 *  - 第三方组件：极验 v4、Cloudflare Turnstile，通过后拿到一个令牌。
 * v-model 是随业务请求一起提交的字段；没完成时是 null。
 * 验证结果是一次性的：业务请求不管成功失败，都要调 refresh() 换新的。
 */
const props = defineProps<{ config: CaptchaConfig }>();
const emit = defineEmits<{ verified: [] }>();
const model = defineModel<CaptchaPayload | null>({ default: null });
const provider = computed(() => props.config?.provider || '');
const isChallenge = computed(() => props.config?.mode !== 'widget');

/* ---------- 后端出题 ---------- */
const challenge = ref<CaptchaChallenge | null>(null);
const failed = ref(false);
const answer = ref('');
const clicks = ref<Array<{ dx: number; dy: number; x: number; y: number }>>([]);
const imgRef = ref<HTMLImageElement>();

function sync() {
  const c = challenge.value;
  if (!c?.id) {
    model.value = null;
    return;
  }
  const code =
    c.kind === 'click'
      ? clicks.value.map((p) => `${p.x},${p.y}`).join(';')
      : answer.value.trim();
  model.value = code ? { captcha_code: code, captcha_id: c.id } : null;
}

async function loadChallenge() {
  failed.value = false;
  answer.value = '';
  clicks.value = [];
  model.value = null;
  try {
    challenge.value = await getCaptchaChallenge();
    if (!challenge.value?.id) failed.value = true;
  } catch {
    challenge.value = null;
    failed.value = true;
  }
}

/** 点选题：把点在页面上的位置换算成题面图片的像素坐标 */
function onImageClick(e: MouseEvent) {
  const img = imgRef.value;
  const c = challenge.value;
  if (!img || !c || clicks.value.length >= 8) return;
  const r = img.getBoundingClientRect();
  const dx = e.clientX - r.left;
  const dy = e.clientY - r.top;
  const w = c.width || img.naturalWidth || r.width;
  const h = c.height || img.naturalHeight || r.height;
  clicks.value.push({
    dx,
    dy,
    x: Math.round((dx / r.width) * w),
    y: Math.round((dy / r.height) * h),
  });
  sync();
}

function clearClicks() {
  clicks.value = [];
  sync();
}

/* ---------- 第三方组件 ---------- */
const widgetRef = ref<HTMLElement>();
const widgetError = ref('');
const widgetLoading = ref(false);
const token = ref('');
let geetest: any = null;
let turnstileId: null | string = null;

const w = window as any;
const scripts: Record<string, Promise<void>> = (w.__smartScripts ??= {});
function loadScript(src: string) {
  scripts[src] ??= new Promise<void>((resolve, reject) => {
    const s = document.createElement('script');
    s.src = src;
    s.async = true;
    s.addEventListener('load', () => resolve());
    s.addEventListener('error', () => {
      delete scripts[src];
      reject(new Error(t('验证组件加载失败，请检查网络后重试')));
    });
    document.head.append(s);
  });
  return scripts[src]!;
}

function setToken(value: string) {
  token.value = value;
  model.value = value ? { captcha_token: value } : null;
  if (value) emit('verified');
}

const geetestProduct = computed(() => props.config?.params?.product || 'bind');

async function initGeetest() {
  const id = props.config?.params?.captcha_id;
  if (!id) {
    widgetError.value = t('人机验证没有配置完整，请联系客服');
    return;
  }
  widgetLoading.value = true;
  widgetError.value = '';
  try {
    await loadScript('https://static.geetest.com/v4/gt4.js');
    await new Promise<void>((resolve, reject) => {
      if (!w.initGeetest4)
        return reject(new Error(t('验证组件没有就绪，请刷新页面')));
      w.initGeetest4(
        {
          captchaId: id,
          // 极验自己的界面语言跟着页面走
          language: locale.value === 'en' ? 'eng' : 'zho',
          product: geetestProduct.value,
        },
        (c: any) => {
          geetest = c;
          c.onReady(() => resolve());
          c.onSuccess(() => {
            const r = c.getValidate();
            setToken(r ? JSON.stringify(r) : '');
          });
          c.onError((err: any) => {
            widgetError.value = err?.msg || t('验证组件出错了，请重试');
            reject(new Error(widgetError.value));
          });
          if (geetestProduct.value !== 'bind' && widgetRef.value)
            c.appendTo(widgetRef.value);
        },
      );
    });
  } catch (error: any) {
    widgetError.value = error?.message || t('验证组件加载失败');
  } finally {
    widgetLoading.value = false;
  }
}

async function showGeetest() {
  if (token.value) return;
  if (!geetest) await initGeetest();
  geetest?.showCaptcha();
}

async function initTurnstile() {
  const key = props.config?.params?.site_key;
  if (!key) {
    widgetError.value = t('人机验证没有配置完整，请联系客服');
    return;
  }
  try {
    await loadScript(
      'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit',
    );
    await nextTick();
    if (!w.turnstile || !widgetRef.value)
      throw new Error(t('验证组件没有就绪，请刷新页面'));
    turnstileId = w.turnstile.render(widgetRef.value, {
      callback: (value: string) => setToken(value),
      'error-callback': () => {
        widgetError.value = t('验证没有通过，请重试');
        setToken('');
      },
      'expired-callback': () => setToken(''),
      // 英文页面让 Turnstile 自己的界面也出英文；中文下不传，和原来一样由它自己定
      ...(locale.value === 'en' ? { language: 'en' } : {}),
      sitekey: key,
    });
  } catch (error: any) {
    widgetError.value = error?.message || t('验证组件加载失败');
  }
}

/** 换一道题 / 重置组件 */
async function refresh() {
  if (isChallenge.value) return loadChallenge();
  setToken('');
  widgetError.value = '';
  if (provider.value === 'geetest') geetest?.reset?.();
  else if (provider.value === 'turnstile' && turnstileId !== null)
    w.turnstile?.reset(turnstileId);
}

onMounted(() => {
  if (isChallenge.value) loadChallenge();
  else if (provider.value === 'geetest') {
    if (geetestProduct.value !== 'bind') initGeetest();
  } else if (provider.value === 'turnstile') initTurnstile();
});

onBeforeUnmount(() => {
  if (turnstileId !== null) {
    try {
      w.turnstile?.remove(turnstileId);
    } catch {
      /* 组件已经不在了 */
    }
  }
  geetest?.destroy?.();
});

defineExpose({ refresh });
</script>

<template>
  <div class="cb">
    <template v-if="isChallenge && challenge && challenge.kind !== 'click'">
      <div class="cb-row">
        <input
          v-model="answer"
          :aria-label="t('验证码')"
          autocomplete="off"
          class="fm-input"
          maxlength="16"
          :placeholder="challenge.prompt || t('输入图中的验证码')"
          @input="sync"
        />
        <button
          :aria-label="t('看不清，换一张')"
          class="cb-img"
          type="button"
          @click="refresh"
        >
          <img
            v-if="challenge.image"
            :alt="t('验证码图片')"
            :src="challenge.image"
          />
        </button>
      </div>
    </template>

    <template v-else-if="isChallenge && challenge">
      <div class="cb-head">
        <img v-if="challenge.thumb" :src="challenge.thumb" alt="" />
        <span>{{ challenge.prompt }}</span>
        <button class="sc-link" type="button" @click="clearClicks">
          {{ t('重选') }}
        </button>
        <button class="sc-link" type="button" @click="refresh">
          {{ t('换一张') }}
        </button>
      </div>
      <!-- 点选题没有键盘操作的替代方式，这是题型本身的限制 -->
      <div class="cb-canvas" @click="onImageClick">
        <img
          ref="imgRef"
          :src="challenge.image"
          :alt="t('按提示依次点击图中的目标')"
          draggable="false"
        />
        <span
          v-for="(p, i) in clicks"
          :key="i"
          :style="{ left: `${p.dx}px`, top: `${p.dy}px` }"
        >
          {{ i + 1 }}
        </span>
      </div>
    </template>

    <button
      v-else-if="isChallenge"
      class="sc-link"
      type="button"
      @click="refresh"
    >
      {{ failed ? t('验证码加载失败，点这里重试') : t('正在加载验证码…') }}
    </button>

    <template v-else-if="provider === 'geetest'">
      <div ref="widgetRef"></div>
      <button
        v-if="geetestProduct === 'bind'"
        class="sc-btn cb-wide"
        :class="{ done: token }"
        :disabled="widgetLoading"
        type="button"
        @click="showGeetest"
      >
        {{
          token ? t('人机验证已通过') : widgetError || t('点这里完成人机验证')
        }}
      </button>
    </template>

    <template v-else-if="provider === 'turnstile'">
      <div ref="widgetRef"></div>
      <p v-if="widgetError" class="fm-err">{{ widgetError }}</p>
    </template>

    <p v-else class="fm-err">{{ t('人机验证没有配置，请联系客服') }}</p>
  </div>
</template>

<style scoped>
.cb-row {
  display: flex;
  gap: 8px;
}

.cb-row .fm-input {
  height: 40px;
}

.cb-img {
  flex: none;
  width: 120px;
  height: 40px;
  padding: 0;
  overflow: hidden;
  cursor: pointer;
  background: #fff;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.cb-img img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
}

.cb-head {
  display: flex;
  gap: 10px;
  align-items: center;
  margin-bottom: 6px;
  font-size: 13px;
}

.cb-head img {
  height: 28px;
}

.cb-head span {
  flex: 1;
}

.cb-canvas {
  position: relative;
  overflow: hidden;
  cursor: pointer;
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.cb-canvas img {
  display: block;
  width: 100%;
  user-select: none;
}

.cb-canvas span {
  position: absolute;
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  margin: -11px 0 0 -11px;
  font-size: 12px;
  font-weight: 600;
  color: #fff;
  pointer-events: none;
  background: hsl(var(--primary));
  border: 2px solid #fff;
  border-radius: 50%;
}

.cb-wide {
  justify-content: center;
  width: 100%;
  height: 40px;
}

.cb-wide.done {
  color: #18794e;
  border-color: #18794e;
}

/* 用户端照样稿：直角、灰边、样稿的绿。后台（网页根上有 adm-shell）和后台入口登录页（框在 .al-card 里）保持上面原来的样子 */
:global(html:not(.adm-shell) .cb:not(.al-card .cb) .cb-img),
:global(html:not(.adm-shell) .cb:not(.al-card .cb) .cb-canvas) {
  border-color: #d9d9d9;
  border-radius: 2px;
}

:global(html:not(.adm-shell) .cb:not(.al-card .cb) .cb-wide.done) {
  color: #389e0d;
  background: #f6ffed;
  border-color: #b7eb8f;
}
</style>
