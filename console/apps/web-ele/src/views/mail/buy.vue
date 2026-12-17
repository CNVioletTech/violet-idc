<script lang="ts" setup>
import type { MailEdition, MailLine, MailNotice, MailQuote } from '#/api/mail';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  addMailToCart,
  domainLooksOk,
  getMailLine,
  listEditions,
  mailAmount,
  quoteCreate,
  tidyDomain,
} from '#/api/mail';
import { ApiError } from '#/api/request';
import { getCart, money } from '#/api/shop';
import { isGuest, loginLocation } from '#/console/guest';
import { t } from '#/console/i18n';
import { iconUrl, lineSellable } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';

// 「域名」那一行的小标题用的是 parts/shared.ts 里登记的词条
import './parts/shared';

import '#/views/domain/parts/domain.css';
import './parts/mail.css';

/**
 * 购买企业邮箱：选版本、用户数、年限，域名可以现在填、也可以买了以后再绑定。
 * 版式照域名查询页：左边选配，右边吸顶的配置概要（金额和两个按钮在里面）。
 *
 * 邮箱和别的产品一样进统一购物车：「加入购物车」留在这一页接着选，
 * 「立即购买」加进购物车后直接去结算（新购没有单独的下单接口，都从购物车结算）。
 * 访客也能用（套官网页头页脚）：选好的存在浏览器本地，结算时再登录。
 * 价格按「用户数 × 年」：首年有优惠价，第 2 年起按续费价；金额以后端的报价和结算为准。
 */
const route = useRoute();
const router = useRouter();
const guest = isGuest();

const loading = ref(true);
const line = ref<MailLine | null>(null);
const editions = ref<MailEdition[]>([]);
const notice = ref<MailNotice | null>(null);

const editionId = ref(0);
const users = ref(5);
const years = ref(1);
/** 域名现在填，还是以后再绑 */
const domainMode = ref<'later' | 'now'>('later');
const domain = ref('');
const domainError = ref('');
const busy = ref<'' | 'buy' | 'cart'>('');

const edition = computed(
  () => editions.value.find((e) => e.id === editionId.value) ?? null,
);
const yearOptions = computed(() => {
  const e = edition.value;
  if (!e) return [];
  const lo = Math.max(1, e.min_years || 1);
  const hi = Math.max(lo, e.max_years || lo);
  return Array.from({ length: hi - lo + 1 }, (_, i) => lo + i);
});

function clampUsers(n: number) {
  const e = edition.value;
  const lo = Math.max(1, e?.min_users || 1);
  const hi = Math.max(lo, e?.max_users || lo);
  return Math.min(hi, Math.max(lo, Math.round(n) || lo));
}

function setUsers(n: number) {
  users.value = clampUsers(n);
}

function pickEdition(e: MailEdition) {
  editionId.value = e.id;
  // 换了版本，用户数和年限要落在新版本允许的范围里
  users.value = clampUsers(users.value);
  if (!yearOptions.value.includes(years.value))
    years.value = yearOptions.value[0] ?? 1;
}

/* ---------- 金额：先按公式本地算，再用后端的报价核一遍 ---------- */
const quote = ref<MailQuote | null>(null);
const quoting = ref(false);
const quoteError = ref('');
const localAmount = computed(() =>
  mailAmount(edition.value?.prices, users.value, years.value),
);
const amount = computed(() => quote.value?.amount ?? localAmount.value);
/** 首年省了多少：首年价比续费价低的那部分 */
const saved = computed(() => {
  const p = edition.value?.prices;
  if (!p) return 0;
  return (
    Math.max(
      0,
      Math.round((Number(p.renew) - Number(p.first_year)) * 100) * users.value,
    ) / 100
  );
});

let seq = 0;
let timer: ReturnType<typeof setTimeout> | undefined;
function askQuote() {
  clearTimeout(timer);
  quote.value = null;
  quoteError.value = '';
  if (!edition.value) return;
  const mine = ++seq;
  quoting.value = true;
  timer = setTimeout(async () => {
    try {
      const q = await quoteCreate(editionId.value, users.value, years.value);
      if (mine === seq) quote.value = q;
    } catch (error) {
      // 只有邮箱自己的拒绝（版本停售、没定价、用户数或年限不对，724xx）才拦人；
      // 网络问题之类的报价没取到不拦：本地按公式算的金额还在，结算时后端会再算
      if (
        mine === seq &&
        error instanceof ApiError &&
        error.code >= 72_400 &&
        error.code < 72_600
      )
        quoteError.value = error.message;
    } finally {
      if (mine === seq) quoting.value = false;
    }
  }, 250);
}
watch([editionId, users, years], askQuote);

