<script lang="ts" setup>
import { ref } from 'vue';

import { ElMessage } from 'element-plus';

import { submitVoucher, uploadFile } from '#/api/billing';
import { t } from '#/console/i18n';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 线下付款后上传付款凭证（转账回单的截图或照片）。
 * 先把图片传上去拿到地址，再连同备注交给财务核对；提交后可以重新提交覆盖。
 */
const props = defineProps<{ paymentNo: string }>();

const file = ref<File | null>(null);
const note = ref('');
const busy = ref(false);
const done = ref(false);
const MAX = 5 * 1024 * 1024;

function pick(e: Event) {
  const f = (e.target as HTMLInputElement).files?.[0] ?? null;
  if (f && f.size > MAX) {
    ElMessage.warning(t('文件不能超过 5 MB，请压缩或截图后再传'));
    (e.target as HTMLInputElement).value = '';
    file.value = null;
    return;
  }
  file.value = f;
  done.value = false;
}

async function submit() {
  if (!file.value) {
    ElMessage.warning(t('请先选择付款凭证的图片'));
    return;
  }
  busy.value = true;
  try {
    const url = await uploadFile(file.value);
    const r = await submitVoucher(props.paymentNo, url, note.value.trim());
    done.value = true;
    const until = r?.hold_until ? fmtDate(r.hold_until, true) : '';
    ElMessage.success(
      until
        ? t('凭证已提交，财务确认收款后自动处理。订单最多保留到 {time}', {
            time: until,
          })
        : t('凭证已提交，财务确认收款后自动处理'),
    );
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <form class="vb" @submit.prevent="submit">
    <b>{{ t('上传付款凭证') }}</b>
    <p class="sc-muted sc-small">
      {{
        t(
          '付款后把转账回单的截图或照片传上来，财务核对会更快。支持 JPG、PNG、WebP，不超过 5 MB。',
        )
      }}
    </p>
    <input
      accept="image/jpeg,image/png,image/webp"
      :aria-label="t('付款凭证图片')"
      class="vb-file"
      type="file"
      @change="pick"
    />
    <input
      v-model="note"
      :aria-label="t('备注')"
      class="fm-input"
      maxlength="200"
      :placeholder="t('备注（选填）：付款账户名、转账时间等')"
    />
    <div class="vb-foot">
      <button
        class="sc-btn sc-btn--pri"
        :disabled="busy || !file"
        type="submit"
      >
        {{ busy ? t('正在提交…') : done ? t('重新提交') : t('提交凭证') }}
      </button>
      <span v-if="done" class="vb-ok">{{ t('已提交，等待财务确认') }}</span>
    </div>
  </form>
</template>

<style scoped>
.vb {
  display: grid;
  gap: 8px;
  width: 100%;
  max-width: 520px;
  padding: 14px 16px;
  margin-top: 12px;
  text-align: left;
  border: 1px solid var(--sc-split, #f0f0f0);
  border-radius: var(--sc-radius, 2px);
}

.vb-file {
  font-size: 13px;
}

.vb-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}

.vb-ok {
  font-size: 13px;
  color: var(--sc-ok, #389e0d);
}
</style>
