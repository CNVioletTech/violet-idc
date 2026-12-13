<script lang="ts" setup>
import type { CaptchaConfig, CaptchaPayload } from '#/api/auth';
import type {
  CheckResult,
  DomainAvailability,
  DomainSuffix,
} from '#/api/domain';
import type { CartExtLine } from '#/api/shop';

import { computed, onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  CaptchaRequired,
  checkDomains,
  getDomainAvailability,
  listSuffixes,
} from '#/api/domain';
import { addDomainToCart, getCart, money, removeExtLine } from '#/api/shop';
import { isGuest, loginLocation } from '#/console/guest';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import CaptchaBox from '#/views/_core/authentication/parts/captcha-box.vue';

import { CHECK_STATUS } from './parts/shared';

import './parts/domain.css';

/**
 * 域名查询加车。对应原型 reports/console-2026-11.prototype.html 的「域名查询加车」：
 * 左边查询、后缀、结果，右边是「已选域名」面板（清单、合计、去结算）。
 *
 * 两种查法：一个名字配多个后缀；或者一次贴一批域名（最多 50 个）。
 * 访客也能用（套官网页头页脚）：查询前要过人机验证，域名加进本地购物车，结算时再登录。
 * 年限、持有人和 DNS 都在购物车里选，这一页只管查和加车。
 *
 * 页签缓存（console/tab-cache.ts）开着：这页不看地址，查到的结果、输到一半的名字切走再回来还在；
 * 切回来时悄悄把右边「已选域名」按购物车重取一遍（可能在购物车页删过）。这页没有下单、付款的中间状态。
 */
const guest = isGuest();
const MAX = 50;

const avail = ref<DomainAvailability | null>(null);
const suffixes = ref<DomainSuffix[]>([]);
const chosen = ref<Set<string>>(new Set());
const mode = ref<'batch' | 'single'>('single');
const keyword = ref('');
const batchText = ref('');
const results = ref<CheckResult[]>([]);
/** 查过没有：没查过时结果区显示引导，查过没结果显示「没查到」 */
const searched = ref(false);
const searching = ref(false);
const error = ref('');

/* ---------- 人机验证 ---------- */
const captchaConfig = ref<CaptchaConfig | null>(null);
const captcha = ref<CaptchaPayload | null>(null);
const captchaRef = ref<InstanceType<typeof CaptchaBox>>();

/* ---------- 购物车里的域名 ---------- */
const picked = ref<CartExtLine[]>([]);
const others = ref(0);
const pending = ref<Set<string>>(new Set());

const pickedNames = computed(
  () => new Set(picked.value.map((l) => l.payload?.name)),
);
const pickedTotal = computed(() =>
  picked.value
    .filter((l) => !l.unavailable)
    .reduce((n, l) => n + (Number(l.amount) || 0), 0),
);

async function loadCart() {
  try {
    const d = await getCart();
    picked.value = d.ext.filter((l) => l.kind === 'domain');
    others.value = d.list.length;
  } catch {
    picked.value = [];
  }
}

function toggleSuffix(s: string) {
  const next = new Set(chosen.value);
  if (next.has(s)) next.delete(s);
  else next.add(s);
  chosen.value = next;
  // 已经查过这个名字：换后缀直接重查，不用再点一次
  if (mode.value === 'single' && searched.value && keyword.value.trim())
    search();
}

/** 批量框里有几个域名（换行、逗号、空格都算分隔） */
const batchCount = computed(
  () => batchText.value.split(/[\s,，;；]+/).filter(Boolean).length,
);

/** 一个名字配多个后缀时，名字本身不带点 */
const singleName = computed(() => keyword.value.trim().toLowerCase());
const isFullName = computed(() => singleName.value.includes('.'));

