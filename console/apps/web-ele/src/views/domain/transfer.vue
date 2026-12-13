<script lang="ts" setup>
import type { DomainAvailability, DomainSuffix } from '#/api/domain';

import { computed, onMounted, ref } from 'vue';
import { useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  addTransfersToCart,
  getDomainAvailability,
  listSuffixes,
} from '#/api/domain';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';

import { dt } from './parts/shared';

import './parts/domain.css';

/**
 * 域名转入：把在别的注册商的域名转到这里。一次贴一批「域名 + 转移码」，
 * 加进购物车后和别的东西一起结算；持有人在结算时选。转入价含续费 1 年。
 *
 * 这一页只做能在本地看出来的检查（格式、有没有转移码、后缀支不支持转入）；
 * 域名是不是已在平台上、转移码对不对，要等加车和注册商处理时才知道。
 *
 * 页签缓存（console/tab-cache.ts）开着：这页不看地址，贴了一半的清单切走再回来还在；
 * 加进购物车以后把清单清掉，免得缓存着的这一页下次打开还摆着已经提交过的域名和转移码。
 */
const router = useRouter();
const MAX = 50;

const avail = ref<DomainAvailability | null>(null);
const suffixes = ref<DomainSuffix[]>([]);
const text = ref('');
const busy = ref(false);

const NAME_RE =
  /^(?=.{3,253}$)[\da-z一-龥](?:[\da-z一-龥-]{0,61}[\da-z一-龥])?(?:\.[\da-z一-龥-]{1,63})+$/;

/** 这个域名属于哪个在售后缀：.com.cn 要先于 .cn 匹配，所以挑最长的 */
function suffixOf(name: string) {
  return suffixes.value
    .filter((s) => name.endsWith(s.suffix))
    .toSorted((a, b) => b.suffix.length - a.suffix.length)[0];
}

interface Row {
  code: string;
  name: string;
  price: string;
  problem: string;
}

/** 一行一个：域名和转移码之间用空格、逗号或制表符隔开 */
const rows = computed<Row[]>(() => {
  const seen = new Set<string>();
  return text.value
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(Boolean)
    .map((line) => {
      const [first = '', ...rest] = line.split(/[\s,，]+/);
      const name = first.toLowerCase().replace(/\.$/, '');
      const code = rest.join('');
      const s = suffixOf(name);
      let problem = '';
      if (!NAME_RE.test(name)) problem = t('域名格式不对');
      else if (seen.has(name)) problem = t('重复了');
      else if (!s) problem = t('这个后缀暂不支持');
      else if (!s.transfer) problem = t('这个后缀不支持转入');
      else if (!code) problem = t('缺少转移码');
      seen.add(name);
      return { code, name, price: s?.prices.transfer ?? '', problem };
    });
});

const good = computed(() => rows.value.filter((r) => !r.problem));
const total = computed(() =>
  good.value.reduce((n, r) => n + (Number(r.price) || 0), 0),
);
const tooMany = computed(() => rows.value.length > MAX);

/** 转移码不整段显示：别人从屏幕上看一眼就能拿走 */
const mask = (code: string) =>
  code.length <= 4 ? '••••' : `${code.slice(0, 2)}••••${code.slice(-2)}`;

