<!--
  人机验证组件：按后端 /v1/auth/options 返回的 captcha 配置渲染。

  - challenge 模式（内置 Smart 图形验证码）：文本/算术题 = 图片 + 输入框；
    点选题 = 图片上点击目标图形，坐标换算成题面像素坐标提交
  - widget 模式：极验 v4（gt4.js）/ Cloudflare Turnstile，用户通过后拿到 token

  v-model 的值是随业务请求一起提交的字段（captcha_id + captcha_code 或 captcha_token）。
  验证码一次性：业务请求失败后请调 refresh() 换一道新题。
-->
<template>
  <div class="smart-captcha">
    <!-- 服务端出题：文本 / 算术 -->
    <template v-if="isChallenge && challenge && challenge.kind !== 'click'">
      <div class="smart-captcha-row">
        <el-input
          v-model="answer"
          clearable
          :placeholder="challenge.prompt || '请输入验证码'"
          :maxlength="16"
          @input="emitValue"
        >
          <template #prefix>
            <el-icon><ProtectOutlined /></el-icon>
          </template>
        </el-input>
        <div class="smart-captcha-img" title="看不清？点击换一张" @click="refresh">
          <img v-if="challenge.image" :src="challenge.image" alt="captcha" />
        </div>
      </div>
    </template>

    <!-- 服务端出题：点选图形 -->
    <template v-else-if="isChallenge && challenge && challenge.kind === 'click'">
      <div class="smart-captcha-click">
        <div class="smart-captcha-click-head">
          <img v-if="challenge.thumb" :src="challenge.thumb" class="smart-captcha-thumb" alt="" />
          <span class="smart-captcha-prompt">{{ challenge.prompt }}</span>
          <el-link type="primary" underline="never" @click="clearClicks">重选</el-link>
          <el-link type="primary" underline="never" @click="refresh">换一张</el-link>
        </div>
        <div class="smart-captcha-canvas" @click="onCanvasClick">
          <img ref="imgRef" :src="challenge.image" alt="captcha" draggable="false" />
          <span
            v-for="(p, i) in clicks"
            :key="i"
            class="smart-captcha-dot"
            :style="{ left: p.dx + 'px', top: p.dy + 'px' }"
            >{{ i + 1 }}</span
          >
        </div>
      </div>
    </template>

    <!-- 出题失败 / 加载中 -->
    <div v-else-if="isChallenge" class="smart-captcha-loading">
      <el-link type="primary" underline="never" @click="refresh">
        {{ loadError ? '验证码加载失败，点击重试' : '正在加载验证码…' }}
      </el-link>
    </div>

    <!-- 极验 -->
    <template v-else-if="provider === 'geetest'">
      <div ref="widgetRef" class="smart-captcha-widget"></div>
      <el-button
        v-if="geetestProduct === 'bind'"
        :type="token ? 'success' : 'default'"
        :loading="widgetLoading"
        style="width: 100%"
        @click="showGeetest"
      >
        {{ token ? '人机验证已通过' : widgetError || '点击完成人机验证' }}
      </el-button>
    </template>

    <!-- Turnstile -->
    <template v-else-if="provider === 'turnstile'">
      <div ref="widgetRef" class="smart-captcha-widget"></div>
      <div v-if="widgetError" class="smart-captcha-error">{{ widgetError }}</div>
    </template>

    <div v-else class="smart-captcha-error">验证码服务未配置</div>
  </div>
</template>

