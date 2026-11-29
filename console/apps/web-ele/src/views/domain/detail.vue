<script lang="ts" setup>
import type { Contact, Domain, DomainTask } from '#/api/domain';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  changeDomainContact,
  getAuthCode,
  getDomain,
  getRedeemQuote,
  listContacts,
  listDomainTasks,
  redeemDomain,
  setAutoRenew,
  setDomainLock,
} from '#/api/domain';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';

import NsDialog from './parts/ns-dialog.vue';
import RecordsTab from './parts/records-tab.vue';
import RenewDialog from './parts/renew-dialog.vue';
import {
  CONTACT_TYPE,
  contactBlock,
  domainStatus,
  dueHint,
  FAIL_TEXT,
  fmtDay,
  fmtTime,
  manageable,
  TASK_ACTION,
  taskStatus,
} from './parts/shared';

import './parts/domain.css';

/**
 * 域名详情。页签：概要、DNS 服务器、解析记录、续费与赎回、过户、转移码与锁定、操作记录。
 * 注册商不支持的功能对应的页签不出现（看域名自己的 features）：
 * 解析记录看 dns，过户看 change_contact，转移码与锁定看 transfer_out。
 * 改 DNS、过户是异步的：提交后按钮先置灰（busy_actions），结果在操作记录里。
 */
type Tab =
  | 'contact'
  | 'dns'
  | 'out'
  | 'overview'
  | 'records'
  | 'renew'
  | 'tasks';

const route = useRoute();
const router = useRouter();
const id = computed(() => Number(route.params.id));

const loading = ref(true);
const missing = ref(false);
const dom = ref<Domain | null>(null);
const tab = ref<Tab>('overview');

const st = computed(() => domainStatus(dom.value?.status ?? ''));
const hint = computed(() => (dom.value ? dueHint(dom.value) : null));
const usable = computed(() => !!dom.value && manageable(dom.value));
/** 还在注册 / 转入：注册商出结果之前什么都改不了 */
const waiting = computed(
  () => dom.value?.status === 'pending' || dom.value?.status === 'transferring',
);
const busyOn = (action: string) => !!dom.value?.busy_actions?.includes(action);

const TABS = computed(() => {
  const f = dom.value?.features;
  const list: Array<{ key: Tab; text: string }> = [
    { key: 'overview', text: '概要' },
    { key: 'dns', text: 'DNS 服务器' },
  ];
  if (f?.dns) list.push({ key: 'records', text: '解析记录' });
  list.push({ key: 'renew', text: '续费与赎回' });
  if (f?.change_contact) list.push({ key: 'contact', text: '过户' });
  if (f?.transfer_out) list.push({ key: 'out', text: '转移码与锁定' });
  list.push({ key: 'tasks', text: '操作记录' });
  return list;
});

function setTab(k: Tab) {
  tab.value = k;
  router.replace({ query: k === 'overview' ? {} : { tab: k } });
}

async function load() {
  loading.value = true;
  try {
    dom.value = await getDomain(id.value);
    missing.value = false;
    const want = String(route.query.tab ?? '') as Tab;
    tab.value = TABS.value.some((t) => t.key === want) ? want : 'overview';
    if (dom.value.status === 'redemption') loadQuote();
  } catch {
    dom.value = null;
    missing.value = true;
  } finally {
    loading.value = false;
  }
}

/** 不换页签地重新取一次（操作之后用） */
async function refresh() {
  try {
    dom.value = await getDomain(id.value);
  } catch {
    /* 已提示 */
  }
  tasks.load();
}

/* ---------- 操作记录 ---------- */
const tasks = usePaged<DomainTask>(
  (p, l) => listDomainTasks(id.value, p, l),
  10,
);
const recent = computed(() => tasks.rows.value.slice(0, 5));
const failText = (t: DomainTask) =>
  t.status === 'failed' || t.status === 'suspended'
    ? FAIL_TEXT[t.fail_code] || t.last_error
    : '';