async function submit() {
  if (good.value.length === 0 || tooMany.value) return;
  if (good.value.length < rows.value.length) {
    ElMessage.warning(t('还有填得不对的行，改好或删掉后再提交'));
    return;
  }
  busy.value = true;
  try {
    await addTransfersToCart(
      good.value.map((r) => ({ auth_code: r.code, name: r.name })),
    );
    ElMessage.success(t('{n} 个域名已加入购物车', { n: good.value.length }));
    text.value = '';
    router.push('/cart');
  } catch {
    /* 哪一条不合格（已在平台上、缺转移码等）已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

async function load() {
  const [a, list] = await Promise.all([
    getDomainAvailability(),
    listSuffixes().catch(() => [] as DomainSuffix[]),
  ]);
  avail.value = a;
  if (list.length > 0 || suffixes.value.length === 0) suffixes.value = list;
}

// 切回来时悄悄把后缀和价格重取一遍（取不到留着原来的），贴的内容不动
useTabPage(() => {
  load().catch(() => {});
});

onMounted(load);
</script>

<template>
  <div>
    <header class="dm-head">
      <h1>{{ t('域名转入') }}</h1>
      <span v-if="avail?.test_mode" class="dm-test">{{ t('测试环境') }}</span>
      <span class="sc-muted sc-small">
        {{ t('把在别的注册商的域名转到这里管理。转入价含续费 1 年。') }}
      </span>
    </header>

    <div class="dm-page">
      <section
        v-if="avail && !avail.features.transfer"
        class="sc-card pg-empty"
      >
        <img alt="" :src="iconUrl('icons-product-4')" />
        <p>{{ t('现在不支持域名转入') }}</p>
        <p class="sc-small">{{ t('当前的注册商没有提供转入功能。') }}</p>
        <RouterLink class="sc-btn" to="/domain/register">{{
          t('去注册新域名')
        }}</RouterLink>
      </section>

      <div v-else class="dm-two">
        <div>
          <section class="sc-card dm-sec">
            <h2 class="dm-h2">
              {{ t('要转入的域名') }}
              <small>{{ t('一行一个，域名和转移码之间空一格') }}</small>
            </h2>
            <div class="dm-pad">
              <textarea
                v-model="text"
                :aria-label="t('域名和转移码')"
                class="dm-area sc-mono dt-area"
                placeholder="example.com Ab12-xyz&#10;example.net Qw34-abc"
                rows="6"
                spellcheck="false"
              ></textarea>
              <p class="dm-hint" :class="{ 'dt-over': tooMany }">
                {{
                  t(
                    '{n} / {max} 个。转移码在原注册商那边获取，取之前要先解除域名锁定。',
                    { max: MAX, n: rows.length },
                  )
                }}
              </p>
            </div>

            <div v-if="rows.length > 0" class="pg-scroll">
              <table class="sc-table sc-cards">
                <thead>
                  <tr>
                    <th>{{ dt('域名') }}</th>
                    <th>{{ t('转移码') }}</th>
                    <th class="is-right">{{ t('转入价') }}</th>
                    <th>{{ t('检查') }}</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="(r, i) in rows" :key="i">
                    <td class="c-main">
                      <b class="dm-name">{{ r.name }}</b>
                    </td>
                    <td class="sc-mono" :data-label="t('转移码')">
                      <span>{{ r.code ? mask(r.code) : '—' }}</span>
                    </td>
                    <td class="is-right" :data-label="t('转入价')">
                      <span v-if="r.price">¥{{ money(r.price) }}</span>
                      <span v-else class="sc-muted">—</span>
                    </td>
                    <td class="c-state">
                      <span v-if="r.problem" class="dm-badge dm-badge--warn">
                        {{ r.problem }}
                      </span>
                      <span v-else class="dm-badge dm-badge--ok">{{
                        t('可以提交')
                      }}</span>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>

          <section class="sc-card">
            <h2 class="dm-h2">{{ t('转入流程') }}</h2>
            <div class="dt-steps">
              <div>
                <img alt="" :src="iconUrl('icons-product-6')" />
                <b>{{ t('在原注册商解锁') }}</b>
                <small>{{ t('关掉域名锁定，获取转移码') }}</small>
              </div>
              <div>
                <img alt="" :src="iconUrl('icons-promo-3')" />
                <b>{{ t('在这里提交并付款') }}</b>
                <small>{{ t('结算时选持有人模板') }}</small>
              </div>
              <div>
                <img alt="" :src="iconUrl('icons-promo-6')" />
                <b>{{ t('等注册局处理') }}</b>
                <small>{{ t('通常要几天，进度在操作记录里') }}</small>
              </div>
              <div>
                <img alt="" :src="iconUrl('icons-feature-1')" />
                <b>{{ t('转入完成') }}</b>
                <small>{{ t('域名出现在列表里；没成功会退款') }}</small>
              </div>
            </div>
          </section>
        </div>

        <aside class="sc-card dm-side">
          <h2 class="dm-h2">
            {{ t('转入清单') }}
            <small>{{ t('{n} 个可以提交', { n: good.length }) }}</small>
          </h2>
          <div class="dm-pad">
            <div class="dm-kv">
              <span>{{ t('可以提交') }}</span>
              <span>{{ t('{n} 个', { n: good.length }) }}</span>
            </div>
            <div v-if="rows.length > good.length" class="dm-kv">
              <span>{{ t('要修改') }}</span>
              <span class="dt-over">
                {{ t('{n} 个', { n: rows.length - good.length }) }}
              </span>
            </div>
            <div class="dm-kv">
              <span>{{ t('转入合计') }}</span>
              <b class="dm-money dt-total">¥{{ money(total) }}</b>
            </div>
            <button
              class="sc-btn sc-btn--pri dm-lg dt-go"
              :disabled="busy || good.length === 0 || tooMany"
              type="button"
              @click="submit"
            >
              {{ t('加入购物车') }}
            </button>
            <p class="dm-hint">
              {{
                t(
                  '有一条不合格整批都不会加进去，提示里会说是哪一条。持有人在结算时选。',
                )
              }}
            </p>
          </div>
        </aside>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dt-area {
  min-height: 132px;
}

.dt-over {
  color: var(--sc-err);
}

.dt-total {
  font-size: 20px;
}

.dt-go {
  display: flex;
  width: 100%;
  margin-top: 12px;
}

.dt-steps {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  padding: 16px 24px 20px;
}

.dt-steps div {
  display: flex;
  flex-direction: column;
  gap: 2px;
  font-size: 13px;
}

.dt-steps img {
  width: 40px;
  height: 40px;
  margin-bottom: 4px;
  object-fit: contain;
}

.dt-steps b {
  font-weight: 600;
}

.dt-steps small {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

@media (width <= 980px) {
  .dt-steps {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
