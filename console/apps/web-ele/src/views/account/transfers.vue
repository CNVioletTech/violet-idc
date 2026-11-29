<script lang="ts" setup>
import type { Transfer, TransferReason } from '#/api/transfer';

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
  renewalText,
  TRANSFER_STATUS,
} from '#/api/transfer';
import { iconUrl, instancePath, loadLines } from '#/console/lines';
import { featureOn } from '#/console/site';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 实例过户：别人转给我的（等我接受），和我转给别人的。
 * 接受之前把续费价和到期时间摆出来：接过来之后续费是我出钱。
 * 发起过户在实例列表和实例详情的「过户」里。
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
  TABS.some((t) => t.key === route.query.tab)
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

function pick(t: Tab) {
  tab.value = t;
  if (route.query.tab !== t) router.replace({ query: { tab: t } });
  if (loaded.has(t)) return;
  loaded.add(t);
  ({ incoming: pending, outgoing, received })[t].load();
}

function reloadAll() {
  for (const t of loaded) ({ incoming: pending, outgoing, received })[t].load();
}

watch(outStatus, () => outgoing.reset());
// 已经在这一页时从别处点进 ?tab=（页面按路径做 key，不会重新挂载）
watch(
  () => route.query.tab,
  (v) => {
    if (TABS.some((t) => t.key === v) && v !== tab.value) pick(v as Tab);
  },
);

/* ---------- 时间 ---------- */
/** 离截止还有多久：「还剩 2 天 3 小时」；过了就是空串 */
function leftText(deadline: string) {
  const ms = new Date(deadline).getTime() - Date.now();
  if (Number.isNaN(ms) || ms <= 0) return '';
  const hours = Math.floor(ms / 3_600_000);
  if (hours >= 24)
    return `还剩 ${Math.floor(hours / 24)} 天 ${hours % 24} 小时`;
  if (hours >= 1) return `还剩 ${hours} 小时`;
  return `还剩 ${Math.max(1, Math.floor(ms / 60_000))} 分钟`;
}

const instName = (t: Transfer) =>
  t.instance?.name || t.instance?.instance_no || `#${t.instance?.id}`;

/** 结束了的过户，补一句怎么结束的 */
function closedNote(t: Transfer) {
  if (t.status === 'admin_cancelled') {
    return t.handle_note === 'instance_owner_changed'
      ? '实例已不在发起方名下'
      : t.handle_note || '';
  }
  return '';
}

/* ---------- 接受 / 拒绝 / 撤回 ---------- */
const acting = ref(0);
const confirming = ref<null | Transfer>(null);
const confirmOpen = ref(false);
const blocked = ref<TransferReason[]>([]);
const blockedOpen = ref(false);

function askAccept(t: Transfer) {
  confirming.value = t;
  confirmOpen.value = true;
}

async function accept() {
  const t = confirming.value;
  if (!t || acting.value) return;
  acting.value = t.id;
  try {
    await acceptTransfer(t.id);
    confirmOpen.value = false;
    ElMessage.success(`「${instName(t)}」已经转到你的名下`);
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
      ElMessage.error((error as Error)?.message || '过户失败，请稍后再试');
    }
    reloadAll();
  } finally {
    acting.value = 0;
  }
}

async function reject(t: Transfer) {
  try {
    await ElMessageBox.confirm(
      `拒绝后这次过户就结束了，「${instName(t)}」仍归对方。对方想转给你要重新发起。`,
      '拒绝过户',
      { cancelButtonText: '取消', confirmButtonText: '拒绝', type: 'warning' },
    );
  } catch {
    return;
  }
  acting.value = t.id;
  try {
    await rejectTransfer(t.id);
    ElMessage.success('已拒绝');
    reloadAll();
  } catch {
    reloadAll();
  } finally {
    acting.value = 0;
  }
}

