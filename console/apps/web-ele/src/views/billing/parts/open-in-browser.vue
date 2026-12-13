<script lang="ts" setup>
/**
 * 在微信里付支付宝时的提示（需求表 #4）：微信会拦下支付宝的页面，跳过去付不了。
 * 所以不跳，盖一层提示让客户点微信右上角的「···」选「在浏览器打开」，到浏览器里再点一次支付
 * （在浏览器里设备场景是手机浏览器，后端会给手机网站支付）。箭头指着右上角那个按钮的位置。
 * 「知道了」关掉这一层，客户也可以留在微信里换一种支付方式。
 * 这一层直接挂在 body 下面：盖住整个页面，不受控制台外壳里各层的遮挡。
 *
 * 中间那句「为什么、换过去以后怎么做」：后端说了（付款接口回 pay_mode=open_in_browser 时的 instructions）就用后端的，
 * 没说（页面自己拦下来的、后端没给文字）用这里写好的。
 */
import { t } from '#/console/i18n';

withDefaults(defineProps<{ hint?: string }>(), { hint: '' });
defineEmits<{ close: [] }>();
</script>

<template>
  <Teleport to="body">
    <div
      :aria-label="t('请在浏览器打开')"
      aria-modal="true"
      class="ob"
      role="dialog"
      @click.self="$emit('close')"
    >
      <svg aria-hidden="true" class="ob-arrow" viewBox="0 0 80 80">
        <path
          d="M10 72 C 22 40, 44 22, 68 12 M68 12 L50 12 M68 12 L62 29"
          fill="none"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-linejoin="round"
          stroke-width="4"
        />
      </svg>
      <div class="ob-text">
        <p class="ob-main">
          {{ t('请点右上角「···」，选择「在浏览器打开」') }}
        </p>
        <p v-if="hint">{{ hint }}</p>
        <p v-else>
          {{
            t(
              '微信里打不开支付宝的付款页面。在浏览器里打开本页以后，再点一次支付，就可以用支付宝付款。',
            )
          }}
        </p>
        <p>{{ t('也可以关掉这个提示，换一种支付方式。') }}</p>
        <button class="ob-btn" type="button" @click="$emit('close')">
          {{ t('知道了') }}
        </button>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.ob {
  position: fixed;
  inset: 0;
  z-index: 3000;
  display: flex;
  flex-direction: column;
  padding: 12px 20px 20px;
  color: #fff;
  background: rgb(0 0 0 / 78%);
}

.ob-arrow {
  align-self: flex-end;
  width: 72px;
  height: 72px;
  margin-right: 6px;
}

.ob-text {
  display: flex;
  flex-direction: column;
  gap: 10px;
  max-width: 420px;
  margin: 8px auto 0;
  font-size: 15px;
  line-height: 1.7;
}

.ob-main {
  font-size: 18px;
  font-weight: 600;
}

.ob-btn {
  align-self: center;
  min-width: 120px;
  height: 40px;
  padding: 0 24px;
  margin-top: 12px;
  font-size: 16px;
  color: #fff;
  cursor: pointer;
  background: transparent;
  border: 1px solid rgb(255 255 255 / 70%);
  border-radius: var(--sc-radius, 2px);
}
</style>
