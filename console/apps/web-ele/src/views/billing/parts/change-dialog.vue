<script lang="ts" setup>
import type { SpecStart } from './change-specs';

import type { DowngradeQuote, UpgradeQuote } from '#/api/billing';
import type { Instance } from '#/api/instance';
import type { SpecTemplate } from '#/api/shop';

import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDialog, ElMessage } from 'element-plus';

import {
  downgradeInstance,
  previewDowngrade,
  previewUpgrade,
  UPGRADE_NEEDS_RENEW,
  UPGRADE_NEEDS_SUPPORT,
  upgradeInstance,
} from '#/api/billing';
import { getInstanceProduct, money } from '#/api/shop';
import { t } from '#/console/i18n';
import { changeBlockOf } from '#/console/route-text';
import { fmtDate } from '#/views/instance/parts/shared';

import {
  canUnset,
  maxOf,
  minOf,
  settleSpecs,
  specChanged,
  specNote,
  specPayload,
  specValueText,
  startSpecs,
  stepOf,
} from './change-specs';

/**
 * 升配 / 降配弹窗。规格项来自商品的规格模板，初始值是实例现在的规格。
 *  - 升配：当场算出要补的差价，确认后生成订单去付款，付款后生效；
 *  - 降配：不退款，下个计费周期开始时生效。
 * 改了哪几项由后端判断是否允许（比如磁盘不能缩），不允许时试算会给出原因。
 *
 * 归了线路的实例（第三步一期）：线路关了升级时试算就被拦（73141），由线路决定的规格（魔方 V10 的 line_id 等）
 * 不能在这里改（73142）——弹窗里用后端那句话说明，不当成系统错误；由线路决定的规格只显示、不让选。
 *
 * 没归线路的老实例（商品勾线路之前买的；后端 971cc1aa，对接说明 5.2）：这些规格照常能选，但改了就等于换到另一条
 * 线路，后端按新购的口径判定目标线路，不通过回 73131（看不到的线路；740f5973 之前是 73134）/ 73132 / 73133 /
 * 73135 / 73137（升级另有 73141），对应不到唯一一条线路回 73142。升级试算和升级下单是同一个判定，试算阶段就回：原因和说明写在弹窗里、拦住提交；
 * 降级只在提交时查，提交被拦同样写在弹窗里。这几个码提交请求不弹提示（api/billing.ts），不会弹两次。
 *
 * 商品信息按实例取（2.6.0.0，需求表 #14；GET /v1/service-instances/:id/product）：商品下架了、被后台删了，
 * 老客户照样能给自己的实例升级降级——以前这里取的是公开的商品详情，下架 / 已删除的查不到，弹窗就只剩一句
 * 「没有可以调整的规格」。由线路决定的规格（hidden_specs）也从这个接口来。商品已经不卖了的在弹窗里说一声；
 * 真取不到（实例不存在等）时把后端的原因写在弹窗里。
 *
 * 客户没动过的规格一项都不改：机器上的老取值不在选项里也原样交回去，机器上没有的不替客户加，见 change-specs.ts。
 * 机器已到期（60529）、到期日太远（60530）不能自助升配：写后端那句话，旁边给「去续费」「联系客服」。
 */
const props = defineProps<{
  instance: Instance | null;
  mode: 'downgrade' | 'upgrade';
}>();
const emit = defineEmits<{ done: []; renew: [] }>();
const open = defineModel<boolean>({ default: false });
const router = useRouter();

