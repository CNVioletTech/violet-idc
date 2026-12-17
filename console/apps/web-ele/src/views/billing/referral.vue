<script lang="ts" setup>
import type { Commission, ReferralSummary } from '#/api/partner';

import { computed, onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  COMMISSION_STATUS,
  getBaseCurrencySymbol,
  getReferralSummary,
  listCommissions,
} from '#/api/partner';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

import Pager from './parts/pager.vue';
import { usePaged } from './parts/use-paged';

/**
 * 推广返佣：我的推广码和推广链接、四个数字（邀请人数、累计 / 待结算 / 已结算佣金）、佣金明细。
 * 2026-12 从借用的旧后台页（adm/views/market/referral）重写成用户端写法，功能一比一。
 */
const my = ref<ReferralSummary>({
  code: '',
  enabled: true,
  invited_count: 0,
  pending_amount: '0.00',
  settled_amount: '0.00',
  total_amount: '0.00',
});

/** 金额前面的符号跟着站点本位币走（旧页也是这样），取到之前先按「¥」 */
const symbol = ref('¥');
getBaseCurrencySymbol().then((s) => {
  symbol.value = s;
});

/** 好友从这个链接注册就绑定到我名下 */
const link = computed(() =>
  my.value.code
    ? `${location.origin}${import.meta.env.BASE_URL}login?ref=${my.value.code}`
    : '',
);

const { limit, load, loading, page, refresh, rows, total } =
  usePaged<Commission>((p, l) => listCommissions(p, l));

async function loadSummary() {
  try {
    my.value = await getReferralSummary();
  } catch {
    /* 取不到就留着原来的（失败原因由请求层提示） */
  }
}

// 页签缓存：切回来时悄悄把数字和当前这一页明细重取一遍，页码不动
useTabPage(() => {
  loadSummary();
  refresh();
});

function copyLink() {
  if (!link.value) return;
  navigator.clipboard
    ?.writeText(link.value)
    .then(() => ElMessage.success(t('链接已复制')))
    .catch(() => ElMessage.warning(t('复制失败，请手动选择复制')));
}

const percent = (rate: string) => `${(Number(rate) * 100).toFixed(0)}%`;