<script lang="ts" setup>
  import { ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue';
  import { ProtectOutlined } from '@/components/icons';
  import {
    getCaptchaChallenge,
    type CaptchaConfig,
    type CaptchaChallenge,
    type CaptchaPayload
  } from '@/api/smart/auth-extra';

  const props = defineProps<{
    config: CaptchaConfig;
    modelValue?: CaptchaPayload | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: CaptchaPayload | null): void;
    /** widget 通过时触发（表单可据此自动提交） */
    (e: 'verified'): void;
  }>();

  const provider = computed(() => props.config?.provider || '');
  const isChallenge = computed(() => props.config?.mode !== 'widget');
  const geetestProduct = computed(() => props.config?.params?.product || 'bind');

  /* ---------------- challenge ---------------- */
  const challenge = ref<CaptchaChallenge | null>(null);
  const loadError = ref(false);
  const answer = ref('');
  const clicks = ref<{ x: number; y: number; dx: number; dy: number }[]>([]);
  const imgRef = ref<HTMLImageElement | null>(null);

  const emitValue = () => {
    if (!challenge.value?.id) {
      emit('update:modelValue', null);
      return;
    }
    const code =
      challenge.value.kind === 'click'
        ? clicks.value.map((p) => `${p.x},${p.y}`).join(';')
        : answer.value.trim();
    emit(
      'update:modelValue',
      code ? { captcha_id: challenge.value.id, captcha_code: code } : null
    );
  };

  const loadChallenge = async () => {
    loadError.value = false;
    answer.value = '';
    clicks.value = [];
    emit('update:modelValue', null);
    try {
      challenge.value = await getCaptchaChallenge();
      if (!challenge.value?.id) loadError.value = true;
    } catch {
      challenge.value = null;
      loadError.value = true;
    }
  };

  const clearClicks = () => {
    clicks.value = [];
    emitValue();
  };

  const onCanvasClick = (e: MouseEvent) => {
    const img = imgRef.value;
    if (!img || !challenge.value) return;
    const rect = img.getBoundingClientRect();
    const dx = e.clientX - rect.left;
    const dy = e.clientY - rect.top;
    const natW = challenge.value.width || img.naturalWidth || rect.width;
    const natH = challenge.value.height || img.naturalHeight || rect.height;
    const x = Math.round((dx / rect.width) * natW);
    const y = Math.round((dy / rect.height) * natH);
    if (clicks.value.length >= 8) return;
    clicks.value.push({ x, y, dx, dy });
    emitValue();
  };

  /* ---------------- widget ---------------- */
  const widgetRef = ref<HTMLElement | null>(null);
  const widgetLoading = ref(false);
  const widgetError = ref('');
  const token = ref('');
  let geetestObj: any = null;
  let turnstileId: string | null = null;

  const scriptCache: Record<string, Promise<void>> = ((window as any).__smartScriptCache ??=
    {});
  const loadScript = (src: string) => {
    if (!scriptCache[src]) {
      scriptCache[src] = new Promise<void>((resolve, reject) => {
        const s = document.createElement('script');
        s.src = src;
        s.async = true;
        s.onload = () => resolve();
        s.onerror = () => {
          delete scriptCache[src];
          reject(new Error('脚本加载失败：' + src));
        };
        document.head.appendChild(s);
      });
    }
    return scriptCache[src];
  };

  const setToken = (t: string) => {
    token.value = t;
    emit('update:modelValue', t ? { captcha_token: t } : null);
    if (t) emit('verified');
  };

  const initGeetest = async () => {
    const id = props.config?.params?.captcha_id;
    if (!id) {
      widgetError.value = '极验 captcha_id 未配置';
      return;
    }
    widgetLoading.value = true;
    widgetError.value = '';
    try {
      await loadScript('https://static.geetest.com/v4/gt4.js');
      await new Promise<void>((resolve, reject) => {
        const init = (window as any).initGeetest4;
        if (!init) {
          reject(new Error('gt4.js 未就绪'));
          return;
        }
        init(
          { captchaId: id, product: geetestProduct.value, language: 'zho' },
          (captcha: any) => {
            geetestObj = captcha;
            captcha.onReady(() => resolve());
            captcha.onSuccess(() => {
              const r = captcha.getValidate();
              setToken(r ? JSON.stringify(r) : '');
            });
            captcha.onError((err: any) => {
              widgetError.value = err?.msg || '验证组件异常';
              reject(new Error(widgetError.value));
            });
            captcha.onClose?.(() => {
              /* 用户关掉了弹窗，什么都不做 */
            });
            if (geetestProduct.value !== 'bind' && widgetRef.value) {
              captcha.appendTo(widgetRef.value);
            }
          }
        );
      });
    } catch (e: any) {
      widgetError.value = e?.message || '极验加载失败';
    } finally {
      widgetLoading.value = false;
    }
  };

  const showGeetest = () => {
    if (token.value) return;
    if (!geetestObj) {
      initGeetest().then(() => geetestObj?.showCaptcha());
      return;
    }
    geetestObj.showCaptcha();
  };

  const initTurnstile = async () => {
    const siteKey = props.config?.params?.site_key;
    if (!siteKey) {
      widgetError.value = 'Turnstile site_key 未配置';
      return;
    }
    try {
      await loadScript('https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit');
      await nextTick();
      const ts = (window as any).turnstile;
      if (!ts || !widgetRef.value) throw new Error('Turnstile 未就绪');
      turnstileId = ts.render(widgetRef.value, {
        sitekey: siteKey,
        callback: (t: string) => setToken(t),
        'expired-callback': () => setToken(''),
        'error-callback': () => {
          widgetError.value = '验证失败，请刷新重试';
          setToken('');
        }
      });
    } catch (e: any) {
      widgetError.value = e?.message || 'Turnstile 加载失败';
    }
  };

  /** 换一道题 / 重置小组件。业务请求失败后必须调用（验证码一次性） */
  const refresh = async () => {
    if (isChallenge.value) {
      await loadChallenge();
      return;
    }
    setToken('');
    widgetError.value = '';
    if (provider.value === 'geetest') {
      geetestObj?.reset?.();
    } else if (provider.value === 'turnstile') {
      const ts = (window as any).turnstile;
      if (ts && turnstileId !== null) ts.reset(turnstileId);
    }
  };

  const init = () => {
    if (isChallenge.value) {
      loadChallenge();
    } else if (provider.value === 'geetest') {
      if (geetestProduct.value !== 'bind') initGeetest();
    } else if (provider.value === 'turnstile') {
      initTurnstile();
    }
  };

  onMounted(init);
  watch(
    () => [props.config?.provider, props.config?.mode],
    () => {
      geetestObj = null;
      turnstileId = null;
      setToken('');
      init();
    }
  );
  onBeforeUnmount(() => {
    const ts = (window as any).turnstile;
    if (ts && turnstileId !== null) {
      try {
        ts.remove(turnstileId);
      } catch {
        /* ignore */
      }
    }
    geetestObj?.destroy?.();
  });

  defineExpose({ refresh });