async function search() {
  error.value = '';
  const q: Parameters<typeof checkDomains>[0] = {};
  if (mode.value === 'single') {
    if (!singleName.value) {
      error.value = t('先输入想要的名字');
      return;
    }
    q.keyword = singleName.value;
    if (!isFullName.value) {
      if (chosen.value.size === 0) {
        error.value = t('至少选一个后缀');
        return;
      }
      // 按后缀条上的顺序发，结果也是这个顺序
      q.suffixes = suffixes.value
        .map((s) => s.suffix)
        .filter((s) => chosen.value.has(s));
    }
  } else {
    if (batchCount.value === 0) {
      error.value = t('先填要查的域名，一行一个');
      return;
    }
    if (batchCount.value > MAX) {
      error.value = t('一次最多查 {max} 个，现在有 {n} 个', {
        max: MAX,
        n: batchCount.value,
      });
      return;
    }
    q.names = [batchText.value];
  }
  // 正在要求人机验证、但还没作答
  if (captchaConfig.value && !captcha.value) {
    error.value = t('请先完成下面的人机验证');
    return;
  }
  const answered = !!captcha.value;
  searching.value = true;
  try {
    results.value = await checkDomains({ ...q, captcha: captcha.value });
    searched.value = true;
    captchaConfig.value = null;
    captcha.value = null;
  } catch (error_: any) {
    if (error_ instanceof CaptchaRequired) {
      // 验证结果是一次性的：已经显示着的换一道题，没显示的显示出来
      if (captchaConfig.value) captchaRef.value?.refresh();
      captchaConfig.value = error_.config;
      captcha.value = null;
      error.value = answered
        ? t('人机验证没有通过，请再试一次')
        : t('查询前请先完成人机验证');
    } else {
      if (answered) captchaRef.value?.refresh();
      error.value = error_?.message || t('查询失败，请稍后再试');
    }
  } finally {
    searching.value = false;
  }
}

async function add(r: CheckResult) {
  if (!r.prices) return;
  pending.value = new Set(pending.value).add(r.name);
  try {
    await addDomainToCart({
      max_years: r.max_years,
      min_years: r.min_years,
      name: r.name,
      prices: r.prices,
      suffix: r.suffix,
      unicode_name: r.unicode_name,
    });
    await loadCart();
    ElMessage.success(t('已加入购物车'));
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    const next = new Set(pending.value);
    next.delete(r.name);
    pending.value = next;
  }
}

/** 把这次查到的能注册的都加进购物车 */
async function addAll() {
  const todo = results.value.filter(
    (r) => r.status === 'available' && !pickedNames.value.has(r.name),
  );
  for (const r of todo) await add(r);
}

async function unpick(l: CartExtLine) {
  try {
    await removeExtLine(l.id);
    await loadCart();
  } catch {
    /* 已提示 */
  }
}

const addable = computed(
  () =>
    results.value.filter(
      (r) => r.status === 'available' && !pickedNames.value.has(r.name),
    ).length,
);

/** 名字和后缀分开显示：名字加粗，后缀灰色 */
function split(r: CheckResult) {
  const full = r.unicode_name || r.name || r.input;
  const s = r.suffix && full.endsWith(r.suffix) ? r.suffix : '';
  return { head: s ? full.slice(0, -s.length) : full, tail: s };
}

const badgeOf = (r: CheckResult) =>
  r.status === 'available'
    ? 'ok'
    : r.status === 'premium' || r.status === 'error'
      ? 'warn'
      : 'no';

useTabPage(loadCart);

onMounted(async () => {
  loadCart();
  const [a, list] = await Promise.all([
    getDomainAvailability(),
    listSuffixes().catch(() => [] as DomainSuffix[]),
  ]);
  avail.value = a;
  suffixes.value = list;
  // 默认勾上前四个（后台排在前面的），想查别的自己点
  chosen.value = new Set(list.slice(0, 4).map((s) => s.suffix));
});
</script>