const loading = ref(false);
const templates = ref<SpecTemplate[]>([]);
const specs = reactive<Record<string, number | string>>({});
const start = ref<SpecStart>(startSpecs([], null));
const up = ref<null | UpgradeQuote>(null);
const down = ref<DowngradeQuote | null>(null);
/** 当前这份报价是按哪份规格算的（JSON 串），提交前和现在选的比对，防旧报价提交新规格 */
const quotedKey = ref('');
const quoting = ref(false);
const error = ref('');
/** 试算失败的业务码：认得的旁边给一个能做的事（去续费、联系客服） */
const errorCode = ref(0);
/** 被线路拦下（所在线路关了升级、改了线路决定的规格、老实例改规格等于换到买不了的线路）：后端的话 + 说明 */
const blockedBy = ref<null | { hint: string; message: string }>(null);
/** 实例归没归线路：没归的老实例被拦下时，说明的是「改这一项等于换线路」 */
const assigned = computed(() => Number(props.instance?.route_id) > 0);
/** 由线路决定、不能在这里改的规格 code */
const lockedSpecs = ref<Set<string>>(new Set());
/** 商品已经不卖了（下架或被后台删除）：不影响给现有实例改配置，说一声免得客户疑惑 */
const offSale = ref(false);
/** 商品信息没取到时后端给的原因 */
const loadError = ref('');
const busy = ref(false);
let seq = 0;
let timer: ReturnType<typeof setTimeout> | undefined;

const isUp = computed(() => props.mode === 'upgrade');
/** 现在显示着的规格（条件引用的规格自己也藏着时跟着一起藏），见 settleSpecs */
const visible = ref<SpecTemplate[]>([]);
const changed = computed(() =>
  visible.value.some((sp) => specChanged(sp, specs, start.value)),
);
/** 预付费的写上补到哪天；一次性、按量的到期日不代表付到了哪天，不写 */
const paidUntil = computed(() =>
  props.instance?.billing_type === 1 ? fmtDate(props.instance.expire_at) : '',
);
const ticketTo = computed(() => ({
  path: '/support/tickets',
  query: {
    new: '1',
    title: t('升级配置：{name}', {
      name: props.instance?.name || props.instance?.instance_no || '',
    }),
  },
}));
/** 一项规格下面的说明 */
function noteText(sp: SpecTemplate) {
  const was = specValueText(sp, start.value.values[sp.code]);
  switch (specNote(sp, specs, start.value)) {
    case 'absent': {
      return t('这台机器上没有这一项，不选就不加');
    }
    case 'changed': {
      return t('原来是 {value}', { value: was });
    }
    case 'offered-no-more': {
      return t('现在是 {value}，已经不在可选范围里；不改就保持原样', {
        value: was,
      });
    }
    case 'old-format': {
      return t('现在是 {value}；不改就保持原样', { value: was });
    }
    case 'revealed': {
      return t('改了其他选项后新增的必选项，请选择');
    }
    default: {
      return '';
    }
  }
}
/** 由线路决定的规格：值是实例现在的，不能改 */
const locked = (sp: SpecTemplate) => lockedSpecs.value.has(sp.code);

function pick(code: string, v: number | string) {
  specs[code] = v;
  visible.value = settleSpecs(templates.value, specs, start.value);
}
/** 点一档。机器上本来没有的那几项，再点一次选中的就退回不加 */
function pickOption(sp: SpecTemplate, v: string) {
  pick(sp.code, canUnset(sp, start.value) && specs[sp.code] === v ? '' : v);
}
function typeNumber(sp: SpecTemplate, raw: string) {
  if (raw.trim() === '' && canUnset(sp, start.value)) pick(sp.code, '');
  else setNumber(sp, Number(raw));
}
function setNumber(sp: SpecTemplate, raw: number) {
  const min = minOf(sp);
  const max = maxOf(sp);
  const step = stepOf(sp);
  let v = Math.round((raw - min) / step) * step + min;
  if (Number.isNaN(v) || v < min) v = min;
  if (max > 0 && v > max) v = max;
  pick(sp.code, v);
}

const payload = () => specPayload(visible.value, specs);
const currentKey = computed(() => JSON.stringify(payload()));
const quoteMatches = computed(
  () => quotedKey.value !== '' && quotedKey.value === currentKey.value,
);
function toRenew() {
  open.value = false;
  emit('renew');
}

