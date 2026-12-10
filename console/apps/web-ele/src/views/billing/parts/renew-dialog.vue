<script lang="ts" setup>
import type { RenewPreview } from '#/api/billing';
import type { Instance } from '#/api/instance';

import { computed, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog } from 'element-plus';

import { previewRenew, renewInstance } from '#/api/billing';
import { money } from '#/api/shop';
import { routeBlockOf } from '#/console/route-text';
import { fmtDate } from '#/views/instance/parts/shared';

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
  1: { months: 1, text: '个月' },
  2: { months: 3, text: '个月' },
  3: { months: 6, text: '个月' },
  4: { months: 12, text: '年' },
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
          ? `${months / 12} 年`
          : `${months} 个月`,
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
    blockedBy.value = routeBlockOf(error_);
    if (!blockedBy.value)
      error.value = error_?.message || '暂时算不出续费价格，请稍后再试';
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
    blockedBy.value = routeBlockOf(error_);
    if (blockedBy.value) preview.value = null;
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog v-model="open" append-to-body title="续费" width="480px">
    <div v-if="instance" class="rn">
      <div class="rn-who">
        <b>{{ instance.name }}</b>
        <span class="sc-muted sc-small">
          {{ instance.product_name }}，现在到期日
          {{ fmtDate(instance.expire_at) || '无' }}
        </span>
      </div>

      <div class="rn-label">续多久</div>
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
            <span>单价</span
            ><span>¥{{ money(preview.per_cycle_price) }} 每周期</span>
          </div>
          <div v-if="Number(preview.discount_amount) > 0" class="rn-kv">
            <span>优惠</span
            ><span class="rn-save">−¥{{ money(preview.discount_amount) }}</span>
          </div>
          <div class="rn-kv">
            <span>续费后到期</span>
            <span>{{
              fmtDate(new Date(preview.new_expires_at * 1000).toISOString())
            }}</span>
          </div>
          <div class="rn-kv rn-total">
            <span>应付</span><b>¥{{ money(preview.total) }}</b>
          </div>
        </template>
        <div v-else-if="blockedBy" class="rn-block" role="alert">
          <b>{{ blockedBy.message }}</b>
          <p>{{ blockedBy.hint }}</p>
        </div>
        <p v-else-if="error" class="rn-err">{{ error }}</p>
      </div>

      <div class="rn-foot">
        <button class="sc-btn" type="button" @click="open = false">取消</button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="busy || loading || !preview"
          type="button"
          @click="submit"
        >
          去支付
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
  padding-bottom: 14px;
  border-bottom: 1px solid hsl(var(--border));
}

.rn-who b {
  font-size: 15px;
  font-weight: 600;
}

.rn-label {
  margin: 14px 0 8px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.rn-opts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.rn-opts button {
  min-width: 76px;
  padding: 6px 14px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.rn-opts button.on {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.rn-box {
  min-height: 120px;
  padding: 6px 14px;
  margin-top: 16px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
}

.rn-kv {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 7px 0;
  font-size: 13px;
}

.rn-kv span:first-child {
  color: hsl(var(--muted-foreground));
}

.rn-save {
  color: #18794e;
}

.rn-total {
  margin-top: 4px;
  border-top: 1px solid hsl(var(--border));
}

.rn-total b {
  font-size: 22px;
  font-weight: 600;
  color: #c62f2f;
}

.rn-block {
  padding: 24px 4px;
  font-size: 13px;
  line-height: 1.6;
}

.rn-block b {
  display: block;
  margin-bottom: 6px;
  font-size: 14px;
  font-weight: 600;
}

.rn-block p {
  color: hsl(var(--muted-foreground));
}

.rn-err {
  padding: 40px 0;
  color: #b4540a;
  text-align: center;
}

.rn-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 18px;
}
</style>
