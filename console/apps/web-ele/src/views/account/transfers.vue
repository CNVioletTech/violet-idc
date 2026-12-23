<script lang="ts" setup>
import type {
  Transfer,
  TransferInstance,
  TransferReason,
} from '#/api/transfer';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  acceptTransfer,
  cancelTransfer,
  listIncomingTransfers,
  listOutgoingTransfers,
  reasonsOf,
  rejectTransfer,
  TRANSFER_STATUS,
} from '#/api/transfer';
import { t } from '#/console/i18n';
import { iconUrl, instancePath, loadLines } from '#/console/lines';
import { featureOn } from '#/console/site';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 实例过户：别人转给我的（等我接受），和我转给别人的。
 * 接受之前把续费价和到期时间摆出来：接过来之后续费是我出钱。
 * 发起过户在实例列表和实例详情的「过户」里。
 *
 * 下面的常量表（TABS、OUT_FILTERS、RENEW_TEXT）和 api/transfer.ts 的 TRANSFER_STATUS 留着中文原文，
 * 显示的地方再包一层 t()。
 */
type Tab = 'incoming' | 'outgoing' | 'received';

const route = useRoute();
const router = useRouter();
const TABS: Array<{ key: Tab; text: string }> = [
  { key: 'incoming', text: '待我接受' },
  { key: 'outgoing', text: '我发起的' },
  { key: 'received', text: '转入记录' },
];
const tab = ref<Tab>(
  TABS.some((x) => x.key === route.query.tab)
    ? (route.query.tab as Tab)
    : 'incoming',
);

/** 「我发起的」可以再按状态筛 */
const outStatus = ref('');
const OUT_FILTERS = [
  { key: '', text: '全部' },
  { key: 'pending', text: '待对方接受' },
  { key: 'accepted', text: '已过户' },
  { key: 'rejected', text: '被拒绝' },
  { key: 'cancelled', text: '已撤回' },
  { key: 'expired', text: '超时失效' },
];

const pending = usePaged<Transfer>(
  (p, l) => listIncomingTransfers(p, l, 'pending'),
  10,
);
const outgoing = usePaged<Transfer>((p, l) =>
  listOutgoingTransfers(p, l, outStatus.value || undefined),
);
const received = usePaged<Transfer>((p, l) => listIncomingTransfers(p, l));
const loaded = new Set<Tab>();

/**
 * 页签缓存（console/tab-cache.ts）：这一页被缓存着、客户在看别的页签时，地址是别人的，
 * 不能跟着别人地址里的 ?tab= 换页签，也不能往别人的地址上写 ?tab=。
 * 切回来时把看过的几个页签悄悄重取一遍（不转圈，页签、筛选、页码不动）。
 */
const { isMine } = useTabPage(() => {
  for (const x of loaded)
    ({ incoming: pending, outgoing, received })[x].refresh();
});

function pick(x: Tab) {
  tab.value = x;
  if (isMine() && route.query.tab !== x) router.replace({ query: { tab: x } });
  if (loaded.has(x)) return;
  loaded.add(x);
  ({ incoming: pending, outgoing, received })[x].load();
}

function reloadAll() {
  for (const x of loaded) ({ incoming: pending, outgoing, received })[x].load();
}

watch(outStatus, () => outgoing.reset());
// 已经在这一页时从别处点进 ?tab=（页面按路径做 key，不会重新挂载）
watch(
  () => route.query.tab,
  (v) => {
    if (!isMine()) return;
    if (TABS.some((x) => x.key === v) && v !== tab.value) pick(v as Tab);
  },
);

/* ---------- 时间 ---------- */
/** 离截止还有多久：「还剩 2 天 3 小时」；过了就是空串 */
function leftText(deadline: string) {
  const ms = new Date(deadline).getTime() - Date.now();
  if (Number.isNaN(ms) || ms <= 0) return '';
  const hours = Math.floor(ms / 3_600_000);
  if (hours >= 24)
    return t('还剩 {d} 天 {h} 小时', {
      d: Math.floor(hours / 24),
      h: hours % 24,
    });
  if (hours >= 1) return t('还剩 {h} 小时', { h: hours });
  return t('还剩 {m} 分钟', { m: Math.max(1, Math.floor(ms / 60_000)) });
}