async function requote() {
  if (!props.instance || !changed.value) {
    // 改回原样：序号加一作废在途试算，同时把转圈放下
    ++seq;
    quoting.value = false;
    quotedKey.value = '';
    up.value = null;
    down.value = null;
    error.value = '';
    blockedBy.value = null;
    return;
  }
  const req = payload();
  const key = JSON.stringify(req);
  const mine = ++seq;
  quoting.value = true;
  try {
    if (isUp.value) {
      const d = await previewUpgrade(props.instance.id, req);
      if (mine !== seq) return;
      up.value = d;
    } else {
      const d = await previewDowngrade(props.instance.id, req);
      if (mine !== seq) return;
      down.value = d;
    }
    quotedKey.value = key;
    error.value = '';
    blockedBy.value = null;
  } catch (error_: any) {
    if (mine !== seq) return;
    quotedKey.value = '';
    up.value = null;
    down.value = null;
    blockedBy.value = changeBlockOf(error_, assigned.value, t);
    errorCode.value = Number(error_?.code) || 0;
    error.value = blockedBy.value
      ? blockedBy.value.message
      : error_?.message || t('这个配置暂时算不出价格');
  } finally {
    if (mine === seq) quoting.value = false;
  }
}

watch(
  () => JSON.stringify(specs),
  () => {
    clearTimeout(timer);
    if (!changed.value) {
      requote();
      return;
    }
    // 改回手里已经报过价的规格：停掉在途旧试算和转圈
    if (quoteMatches.value && (isUp.value ? up.value : down.value)) {
      ++seq;
      quoting.value = false;
      return;
    }
    timer = setTimeout(requote, 300);
  },
);

watch(open, async (v) => {
  clearTimeout(timer);
  ++seq;
  quoting.value = false;
  quotedKey.value = '';
  if (!v || !props.instance) return;
  loading.value = true;
  up.value = null;
  down.value = null;
  error.value = '';
  for (const k of Object.keys(specs)) delete specs[k];
  blockedBy.value = null;
  lockedSpecs.value = new Set();
  offSale.value = false;
  loadError.value = '';
  try {
    // 按实例取：下架、已删除的商品也取得到；哪些规格由线路决定也在里面（没锁住的改了后端会回 73142，写在弹窗里）
    const p = await getInstanceProduct(props.instance.id);
    lockedSpecs.value = new Set(p.hidden_specs);
    offSale.value = p.product_deleted || !p.product_on_sale;
    templates.value = p.spec_templates;
    start.value = startSpecs(p.spec_templates, props.instance.specs);
    Object.assign(specs, start.value.values);
    visible.value = settleSpecs(templates.value, specs, start.value);
  } catch (error_: any) {
    templates.value = [];
    visible.value = [];
    loadError.value = error_?.message || t('商品信息暂时取不到，请稍后再试');
  } finally {
    loading.value = false;
  }
});

onBeforeUnmount(() => clearTimeout(timer));