/* ---------- 购物车里已经有几个邮箱 ---------- */
const inCart = ref(0);
const others = ref(0);
async function loadCart() {
  try {
    const d = await getCart();
    inCart.value = d.ext.filter((l) => l.kind === 'mail').length;
    others.value =
      d.list.length + d.ext.filter((l) => l.kind !== 'mail').length;
  } catch {
    inCart.value = 0;
  }
}

/** 填的域名收拾成 example.com 的样子；以后再绑时是空的 */
const wantedDomain = computed(() =>
  domainMode.value === 'now' ? tidyDomain(domain.value) : '',
);

function checkDomain() {
  domainError.value = '';
  if (domainMode.value !== 'now') return true;
  if (!wantedDomain.value) {
    domainError.value = t('填上域名，或者选「以后再绑定」');
    return false;
  }
  if (!domainLooksOk(wantedDomain.value)) {
    domainError.value = t('域名格式不对，要写成 example.com 这样');
    return false;
  }
  return true;
}

async function submit(mode: 'buy' | 'cart') {
  const e = edition.value;
  if (!e) return;
  if (quoteError.value) {
    ElMessage.warning(quoteError.value);
    return;
  }
  if (!checkDomain()) return;
  busy.value = mode;
  try {
    await addMailToCart(
      e,
      { domain: wantedDomain.value, users: users.value, years: years.value },
      notice.value,
    );
    if (mode === 'buy') {
      router.push('/cart');
      return;
    }
    ElMessage.success(t('已加入购物车，可以继续选购'));
    await loadCart();
  } catch (error) {
    // 域名已经绑了别的邮箱、格式不对：标在域名那一栏（原因已由请求层提示）
    const code = error instanceof ApiError ? error.code : 0;
    if ([72_407, 72_408, 72_409].includes(code))
      domainError.value = (error as ApiError).message;
  } finally {
    busy.value = '';
  }
}

async function load() {
  loading.value = true;
  const [l, e] = await Promise.allSettled([getMailLine(), listEditions()]);
  line.value = l.status === 'fulfilled' ? l.value : null;
  editions.value = e.status === 'fulfilled' ? e.value.list : [];
  notice.value =
    (e.status === 'fulfilled' ? e.value.notice : null) ??
    line.value?.notice ??
    null;
  selectInitial(Number(route.query.edition));
  loading.value = false;
}

/** 从官网或别的页面带着 ?edition= 进来时，直接选中那个版本；没带或找不到就选第一个 */
function selectInitial(want: number) {
  const first =
    editions.value.find((x) => x.id === want) ?? editions.value[0] ?? null;
  if (first) {
    editionId.value = first.id;
    users.value = Math.max(1, first.min_users || 1);
    years.value = Math.max(1, first.min_years || 1);
  }
}
// 页面按路径做 key，已经在这一页时再点带 ?edition= 的链接不会重新挂载。
// 这一页被页签缓存着、客户在看别的页面时，别人地址上的 ?edition= 不认
watch(
  () => route.query.edition,
  (v) => v && isMine() && selectInitial(Number(v)),
);

/*
 * 页签缓存（console/tab-cache.ts）：选了一半的版本、用户数、年限、域名切走再回来都还在。
 * 这一页只是「选好放进购物车」，钱在购物车和收银台那边结，所以可以缓存；
 * 切回来时只重新数一下购物车里有几件，报价在改选项时会重新问后端。
 * 例外：是从别处带着 ?edition= 的链接进来的，而且和现在选的不是同一个版本，按链接选过去。
 */
const { isMine } = useTabPage(() => {
  const want = Number(route.query.edition);
  if (
    want &&
    want !== editionId.value &&
    editions.value.some((e) => e.id === want)
  )
    selectInitial(want);
  loadCart();
});

const off = computed(
  () =>
    !loading.value &&
    (editions.value.length === 0 || line.value?.available === false),
);

onMounted(() => {
  load();
  loadCart();
});
</script>

