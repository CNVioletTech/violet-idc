<script lang="ts" setup>
import type { RenewPreview } from '#/api/billing';
import type { Instance } from '#/api/instance';

import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog } from 'element-plus';

import { previewRenew, renewInstance } from '#/api/billing';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { routeBlockOf } from '#/console/route-text';
import { fmtDate, hasPendingDowngrade } from '#/views/instance/parts/shared';

/**
 * 续费弹窗：选续多久 → 看到价格和续费后的到期日 → 生成订单去付款。
 * 实例列表、实例详情、续费管理三处共用。
 *
 * 续费按实例自己的计费周期算：月付的可以续 1、3、6、12 个月，年付的续 1、2、3 年。
 *
 * 实例所在的线路关了续费（第三步一期，73140）：试算就被拦，弹窗里用后端那句话说明
 * （「该实例所在的线路已停止续费：线路「CN2 GIA」」）再加一句能做什么，不当成系统错误。
 */
const props = defineProps<{ instance: Instance | null }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

const UNIT: Record<number, { months: number; text: string }> = {
  1: { months: 1, text: 'month' },
  2: { months: 3, text: 'month' },
  3: { months: 6, text: 'month' },
  4: { months: 12, text: 'year' },
};

/** 可选的周期数，以及每一档显示成多长时间 */
const choices = computed(() => {
  const cycle = props.instance?.billing_cycle ?? 1;
  const u = UNIT[cycle] ?? UNIT[1]!;
  const counts =
    cycle === 1 ? [1, 3, 6, 12] : cycle === 4 ? [1, 2, 3] : [1, 2, 4];
  return counts.map((n) => {
    const months = n * u.months;
    return {
      n,
      text:
        cycle === 4 || months % 12 === 0
          ? t('{n} 年', { n: months / 12 })
          : t('{n} 个月', { n: months }),
    };
  });
});

const cycles = ref(1);
const preview = ref<null | RenewPreview>(null);
const loading = ref(false);
const error = ref('');
/** 被线路的续费开关拦下：后端的话 + 说明 */
const blockedBy = ref<null | { hint: string; message: string }>(null);
const busy = ref(false);
let seq = 0;

async function load() {
  if (!props.instance) return;
  const mine = ++seq;
  loading.value = true;
  error.value = '';
  blockedBy.value = null;
  try {
    const d = await previewRenew(props.instance.id, cycles.value);
    if (mine !== seq) return;
    preview.value = d;
  } catch (error_: any) {
    if (mine !== seq) return;
    preview.value = null;
    blockedBy.value = routeBlockOf(error_, t);
    if (!blockedBy.value)
      error.value = error_?.message || t('暂时算不出续费价格，请稍后再试');
  } finally {
    if (mine === seq) loading.value = false;
  }
}

watch(open, (v) => {
  if (!v) return;
  cycles.value = 1;
  preview.value = null;
  load();
});
watch(cycles, load);

async function submit() {
  if (!props.instance || !preview.value) return;
  busy.value = true;
  try {
    const r = await renewInstance(
      props.instance.id,
      props.instance.billing_cycle || 1,
      cycles.value,
    );
    open.value = false;
    router.push(`/pay/${r.order_no}`);
  } catch (error_: any) {
    // 试算后线路才关了续费（73140）：请求层对这个码不弹，同样写在弹窗里。
    // 其余失败原因已由请求层提示，和改造前一样，这里不再弹
    blockedBy.value = routeBlockOf(error_, t);
    if (blockedBy.value) preview.value = null;
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog v-model="open" append-to-body :title="t('续费')" width="480px">
    <div v-if="instance" class="rn">
      <div class="rn-who">
        <b>{{ instance.name }}</b>
        <span class="sc-muted sc-small">
          {{
            t('{product}，现在到期日 {date}', {
              date: fmtDate(instance.expire_at) || t('无'),
              product: instance.product_name,
            })
          }}
        </span>
      </div>

      <div class="rn-label">{{ t('续多久') }}</div>
      <div class="rn-opts">
        <button
          v-for="c in choices"
          :key="c.n"
          :class="{ on: cycles === c.n }"
          type="button"
          @click="cycles = c.n"
        >
          {{ c.text }}
        </button>
      </div>

      <div v-loading="loading" class="rn-box">
        <template v-if="preview">
          <div class="rn-kv">
            <span>{{ t('单价') }}</span
            ><span>{{
              t('¥{price} 每周期', { price: money(preview.per_cycle_price) })
            }}</span>
          </div>
          <div v-if="Number(preview.discount_amount) > 0" class="rn-kv">
            <span>{{ t('优惠') }}</span
            ><span class="rn-save">−¥{{ money(preview.discount_amount) }}</span>
          </div>
          <div class="rn-kv">
            <span>{{ t('续费后到期') }}</span>
            <span>{{
              fmtDate(new Date(preview.new_expires_at * 1000).toISOString())
            }}</span>
          </div>
          <div class="rn-kv rn-total">
            <span>{{ t('应付') }}</span
            ><b>¥{{ money(preview.total) }}</b>
          </div>
        </template>
        <div v-else-if="blockedBy" class="rn-block" role="alert">
          <b>{{ blockedBy.message }}</b>
          <p>{{ blockedBy.hint }}</p>
        </div>
        <p v-else-if="error" class="rn-err">{{ error }}</p>
      </div>
      <p v-if="hasPendingDowngrade(instance)" class="sc-muted sc-small rn-note">
        {{
          t(
            '已预约降配：续费的部分按降配后的配置和价格算；已经付过的时间照旧用现在的配置。',
          )
        }}
      </p>

      <div class="rn-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || loading || !preview"
          type="button"
          @click="submit"
        >
          {{ t('去支付') }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.rn {
  font-size: 14px;
}

.rn-who {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--sc-split, #f0f0f0);
}

.rn-who b {
  font-size: 16px;
  font-weight: 600;
}

.rn-label {
  margin: 16px 0 8px;
}

.rn-opts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rn-opts button {
  min-width: 76px;
  height: 32px;
  padding: 0 15px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, #d9d9d9);
  border-radius: var(--sc-radius, 2px);
  transition:
    color 0.2s,
    border-color 0.2s;
}

.rn-opts button:hover {
  border-color: hsl(var(--primary) / 80%);
}

/* 选中：主色边框和主色字，不铺底色（Ant Design 的按钮式单选） */
.rn-opts button.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

/* 价格块：浅灰底的明细 */
.rn-box {
  min-height: 120px;
  padding: 8px 16px;
  margin-top: 16px;
  background: var(--sc-fill, #fafafa);
  border-radius: var(--sc-radius, 2px);
}

.rn-kv {
  display: flex;
  gap: 12px;
  align-items: baseline;
  justify-content: space-between;
  padding: 7px 0;
}

.rn-kv span:first-child {
  color: hsl(var(--muted-foreground));
}

.rn-save {
  color: var(--sc-ok, #389e0d);
}

.rn-total {
  margin-top: 4px;
  border-top: 1px solid var(--sc-split, #f0f0f0);
}

.rn-total b {
  font-size: 24px;
  font-weight: 600;
  color: var(--sc-err, #cf1322);
}

.rn-block {
  padding: 24px 4px;
  line-height: 1.6;
}

.rn-block b {
  display: block;
  margin-bottom: 6px;
  font-weight: 600;
}

.rn-block p {
  color: hsl(var(--muted-foreground));
}

.rn-err {
  padding: 40px 0;
  color: var(--sc-warn, #d46b08);
  text-align: center;
}

.rn-note {
  margin-top: 12px;
}

.rn-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 20px;
}
</style>