async function submit() {
  if (!props.instance || !changed.value || error.value) return;
  // 报价对应的规格和当前要提交的不一致（比如刚改完数字框直接点确认）：不提交，先算新报价让客户再点一次
  if (!quoteMatches.value) {
    clearTimeout(timer);
    requote();
    ElMessage.info(t('配置刚改动，正在重新算价，请看新价后再点一次'));
    return;
  }
  busy.value = true;
  try {
    if (isUp.value) {
      const r = await upgradeInstance(props.instance.id, payload());
      open.value = false;
      emit('done');
      if (r?.order_no) router.push(`/pay/${r.order_no}`);
      else ElMessage.success(t('升配已提交'));
    } else {
      await downgradeInstance(props.instance.id, payload());
      open.value = false;
      emit('done');
      ElMessage.success(t('降配已提交，下个计费周期开始时生效'));
    }
  } catch (error_: any) {
    // 被线路拦下的（ROUTE_CHANGE_BLOCK_CODES）：请求层对这几个码不弹，写在弹窗里。
    // 其余失败原因已由请求层提示，和改造前一样，这里不再弹
    blockedBy.value = changeBlockOf(error_, assigned.value, t);
    if (blockedBy.value) error.value = blockedBy.value.message;
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <ElDialog
    v-model="open"
    append-to-body
    :title="isUp ? t('升级配置') : t('降低配置')"
    width="560px"
  >
    <div v-if="instance" v-loading="loading" class="cg">
      <p class="sc-muted sc-small cg-who">
        {{
          t('{name}，{product}。', {
            name: instance.name,
            product: instance.product_name,
          })
        }}
        {{
          isUp
            ? t('升配按到期前剩余的时间补差价，付款后生效。')
            : t('降配不退款，下个计费周期开始时生效。')
        }}
      </p>
      <p v-if="offSale && visible.length > 0" class="sc-muted sc-small cg-off">
        {{ t('该商品已停售，不影响为现有实例变更配置。') }}
      </p>

      <template v-if="visible.length > 0">
        <div v-for="sp in visible" :key="sp.code" class="cg-row">
          <span class="cg-label">{{ sp.name }}</span>
          <div>
            <!-- 由线路决定的规格：只显示，不让改（换线路这一期不做） -->
            <div v-if="locked(sp)" class="cg-locked">
              {{ specValueText(sp, specs[sp.code]) || '-' }}
              <span class="sc-muted sc-small">{{
                t('由所在线路决定，不能在这里改')
              }}</span>
            </div>
            <div v-else-if="sp.options?.length" class="fm-seg">
              <button
                v-for="o in sp.options"
                :key="o.id"
                :class="{ on: String(specs[sp.code]) === String(o.value) }"
                type="button"
                @click="pickOption(sp, String(o.value))"
              >
                {{ o.label }}
              </button>
            </div>
            <template v-else>
              <input
                :aria-label="sp.name"
                class="fm-input cg-num"
                inputmode="numeric"
                :value="specs[sp.code]"
                @change="
                  typeNumber(sp, ($event.target as HTMLInputElement).value)
                "
              />
              <span class="sc-muted">{{ sp.unit }}</span>
              <span class="sc-muted sc-small">
                {{
                  maxOf(sp) > 0
                    ? t('可选 {min} 到 {max}', {
                        max: maxOf(sp),
                        min: minOf(sp),
                      })
                    : t('可选 {min}', { min: minOf(sp) })
                }}
              </span>
            </template>
            <div v-if="noteText(sp)" class="sc-small cg-was">
              {{ noteText(sp) }}
            </div>
          </div>
        </div>
      </template>
      <p v-else-if="loadError && !loading" class="cg-err" role="alert">
        {{ loadError }}
      </p>
      <p v-else-if="!loading" class="cg-none">
        {{ t('这个商品没有可以调整的规格。') }}
      </p>

      <div v-if="visible.length > 0" v-loading="quoting" class="cg-box">
        <p v-if="!changed" class="sc-muted">
          {{ t('改动上面的规格后，这里显示费用。') }}
        </p>
        <div v-else-if="blockedBy" class="cg-block" role="alert">
          <b>{{ blockedBy.message }}</b>
          <p>{{ blockedBy.hint }}</p>
        </div>
        <div v-else-if="error" class="cg-err" role="alert">
          <p>{{ error }}</p>
          <button
            v-if="errorCode === UPGRADE_NEEDS_RENEW"
            class="sc-btn sc-btn--sm"
            type="button"
            @click="toRenew"
          >
            {{ t('去续费') }}
          </button>
          <RouterLink
            v-else-if="errorCode === UPGRADE_NEEDS_SUPPORT"
            class="sc-btn sc-btn--sm"
            :to="ticketTo"
            @click="open = false"
          >
            {{ t('联系客服') }}
          </RouterLink>
        </div>
        <template v-else-if="isUp && up">
          <div class="cg-kv">
            <span>{{ t('原配置每周期') }}</span
            ><span>¥{{ money(up.old_period_total) }}</span>
          </div>
          <div class="cg-kv">
            <span>{{ t('新配置每周期') }}</span
            ><span>¥{{ money(up.new_period_total) }}</span>
          </div>
          <div class="cg-kv cg-total">
            <span
              >{{ t('到期前需补差价')
              }}<small v-if="paidUntil" class="cg-until">{{
                t('到 {date} 到期', { date: paidUntil })
              }}</small></span
            ><b>¥{{ money(up.difference) }}</b>
          </div>
        </template>
        <template v-else-if="!isUp && down">
          <div class="cg-kv">
            <span>{{ t('现在每周期') }}</span
            ><span>¥{{ money(down.current_cycle_price) }}</span>
          </div>
          <div class="cg-kv">
            <span>{{ t('下个周期起每期') }}</span
            ><span>¥{{ money(down.next_cycle_price) }}</span>
          </div>
          <div class="cg-kv">
            <span>{{ t('生效时间') }}</span>
            <span>{{
              fmtDate(new Date(down.effective_at * 1000).toISOString(), true)
            }}</span>
          </div>
        </template>
      </div>

      <div class="fm-foot">
        <button class="sc-btn" type="button" @click="open = false">
          {{ t('取消') }}
        </button>
        <button
          class="sc-btn sc-btn--pri"
          :disabled="
            busy ||
            quoting ||
            !changed ||
            Boolean(error) ||
            !(isUp ? up : down) ||
            !quoteMatches
          "
          type="button"
          @click="submit"
        >
          {{ isUp ? t('去支付差价') : t('确认降配') }}
        </button>
      </div>
    </div>
  </ElDialog>
</template>

<style scoped>
.cg-locked {
  padding: 5px 0;
}

.cg-locked .sc-small {
  margin-left: 8px;
}

.cg-block {
  padding: 18px 4px;
  line-height: 1.6;
}

.cg-block b {
  display: block;
  margin-bottom: 6px;
  font-weight: 600;
}

.cg-block p {
  color: hsl(var(--muted-foreground));
}

.cg {
  min-height: 160px;
  font-size: 14px;
}

.cg-who {
  margin-bottom: 16px;
}

.cg-off {
  margin: -8px 0 16px;
}

.cg-row {
  display: grid;
  grid-template-columns: 90px minmax(0, 1fr);
  gap: 12px;
  align-items: start;
  margin-bottom: 16px;
}

.cg-label {
  padding-top: 5px;
  overflow-wrap: anywhere;
}

.cg-num {
  width: 110px;
  margin-right: 8px;
}

.cg-was {
  margin-top: 4px;
  color: var(--sc-warn, #d46b08);
}

.cg-none {
  padding: 30px 0;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

/* 价格块：浅灰底的明细 */
.cg-box {
  min-height: 86px;
  padding: 8px 16px;
  background: var(--sc-fill, #fafafa);
  border-radius: var(--sc-radius, 2px);
}

.cg-box > p {
  padding: 22px 0;
  text-align: center;
}

.cg-err {
  color: var(--sc-warn, #d46b08);
}

div.cg-err {
  display: flex;
  flex-direction: column;
  gap: 10px;
  align-items: center;
  padding: 16px 0;
  text-align: center;
}

.cg-until {
  display: block;
  margin-top: 2px;
  font-size: 12px;
}

.cg-kv {
  display: flex;
  gap: 12px;
  align-items: baseline;
  justify-content: space-between;
  padding: 7px 0;
}

.cg-kv span:first-child {
  color: hsl(var(--muted-foreground));
}

.cg-total {
  margin-top: 4px;
  border-top: 1px solid var(--sc-split, #f0f0f0);
}

.cg-total b {
  font-size: 24px;
  font-weight: 600;
  color: var(--sc-err, #cf1322);
}

@media (width <= 640px) {
  .cg-row {
    grid-template-columns: 1fr;
    gap: 4px;
  }

  .cg-label {
    padding-top: 0;
  }
}
</style>