<template>
  <div class="mby" :class="{ 'mby--guest': guest }">
    <header class="dm-head">
      <img alt="" class="dm-head-ic" :src="iconUrl('icons-product-mail')" />
      <h1>{{ t('购买企业邮箱') }}</h1>
      <span v-if="line?.test_mode" class="dm-test">{{ t('测试环境') }}</span>
      <span class="sc-muted sc-small">
        {{
          t(
            '按用户数和年限购买，可以和别的产品一起结算。域名可以先不填，买了以后再绑定。',
          )
        }}
      </span>
    </header>

    <div v-loading="loading" class="dm-page mby-page">
      <section v-if="off" class="sc-card pg-empty">
        <img alt="" :src="iconUrl('icons-product-mail')" />
        <p>{{ t('企业邮箱暂时没有开通') }}</p>
        <p class="sc-small">{{ t('开通后可以在这里选购。') }}</p>
      </section>

      <div v-else-if="edition" class="dm-two">
        <div>
          <!-- 开通后不退款：下单前就说清楚 -->
          <p v-if="notice?.text" class="dm-note dm-note--warn mby-notice">
            <b v-if="notice.no_refund">{{ t('开通后不退款。') }}</b
            >{{ notice.text }}
          </p>

          <section class="sc-card dm-sec">
            <h2 class="dm-h2">
              {{ t('mail:版本') }}
              <small>{{ t('买了以后只能升级，不能降级') }}</small>
            </h2>
            <div class="dm-pad mby-eds">
              <button
                v-for="e in editions"
                :key="e.id"
                :aria-pressed="editionId === e.id"
                class="mby-ed"
                :class="{ on: editionId === e.id }"
                type="button"
                @click="pickEdition(e)"
              >
                <span class="mby-ed-head">
                  <b>{{ e.title }}</b>
                  <span v-if="e.is_test" class="dm-test">{{
                    t('测试版本')
                  }}</span>
                </span>
                <span v-if="e.description" class="sc-muted sc-small">
                  {{ e.description }}
                </span>
                <span class="mby-ed-price">
                  <b>¥{{ money(e.prices.first_year) }}</b>
                  <small>{{ t('/ 用户 / 首年') }}</small>
                </span>
                <span class="sc-muted sc-small">
                  {{
                    t('续费 ¥{price} / 用户 / 年', {
                      price: money(e.prices.renew),
                    })
                  }}
                </span>
                <span v-if="e.specs.length > 0" class="mby-ed-specs">
                  <span v-for="s in e.specs" :key="s.label">
                    <span class="sc-muted">{{ s.label }}</span>
                    <span>{{ s.value }}</span>
                  </span>
                </span>
                <span class="mby-ed-foot sc-small">
                  <template v-if="e.upgrade_to.length > 0">
                    {{
                      t('以后可以升级到 {names}', {
                        names: e.upgrade_to.map((u) => u.title).join(t('、')),
                      })
                    }}
                  </template>
                  <template v-else>{{
                    t('{n} 用户起', { n: e.min_users })
                  }}</template>
                </span>
              </button>
            </div>
          </section>

          <section class="sc-card dm-sec">
            <h2 class="dm-h2">{{ t('用户数和年限') }}</h2>
            <div class="dm-pad">
              <div class="dm-label">{{ t('用户数') }}</div>
              <span class="mb-stepper">
                <button
                  :aria-label="t('减少用户数')"
                  :disabled="users <= edition.min_users"
                  type="button"
                  @click="setUsers(users - 1)"
                >
                  −
                </button>
                <input
                  :aria-label="t('用户数')"
                  inputmode="numeric"
                  :value="users"
                  @change="
                    setUsers(Number(($event.target as HTMLInputElement).value))
                  "
                />
                <button
                  :aria-label="t('增加用户数')"
                  :disabled="users >= edition.max_users"
                  type="button"
                  @click="setUsers(users + 1)"
                >
                  +
                </button>
              </span>
              <span class="sc-muted sc-small mby-range">
                {{
                  t('{min} 到 {max} 个', {
                    min: edition.min_users,
                    max: edition.max_users,
                  })
                }}
              </span>
              <p class="dm-hint">
                {{
                  t(
                    '一个用户是一个邮箱账号。买了以后可以再加，按剩余时间折算；不能减少。',
                  )
                }}
              </p>

              <div class="dm-label">{{ t('年限') }}</div>
              <div class="fm-seg">
                <button
                  v-for="y in yearOptions"
                  :key="y"
                  :class="{ on: years === y }"
                  type="button"
                  @click="years = y"
                >
                  {{ t('{n} 年', { n: y }) }}
                </button>
              </div>
              <p class="dm-hint">
                {{
                  t(
                    '首年每用户 ¥{first}，第 2 年起每用户每年 ¥{renew}。到期时间从开通那天算。',
                    {
                      first: money(edition.prices.first_year),
                      renew: money(edition.prices.renew),
                    },
                  )
                }}
              </p>
            </div>
          </section>

          <section class="sc-card dm-sec">
            <h2 class="dm-h2">
              {{ t('邮箱域名') }}
              <small>{{ t('邮箱地址是「名字@域名」') }}</small>
            </h2>
            <div class="dm-pad">
              <div class="dm-radios">
                <label class="dm-radio" :class="{ on: domainMode === 'later' }">
                  <input
                    v-model="domainMode"
                    name="mby-domain"
                    type="radio"
                    value="later"
                  />
                  <span>
                    <b>{{ t('以后再绑定') }}</b
                    ><br />
                    <span class="sc-muted sc-small">
                      {{ t('先买下来，绑定域名时才开通、才开始算时间') }}
                    </span>
                  </span>
                </label>
                <label class="dm-radio" :class="{ on: domainMode === 'now' }">
                  <input
                    v-model="domainMode"
                    name="mby-domain"
                    type="radio"
                    value="now"
                  />
                  <span>
                    <b>{{ t('现在填域名') }}</b
                    ><br />
                    <span class="sc-muted sc-small">
                      {{ t('付款后马上开通，到期时间从那时算') }}
                    </span>
                  </span>
                </label>
              </div>
              <template v-if="domainMode === 'now'">
                <input
                  v-model="domain"
                  :aria-label="t('邮箱域名')"
                  autocomplete="off"
                  class="fm-input mby-domain"
                  placeholder="example.com"
                  spellcheck="false"
                  @blur="checkDomain"
                />
                <p v-if="domainError" class="fm-err">{{ domainError }}</p>
                <p class="dm-hint">
                  {{
                    t(
                      '一般填主域名，不用带 www。域名要是你自己的：开通后要给它添加解析记录才能收发信。',
                    )
                  }}<template v-if="lineSellable('domain')">
                    {{ t('还没有域名可以先') }}
                    <RouterLink class="mby-a" to="/domain/register">
                      {{ t('mail:注册一个') }} </RouterLink
                    >{{ t('，在本平台的域名能一键添加解析。') }}
                  </template>
                </p>
              </template>
            </div>
          </section>
        </div>

        <aside class="sc-card dm-side mby-sum">
          <h2 class="dm-h2">{{ t('配置概要') }}</h2>
          <div class="dm-pad">
            <div class="dm-kv">
              <span>{{ t('mail:版本') }}</span
              ><span>{{ edition.title }}</span>
            </div>
            <div class="dm-kv">
              <span>{{ t('用户数') }}</span
              ><span>{{ t('{n} 个', { n: users }) }}</span>
            </div>
            <div class="dm-kv">
              <span>{{ t('年限') }}</span
              ><span>{{ t('{n} 年', { n: years }) }}</span>
            </div>
            <div class="dm-kv">
              <span>{{ t('mail:域名') }}</span>
              <span>{{ wantedDomain || t('以后再绑定') }}</span>
            </div>
            <div class="dm-kv">
              <span>{{ t('怎么算的') }}</span>
              <span>
                {{
                  quote?.formula ||
                  (years > 1
                    ? t(
                        '{users} 用户 ×（首年 {first} + 续费 {renew} × {more}）',
                        {
                          first: money(edition.prices.first_year),
                          more: years - 1,
                          renew: money(edition.prices.renew),
                          users,
                        },
                      )
                    : t('{users} 用户 ×（首年 {first}）', {
                        first: money(edition.prices.first_year),
                        users,
                      }))
                }}
              </span>
            </div>
            <div v-if="saved > 0" class="dm-kv">
              <span>{{ t('首年优惠') }}</span>
              <span class="mby-saved">{{
                t('已省 ¥{amount}', { amount: money(saved) })
              }}</span>
            </div>
            <div class="mby-total">
              <span>{{ t('应付') }}</span>
              <b :class="{ dim: quoting }">¥{{ money(amount) }}</b>
            </div>
            <p v-if="quoteError" class="fm-err">{{ quoteError }}</p>

            <button
              class="sc-btn sc-btn--pri dm-lg mby-go"
              :disabled="busy !== ''"
              type="button"
              @click="submit('buy')"
            >
              {{ t('立即购买') }}
            </button>
            <button
              class="sc-btn dm-lg mby-go"
              :disabled="busy !== ''"
              type="button"
              @click="submit('cart')"
            >
              {{ t('加入购物车') }}
            </button>

            <p v-if="notice?.no_refund" class="mby-refund">
              {{ t('开通后不退款，请确认版本、用户数和年限。') }}
            </p>
            <div class="dm-hint">
              <template v-if="inCart > 0">
                {{
                  others > 0
                    ? t('购物车里已有 {n} 个邮箱和 {m} 件其他商品，', {
                        m: others,
                        n: inCart,
                      })
                    : t('购物车里已有 {n} 个邮箱，', { n: inCart })
                }}<RouterLink class="mby-a" to="/cart">{{
                  t('去结算')
                }}</RouterLink
                >{{ t('。') }}
              </template>
              <template v-else-if="others > 0">
                {{
                  t('购物车里还有 {n} 件其他商品，会一起结算。', { n: others })
                }}
              </template>
              <template v-else-if="guest">
                {{ t('结算时要登录。已有账号可以先')
                }}<RouterLink class="mby-a" :to="loginLocation('/mail/buy')">{{
                  t('登录')
                }}</RouterLink
                >{{ t('。') }}
              </template>
              <template v-else>
                {{ t('「立即购买」会先放进购物车，再去结算。') }}
              </template>
            </div>
          </div>
        </aside>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* 访客看到的是官网的一部分：内容居中、页头不要白底通栏（和域名查询页一样） */
