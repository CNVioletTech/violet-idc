<script lang="ts" setup>
import type { DowngradeQuote, UpgradeQuote } from '#/api/billing';
import type { Instance } from '#/api/instance';
import type { SpecTemplate } from '#/api/shop';

import { computed, reactive, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog, ElMessage } from 'element-plus';

import {
  downgradeInstance,
  previewDowngrade,
  previewUpgrade,
  upgradeInstance,
} from '#/api/billing';
import { getProduct, money } from '#/api/shop';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 升配 / 降配弹窗。规格项来自商品的规格模板，初始值是实例现在的规格。
 *  - 升配：当场算出要补的差价，确认后生成订单去付款，付款后生效；
 *  - 降配：不退款，下个计费周期开始时生效。
 * 改了哪几项由后端判断是否允许（比如磁盘不能缩），不允许时试算会给出原因。
 */
const props = defineProps<{
  instance: Instance | null;
  mode: 'downgrade' | 'upgrade';
}>();
const emit = defineEmits<{ done: [] }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

const loading = ref(false);
const templates = ref<SpecTemplate[]>([]);
const specs = reactive<Record<string, number | string>>({});
const original = ref<Record<string, number | string>>({});
const up = ref<null | UpgradeQuote>(null);
const down = ref<DowngradeQuote | null>(null);
const quoting = ref(false);
const error = ref('');
const busy = ref(false);
let seq = 0;
let timer: ReturnType<typeof setTimeout> | undefined;

const isUp = computed(() => props.mode === 'upgrade');
const num = (v: unknown, d: number) => {
  const n = Number(v);
  return v === '' || v === null || v === undefined || Number.isNaN(n) ? d : n;
};
const minOf = (t: SpecTemplate) => num(t.min_value, 1);
const maxOf = (t: SpecTemplate) => num(t.max_value, 0);
const stepOf = (t: SpecTemplate) => Math.max(num(t.step, 1), 1);

const visible = computed(() =>
  templates.value.filter((t) =>
    Object.entries(t.when ?? {}).every(
      ([k, v]) => String(specs[k] ?? '') === String(v),
    ),
  ),
);
const changed = computed(() =>
  visible.value.some(
    (t) => String(specs[t.code]) !== String(original.value[t.code]),
  ),
);

function setNumber(t: SpecTemplate, raw: number) {
  const min = minOf(t);
  const max = maxOf(t);
  const step = stepOf(t);
  let v = Math.round((raw - min) / step) * step + min;
  if (Number.isNaN(v) || v < min) v = min;
  if (max > 0 && v > max) v = max;
  specs[t.code] = v;
}

const payload = () =>
  Object.fromEntries(visible.value.map((t) => [t.code, specs[t.code]]));

async function requote() {
  if (!props.instance || !changed.value) {
    up.value = null;
    down.value = null;
    error.value = '';
    return;
  }
  const mine = ++seq;
  quoting.value = true;
  try {
    if (isUp.value) {
      const d = await previewUpgrade(props.instance.id, payload());
      if (mine !== seq) return;
      up.value = d;
    } else {
      const d = await previewDowngrade(props.instance.id, payload());
      if (mine !== seq) return;
      down.value = d;
    }
    error.value = '';
  } catch (error_: any) {
    if (mine !== seq) return;
    up.value = null;
    down.value = null;
    error.value = error_?.message || '这个配置暂时算不出价格';
  } finally {
    if (mine === seq) quoting.value = false;
  }
}

watch(
  () => JSON.stringify(specs),
  () => {
    clearTimeout(timer);
    timer = setTimeout(requote, 300);
  },
);

watch(open, async (v) => {
  if (!v || !props.instance) return;
  loading.value = true;
  up.value = null;
  down.value = null;
  error.value = '';
  for (const k of Object.keys(specs)) delete specs[k];
  try {
    const p = await getProduct(props.instance.product_id);
    templates.value = p.spec_templates;
    const cur = (props.instance.specs ?? {}) as Record<string, unknown>;
    for (const t of p.spec_templates) {
      const now = cur[t.code];
      if (t.options?.length) {
        const s = String(now ?? t.default_value ?? '');
        specs[t.code] = t.options.some((o) => String(o.value) === s)
          ? s
          : String(t.options[0]!.value);
      } else {
        specs[t.code] = num(now, num(t.default_value, minOf(t)));
      }
    }
    original.value = { ...specs };
  } catch {
    templates.value = [];
  } finally {
    loading.value = false;
  }
});