/**
 * 续费价：「59.90 元/月」。不认识的周期只显示金额。
 * api/transfer.ts 的 renewalText 是拼出来的中文，英文语序不一样，这里按周期各写一整句。
 */
const RENEW_TEXT: Record<string, string> = {
  annually: '{price} 元/年',
  biennially: '{price} 元/2 年',
  daily: '{price} 元/天',
  hourly: '{price} 元/小时',
  monthly: '{price} 元/月',
  quarterly: '{price} 元/季',
  semi_annually: '{price} 元/半年',
  triennially: '{price} 元/3 年',
};
function renewalText(
  i?: Pick<TransferInstance, 'billing_cycle' | 'renewal_price'>,
) {
  if (!i?.renewal_price) return '';
  return t(RENEW_TEXT[i.billing_cycle] ?? '{price} 元', {
    price: i.renewal_price,
  });
}

const instName = (x: Transfer) =>
  x.instance?.name || x.instance?.instance_no || `#${x.instance?.id}`;

/** 结束了的过户，补一句怎么结束的 */
function closedNote(x: Transfer) {
  if (x.status === 'admin_cancelled') {
    return x.handle_note === 'instance_owner_changed'
      ? t('实例已不在发起方名下')
      : x.handle_note || '';
  }
  return '';
}

/* ---------- 接受 / 拒绝 / 撤回 ---------- */
const acting = ref(0);
const confirming = ref<null | Transfer>(null);
const confirmOpen = ref(false);
const blocked = ref<TransferReason[]>([]);
const blockedOpen = ref(false);

function askAccept(x: Transfer) {
  confirming.value = x;
  confirmOpen.value = true;
}

async function accept() {
  const x = confirming.value;
  if (!x || acting.value) return;
  acting.value = x.id;
  try {
    await acceptTransfer(x.id);
    confirmOpen.value = false;
    ElMessage.success(t('「{name}」已经转到你的名下', { name: instName(x) }));
    // 多了一台实例，产品线的数量跟着变
    loadLines(true);
    reloadAll();
  } catch (error) {
    confirmOpen.value = false;
    const list = reasonsOf(error);
    if (list.length > 0) {
      blocked.value = list;
      blockedOpen.value = true;
    } else {
      ElMessage.error((error as Error)?.message || t('过户失败，请稍后再试'));
    }
    reloadAll();
  } finally {
    acting.value = 0;
  }
}