async function cancel(t: Transfer) {
  try {
    await ElMessageBox.confirm(
      `撤回后「${instName(t)}」仍归你，对方不能再接受。`,
      '撤回过户',
      { cancelButtonText: '取消', confirmButtonText: '撤回', type: 'warning' },
    );
  } catch {
    return;
  }
  acting.value = t.id;
  try {
    await cancelTransfer(t.id);
    ElMessage.success('已撤回');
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
      <h1>实例过户</h1>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="reloadAll">刷新</button>
    </header>

    <section class="sc-card tr-how">
      <img alt="" :src="iconUrl('icons-feature-2')" />
      <ol>
        <li>
          <b>发起</b>
          <span class="sc-muted sc-small">
            在实例列表或实例详情点「过户」，填对方的账号、手机或邮箱。
          </span>
        </li>
        <li>
          <b>对方确认</b>
          <span class="sc-muted sc-small">
            对方看过续费价和到期时间后接受。72
            小时内没处理自动失效，之前可以撤回。
          </span>
        </li>
        <li>
          <b>生效</b>
          <span class="sc-muted sc-small">
            实例连同附加 IP、自动续费设置转到对方名下，之后的续费由对方承担。
          </span>
        </li>
      </ol>
    </section>

    <p v-if="off" class="tr-off">
      过户功能现在关着，不能发起和接受；已有的记录仍然可以查看。
    </p>

    <section class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          v-for="t in TABS"
          :key="t.key"
          :aria-selected="tab === t.key"
          :class="{ on: tab === t.key }"
          role="tab"
          type="button"
          @click="pick(t.key)"
        >
          {{ t.text
          }}<b v-if="t.key === 'incoming' && pending.total.value > 0">{{
            pending.total.value
          }}</b>
        </button>
      </div>

      <!-- 待我接受：一张一张摆开，续费价和到期时间放在最显眼的地方 -->
      <div v-show="tab === 'incoming'" v-loading="pending.loading.value">
        <ul v-if="pending.rows.value.length > 0" class="tr-cards">
          <li v-for="t in pending.rows.value" :key="t.id">
            <div class="tr-card-main">
              <img alt="" :src="iconUrl('icons-product-1')" />
              <div>
                <b>{{ instName(t) }}</b>
                <div class="sc-muted sc-small">
                  {{ t.instance.product_name }}
                  <span class="sc-mono">{{ t.instance.instance_no }}</span>
                </div>
                <div class="tr-from">
                  {{ t.from_name || '对方' }} 转给你，{{
                    fmtDate(t.created_at, true)
                  }}
                  发起
                </div>
                <p v-if="t.remark" class="tr-remark">「{{ t.remark }}」</p>
              </div>
            </div>
            <dl class="tr-facts">
              <div>
                <dt>续费价</dt>
                <dd class="tr-price">{{ renewalText(t.instance) || '—' }}</dd>
              </div>
              <div>
                <dt>到期时间</dt>
                <dd>{{ fmtDate(t.instance.expires_at, true) || '长期' }}</dd>
              </div>
              <div>
                <dt>处理期限</dt>
                <dd>
                  {{ fmtDate(t.deadline, true) }}
                  <span
                    v-if="leftText(t.deadline)"
                    class="sc-hint sc-hint--soon"
                  >
                    {{ leftText(t.deadline) }}
                  </span>
                </dd>
              </div>
            </dl>
            <div class="tr-card-acts">
              <button
                class="sc-btn sc-btn--pri"
                :disabled="!t.actions?.accept || acting === t.id"
                type="button"
                @click="askAccept(t)"
              >
                接受
              </button>
              <button
                class="sc-btn"
                :disabled="!t.actions?.reject || acting === t.id"
                type="button"
                @click="reject(t)"
              >
                拒绝
              </button>
              <span
                v-if="!t.actions?.accept"
                class="sc-muted sc-small tr-noperm"
              >
                只有主账号和管理员子账号可以处理
              </span>
            </div>
          </li>
        </ul>
        <div v-else-if="!pending.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-feature-2')" alt="" />
          <p>没有等你接受的过户</p>
          <p class="sc-small">
            别人把实例转给你时会出现在这里，同时会发站内信和邮件通知你。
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
              {{ f.text }}
            </button>
          </div>
        </div>
        <div v-if="outgoing.rows.value.length > 0" class="pg-scroll">
          <table class="sc-table" style="min-width: 860px">
            <thead>
              <tr>
                <th>实例</th>
                <th>转给</th>
                <th>状态</th>
                <th>发起时间</th>
                <th>处理期限 / 处理时间</th>
                <th class="is-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="t in outgoing.rows.value" :key="t.id">
                <td>
                  <RouterLink
                    v-if="t.status === 'pending'"
                    class="tr-name"
                    :to="instancePath(t.instance.id, t.instance.product_line)"
                  >
                    {{ instName(t) }}
                  </RouterLink>
                  <b v-else class="tr-name">{{ instName(t) }}</b>
                  <div class="sc-mono sc-muted sc-small">
                    {{ t.transfer_no }}
                  </div>
                </td>
                <td>
                  {{ t.target_hint }}
                  <div v-if="t.remark" class="sc-muted sc-small tr-clip">
                    {{ t.remark }}
                  </div>
                </td>
                <td>
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${TRANSFER_STATUS[t.status]?.kind ?? 'plain'}`"
                  >
                    {{
                      t.status === 'pending'
                        ? '待对方接受'
                        : (TRANSFER_STATUS[t.status]?.text ?? t.status)
                    }}
                  </span>
                  <div v-if="closedNote(t)" class="sc-muted sc-small">
                    {{ closedNote(t) }}
                  </div>
                  <div
                    v-if="t.voided_invoice_ids?.length"
                    class="sc-muted sc-small"
                  >
                    作废了 {{ t.voided_invoice_ids.length }} 张待支付账单
                  </div>
                </td>
                <td>{{ fmtDate(t.created_at, true) }}</td>
                <td>
                  <template v-if="t.status === 'pending'">
                    {{ fmtDate(t.deadline, true) }}
                    <div class="sc-muted sc-small">
                      {{ leftText(t.deadline) || '已到期限' }}
                    </div>
                  </template>
                  <template v-else>
                    {{ fmtDate(t.handled_at, true) }}
                  </template>
                </td>
                <td>
                  <div class="pg-acts">
                    <button
                      v-if="t.status === 'pending'"
                      class="sc-link"
                      :disabled="!t.actions?.cancel || acting === t.id"
                      type="button"
                      @click="cancel(t)"
                    >
                      撤回
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!outgoing.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-feature-2')" alt="" />
          <p>{{ outStatus ? '这个状态下没有记录' : '还没有发起过过户' }}</p>
          <p v-if="!outStatus" class="sc-small">
            要把一台实例转给别的账号，到实例列表或实例详情点「过户」。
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
          <table class="sc-table" style="min-width: 820px">
            <thead>
              <tr>
                <th>实例</th>
                <th>来自</th>
                <th>状态</th>
                <th>续费价</th>
                <th>发起时间</th>
                <th>处理时间</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="t in received.rows.value" :key="t.id">
                <td>
                  <RouterLink
                    v-if="t.status === 'accepted' && t.instance.live"
                    class="tr-name"
                    :to="instancePath(t.instance.id, t.instance.product_line)"
                  >
                    {{ instName(t) }}
                  </RouterLink>
                  <b v-else class="tr-name">{{ instName(t) }}</b>
                  <div class="sc-mono sc-muted sc-small">
                    {{ t.transfer_no }}
                  </div>
                </td>
                <td>{{ t.from_name }}</td>
                <td>
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${TRANSFER_STATUS[t.status]?.kind ?? 'plain'}`"
                  >
                    {{ TRANSFER_STATUS[t.status]?.text ?? t.status }}
                  </span>
                  <div v-if="closedNote(t)" class="sc-muted sc-small">
                    {{ closedNote(t) }}
                  </div>
                </td>
                <td>{{ renewalText(t.instance) }}</td>
                <td>{{ fmtDate(t.created_at, true) }}</td>
                <td>{{ fmtDate(t.handled_at, true) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!received.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-feature-2')" alt="" />
          <p>还没有转给你的过户</p>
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
      title="接受过户"
      width="480px"
    >
      <div v-if="confirming" class="tr-confirm">
        <p>
          接受后「<b>{{ instName(confirming) }}</b
          >」立即转到你的名下，不能退回给对方。
        </p>
        <dl>
          <dt>续费价</dt>
          <dd class="tr-price">
            {{ renewalText(confirming.instance) || '—' }}
          </dd>
          <dt>到期时间</dt>
          <dd>{{ fmtDate(confirming.instance.expires_at, true) || '长期' }}</dd>
          <dt>自动续费</dt>
          <dd>
            {{
              confirming.instance.auto_renew
                ? '已开启，到期前会从你的余额扣款'
                : '未开启'
            }}
          </dd>
        </dl>
        <p class="sc-muted sc-small">之后的续费按上面的价格从你的账户支付。</p>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="confirmOpen = false">
            再想想
          </button>
          <button
            class="sc-btn sc-btn--pri"
            :disabled="acting !== 0"
            type="button"
            @click="accept"
          >
            接受过户
          </button>
        </div>
      </div>
    </ElDialog>

    <!-- 接受时后端重新检查没通过 -->
    <ElDialog
      v-model="blockedOpen"
      append-to-body
      title="现在还不能接受"
      width="480px"
    >
      <div class="tr-blocked">
        <ul>
          <li v-for="(r, i) in blocked" :key="i">{{ r.message }}</li>
        </ul>
        <p class="sc-muted sc-small">
          这次过户还在，等上面的问题处理好之后可以再点接受。
        </p>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="blockedOpen = false">
            知道了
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
  padding: 14px 20px;
  margin-bottom: 12px;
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

.tr-off {
  padding: 8px 12px;
  margin-bottom: 12px;
  font-size: 13px;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 8px;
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
  background: #d9534f;
  border-radius: 9px;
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
  padding: 14px 16px;
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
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
  font-size: 15px;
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
  padding: 10px 14px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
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
  color: #b4540a;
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
  padding: 12px;
}

.tr-bar .fm-seg button {
  min-width: 0;
  padding: 3px 12px;
  font-size: 13px;
}

.tr-name {
  font-weight: 600;
  color: hsl(var(--foreground));
}

a.tr-name:hover {
  color: hsl(var(--primary));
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
  padding: 12px 14px;
  margin-bottom: 10px;
  background: hsl(var(--muted) / 45%);
  border-radius: 8px;
}

.tr-confirm dt {
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.tr-confirm dd {
  font-weight: 600;
}

.tr-blocked ul {
  padding: 10px 14px 10px 30px;
  margin-bottom: 10px;
  line-height: 1.8;
  color: #b4540a;
  list-style: disc;
  background: #fdf1e3;
  border-radius: 8px;
}

@media (width <= 1100px) {
  .tr-cards li {
    grid-template-columns: minmax(0, 1fr);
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

  .tr-how ol,
  .tr-facts {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