async function submit() {
  if (!props.instance || !changed.value || error.value) return;
  busy.value = true;
  try {
    if (isUp.value) {
      const r = await upgradeInstance(props.instance.id, payload());
      open.value = false;
      emit('done');
      if (r?.order_no) router.push(`/pay/${r.order_no}`);
      else ElMessage.success('升配已提交');
    } else {
      await downgradeInstance(props.instance.id, payload());
      open.value = false;
      emit('done');
      ElMessage.success('降配已提交，下个计费周期开始时生效');
    }
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    :title="isUp ? '升级配置' : '降低配置'"
    width="560px"
  >
    <div v-if="instance" v-loading="loading" class="cg">
      <p class="sc-muted sc-small cg-who">
        {{ instance.name }}，{{ instance.product_name }}。
        {{
          isUp
            ? '升配按当前周期剩余时间补差价，付款后生效。'
            : '降配不退款，下个计费周期开始时生效。'
        }}
      </p>

      <template v-if="visible.length > 0">
        <div v-for="t in visible" :key="t.code" class="cg-row">
          <span class="cg-label">{{ t.name }}</span>
          <div>
            <div v-if="t.options?.length" class="fm-seg">
              <button
                v-for="o in t.options"
                :key="o.id"
                :class="{ on: String(specs[t.code]) === String(o.value) }"
                type="button"
                @click="specs[t.code] = String(o.value)"
              >
                {{ o.label }}
              </button>
            </div>
            <template v-else>
              <input
                :aria-label="t.name"
                class="fm-input cg-num"
                inputmode="numeric"
                :value="specs[t.code]"
                @change="
                  setNumber(
                    t,
                    Number(($event.target as HTMLInputElement).value),
                  )
                "
              />
              <span class="sc-muted">{{ t.unit }}</span>
              <span class="sc-muted sc-small">
                可选 {{ minOf(t)
                }}<template v-if="maxOf(t) > 0"> 到 {{ maxOf(t) }}</template>
              </span>
            </template>
            <div
              v-if="String(specs[t.code]) !== String(original[t.code])"
              class="sc-small cg-was"
            >
              原来是
              {{
                t.options?.find(
                  (o) => String(o.value) === String(original[t.code]),
                )?.label ?? `${original[t.code]} ${t.unit || ''}`
              }}
            </div>
          </div>
        </div>
      </template>
      <p v-else-if="!loading" class="cg-none">这个商品没有可以调整的规格。</p>

      <div v-if="visible.length > 0" v-loading="quoting" class="cg-box">
        <p v-if="!changed" class="sc-muted">改动上面的规格后，这里显示费用。</p>
        <p v-else-if="error" class="cg-err">{{ error }}</p>
        <template v-else-if="isUp && up">
          <div class="cg-kv">
            <span>原配置本周期</span
            ><span>¥{{ money(up.old_period_total) }}</span>
          </div>
          <div class="cg-kv">
            <span>新配置本周期</span
            ><span>¥{{ money(up.new_period_total) }}</span>
          </div>
          <div class="cg-kv cg-total">
            <span>需补差价</span><b>¥{{ money(up.difference) }}</b>
          </div>
        </template>
        <template v-else-if="!isUp && down">
          <div class="cg-kv">
            <span>现在每周期</span
            ><span>¥{{ money(down.current_cycle_price) }}</span>
          </div>
          <div class="cg-kv">
            <span>降配后每周期</span
            ><span>¥{{ money(down.next_cycle_price) }}</span>
          </div>
          <div class="cg-kv">
            <span>生效时间</span>
            <span>{{
              fmtDate(new Date(down.effective_at * 1000).toISOString(), true)
            }}</span>
          </div>
        </template>
      </div>

      <div class="fm-foot">
        <button class="sc-btn" type="button" @click="open = false">取消</button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="
            busy || quoting || !changed || Boolean(error) || !(isUp ? up : down)
          "
          type="button"
          @click="submit"
        >
          {{ isUp ? '去支付差价' : '确认降配' }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.cg {
  min-height: 160px;
  font-size: 14px;
}

.cg-who {
  margin-bottom: 14px;
}

.cg-row {
  display: grid;
  grid-template-columns: 90px 1fr;
  gap: 12px;
  align-items: start;
  margin-bottom: 14px;
}

.cg-label {
  padding-top: 6px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.cg-num {
  width: 110px;
  margin-right: 8px;
}

.cg-was {
  margin-top: 4px;
  color: #b4540a;
}

.cg-none {
  padding: 30px 0;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.cg-box {
  min-height: 86px;
  padding: 8px 14px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
}

.cg-box > p {
  padding: 22px 0;
  text-align: center;
}

.cg-err {
  color: #b4540a;
}

.cg-kv {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 6px 0;
  font-size: 13px;
}

.cg-kv span:first-child {
  color: hsl(var(--muted-foreground));
}

.cg-total {
  margin-top: 4px;
  border-top: 1px solid hsl(var(--border));
}

.cg-total b {
  font-size: 20px;
  font-weight: 600;
  color: #c62f2f;
}
</style>