async function reject(x: Transfer) {
  try {
    await ElMessageBox.confirm(
      t(
        '拒绝后这次过户就结束了，「{name}」仍归对方。对方想转给你要重新发起。',
        { name: instName(x) },
      ),
      t('拒绝过户'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('拒绝'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  acting.value = x.id;
  try {
    await rejectTransfer(x.id);
    ElMessage.success(t('已拒绝'));
    reloadAll();
  } catch {
    reloadAll();
  } finally {
    acting.value = 0;
  }
}

async function cancel(x: Transfer) {
  try {
    await ElMessageBox.confirm(
      t('撤回后「{name}」仍归你，对方不能再接受。', { name: instName(x) }),
      t('撤回过户'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('撤回'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  acting.value = x.id;
  try {
    await cancelTransfer(x.id);
    ElMessage.success(t('已撤回'));
    reloadAll();
  } catch {
    reloadAll();
  } finally {
    acting.value = 0;
  }
}

const off = computed(() => !featureOn('instance_transfer'));

onMounted(() => {
  pick(tab.value);
  // 页签上的「待我接受」数量：不管先看哪一页都要取
  if (!loaded.has('incoming')) {
    loaded.add('incoming');
    pending.load();
  }
});
</script>

<template>
  <div class="pg tr">
    <header class="pg-head">
      <h1>{{ t('实例过户') }}</h1>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="reloadAll">
        {{ t('刷新') }}
      </button>
    </header>

    <section class="sc-card tr-how">
      <img alt="" :src="iconUrl('icons-feature-2')" />
      <ol>
        <li>
          <b>{{ t('发起') }}</b>
          <span class="sc-muted sc-small">
            {{
              t('在实例列表或实例详情点「过户」，填对方的账号、手机或邮箱。')
            }}
          </span>
        </li>
        <li>
          <b>{{ t('对方确认') }}</b>
          <span class="sc-muted sc-small">
            {{
              t(
                '对方看过续费价和到期时间后接受。72 小时内没处理自动失效，之前可以撤回。',
              )
            }}
          </span>
        </li>
        <li>
          <b>{{ t('生效') }}</b>
          <span class="sc-muted sc-small">
            {{
              t(
                '实例连同附加 IP、自动续费设置转到对方名下，之后的续费由对方承担。',
              )
            }}
          </span>
        </li>
      </ol>
    </section>

    <p v-if="off" class="sc-alert sc-alert--warn">
      {{ t('过户功能现在关着，不能发起和接受；已有的记录仍然可以查看。') }}
    </p>

    <section class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="x in TABS"
          :key="x.key"
          :aria-selected="tab === x.key"
          :class="{ on: tab === x.key }"
          role="tab"
          type="button"
          @click="pick(x.key)"
        >
          {{ t(x.text)
          }}<b v-if="x.key === 'incoming' && pending.total.value > 0">{{
            pending.total.value
          }}</b>
        </button>
      </div>

      <!-- 待我接受：一张一张摆开，续费价和到期时间放在最显眼的地方 -->
      <div v-show="tab === 'incoming'" v-loading="pending.loading.value">
        <ul v-if="pending.rows.value.length > 0" class="tr-cards">
          <li v-for="x in pending.rows.value" :key="x.id">
            <div class="tr-card-main">
              <img alt="" :src="iconUrl('icons-product-1')" />
              <div>
                <b>{{ instName(x) }}</b>
                <div class="sc-muted sc-small">
                  {{ x.instance.product_name }}
                  <span class="sc-mono">{{ x.instance.instance_no }}</span>
                </div>
                <div class="tr-from">
                  {{
                    t('{from} 转给你，{time} 发起', {
                      from: x.from_name || t('对方'),
                      time: fmtDate(x.created_at, true),
                    })
                  }}
                </div>
                <p v-if="x.remark" class="tr-remark">
                  {{ t('「{text}」', { text: x.remark }) }}
                </p>
              </div>
            </div>
            <dl class="tr-facts">
              <div>
                <dt>{{ t('续费价') }}</dt>
                <dd class="tr-price">{{ renewalText(x.instance) || '—' }}</dd>
              </div>
              <div>
                <dt>{{ t('到期时间') }}</dt>
                <dd>
                  {{ fmtDate(x.instance.expires_at, true) || t('长期') }}
                </dd>
              </div>
              <div>
                <dt>{{ t('处理期限') }}</dt>
                <dd>
                  {{ fmtDate(x.deadline, true) }}
                  <span
                    v-if="leftText(x.deadline)"
                    class="sc-hint sc-hint--soon"
                  >
                    {{ leftText(x.deadline) }}
                  </span>
                </dd>
              </div>
            </dl>
            <div class="tr-card-acts">
              <button
                class="sc-btn sc-btn--pri"
                :disabled="!x.actions?.accept || acting === x.id"
                type="button"
                @click="askAccept(x)"
              >
                {{ t('接受') }}
              </button>
              <button
                class="sc-btn"
                :disabled="!x.actions?.reject || acting === x.id"
                type="button"
                @click="reject(x)"
              >
                {{ t('拒绝') }}
              </button>
              <span
                v-if="!x.actions?.accept"
                class="sc-muted sc-small tr-noperm"
              >
                {{ t('只有主账号和管理员子账号可以处理') }}
              </span>
            </div>
          </li>
        </ul>
        <div v-else-if="!pending.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-feature-2')" alt="" />
          <p>{{ t('没有等你接受的过户') }}</p>
          <p class="sc-small">
            {{
              t('别人把实例转给你时会出现在这里，同时会发站内信和邮件通知你。')
            }}
          </p>
        </div>
        <Pager
          v-model:page="pending.page.value"
          :limit="pending.limit"
          :total="pending.total.value"
        />
      </div>

      <!-- 我发起的 -->
      <div v-show="tab === 'outgoing'" v-loading="outgoing.loading.value">
        <div class="tr-bar">
          <div class="fm-seg">
            <button
              v-for="f in OUT_FILTERS"
              :key="f.key"
              :class="{ on: outStatus === f.key }"
              type="button"
              @click="outStatus = f.key"
            >
              {{ t(f.text) }}
            </button>
          </div>
        </div>
        <div v-if="outgoing.rows.value.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 860px">
            <thead>
              <tr>
                <th>{{ t('实例') }}</th>
                <th>{{ t('转给') }}</th>
                <th>{{ t('状态') }}</th>
                <th>{{ t('发起时间') }}</th>
                <th>{{ t('处理期限 / 处理时间') }}</th>
                <th class="is-right">{{ t('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="x in outgoing.rows.value" :key="x.id">
                <td class="c-main">
                  <RouterLink
                    v-if="x.status === 'pending'"
                    class="tr-name"
                    :to="instancePath(x.instance.id, x.instance.product_line)"
                  >
                    {{ instName(x) }}
                  </RouterLink>
                  <b v-else class="tr-name">{{ instName(x) }}</b>
                  <div class="sc-mono sc-muted sc-small">
                    {{ x.transfer_no }}
                  </div>
                </td>
                <td :data-label="t('转给')">
                  <span>{{ x.target_hint }}</span>
                  <div v-if="x.remark" class="sc-muted sc-small tr-clip">
                    {{ x.remark }}
                  </div>
                </td>
                <td :data-label="t('状态')">
                  <span>
                    <span
                      class="sc-hint"
                      :class="`sc-hint--${TRANSFER_STATUS[x.status]?.kind ?? 'plain'}`"
                    >
                      {{
                        x.status === 'pending'
                          ? t('待对方接受')
                          : t(TRANSFER_STATUS[x.status]?.text ?? x.status)
                      }}
                    </span>
                  </span>
                  <div v-if="closedNote(x)" class="sc-muted sc-small">
                    {{ closedNote(x) }}
                  </div>
                  <div
                    v-if="x.voided_invoice_ids?.length"
                    class="sc-muted sc-small"
                  >
                    {{
                      t('作废了 {n} 张待支付账单', {
                        n: x.voided_invoice_ids.length,
                      })
                    }}
                  </div>
                </td>
                <td :data-label="t('发起时间')">
                  <span>{{ fmtDate(x.created_at, true) }}</span>
                </td>
                <td
                  :data-label="
                    x.status === 'pending' ? t('处理期限') : t('处理时间')
                  "
                >
                  <template v-if="x.status === 'pending'">
                    <span>{{ fmtDate(x.deadline, true) }}</span>
                    <div class="sc-muted sc-small">
                      {{ leftText(x.deadline) || t('已到期限') }}
                    </div>
                  </template>
                  <span v-else>{{ fmtDate(x.handled_at, true) }}</span>
                </td>
                <td class="c-ops">
                  <div v-if="x.status === 'pending'" class="pg-acts">
                    <button
                      class="sc-link"
                      :disabled="!x.actions?.cancel || acting === x.id"
                      type="button"
                      @click="cancel(x)"
                    >
                      {{ t('撤回') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!outgoing.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-feature-2')" alt="" />
          <p>
            {{ outStatus ? t('这个状态下没有记录') : t('还没有发起过过户') }}
          </p>
          <p v-if="!outStatus" class="sc-small">
            {{
              t('要把一台实例转给别的账号，到实例列表或实例详情点「过户」。')
            }}
          </p>
        </div>
        <Pager
          v-model:page="outgoing.page.value"
          :limit="outgoing.limit"
          :total="outgoing.total.value"
        />
      </div>

      <!-- 转入记录：转给我的全部，含已经处理的 -->
      <div v-show="tab === 'received'" v-loading="received.loading.value">
        <div v-if="received.rows.value.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 820px">
            <thead>
              <tr>
                <th>{{ t('实例') }}</th>
                <th>{{ t('来自') }}</th>
                <th>{{ t('状态') }}</th>
                <th>{{ t('续费价') }}</th>
                <th>{{ t('发起时间') }}</th>
                <th>{{ t('处理时间') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="x in received.rows.value" :key="x.id">
                <td class="c-main">
                  <RouterLink
                    v-if="x.status === 'accepted' && x.instance.live"
                    class="tr-name"
                    :to="instancePath(x.instance.id, x.instance.product_line)"
                  >
                    {{ instName(x) }}
                  </RouterLink>
                  <b v-else class="tr-name">{{ instName(x) }}</b>
                  <div class="sc-mono sc-muted sc-small">
                    {{ x.transfer_no }}
                  </div>
                </td>
                <td :data-label="t('来自')">
                  <span>{{ x.from_name }}</span>
                </td>
                <td :data-label="t('状态')">
                  <span>
                    <span
                      class="sc-hint"
                      :class="`sc-hint--${TRANSFER_STATUS[x.status]?.kind ?? 'plain'}`"
                    >
                      {{ t(TRANSFER_STATUS[x.status]?.text ?? x.status) }}
                    </span>
                  </span>
                  <div v-if="closedNote(x)" class="sc-muted sc-small">
                    {{ closedNote(x) }}
                  </div>
                </td>
                <td :data-label="t('续费价')">
                  <span>{{ renewalText(x.instance) }}</span>
                </td>
                <td :data-label="t('发起时间')">
                  <span>{{ fmtDate(x.created_at, true) }}</span>
                </td>
                <td :data-label="t('处理时间')">
                  <span>{{ fmtDate(x.handled_at, true) }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!received.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-feature-2')" alt="" />
          <p>{{ t('还没有转给你的过户') }}</p>
        </div>
        <Pager
          v-model:page="received.page.value"
          :limit="received.limit"
          :total="received.total.value"
        />
      </div>
    </section>

    <!-- 接受前再确认一次：续费价、到期时间 -->
    <ElDialog
      v-model="confirmOpen"
      append-to-body
      :title="t('接受过户')"
      width="480px"
    >
      <div v-if="confirming" class="tr-confirm">
        <p>
          {{
            t('接受后「{name}」立即转到你的名下，不能退回给对方。', {
              name: instName(confirming),
            })
          }}
        </p>
        <dl>
          <dt>{{ t('续费价') }}</dt>
          <dd class="tr-price">
            {{ renewalText(confirming.instance) || '—' }}
          </dd>
          <dt>{{ t('到期时间') }}</dt>
          <dd>
            {{ fmtDate(confirming.instance.expires_at, true) || t('长期') }}
          </dd>
          <dt>{{ t('自动续费') }}</dt>
          <dd>
            {{
              confirming.instance.auto_renew
                ? t('已开启，到期前会从你的余额扣款')
                : t('未开启')
            }}
          </dd>
        </dl>
        <p class="sc-muted sc-small">
          {{ t('之后的续费按上面的价格从你的账户支付。') }}
        </p>
        <p
          v-if="confirming.may_restart"
          class="sc-alert sc-alert--warn tr-restart"
          role="note"
        >
          {{
            t(
              '接受后机器会关机重启一次，内网 IP 可能会变，通常几分钟内完成。确定现在接受吗？',
            )
          }}
        </p>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="confirmOpen = false">
            {{ t('再想想') }}
          </button>
          <button
            class="sc-btn sc-btn--pri"
            :disabled="acting !== 0"
            type="button"
            @click="accept"
          >
            {{ t('接受过户') }}
          </button>
        </div>
      </div>
    </ElDialog>

    <!-- 接受时后端重新检查没通过 -->
    <ElDialog
      v-model="blockedOpen"
      append-to-body
      :title="t('现在还不能接受')"
      width="480px"
    >
      <div class="tr-blocked">
        <ul>
          <li v-for="(r, i) in blocked" :key="i">{{ r.message }}</li>
        </ul>
        <p class="sc-muted sc-small">
          {{ t('这次过户还在，等上面的问题处理好之后可以再点接受。') }}
        </p>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="blockedOpen = false">
            {{ t('知道了') }}
          </button>
        </div>
      </div>
    </ElDialog>
  </div>
</template>

<style scoped>
.tr-how {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 16px 24px;
  margin-bottom: 16px;
}

.tr-how > img {
  flex: none;
  width: 64px;
  height: 64px;
  object-fit: contain;
}

.tr-how ol {
  display: grid;
  flex: 1;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 16px;
  counter-reset: step;
}

.tr-how li {
  position: relative;
  padding-left: 34px;
  counter-increment: step;
}

.tr-how li::before {
  position: absolute;
  top: 1px;
  left: 0;
  width: 24px;
  height: 24px;
  font-size: 12px;
  font-weight: 600;
  line-height: 24px;
  color: hsl(var(--primary));
  text-align: center;
  content: counter(step);
  background: hsl(var(--primary) / 10%);
  border-radius: 50%;
}

.tr-how b {
  display: block;
  font-weight: 600;
}

.pg-tabs button b {
  display: inline-block;
  min-width: 18px;
  height: 18px;
  padding: 0 5px;
  margin-left: 6px;
  font-size: 12px;
  font-weight: 500;
  line-height: 18px;
  color: #fff;
  text-align: center;
  background: #ff4d4f;
  border-radius: 9px;
}

.tr-restart {
  margin-top: 12px;
}

.tr-cards {
  display: flex;
  flex-direction: column;
  gap: 12px;
  padding: 12px;
}

.tr-cards li {
  display: grid;
  grid-template-columns: minmax(0, 1.4fr) minmax(0, 1.6fr) auto;
  gap: 16px;
  align-items: center;
  padding: 16px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.tr-card-main {
  display: flex;
  gap: 12px;
  align-items: flex-start;
  min-width: 0;
}

.tr-card-main img {
  flex: none;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.tr-card-main b {
  font-size: 16px;
  font-weight: 600;
}

.tr-from {
  margin-top: 4px;
  font-size: 13px;
}

.tr-remark {
  margin-top: 4px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  overflow-wrap: anywhere;
}

.tr-facts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  padding: 0 0 0 16px;
  border-left: 1px solid var(--sc-split);
}

.tr-facts dt {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.tr-facts dd {
  font-weight: 600;
}

.tr-facts dd .sc-hint {
  margin-top: 2px;
  font-weight: 400;
}

.tr-price {
  font-size: 16px;
  color: var(--sc-warn);
}

.tr-card-acts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  justify-content: flex-end;
  max-width: 220px;
}

.tr-noperm {
  flex-basis: 100%;
  text-align: right;
}

.tr-bar {
  padding: 12px 16px;
}

.tr-bar .fm-seg button {
  min-width: 0;
  padding: 3px 12px;
  font-size: 13px;
}

.tr-name {
  font-weight: 500;
  color: hsl(var(--foreground));
}

a.tr-name {
  color: hsl(var(--primary));
}

a.tr-name:hover {
  color: hsl(var(--primary) / 80%);
}

.tr-clip {
  max-width: 220px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tr-confirm p {
  margin-bottom: 12px;
}

.tr-confirm b {
  font-weight: 600;
}

.tr-confirm dl {
  display: grid;
  grid-template-columns: 76px minmax(0, 1fr);
  gap: 8px 12px;
  padding: 12px 16px;
  margin-bottom: 10px;
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

html[lang^='en'] .tr-confirm dl {
  grid-template-columns: 96px minmax(0, 1fr);
}

.tr-confirm dt {
  font-size: 14px;
  color: hsl(var(--muted-foreground));
}

.tr-confirm dd {
  font-weight: 600;
}

.tr-blocked ul {
  padding: 10px 14px 10px 30px;
  margin-bottom: 10px;
  line-height: 1.8;
  list-style: disc;
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius);
}

@media (width <= 1100px) {
  .tr-cards li {
    grid-template-columns: minmax(0, 1fr);
  }

  .tr-facts {
    padding: 12px 0 0;
    border-top: 1px solid var(--sc-split);
    border-left: 0;
  }

  .tr-card-acts {
    justify-content: flex-start;
    max-width: none;
  }

  .tr-noperm {
    text-align: left;
  }
}

@media (width <= 700px) {
  .tr-how > img {
    display: none;
  }

  .tr-how {
    padding: 16px;
  }

  .tr-how ol,
  .tr-facts {
    grid-template-columns: minmax(0, 1fr);
  }

  .tr-clip {
    max-width: none;
    white-space: normal;
  }
}
</style>