onMounted(() => {
  loadSummary();
  load();
});
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('推广返佣') }}</h1>
    </header>

    <!-- 推广返佣关着：菜单里本来就没有这一页（console/lines.ts 挂着 referral 开关），
         从书签、旧链接进来的说一句没开放，不给推广码和链接；以前记过的佣金照样列在下面 -->
    <section v-if="!my.enabled" class="sc-card rf-top">
      <p class="rf-off">{{ t('本站暂未开放推广返佣') }}</p>
    </section>

    <section v-else class="sc-card rf-top">
      <div class="rf-mine">
        <div class="rf-code">
          <div class="rf-label">{{ t('专属推广码') }}</div>
          <b>{{ my.code || '-' }}</b>
        </div>
        <div class="rf-link">
          <label class="rf-label" for="rf-link">{{
            t('推广链接（好友注册即绑定，其消费你得佣金）')
          }}</label>
          <div class="rf-linkbox">
            <input
              id="rf-link"
              class="fm-input sc-mono"
              readonly
              :value="link"
              @focus="($event.target as HTMLInputElement).select()"
            />
            <button
              class="sc-btn"
              :disabled="!link"
              type="button"
              @click="copyLink"
            >
              {{ t('复制') }}
            </button>
          </div>
        </div>
      </div>

      <div class="rf-stats">
        <div class="rf-stat">
          <img :src="iconUrl('icons-feature-6')" alt="" />
          <div>
            <div class="rf-label">{{ t('邀请人数') }}</div>
            <div class="rf-num">{{ my.invited_count }}</div>
            <div class="rf-sub">{{ t('通过我的链接注册') }}</div>
          </div>
        </div>
        <div class="rf-stat">
          <img :src="iconUrl('icons-promo-3')" alt="" />
          <div>
            <div class="rf-label">{{ t('累计佣金') }}</div>
            <div class="rf-num">{{ symbol }}{{ money(my.total_amount) }}</div>
            <div class="rf-sub">{{ t('待结算 + 已结算') }}</div>
          </div>
        </div>
        <div class="rf-stat">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <div>
            <div class="rf-label">{{ t('待结算') }}</div>
            <div class="rf-num" :class="{ hot: Number(my.pending_amount) > 0 }">
              {{ symbol }}{{ money(my.pending_amount) }}
            </div>
            <div class="rf-sub">{{ t('订单确认后自动结算') }}</div>
          </div>
        </div>
        <div class="rf-stat">
          <img :src="iconUrl('icons-promo-1')" alt="" />
          <div>
            <div class="rf-label">{{ t('已结算') }}</div>
            <div class="rf-num">{{ symbol }}{{ money(my.settled_amount) }}</div>
            <div class="rf-sub">{{ t('已转入账户余额') }}</div>
          </div>
        </div>
      </div>
    </section>

    <section v-loading="loading" class="sc-card pg-card">
      <h2 class="rf-h">{{ t('佣金明细') }}</h2>
      <div v-if="rows.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 920px">
          <thead>
            <tr>
              <th>{{ t('佣金单号') }}</th>
              <th>{{ t('来源客户') }}</th>
              <th class="is-right">{{ t('订单金额') }}</th>
              <th class="is-right">{{ t('比例') }}</th>
              <th class="is-right">{{ t('佣金') }}</th>
              <th>{{ t('状态') }}</th>
              <th>{{ t('结算时间') }}</th>
              <th>{{ t('产生时间') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="c in rows" :key="c.id">
              <td class="sc-mono c-main">{{ c.commission_no }}</td>
              <td :data-label="t('来源客户')">
                <span>{{ c.referee_tenant || '-' }}</span>
              </td>
              <td class="is-right" :data-label="t('订单金额')">
                <span>{{ symbol }}{{ money(c.order_amount) }}</span>
              </td>
              <td class="is-right" :data-label="t('比例')">
                <span>{{ percent(c.rate) }}</span>
              </td>
              <td class="is-right pg-money" :data-label="t('佣金')">
                <span>{{ symbol }}{{ money(c.amount) }}</span>
              </td>
              <td class="c-state">
                <span
                  class="sc-hint"
                  :class="`sc-hint--${COMMISSION_STATUS[c.status]?.kind ?? 'plain'}`"
                >
                  {{ t(COMMISSION_STATUS[c.status]?.text ?? '未知') }}
                </span>
              </td>
              <td :data-label="t('结算时间')">
                <span>{{ fmtDate(c.settled_at, true) || '-' }}</span>
              </td>
              <td :data-label="t('产生时间')">
                <span>{{ fmtDate(c.created_at, true) || '-' }}</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else-if="!loading" class="pg-empty">
        <img :src="iconUrl('icons-promo-3')" alt="" />
        <p>{{ t('还没有佣金') }}</p>
        <p class="sc-small">
          {{ t('把上面的推广链接发给好友，好友注册并消费后，佣金记在这里。') }}
        </p>
      </div>
      <Pager v-model:page="page" :limit="limit" :total="total" />
    </section>
  </div>
</template>

<style scoped>
.pg {
  font-variant-numeric: tabular-nums;
}

.rf-top {
  padding: 24px;
  margin-bottom: 16px;
}

.rf-mine {
  display: flex;
  flex-wrap: wrap;
  gap: 16px 32px;
  align-items: flex-end;
  padding-bottom: 20px;
  border-bottom: 1px solid var(--sc-split);
}

.rf-off {
  margin: 0;
  color: hsl(var(--muted-foreground));
}

.rf-label {
  display: block;
  margin-bottom: 4px;
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.rf-code b {
  font-size: 24px;
  font-weight: 600;
  line-height: 32px;
  color: hsl(var(--primary));
  letter-spacing: 2px;
}

/* 窄屏时换行而不是把输入框压扁 */
.rf-link {
  flex: 1 1 320px;
  min-width: 0;
}

.rf-linkbox {
  display: flex;
  gap: 8px;
}

.rf-linkbox input {
  flex: 1;
  min-width: 0;
}

/* 四个数字：坐在白卡片上，自己不带底色，竖线隔开 */
.rf-stats {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  padding-top: 20px;
}

.rf-stat {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 4px 20px;
  border-left: 1px solid var(--sc-split);
}

.rf-stat:first-child {
  padding-left: 0;
  border-left: 0;
}

.rf-stat img {
  flex: none;
  width: 52px;
  height: 52px;
  padding: 8px;
  object-fit: contain;
  border-radius: var(--sc-radius);
}

.rf-stat:nth-child(1) img {
  background: #e6f4ff;
}

.rf-stat:nth-child(2) img {
  background: #f6ffed;
}

.rf-stat:nth-child(3) img {
  background: #fff7e6;
}

.rf-stat:nth-child(4) img {
  background: #f6ffed;
}

.rf-stat > div {
  min-width: 0;
}

.rf-stat .rf-label {
  margin-bottom: 0;
}

.rf-num {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
}

.rf-num.hot {
  color: var(--sc-warn);
}

.rf-sub {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.rf-h {
  padding: 16px 24px;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

@media (width <= 1100px) {
  .rf-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 20px 0;
  }

  .rf-stat:nth-child(3) {
    padding-left: 0;
    border-left: 0;
  }
}

@media (width <= 640px) {
  .rf-top {
    padding: 16px;
  }

  .rf-stat {
    gap: 10px;
    padding: 0 0 0 12px;
  }

  .rf-stat img {
    width: 40px;
    height: 40px;
    padding: 6px;
  }

  .rf-num {
    font-size: 20px;
  }

  .rf-h {
    padding: 12px 16px;
  }
}
</style>