.mby--guest {
  box-sizing: border-box;
  max-width: 1280px;
  padding: 8px clamp(0px, 4vw - 16px, 32px) 40px;
  margin: 0 auto;
}

.mby--guest .dm-head {
  background: none;
  border-bottom: 0;
}

.mby-page {
  min-height: 240px;
}

.mby-notice {
  margin-bottom: 12px;
}

.mby-notice b {
  margin-right: 4px;
  font-weight: 600;
}

/* 版本卡片 */
.mby-eds {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 10px;
}

.mby-ed {
  display: flex;
  flex-direction: column;
  gap: 4px;
  align-items: flex-start;
  padding: 14px 16px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition: border-color 0.2s;
}

.mby-ed:hover {
  border-color: hsl(var(--primary));
}

/* 选中：只描主色边，不铺底色 */
.mby-ed.on {
  border-color: hsl(var(--primary));
}

.mby-ed-head {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
}

.mby-ed-head b {
  font-size: 16px;
  font-weight: 600;
}

.mby-ed.on .mby-ed-head b {
  color: hsl(var(--primary));
}

.mby-ed-price {
  margin-top: 6px;
}

.mby-ed-price b {
  font-size: 22px;
  font-weight: 600;
  line-height: 1.2;
  color: var(--sc-err);
}

.mby-ed-price small {
  margin-left: 4px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.mby-ed-specs {
  display: flex;
  flex-direction: column;
  gap: 2px;
  width: 100%;
  padding-top: 8px;
  margin-top: 8px;
  font-size: 13px;
  border-top: 1px solid var(--sc-split);
}

.mby-ed-specs > span {
  display: flex;
  gap: 12px;
  justify-content: space-between;
}

.mby-ed-foot {
  margin-top: 6px;
  color: hsl(var(--primary));
}

.mby-range {
  margin-left: 10px;
}

.mby-domain {
  max-width: 360px;
}

.mby-a {
  color: hsl(var(--primary));
}

/* 右边的配置概要 */
.mby-saved {
  color: var(--sc-ok);
}

.mby-total {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding-top: 12px;
  margin-top: 6px;
  border-top: 1px solid var(--sc-split);
}

.mby-total b {
  font-size: 26px;
  font-weight: 600;
  line-height: 1.2;
  color: var(--sc-err);
}

.mby-total b.dim {
  opacity: 0.5;
}

.mby-go {
  width: 100%;
  margin-top: 10px;
}

.mby-refund {
  margin-top: 10px;
  font-size: 12px;
  color: var(--sc-warn);
}
</style>