</script>

<style lang="scss" scoped>
  .smart-captcha {
    width: 100%;
  }

  .smart-captcha-row {
    display: flex;
    align-items: center;
    gap: 8px;

    :deep(.el-input) {
      flex: 1;
    }
  }

  .smart-captcha-img {
    flex-shrink: 0;
    width: 120px;
    height: 40px;
    border-radius: var(--el-border-radius-base);
    border: 1px solid var(--el-border-color);
    box-sizing: border-box;
    background: #fff;
    overflow: hidden;
    cursor: pointer;
    transition: border 0.2s;

    img {
      width: 100%;
      height: 100%;
      object-fit: contain;
      display: block;
    }

    &:hover {
      border-color: var(--el-color-primary);
    }
  }

  .smart-captcha-click {
    border: 1px solid var(--el-border-color);
    border-radius: var(--el-border-radius-base);
    padding: 8px;
    background: #fff;
  }

  .smart-captcha-click-head {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 13px;
    margin-bottom: 6px;

    .smart-captcha-prompt {
      flex: 1;
      color: var(--el-text-color-regular);
    }
  }

  .smart-captcha-thumb {
    width: 24px;
    height: 24px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 4px;
  }

  .smart-captcha-canvas {
    position: relative;
    width: 100%;
    cursor: crosshair;
    user-select: none;
    line-height: 0;

    img {
      width: 100%;
      display: block;
      border-radius: 4px;
    }
  }

  .smart-captcha-dot {
    position: absolute;
    width: 20px;
    height: 20px;
    margin: -10px 0 0 -10px;
    border-radius: 50%;
    background: var(--el-color-primary);
    color: #fff;
    font-size: 12px;
    line-height: 20px;
    text-align: center;
    box-shadow: 0 0 0 2px #fff;
    pointer-events: none;
  }

  .smart-captcha-loading,
  .smart-captcha-error {
    font-size: 13px;
    color: var(--el-text-color-secondary);
    padding: 6px 0;
  }

  .smart-captcha-error {
    color: var(--el-color-danger);
  }

  .smart-captcha-widget:empty {
    display: none;
  }
</style>