<template>
  <div class="dq" :class="{ 'dq--guest': guest }">
    <header class="dm-head">
      <h1>{{ t('注册域名') }}</h1>
      <span v-if="avail?.test_mode" class="dm-test">{{ t('测试环境') }}</span>
      <span class="sc-muted sc-small">
        {{
          t(
            '查到能注册的就加入购物车，可以和别的产品一起结算。持有人和 DNS 在结算时选。',
          )
        }}
      </span>
    </header>

    <div class="dm-page">
      <section v-if="avail && !avail.available" class="sc-card pg-empty">
        <img alt="" :src="iconUrl('icons-product-4')" />
        <p>{{ t('域名注册暂时没有开通') }}</p>
        <p class="sc-small">{{ t('开通后可以在这里查询和注册域名。') }}</p>
      </section>

      <div v-else class="dm-two">
        <div>
          <section class="sc-card dm-sec">
            <div class="dq-modes" role="tablist">
              <button
                :aria-selected="mode === 'single'"
                :class="{ on: mode === 'single' }"
                role="tab"
                type="button"
                @click="mode = 'single'"
              >
                {{ t('查一个名字') }}
              </button>
              <button
                :aria-selected="mode === 'batch'"
                :class="{ on: mode === 'batch' }"
                role="tab"
                type="button"
                @click="mode = 'batch'"
              >
                {{ t('批量查询') }}
              </button>
            </div>

            <form
              v-if="mode === 'single'"
              class="dq-search"
              @submit.prevent="search"
            >
              <input
                v-model="keyword"
                :aria-label="t('想要的域名')"
                autocomplete="off"
                maxlength="80"
                :placeholder="t('输入想要的名字，如 example')"
                spellcheck="false"
              />
              <button
                class="sc-btn sc-btn--pri dm-lg"
                :disabled="searching"
                type="submit"
              >
                {{ searching ? t('查询中') : t('查询') }}
              </button>
            </form>
            <form v-else class="dq-batch" @submit.prevent="search">
              <textarea
                v-model="batchText"
                :aria-label="t('要查的域名')"
                class="dm-area"
                :placeholder="`${t('一行一个完整域名，如')}\nexample.com\nexample.net`"
                rows="5"
                spellcheck="false"
              ></textarea>
              <div class="dq-batch-foot">
                <span
                  class="sc-small"
                  :class="batchCount > MAX ? 'dq-over' : 'sc-muted'"
                >
                  {{
                    t('{n} / {max} 个，换行、逗号、空格都可以分隔', {
                      max: MAX,
                      n: batchCount,
                    })
                  }}
                </span>
                <button
                  class="sc-btn sc-btn--pri dm-lg"
                  :disabled="searching"
                  type="submit"
                >
                  {{ searching ? t('查询中') : t('查询') }}
                </button>
              </div>
            </form>

            <div
              v-if="mode === 'single' && suffixes.length > 0"
              class="dq-tlds"
            >
              <button
                v-for="s in suffixes"
                :key="s.suffix"
                :aria-pressed="chosen.has(s.suffix)"
                :class="{ on: chosen.has(s.suffix) }"
                :disabled="isFullName"
                type="button"
                @click="toggleSuffix(s.suffix)"
              >
                {{ s.suffix }}
              </button>
            </div>

            <div v-if="captchaConfig" class="dq-captcha">
              <div class="sc-small sc-muted">
                {{
                  guest
                    ? t('人机验证：没登录时要先验证一下')
                    : t('人机验证：查得比较多时要先验证一下')
                }}
              </div>
              <CaptchaBox
                ref="captchaRef"
                v-model="captcha"
                :config="captchaConfig"
                @verified="search"
              />
            </div>
            <p v-if="error" class="dm-note dm-note--warn dq-err">{{ error }}</p>

            <div v-loading="searching" class="dq-results">
              <template v-if="results.length > 0">
                <div class="dq-rhead">
                  <span>
                    {{
                      t('查到 {n} 个，{ok} 个可以注册', {
                        n: results.length,
                        ok: results.filter((r) => r.status === 'available')
                          .length,
                      })
                    }}
                  </span>
                  <button
                    v-if="addable > 1"
                    class="sc-link"
                    type="button"
                    @click="addAll"
                  >
                    {{ t('全部加入购物车') }}
                  </button>
                </div>
                <div
                  v-for="r in results"
                  :key="r.input + r.name"
                  class="dq-row"
                >
                  <div class="dq-name">
                    {{ split(r).head }}<span>{{ split(r).tail }}</span>
                  </div>
                  <div>
                    <span class="dm-badge" :class="`dm-badge--${badgeOf(r)}`">
                      {{ t(CHECK_STATUS[r.status] ?? r.status) }}
                    </span>
                  </div>
                  <div class="dq-price">
                    <template v-if="r.status === 'available' && r.prices">
                      ¥{{ money(r.prices.register) }}
                      <span class="sc-muted sc-small">{{ t('首年') }}</span>
                      <s v-if="r.prices.promo_active" class="sc-muted sc-small">
                        ¥{{ money(r.prices.register_original) }}
                      </s>
                      <br />
                      <span class="sc-muted sc-small">
                        {{
                          t('续费 ¥{price} 每年', {
                            price: money(r.prices.renew),
                          })
                        }}
                      </span>
                    </template>
                    <span v-else-if="r.reason" class="sc-muted sc-small">
                      {{ r.reason }}
                    </span>
                  </div>
                  <div class="dq-act">
                    <button
                      v-if="r.status === 'available'"
                      class="sc-btn"
                      :class="{ 'sc-btn--pri': !pickedNames.has(r.name) }"
                      :disabled="pickedNames.has(r.name) || pending.has(r.name)"
                      type="button"
                      @click="add(r)"
                    >
                      {{
                        pickedNames.has(r.name)
                          ? t('已在购物车')
                          : t('加入购物车')
                      }}
                    </button>
                    <RouterLink
                      v-else-if="r.status === 'owned' && !guest"
                      class="sc-link sc-small"
                      to="/domain/list"
                    >
                      {{ t('去我的域名') }}
                    </RouterLink>
                    <button
                      v-else-if="r.status === 'error'"
                      class="sc-link sc-small"
                      type="button"
                      @click="search"
                    >
                      {{ t('重新查询') }}
                    </button>
                  </div>
                </div>
              </template>
              <div v-else-if="searched && !searching" class="dq-empty">
                {{
                  t(
                    '没有查到结果。检查一下名字，只能用字母、数字、连字符和中文。',
                  )
                }}
              </div>
              <div v-else-if="!searching" class="dq-empty">
                <img alt="" :src="iconUrl('icons-product-4')" />
                {{
                  t('输入一个名字开始查询。只能用字母、数字、连字符和中文。')
                }}
              </div>
            </div>
          </section>

          <section v-if="suffixes.length > 0" class="sc-card dm-sec">
            <h2 class="dm-h2">
              {{ t('后缀价格') }}
              <small>{{
                t('首年价和续费价分开算，注册多年 = 首年价 + 续费价 × 其余年数')
              }}</small>
            </h2>
            <div class="dq-prices">
              <table class="sc-table">
                <thead>
                  <tr>
                    <th>{{ t('后缀') }}</th>
                    <th class="is-right">{{ t('首年') }}</th>
                    <th class="is-right">{{ t('续费 / 年') }}</th>
                    <th class="is-right">{{ t('转入') }}</th>
                    <th>{{ t('可注册年限') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="s in suffixes" :key="s.suffix">
                    <td>
                      <b>{{ s.suffix }}</b>
                      <span
                        v-if="s.prices.promo_active"
                        class="sc-hint sc-hint--soon dq-promo"
                      >
                        {{ t('特惠') }}
                      </span>
                      <span v-if="s.is_test" class="dm-test dq-promo">{{
                        t('测试')
                      }}</span>
                    </td>
                    <td class="is-right">
                      <b>¥{{ money(s.prices.register) }}</b>
                      <s
                        v-if="s.prices.promo_active"
                        class="sc-muted sc-small dq-was"
                      >
                        ¥{{ money(s.prices.register_original) }}
                      </s>
                    </td>
                    <td class="is-right">¥{{ money(s.prices.renew) }}</td>
                    <td class="is-right">
                      <template v-if="s.transfer">
                        ¥{{ money(s.prices.transfer) }}
                      </template>
                      <span v-else class="sc-muted">{{ t('不支持') }}</span>
                    </td>
                    <td class="sc-muted">
                      {{
                        t('{min}–{max} 年', {
                          max: s.max_years,
                          min: s.min_years,
                        })
                      }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <section class="sc-card">
            <h2 class="dm-h2">{{ t('注册流程') }}</h2>
            <div class="dq-steps">
              <div>
                {{ t('查询并加入购物车')
                }}<small>{{ t('没登录也能查、能加车') }}</small>
              </div>
              <div>
                {{ t('结算时选持有人')
                }}<small>{{ t('用审核通过的信息模板') }}</small>
              </div>
              <div>
                {{ t('付款') }}<small>{{ t('余额或在线支付') }}</small>
              </div>
              <div>
                {{ t('提交注册商')
                }}<small>{{ t('个别失败只退那一个') }}</small>
              </div>
            </div>
          </section>
        </div>

        <aside class="sc-card dm-side">
          <h2 class="dm-h2">
            {{ t('已选域名') }}
            <small>{{ t('{n} 个', { n: picked.length }) }}</small>
          </h2>
          <template v-if="picked.length > 0">
            <div class="dq-picked">
              <div
                v-for="l in picked"
                :key="l.id"
                class="dq-pk"
                :class="{ off: l.unavailable }"
              >
                <div>
                  <b>{{ l.payload.unicode_name || l.title }}</b>
                  <div class="sc-muted sc-small">
                    <template v-if="l.unavailable">
                      {{ l.reason || t('不能购买') }}
                    </template>
                    <template v-else-if="l.payload.action === 'transfer'">
                      {{ t('转入，含续费 1 年') }}
                    </template>
                    <template v-else>
                      {{
                        (l.payload.years ?? 1) > 1
                          ? t('{n} 年', { n: l.payload.years })
                          : t('首年')
                      }}<template v-if="l.extra?.prices"
                        >{{ t('，')
                        }}{{
                          t('续费 ¥{price} 每年', {
                            price: money(l.extra.prices.renew),
                          })
                        }}</template
                      >
                    </template>
                  </div>
                </div>
                <div class="dq-pk-r">
                  ¥{{ money(l.amount) }}
                  <button
                    :aria-label="t('移除 {name}', { name: l.title })"
                    class="dq-x"
                    type="button"
                    @click="unpick(l)"
                  >
                    ×
                  </button>
                </div>
              </div>
            </div>
            <div class="dq-pk-foot">
              <div class="dq-sum">
                <span>{{ t('域名合计') }}</span
                ><b>¥{{ money(pickedTotal) }}</b>
              </div>
              <RouterLink class="sc-btn sc-btn--pri dm-lg dq-go" to="/cart">
                {{ t('去结算') }}
              </RouterLink>
              <div class="dm-hint">
                <template v-if="others > 0">
                  {{
                    t('购物车里还有 {n} 件其他商品，会一起结算。', {
                      n: others,
                    })
                  }}
                </template>
                <template v-else-if="guest">
                  {{ t('结算时要登录，登录后选持有人和 DNS。') }}
                </template>
                <template v-else>{{
                  t('年限、持有人和 DNS 在结算时选。')
                }}</template>
              </div>
            </div>
          </template>
          <div v-else class="dq-pk-empty">
            <img alt="" :src="iconUrl('icons-product-4')" />
            {{ t('还没有选域名') }}<br />{{
              t('在左边查到能注册的，点「加入购物车」')
            }}
            <div v-if="guest" class="dm-hint">
              {{ t('已有账号？')
              }}<RouterLink :to="loginLocation('/domain/register')">{{
                t('登录')
              }}</RouterLink
              >{{ t('后可以管理自己的域名。') }}
            </div>
          </div>
        </aside>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dq--guest {
  box-sizing: border-box;
  max-width: 1280px;
  padding: 8px clamp(0px, 4vw - 16px, 32px) 40px;
  margin: 0 auto;
}

.dq--guest .dm-head {
  background: none;
  border-bottom: 0;
}

.dq-modes {
  display: flex;
  gap: 32px;
  padding: 0 24px;
  border-bottom: 1px solid var(--sc-split);
}

.dq-modes button {
  padding: 12px 0;
  margin-bottom: -1px;
  color: var(--sc-text);
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
}

.dq-modes button.on {
  color: hsl(var(--primary));
  text-shadow: 0 0 0.25px currentcolor;
  border-bottom-color: hsl(var(--primary));
}

.dq-search {
  display: flex;
  gap: 8px;
  padding: 20px 16px;
}

.dq-search input {
  flex: 1;
  min-width: 0;
  height: 44px;
  padding: 0 14px;
  font-size: 16px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
}

.dq-search input:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.dq-search .dm-lg {
  height: 44px;
}

.dq-batch {
  padding: 20px 16px 14px;
}

.dq-batch-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  margin-top: 10px;
}

.dq-over {
  color: var(--sc-err);
}

.dq-tlds {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  padding: 0 16px 14px;
}

.dq-tlds button {
  padding: 2px 12px;
  font-size: 13px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
}

.dq-tlds button.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.dq-tlds button:disabled {
  cursor: not-allowed;
  opacity: 0.5;
}

.dq-captcha {
  max-width: 420px;
  padding: 0 16px 14px;
}

.dq-captcha > div:first-child {
  margin-bottom: 6px;
}

.dq-err {
  margin: 0 16px 14px;
}

.dq-results {
  min-height: 96px;
}

.dq-rhead {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 8px 16px;
  font-size: 14px;
  color: var(--sc-text-2);
  background: var(--sc-fill);
  border-top: 1px solid var(--sc-split);
}

.dq-row {
  display: grid;
  grid-template-columns: 1fr 90px 150px 130px;
  gap: 12px;
  align-items: center;
  padding: 12px 16px;
  border-top: 1px solid var(--sc-split);
}

.dq-name {
  font-size: 15px;
  font-weight: 600;
  word-break: break-all;
}

.dq-name span {
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.dq-price {
  line-height: 1.5;
}

.dq-act {
  text-align: right;
}

.dq-empty {
  padding: 40px 16px 44px;
  color: hsl(var(--muted-foreground));
  text-align: center;
  border-top: 1px solid var(--sc-split);
}

.dq-empty img {
  display: block;
  width: 72px;
  height: 72px;
  margin: 0 auto 8px;
  object-fit: contain;
}

.dq-prices {
  margin-top: 12px;
  overflow-x: auto;
}

.dq-promo {
  margin-left: 6px;
}

.dq-was {
  margin-left: 6px;
}

.dq-steps {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  padding: 14px 16px;
  counter-reset: s;
}

.dq-steps div {
  padding-right: 16px;
  font-size: 13px;
  counter-increment: s;
}

.dq-steps div::before {
  display: inline-grid;
  place-items: center;
  width: 20px;
  height: 20px;
  margin-right: 8px;
  font-size: 12px;
  color: hsl(var(--card));
  content: counter(s);
  background: hsl(var(--foreground));
  border-radius: 50%;
}

.dq-steps small {
  display: block;
  padding-left: 28px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.dq-picked {
  margin-top: 10px;
}

.dq-pk {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  padding: 10px 16px;
  border-top: 1px solid var(--sc-split);
}

.dq-pk b {
  font-weight: 600;
  word-break: break-all;
}

.dq-pk.off b,
.dq-pk.off .dq-pk-r {
  color: hsl(var(--muted-foreground));
}

.dq-pk-r {
  flex: none;
  white-space: nowrap;
}

.dq-x {
  padding: 4px 0 4px 8px;
  font-size: 20px;
  line-height: 1;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
}

.dq-x:hover {
  color: var(--sc-err);
}

.dq-pk-foot {
  padding: 14px 16px 16px;
  border-top: 1px solid var(--sc-split);
}

.dq-sum {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding: 8px 0;
  font-size: 13px;
}

.dq-sum b {
  font-size: 20px;
  font-weight: 600;
  color: var(--sc-err);
}

.dq-go {
  display: flex;
  width: 100%;
  margin-top: 10px;
}

.dq-pk-empty {
  padding: 18px 16px 22px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

.dq-pk-empty img {
  display: block;
  width: 88px;
  height: 88px;
  margin: 0 auto 8px;
  object-fit: contain;
}

.dq-pk-empty a {
  color: hsl(var(--primary));
}

@media (width <= 980px) {
  .dq-row {
    grid-template-columns: 1fr 1fr;
  }

  .dq-act {
    text-align: left;
  }

  .dq-steps {
    grid-template-columns: 1fr 1fr;
    gap: 10px;
  }
}

@media (width <= 640px) {
  .dq-modes {
    gap: 20px;
    padding: 0 16px;
  }

  .dq-search {
    flex-wrap: wrap;
  }

  .dq-search input {
    flex-basis: 100%;
  }

  .dq-search .dm-lg {
    flex: 1;
  }
}
</style>