/* ---------- 续费、DNS ---------- */
const renewOpen = ref(false);
const nsOpen = ref(false);

const autoBusy = ref(false);
async function toggleAuto() {
  if (!dom.value) return;
  const next = !dom.value.auto_renew;
  autoBusy.value = true;
  try {
    const [r] = await setAutoRenew([dom.value.id], next);
    if (r && !r.ok) {
      ElMessage.warning(r.message || '没有设置成功');
    } else {
      dom.value = { ...dom.value, auto_renew: next };
      ElMessage.success(next ? '已开自动续费' : '已关自动续费');
    }
  } catch {
    /* 已提示 */
  } finally {
    autoBusy.value = false;
  }
}

/* ---------- 赎回 ---------- */
const quote = ref('');
const redeeming = ref(false);

async function loadQuote() {
  try {
    quote.value = await getRedeemQuote(id.value);
  } catch {
    quote.value = dom.value?.redeem_price ?? '';
  }
}

async function redeem() {
  if (!dom.value) return;
  try {
    await ElMessageBox.confirm(
      `赎回 ${dom.value.unicode_name}${
        quote.value ? `，费用 ¥${money(quote.value)}` : ''
      }。付款后提交注册商，赎回成功后域名恢复正常。`,
      '赎回域名',
      {
        cancelButtonText: '取消',
        confirmButtonText: '去支付',
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  redeeming.value = true;
  try {
    const r = await redeemDomain(dom.value.id);
    router.push(`/pay/${r.order_no}`);
  } catch {
    /* 已提示 */
  } finally {
    redeeming.value = false;
  }
}

/* ---------- 过户 ---------- */
const contacts = ref<Contact[]>([]);
const contactsLoaded = ref(false);
const newContact = ref(0);
const moving = ref(false);

const contactRows = computed(() =>
  contacts.value
    .filter((c) => c.id !== dom.value?.contact_id)
    .map((c) => ({
      block: dom.value ? contactBlock(c, [dom.value.registrar]) : '',
      c,
    })),
);

async function loadContacts() {
  try {
    contacts.value = await listContacts(true);
  } catch {
    contacts.value = [];
  } finally {
    contactsLoaded.value = true;
  }
}

async function move() {
  const d = dom.value;
  const to = contacts.value.find((c) => c.id === newContact.value);
  if (!d || !to) return;
  try {
    await ElMessageBox.confirm(
      `把 ${d.unicode_name} 的持有人从「${d.contact_owner}」换成「${to.owner}」？提交后由注册商处理，期间不能再次过户。`,
      '域名过户',
      {
        cancelButtonText: '取消',
        confirmButtonText: '提交过户',
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  moving.value = true;
  try {
    await changeDomainContact(d.id, to.id);
    ElMessage.success('过户已提交，结果看操作记录');
    newContact.value = 0;
    await refresh();
  } catch {
    /* 模板没通过审核、注册商不支持等原因已由请求层提示 */
  } finally {
    moving.value = false;
  }
}

/* ---------- 转移码与锁定 ---------- */
const lockBusy = ref(false);
const authCode = ref('');
const codeBusy = ref(false);

async function toggleLock() {
  const d = dom.value;
  if (!d) return;
  const next = !d.locked;
  if (!next) {
    try {
      await ElMessageBox.confirm(
        '解锁后，拿到转移码的人可以把域名转到别的注册商。只在准备转出时解锁。',
        '解除注册商锁',
        {
          cancelButtonText: '取消',
          confirmButtonText: '解锁',
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  lockBusy.value = true;
  try {
    await setDomainLock(d.id, next);
    dom.value = { ...d, locked: next };
    ElMessage.success(next ? '已锁定' : '已解锁');
  } catch {
    /* 已提示 */
  } finally {
    lockBusy.value = false;
  }
}

async function showCode() {
  if (!dom.value) return;
  codeBusy.value = true;
  try {
    authCode.value = await getAuthCode(dom.value.id);
    if (!authCode.value) ElMessage.warning('注册商没有返回转移码，请稍后再试');
  } catch {
    /* 锁定中取不到等原因已由请求层提示 */
  } finally {
    codeBusy.value = false;
  }
}

function copy(text: string, what: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success(`已复制${what}`))
    .catch(() => ElMessage.warning('复制失败，请手动选择复制'));
}

watch(tab, (t) => {
  if (t === 'contact' && !contactsLoaded.value) loadContacts();
  // 离开这个页签就把转移码收起来
  if (t !== 'out') authCode.value = '';
});

onMounted(async () => {
  await load();
  if (dom.value) tasks.load();
  if (tab.value === 'contact') loadContacts();
});
// 从一个域名直接跳到另一个（搜索结果等）：组件不会重建，要自己重新取
watch(id, async () => {
  authCode.value = '';
  await load();
  tasks.reset();
});
</script>

<template>
  <div v-loading="loading" class="dd">
    <nav class="dd-crumb">
      <RouterLink to="/domain/list">域名列表</RouterLink>
      <template v-if="dom"> / {{ dom.unicode_name }}</template>
    </nav>

    <div v-if="missing" class="sc-card pg-empty">
      <p>没有找到这个域名</p>
      <p class="sc-small">它可能已经删除、转出，或者不属于当前账号。</p>
      <RouterLink class="sc-btn" to="/domain/list">回到域名列表</RouterLink>
    </div>

    <template v-else-if="dom">
      <section class="sc-card dd-hero">
        <img alt="" :src="iconUrl('icons-product-4')" />
        <div class="dd-title">
          <h1>
            {{ dom.unicode_name }}
            <span class="sc-tag" :class="`sc-tag--${st.kind}`">{{
              st.text
            }}</span>
          </h1>
          <div class="dd-meta">
            <span v-if="dom.unicode_name !== dom.name" class="sc-mono">
              {{ dom.name }}
            </span>
            <span>{{ dom.registrar_title || dom.registrar }}</span>
            <span>{{ dom.source === 'transfer' ? '转入' : '注册' }}</span>
          </div>
        </div>
        <span class="dd-sp"></span>
        <div class="dd-ops">
          <button
            v-if="dom.status === 'redemption'"
            class="sc-btn sc-btn--pri"
            :disabled="redeeming || !dom.features.redeem"
            type="button"
            @click="redeem"
          >
            赎回
          </button>
          <button
            v-else
            class="sc-btn sc-btn--pri"
            :disabled="!usable || !dom.renew_price"
            type="button"
            @click="renewOpen = true"
          >
            续费
          </button>
          <button
            class="sc-btn"
            :disabled="!usable || busyOn('nameservers')"
            type="button"
            @click="nsOpen = true"
          >
            改 DNS
          </button>
          <button class="sc-btn" type="button" @click="refresh">刷新</button>
        </div>
      </section>

      <p v-if="waiting" class="dm-note dm-note--info dd-note">
        {{
          dom.status === 'pending' ? '域名正在注册' : '域名正在转入'
        }}，注册商出结果后才能续费、改 DNS
        和设置解析。进度在「操作记录」里，转入通常要几天。
      </p>
      <p
        v-else-if="dom.status === 'redemption'"
        class="dm-note dm-note--bad dd-note"
      >
        域名已过期并进入赎回期，现在只能赎回<template v-if="quote"
          >，赎回费用 ¥{{ money(quote) }}</template
        >。过了赎回期域名会被删除，别人可以重新注册。
        <button
          v-if="dom.features.redeem"
          class="sc-link"
          :disabled="redeeming"
          type="button"
          @click="redeem"
        >
          现在赎回
        </button>
      </p>
      <p
        v-else-if="dom.status === 'expired'"
        class="dm-note dm-note--warn dd-note"
      >
        域名已过期，解析可能已经停止。现在还能按原价续费，再拖下去会进入赎回期，费用高得多。
      </p>

      <section class="dd-facts">
        <div class="sc-card dd-fact">
          <div class="k">到期时间</div>
          <div class="v">
            {{ fmtDay(dom.expires_at) || '未生效' }}
            <span v-if="hint" class="sc-hint" :class="`sc-hint--${hint.kind}`">
              {{ hint.text }}
            </span>
          </div>
          <div class="s">
            <template v-if="dom.days_left !== null && dom.days_left >= 0">
              还有 {{ dom.days_left }} 天
            </template>
            <template v-else-if="dom.registered_at">
              {{ fmtDay(dom.registered_at) }} 起
            </template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">自动续费</div>
          <div class="v">
            <button
              aria-label="自动续费"
              :aria-checked="dom.auto_renew"
              class="sc-switch"
              :class="{ on: dom.auto_renew }"
              :disabled="autoBusy || !usable"
              role="switch"
              type="button"
              @click="toggleAuto"
            ></button>
            {{ dom.auto_renew ? '已开启' : '未开启' }}
          </div>
          <div class="s">
            {{
              dom.auto_renew
                ? '到期前自动续 1 年，从余额扣款'
                : '到期要自己续费'
            }}
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">持有人</div>
          <div class="v">{{ dom.contact_owner || '—' }}</div>
          <div class="s">
            <RouterLink
              v-if="dom.contact_id"
              class="sc-link"
              :to="`/domain/contacts/${dom.contact_id}`"
            >
              查看信息模板
            </RouterLink>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">DNS 服务器</div>
          <div class="v">
            {{ dom.dns_mode === 'custom' ? '自定义' : '注册商默认' }}
          </div>
          <div class="s sc-mono">
            {{ dom.name_servers?.[0] || '—'
            }}<template v-if="(dom.name_servers?.length ?? 0) > 1">
              等 {{ dom.name_servers.length }} 个</template
            >
          </div>
        </div>
      </section>

      <section class="sc-card">
        <div class="dd-tabs" role="tablist">
          <button
            v-for="t in TABS"
            :key="t.key"
            :aria-selected="tab === t.key"
            :class="{ on: tab === t.key }"
            role="tab"
            type="button"
            @click="setTab(t.key)"
          >
            {{ t.text }}
          </button>
        </div>

        <!-- 概要 -->
        <div v-show="tab === 'overview'" class="dd-pane">
          <div class="dd-cols">
            <div class="tb-blk">
              <h3>基本信息</h3>
              <div class="dd-kvs">
                <div class="dm-kv">
                  <span>域名</span><span>{{ dom.unicode_name }}</span>
                </div>
                <div class="dm-kv">
                  <span>状态</span>
                  <span>
                    {{ st.text
                    }}<span
                      v-if="dom.upstream_status"
                      class="sc-muted sc-small"
                    >
                      （注册商状态 {{ dom.upstream_status }}）</span
                    >
                  </span>
                </div>
                <div class="dm-kv">
                  <span>注册商</span>
                  <span>{{ dom.registrar_title || dom.registrar }}</span>
                </div>
                <div class="dm-kv">
                  <span>{{
                    dom.source === 'transfer' ? '转入时间' : '注册时间'
                  }}</span>
                  <span>{{ fmtTime(dom.registered_at) || '—' }}</span>
                </div>
                <div class="dm-kv">
                  <span>到期时间</span>
                  <span>{{ fmtTime(dom.expires_at) || '—' }}</span>
                </div>
                <div class="dm-kv">
                  <span>持有人</span><span>{{ dom.contact_owner || '—' }}</span>
                </div>
                <div v-if="dom.features.transfer_out" class="dm-kv">
                  <span>注册商锁</span>
                  <span>{{ dom.locked ? '已锁定，不能转出' : '未锁定' }}</span>
                </div>
                <div class="dm-kv">
                  <span>续费价</span>
                  <span>
                    <template v-if="dom.renew_price">
                      ¥{{ money(dom.renew_price) }} / 年
                    </template>
                    <template v-else>暂时没有</template>
                  </span>
                </div>
                <div class="dm-kv">
                  <span>上次同步</span>
                  <span>{{
                    fmtTime(dom.last_synced_at) || '还没有同步过'
                  }}</span>
                </div>
              </div>
            </div>

            <div>
              <div class="tb-blk">
                <h3>
                  DNS 服务器
                  <span>
                    <button
                      class="sc-link"
                      type="button"
                      @click="setTab('dns')"
                    >
                      查看
                    </button>
                  </span>
                </h3>
                <ul class="dd-ns">
                  <li v-for="n in dom.name_servers" :key="n" class="sc-mono">
                    {{ n }}
                  </li>
                  <li v-if="!dom.name_servers?.length" class="sc-muted">
                    注册商还没有返回 DNS 服务器
                  </li>
                </ul>
              </div>
              <div class="tb-blk">
                <h3>
                  最近操作
                  <span>
                    <button
                      class="sc-link"
                      type="button"
                      @click="setTab('tasks')"
                    >
                      全部
                    </button>
                  </span>
                </h3>
                <ul v-if="recent.length > 0" class="dd-feed">
                  <li v-for="t in recent" :key="t.id">
                    <span>{{ t.action_label || TASK_ACTION[t.action] }}</span>
                    <span
                      class="sc-tag"
                      :class="`sc-tag--${taskStatus(t.status).kind}`"
                    >
                      {{ taskStatus(t.status).text }}
                    </span>
                    <time class="sc-muted sc-small">{{
                      fmtTime(t.created_at)
                    }}</time>
                  </li>
                </ul>
                <p v-else class="tb-none">还没有操作记录。</p>
              </div>
            </div>
          </div>
        </div>

        <!-- DNS 服务器 -->
        <div v-show="tab === 'dns'" class="dd-pane">
          <div class="tb-blk">
            <h3>
              DNS 服务器
              <span>
                {{ dom.dns_mode === 'custom' ? '自定义' : '注册商默认' }}
                <button
                  class="sc-btn sc-btn--sm sc-btn--pri"
                  :disabled="!usable || busyOn('nameservers')"
                  type="button"
                  @click="nsOpen = true"
                >
                  {{ busyOn('nameservers') ? '正在修改' : '修改' }}
                </button>
              </span>
            </h3>
            <ul class="dd-ns">
              <li v-for="(n, i) in dom.name_servers" :key="n">
                <span class="sc-muted sc-small">DNS {{ i + 1 }}</span>
                <span class="sc-mono">{{ n }}</span>
              </li>
              <li v-if="!dom.name_servers?.length" class="sc-muted">
                注册商还没有返回 DNS 服务器
              </li>
            </ul>
          </div>
          <p class="dm-hint">
            DNS 服务器决定这个域名的解析由谁负责。用注册商默认的<template
              v-if="dom.features.dns"
              >，可以直接在「解析记录」里加记录</template
            >；改成自定义后，解析要到新的服务商那里设置。修改提交给注册商后，各地生效还要等一段时间。
          </p>
        </div>

        <!-- 解析记录 -->
        <div v-if="tab === 'records' && dom.features.dns" class="dd-pane">
          <p v-if="!usable" class="dm-note dm-note--warn">
            域名现在是「{{ st.text }}」，暂时不能改解析。
          </p>
          <RecordsTab v-else :domain="dom" />
        </div>

        <!-- 续费与赎回 -->
        <div v-show="tab === 'renew'" class="dd-pane">
          <div v-if="dom.status === 'redemption'" class="tb-blk">
            <h3>赎回</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-promo-3')" />
              <div>
                <b>
                  赎回费用
                  <template v-if="quote">¥{{ money(quote) }}</template>
                  <template v-else>以下单时为准</template>
                </b>
                <p class="sc-muted sc-small">
                  赎回期内只能赎回，不能按续费价续费。赎回是一口价，付款后提交注册商，成功后域名恢复正常。
                </p>
              </div>
              <button
                v-if="dom.features.redeem"
                class="sc-btn sc-btn--pri"
                :disabled="redeeming"
                type="button"
                @click="redeem"
              >
                赎回域名
              </button>
              <RouterLink v-else class="sc-btn" to="/support/tickets">
                注册商不支持在线赎回，提交工单
              </RouterLink>
            </div>
          </div>
          <div v-else class="tb-blk">
            <h3>续费</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-promo-6')" />
              <div>
                <b>
                  <template v-if="dom.renew_price">
                    ¥{{ money(dom.renew_price) }} / 年
                  </template>
                  <template v-else>暂时不能续费</template>
                </b>
                <p class="sc-muted sc-small">
                  现在到期日
                  {{ fmtDay(dom.expires_at) || '未生效' }}。一次可以续 1 到 10
                  年，续费后的到期时间不能超过 10 年。
                </p>
              </div>
              <button
                class="sc-btn sc-btn--pri"
                :disabled="!usable || !dom.renew_price"
                type="button"
                @click="renewOpen = true"
              >
                续费
              </button>
            </div>
          </div>
          <div class="tb-blk">
            <h3>自动续费</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-feature-5')" />
              <div>
                <b>{{ dom.auto_renew ? '已开启' : '未开启' }}</b>
                <p class="sc-muted sc-small">
                  开启后，到期前系统自动续 1
                  年，从余额扣款。余额不够时不会续费，会发提醒，第二天再试。
                </p>
              </div>
              <button
                aria-label="自动续费"
                :aria-checked="dom.auto_renew"
                class="sc-switch"
                :class="{ on: dom.auto_renew }"
                :disabled="autoBusy || !usable"
                role="switch"
                type="button"
                @click="toggleAuto"
              ></button>
            </div>
          </div>
        </div>

        <!-- 过户 -->
        <div
          v-if="tab === 'contact' && dom.features.change_contact"
          class="dd-pane"
        >
          <div class="tb-blk">
            <h3>
              过户
              <span>换成另一个审核通过的信息模板</span>
            </h3>
            <div class="dm-pad">
              <div class="dm-label">现在的持有人</div>
              <div class="dd-holder">
                <b>{{ dom.contact_owner || '—' }}</b>
                <RouterLink
                  v-if="dom.contact_id"
                  class="sc-link sc-small"
                  :to="`/domain/contacts/${dom.contact_id}`"
                >
                  查看
                </RouterLink>
              </div>

              <div class="dm-label">过户给</div>
              <p v-if="busyOn('change_contact')" class="dm-note dm-note--info">
                上一次过户还在处理，出结果后才能再次过户。
              </p>
              <template v-else>
                <div v-if="contactRows.length > 0" class="dm-radios">
                  <label
                    v-for="r in contactRows"
                    :key="r.c.id"
                    class="dm-radio"
                    :class="{ on: newContact === r.c.id, off: !!r.block }"
                  >
                    <input
                      v-model="newContact"
                      :disabled="!!r.block"
                      name="dd-contact"
                      type="radio"
                      :value="r.c.id"
                    />
                    <span>
                      <b>{{ r.c.owner }}</b>
                      <template v-if="r.c.alias">（{{ r.c.alias }}）</template>
                      <br />
                      <span class="sc-muted sc-small">
                        {{ CONTACT_TYPE[r.c.type] ?? r.c.type }}，{{
                          r.block || '实名已通过'
                        }}
                      </span>
                    </span>
                  </label>
                </div>
                <p v-else-if="contactsLoaded" class="sc-muted">
                  没有别的信息模板。先新建一个并完成实名，再回来过户。
                </p>
                <div class="dd-row">
                  <button
                    class="sc-btn sc-btn--pri"
                    :disabled="!usable || !newContact || moving"
                    type="button"
                    @click="move"
                  >
                    提交过户
                  </button>
                  <RouterLink
                    class="sc-link sc-small"
                    to="/domain/contacts/new"
                  >
                    新建信息模板
                  </RouterLink>
                </div>
              </template>
              <p class="dm-hint">
                新的持有人模板要在{{
                  dom.registrar_title || '这个注册商'
                }}审核通过。过户由注册商处理，结果在「操作记录」里。
              </p>
            </div>
          </div>
        </div>

        <!-- 转移码与锁定 -->
        <div v-if="tab === 'out' && dom.features.transfer_out" class="dd-pane">
          <div class="tb-blk">
            <h3>注册商锁</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-6')" />
              <div>
                <b>{{ dom.locked ? '已锁定' : '未锁定' }}</b>
                <p class="sc-muted sc-small">
                  锁定时域名不能转到别的注册商，也取不到转移码。平时保持锁定，准备转出时再解锁。
                </p>
              </div>
              <button
                class="sc-btn"
                :disabled="lockBusy || !usable"
                type="button"
                @click="toggleLock"
              >
                {{ dom.locked ? '解锁' : '锁定' }}
              </button>
            </div>
          </div>
          <div class="tb-blk">
            <h3>转移码</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-promo-2')" />
              <div>
                <template v-if="authCode">
                  <b class="sc-mono dd-code">{{ authCode }}</b>
                  <p class="sc-muted sc-small">
                    把它填到新注册商的转入页面。转移码相当于域名的钥匙，不要发给不相关的人；离开这个页签后会收起来。
                  </p>
                </template>
                <template v-else>
                  <b>把域名转到别的注册商时要用</b>
                  <p class="sc-muted sc-small">
                    每次现向注册商取，平台不保存。{{
                      dom.locked ? '域名锁定着，先解锁才能取。' : ''
                    }}
                  </p>
                </template>
              </div>
              <button
                v-if="authCode"
                class="sc-btn"
                type="button"
                @click="copy(authCode, '转移码')"
              >
                复制
              </button>
              <button
                v-else
                class="sc-btn"
                :disabled="codeBusy || !usable || dom.locked"
                type="button"
                @click="showCode"
              >
                获取转移码
              </button>
            </div>
          </div>
        </div>

        <!-- 操作记录 -->
        <div v-show="tab === 'tasks'" v-loading="tasks.loading.value">
          <div v-if="tasks.rows.value.length > 0" class="pg-scroll">
            <table class="sc-table dd-tasks">
              <thead>
                <tr>
                  <th>操作</th>
                  <th>状态</th>
                  <th>说明</th>
                  <th>提交时间</th>
                  <th>完成时间</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="t in tasks.rows.value" :key="t.id">
                  <td>
                    {{ t.action_label || TASK_ACTION[t.action] }}
                    <div class="sc-mono sc-muted sc-small">{{ t.task_no }}</div>
                  </td>
                  <td>
                    <span
                      class="sc-tag"
                      :class="`sc-tag--${taskStatus(t.status).kind}`"
                    >
                      {{ taskStatus(t.status).text }}
                    </span>
                  </td>
                  <td>
                    {{
                      failText(t) || (t.order_no ? `订单 ${t.order_no}` : '—')
                    }}
                  </td>
                  <td>{{ fmtTime(t.created_at) }}</td>
                  <td>{{ fmtTime(t.finished_at) || '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else-if="!tasks.loading.value" class="tb-none">
            这个域名还没有操作记录。
          </p>
          <Pager
            v-model:page="tasks.page.value"
            :limit="tasks.limit"
            :total="tasks.total.value"
          />
        </div>
      </section>

      <RenewDialog v-model="renewOpen" :domains="[dom]" />
      <NsDialog v-model="nsOpen" :domains="[dom]" @done="refresh" />
    </template>
  </div>
</template>

<style scoped src="./parts/detail.css"></style>
