<script lang="ts" setup>
import type { Mailbox, MailTask } from '#/api/mail';

import { computed, onBeforeUnmount, onDeactivated, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { useTabbarStore } from '@vben/stores';

import { ElMessage } from 'element-plus';

import {
  getMailbox,
  getMailLine,
  listMailboxTasks,
  setMailAutoRenew,
} from '#/api/mail';
import { money } from '#/api/shop';
import { t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDay, fmtTime, taskStatus } from '#/views/domain/parts/shared';

import BindDialog from './parts/bind-dialog.vue';
import DnsTab from './parts/dns-tab.vue';
import PasswordDialog from './parts/password-dialog.vue';
import RenewDialog from './parts/renew-dialog.vue';
import {
  boxName,
  changing,
  copyText,
  MAIL_ACTION,
  mailDueHint,
  mailStatus,
  renewable,
  taskFailText,
} from './parts/shared';
import UpgradeDialog from './parts/upgrade-dialog.vue';
import UsersDialog from './parts/users-dialog.vue';

import '#/views/domain/parts/domain.css';
import './parts/mail.css';

/**
 * 企业邮箱详情。页签：概要、登录与密码、解析记录、续费与变更、操作记录。
 * 版式和域名详情是同一套（样式也是同一份，见下面的 style）。
 *
 * 还没绑定域名的邮箱没有账号和解析可看，那两个页签不出现，页面上方给「绑定域名」。
 * 服务商不支持的功能不显示入口：升级看 features.upgrade_edition 和 upgrade_to，换绑看 features.change_domain。
 * 续费、加用户、升级同一时刻只能有一个在处理（busy_actions），期间三个按钮都置灰。
 */
type Tab = 'change' | 'dns' | 'login' | 'overview' | 'tasks';

const route = useRoute();
const router = useRouter();
/*
 * 页签缓存（console/tab-cache.ts）：一个邮箱一个页签、一个页面实例，所以编号认页面自己打开时的。
 * 原来是跟着地址走的：缓存着的时候客户切到另一个邮箱的页签，这一页会去取那个邮箱的数据。
 */
const ownPath = route.path;
const id = Number(route.params.id);

const loading = ref(true);
const missing = ref(false);
const box = ref<Mailbox | null>(null);
const tab = ref<Tab>('overview');
/** 「开通后不退款」的提示文案，后台可以改 */
const notice = ref('');

const st = computed(() => mailStatus(box.value?.status ?? ''));
const hint = computed(() => (box.value ? mailDueHint(box.value) : null));
const pending = computed(() => box.value?.status === 'pending_domain');
const active = computed(() => box.value?.status === 'active');
const canRenew = computed(
  () =>
    !!box.value &&
    renewable(box.value) &&
    !!box.value.renew_price &&
    !changing(box.value),
);
/** 加用户、升级：只有正常的邮箱能做，而且没有别的变更在处理 */
const canChange = computed(
  () => !!box.value && active.value && !changing(box.value),
);
const canUpgrade = computed(
  () =>
    !!box.value?.features.upgrade_edition && box.value.upgrade_to.length > 0,
);
const busyOn = (action: string) => !!box.value?.busy_actions.includes(action);

const TABS = computed(() => {
  const list: Array<{ key: Tab; text: string }> = [
    { key: 'overview', text: '概要' },
  ];
  if (box.value?.domain) {
    list.push(
      { key: 'login', text: '登录与密码' },
      { key: 'dns', text: '解析记录' },
    );
  }
  list.push(
    { key: 'change', text: '续费与变更' },
    { key: 'tasks', text: '操作记录' },
  );
  return list;
});

function setTab(k: Tab) {
  tab.value = k;
  // 页签写在地址的 ?tab= 里；只往自己的地址上写
  if (route.path === ownPath)
    router.replace({ query: k === 'overview' ? {} : { tab: k } });
}

/** 多页签开着时，把这一页的页签标题换成邮箱域名（不然开几个都叫「邮箱详情」）。只改自己那个页签 */
function nameTab() {
  if (!box.value?.domain || route.path !== ownPath) return;
  try {
    const tabs = useTabbarStore();
    tabs.setUpdateTime();
    void tabs.setTabTitle(route, boxName(box.value));
  } catch {
    /* 页签标题只是锦上添花 */
  }
}

async function load() {
  loading.value = true;
  try {
    box.value = await getMailbox(id);
    missing.value = false;
    const want = String(route.query.tab ?? '') as Tab;
    tab.value = TABS.value.some((x) => x.key === want) ? want : 'overview';
    nameTab();
  } catch {
    box.value = null;
    missing.value = true;
  } finally {
    loading.value = false;
  }
  watchProgress();
}

/** 不换页签地重新取一次（操作之后用） */
async function refresh() {
  try {
    box.value = await getMailbox(id);
    if (!TABS.value.some((x) => x.key === tab.value)) tab.value = 'overview';
    nameTab();
  } catch {
    /* 已提示 */
  }
  tasks.load();
  watchProgress();
}

/**
 * 页签切回来时：悄悄重取邮箱和操作记录（不转圈、取不到留着原来的），页内页签不动。
 * 例外：是从别处带着 ?tab= 的链接进来的（比如解析记录），而且和现在停的不一样，按链接换过去。
 */
async function onBack() {
  const want = String(route.query.tab ?? '') as Tab;
  if (want && want !== tab.value && TABS.value.some((x) => x.key === want))
    tab.value = want;
  try {
    box.value = await getMailbox(id);
    missing.value = false;
    if (!TABS.value.some((x) => x.key === tab.value)) tab.value = 'overview';
    nameTab();
  } catch {
    /* 留着原来的 */
  }
  tasks.refresh();
  watchProgress();
}

/*
 * 开通、换绑是异步的，一般几分钟内出结果：页面开着的时候隔一会儿自己取一次，
 * 出了结果就停；最多取 30 次，免得一直开着的页面没完没了地请求。
 */
let timer: ReturnType<typeof setTimeout> | undefined;
let polls = 0;
function watchProgress() {
  clearTimeout(timer);
  const b = box.value;
  const waiting =
    !!b && (b.status === 'opening' || b.busy_actions.includes('change_domain'));
  if (!waiting) {
    polls = 0;
    return;
  }
  if (polls >= 30) return;
  timer = setTimeout(async () => {
    polls++;
    try {
      box.value = await getMailbox(id);
      tasks.load();
    } catch {
      /* 这一次没取到，下一次再试 */
    }
    watchProgress();
  }, 8000);
}

/* ---------- 操作记录 ---------- */
const tasks = usePaged<MailTask>((p, l) => listMailboxTasks(id, p, l), 10);
const recent = computed(() => tasks.rows.value.slice(0, 5));

/* ---------- 弹窗 ---------- */
const renewOpen = ref(false);
const usersOpen = ref(false);
const upgradeOpen = ref(false);
const bindOpen = ref(false);
const passOpen = ref(false);

function onBound(next: Mailbox) {
  box.value = next;
  if (!TABS.value.some((x) => x.key === tab.value)) tab.value = 'overview';
  nameTab();
  tasks.load();
  watchProgress();
}

/* ---------- 自动续费 ---------- */
const autoBusy = ref(false);
async function toggleAuto() {
  if (!box.value) return;
  const next = !box.value.auto_renew;
  autoBusy.value = true;
  try {
    const [r] = await setMailAutoRenew([box.value.id], next);
    if (r && !r.ok) {
      ElMessage.warning(r.message || t('没有设置成功'));
    } else {
      box.value = { ...box.value, auto_renew: next };
      ElMessage.success(next ? t('已开自动续费') : t('已关自动续费'));
    }
  } catch {
    /* 已提示 */
  } finally {
    autoBusy.value = false;
  }
}

async function copy(text: string, done: string) {
  if (await copyText(text)) ElMessage.success(t(done));
  else ElMessage.warning(t('复制失败，请手动选择复制'));
}

onMounted(async () => {
  getMailLine().then((l) => (notice.value = l.notice?.text ?? ''));
  await load();
  if (box.value) tasks.load();
});
onBeforeUnmount(() => clearTimeout(timer));
useTabPage(onBack);
// 被缓存到后台时把弹窗收起来，免得盖在别的页面上。重置密码的弹窗不收：
// 平台生成的密码只显示一次，那时弹窗是锁着的，收掉就再也看不到了
onDeactivated(() => {
  renewOpen.value = false;
  usersOpen.value = false;
  upgradeOpen.value = false;
  bindOpen.value = false;
});
</script>

<template>
  <div v-loading="loading" class="dd">
    <nav class="dd-crumb">
      <RouterLink to="/mail/list">{{ t('邮箱列表') }}</RouterLink>
      <template v-if="box"> / {{ boxName(box) }}</template>
    </nav>

    <div v-if="missing" class="sc-card pg-empty">
      <p>{{ t('没有找到这个邮箱') }}</p>
      <p class="sc-small">{{ t('它可能已经删除，或者不属于当前账号。') }}</p>
      <RouterLink class="sc-btn" to="/mail/list">{{
        t('回到邮箱列表')
      }}</RouterLink>
    </div>

    <template v-else-if="box">
      <section class="sc-card dd-hero">
        <img alt="" :src="iconUrl('icons-product-mail')" />
        <div class="dd-title">
          <h1>
            {{ boxName(box) }}
            <span class="sc-tag" :class="`sc-tag--${st.kind}`">{{
              t(st.text)
            }}</span>
          </h1>
          <div class="dd-meta">
            <span v-if="box.unicode_domain !== box.domain" class="sc-mono">
              {{ box.domain }}
            </span>
            <span>{{ box.edition_title }}</span>
            <span>{{ t('{n} 用户', { n: box.users }) }}</span>
            <span>{{ box.provider_title || box.provider }}</span>
          </div>
        </div>
        <span class="dd-sp"></span>
        <div class="dd-ops">
          <button
            v-if="pending"
            class="sc-btn sc-btn--pri"
            type="button"
            @click="bindOpen = true"
          >
            {{ t('绑定域名') }}
          </button>
          <a
            v-else-if="active && box.webmail_url"
            class="sc-btn sc-btn--pri"
            :href="box.webmail_url"
            rel="noopener noreferrer"
            target="_blank"
          >
            {{ t('mail:登录邮箱') }}
          </a>
          <button
            v-if="!pending"
            class="sc-btn"
            :disabled="!canRenew"
            type="button"
            @click="renewOpen = true"
          >
            {{ t('续费') }}
          </button>
          <button class="sc-btn" type="button" @click="refresh">
            {{ t('刷新') }}
          </button>
        </div>
      </section>

      <!-- 待绑定：钱已经付了，绑定域名后才开通 -->
      <div v-if="pending" class="dm-note dm-note--warn dd-note md-pending">
        <div>
          <b>{{ t('已付款，还没绑定域名。') }}</b>
          {{
            t('绑定域名后才向服务商开通，到期时间从开通那天算（{n} 年）。', {
              n: box.years,
            })
          }}
          <div v-if="box.fail_reason" class="md-reason">
            {{
              t('上一次没有开通成功：{reason}。换一个域名再绑定。', {
                reason: box.fail_reason,
              })
            }}
          </div>
          <div v-if="notice">{{ notice }}</div>
        </div>
      </div>
      <p
        v-else-if="box.status === 'opening'"
        class="dm-note dm-note--info dd-note"
      >
        {{
          t(
            '正在向服务商开通，一般几分钟内完成，页面会自己更新。进度在「操作记录」里。',
          )
        }}
      </p>
      <p
        v-else-if="box.status === 'expired'"
        class="dm-note dm-note--warn dd-note"
      >
        {{
          t(
            '邮箱已过期，收发信可能已经停止。现在还能续费；过了保留期邮箱会被关闭，关闭后不能再续费。',
          )
        }}
      </p>
      <p
        v-else-if="box.status === 'closed'"
        class="dm-note dm-note--bad dd-note"
      >
        {{ t('邮箱过期太久，已经关闭，不能再续费。还要用的话需要重新购买。') }}
      </p>
      <p
        v-else-if="box.status === 'failed'"
        class="dm-note dm-note--bad dd-note"
      >
        {{ t('这个邮箱没有开通成功，款项已退回余额。')
        }}<template v-if="box.fail_reason">{{
          t('原因：{reason}', { reason: box.fail_reason })
        }}</template>
      </p>
      <div
        v-else-if="active && !box.password_set"
        class="dm-note dm-note--warn dd-note md-pending"
      >
        <div>
          <b>{{ t('还没有设置管理员密码。') }}</b>
          {{
            t(
              '开通时用的是随机密码，平台不保存。先重置一次密码，才能用管理员账号登录、添加成员。',
            )
          }}
        </div>
        <button class="sc-btn" type="button" @click="passOpen = true">
          {{ t('设置密码') }}
        </button>
      </div>
      <p v-if="busyOn('change_domain')" class="dm-note dm-note--info dd-note">
        {{ t('换绑域名正在处理，出结果后域名和登录地址会更新。') }}
      </p>

      <section class="dd-facts">
        <div class="sc-card dd-fact">
          <div class="k">{{ t('到期时间') }}</div>
          <div class="v">
            {{ fmtDay(box.expires_at) || t('未开通') }}
            <span v-if="hint" class="sc-hint" :class="`sc-hint--${hint.kind}`">
              {{ hint.text }}
            </span>
          </div>
          <div class="s">
            <template v-if="box.days_left !== null && box.days_left >= 0">
              {{ t('还有 {n} 天', { n: box.days_left }) }}
            </template>
            <template v-else-if="!box.expires_at">
              {{ t('开通后算 {n} 年', { n: box.years }) }}
            </template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">{{ t('mail:版本') }}</div>
          <div class="v">{{ box.edition_title }}</div>
          <div class="s">
            <button
              v-if="canUpgrade && active"
              class="sc-link"
              :disabled="!canChange"
              type="button"
              @click="upgradeOpen = true"
            >
              {{
                t('可以升级到 {names}', {
                  names: box.upgrade_to.map((u) => u.title).join(t('、')),
                })
              }}
            </button>
            <template v-else>{{ box.provider_title }}</template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">{{ t('用户数') }}</div>
          <div class="v">
            {{ box.users }}<small>{{ t('个') }}</small>
          </div>
          <div class="s">
            <button
              v-if="active"
              class="sc-link"
              :disabled="!canChange"
              type="button"
              @click="usersOpen = true"
            >
              {{ t('增加用户') }}
            </button>
            <template v-if="box.max_users">
              <template v-if="active"> · </template
              >{{ t('最多 {n} 个', { n: box.max_users }) }}
            </template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">{{ t('自动续费') }}</div>
          <div class="v">
            <button
              :aria-label="t('自动续费')"
              :aria-checked="box.auto_renew"
              class="sc-switch"
              :class="{ on: box.auto_renew }"
              :disabled="autoBusy || !renewable(box)"
              role="switch"
              type="button"
              @click="toggleAuto"
            ></button>
            {{ box.auto_renew ? t('已开启') : t('未开启') }}
          </div>
          <div class="s">
            {{
              box.auto_renew
                ? t('到期前自动续 1 年，从余额扣款')
                : t('到期要自己续费')
            }}
          </div>
        </div>
      </section>

      <section class="sc-card">
        <div class="dd-tabs" role="tablist">
          <button
            v-for="row in TABS"
            :key="row.key"
            :aria-selected="tab === row.key"
            :class="{ on: tab === row.key }"
            role="tab"
            type="button"
            @click="setTab(row.key)"
          >
            {{ t(row.text) }}
          </button>
        </div>

        <!-- 概要 -->
        <div v-show="tab === 'overview'" class="dd-pane">
          <div class="dd-cols">
            <div class="tb-blk">
              <h3>{{ t('mail:基本信息') }}</h3>
              <div class="dd-kvs">
                <div class="dm-kv">
                  <span>{{ t('邮箱域名') }}</span>
                  <span>
                    <template v-if="box.domain">{{ boxName(box) }}</template>
                    <button
                      v-else
                      class="sc-link"
                      type="button"
                      @click="bindOpen = true"
                    >
                      {{ t('还没绑定，去绑定') }}
                    </button>
                  </span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('状态') }}</span>
                  <span>
                    {{ t(st.text)
                    }}<span
                      v-if="box.upstream_status"
                      class="sc-muted sc-small"
                    >
                      {{
                        t('（服务商状态 {status}）', {
                          status: box.upstream_status,
                        })
                      }}</span
                    >
                  </span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('mail:版本') }}</span
                  ><span>{{ box.edition_title }}</span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('用户数') }}</span
                  ><span>{{ t('{n} 个', { n: box.users }) }}</span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('购买时间') }}</span>
                  <span>{{ fmtTime(box.created_at) || '—' }}</span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('开通时间') }}</span>
                  <span>{{ fmtTime(box.opened_at) || t('还没开通') }}</span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('到期时间') }}</span>
                  <span>
                    {{
                      fmtTime(box.expires_at) ||
                      t('开通后算 {n} 年', { n: box.years })
                    }}
                  </span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('续费价') }}</span>
                  <span>
                    <template v-if="box.renew_price">
                      {{ t('¥{price} / 年', { price: money(box.renew_price) })
                      }}<template v-if="box.prices">{{
                        t('（{n} 用户 × ¥{price}）', {
                          n: box.users,
                          price: money(box.prices.renew),
                        })
                      }}</template>
                    </template>
                    <template v-else>{{ t('暂时没有') }}</template>
                  </span>
                </div>
                <div class="dm-kv">
                  <span>{{ t('服务商') }}</span>
                  <span>{{ box.provider_title || box.provider }}</span>
                </div>
                <div v-if="box.last_synced_at" class="dm-kv">
                  <span>{{ t('上次同步') }}</span>
                  <span>{{ fmtTime(box.last_synced_at) }}</span>
                </div>
              </div>
            </div>

            <div>
              <div v-if="box.domain" class="tb-blk">
                <h3>
                  {{ t('mail:登录邮箱') }}
                  <span>
                    <button
                      class="sc-link"
                      type="button"
                      @click="setTab('login')"
                    >
                      {{ t('登录与密码') }}
                    </button>
                  </span>
                </h3>
                <div class="dd-kvs">
                  <div class="dm-kv">
                    <span>{{ t('网页邮箱') }}</span>
                    <span>
                      <a
                        v-if="box.webmail_url"
                        class="sc-link md-url"
                        :href="box.webmail_url"
                        rel="noopener noreferrer"
                        target="_blank"
                      >
                        {{ box.webmail_url }}
                      </a>
                      <template v-else>
                        {{
                          box.status === 'opening'
                            ? t('开通后才有')
                            : t('服务商没有提供')
                        }}
                      </template>
                    </span>
                  </div>
                  <div class="dm-kv">
                    <span>{{ t('管理员账号') }}</span>
                    <span class="sc-mono">
                      {{ box.admin_account || t('开通后才有') }}
                    </span>
                  </div>
                  <div class="dm-kv">
                    <span>{{ t('管理员密码') }}</span>
                    <span>
                      {{ box.password_set ? t('已设置过') : t('还没有设置') }}
                    </span>
                  </div>
                </div>
              </div>
              <div class="tb-blk">
                <h3>
                  {{ t('最近操作') }}
                  <span>
                    <button
                      class="sc-link"
                      type="button"
                      @click="setTab('tasks')"
                    >
                      {{ t('全部') }}
                    </button>
                  </span>
                </h3>
                <ul v-if="recent.length > 0" class="dd-feed">
                  <li v-for="row in recent" :key="row.id">
                    <span>{{
                      t(row.action_label || MAIL_ACTION[row.action] || '')
                    }}</span>
                    <span
                      class="sc-tag"
                      :class="`sc-tag--${taskStatus(row.status).kind}`"
                    >
                      {{ t(taskStatus(row.status).text) }}
                    </span>
                    <time class="sc-muted sc-small">{{
                      fmtTime(row.created_at)
                    }}</time>
                  </li>
                </ul>
                <p v-else class="tb-none">{{ t('还没有操作记录。') }}</p>
              </div>
            </div>
          </div>
          <p v-if="notice && !pending" class="dm-note dm-note--warn md-notice">
            {{ notice }}
          </p>
        </div>

        <!-- 登录与密码 -->
        <div v-if="tab === 'login' && box.domain" class="dd-pane">
          <div class="tb-blk">
            <h3>{{ t('网页邮箱') }}</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-mail')" />
              <div>
                <template v-if="box.webmail_url">
                  <b class="md-url">{{ box.webmail_url }}</b>
                  <p class="sc-muted sc-small">
                    {{ t('在浏览器里收发信、管理成员。地址由服务商提供。') }}
                  </p>
                </template>
                <template v-else>
                  <b>
                    {{
                      box.status === 'opening'
                        ? t('开通后才有登录地址')
                        : t('服务商没有提供网页登录地址')
                    }}
                  </b>
                  <p class="sc-muted sc-small">
                    {{
                      t('可以用邮件客户端收发信，服务器地址见「解析记录」。')
                    }}
                  </p>
                </template>
              </div>
              <a
                v-if="box.webmail_url"
                class="sc-btn sc-btn--pri"
                :href="box.webmail_url"
                rel="noopener noreferrer"
                target="_blank"
              >
                {{ t('mail:登录邮箱') }}
              </a>
            </div>
          </div>
          <div class="tb-blk">
            <h3>{{ t('管理员账号') }}</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-feature-6')" />
              <div>
                <b class="sc-mono md-account">
                  {{ box.admin_account || t('开通后才有') }}
                </b>
                <p class="sc-muted sc-small">
                  {{
                    t('用它登录网页邮箱，在里面添加、管理其他成员的邮箱账号。')
                  }}
                </p>
              </div>
              <button
                v-if="box.admin_account"
                class="sc-btn"
                type="button"
                @click="copy(box.admin_account, '已复制账号')"
              >
                {{ t('复制') }}
              </button>
            </div>
          </div>
          <div class="tb-blk">
            <h3>{{ t('管理员密码') }}</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-6')" />
              <div>
                <b>{{ box.password_set ? t('已设置过') : t('还没有设置') }}</b>
                <p class="sc-muted sc-small">
                  {{
                    t(
                      '平台不保存邮箱密码，忘了只能重置。可以自己设，也可以让平台生成一个，生成的密码只显示一次。',
                    )
                  }}
                </p>
              </div>
              <button
                class="sc-btn"
                :class="{ 'sc-btn--pri': !box.password_set }"
                :disabled="!renewable(box)"
                type="button"
                @click="passOpen = true"
              >
                {{ box.password_set ? t('重置密码') : t('设置密码') }}
              </button>
            </div>
          </div>
        </div>

        <!-- 解析记录 -->
        <div v-if="tab === 'dns' && box.domain" class="dd-pane">
          <p
            v-if="box.status === 'opening'"
            class="dm-note dm-note--info md-gap"
          >
            {{ t('邮箱还在开通。可以先把解析记录加上，开通后就能收发信。') }}
          </p>
          <DnsTab :box="box" />
        </div>

        <!-- 续费与变更 -->
        <div v-show="tab === 'change'" class="dd-pane">
          <p v-if="changing(box)" class="dm-note dm-note--info md-gap">
            {{
              t(
                '有一笔续费、加用户或升级正在处理或等待支付，完成后才能再做别的变更。待支付的订单在',
              )
            }}
            <RouterLink to="/billing/orders">{{ t('订单管理') }}</RouterLink>
            {{ t('里付款或取消。') }}
          </p>
          <p v-if="notice" class="dm-note dm-note--warn md-gap">
            {{ notice }}
          </p>

          <div v-if="pending" class="tb-blk">
            <h3>{{ t('绑定域名') }}</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-4')" />
              <div>
                <b>{{ t('还没绑定域名') }}</b>
                <p class="sc-muted sc-small">
                  {{
                    t(
                      '绑定后马上开通，到期时间从开通那天算（{n} 年）。开通以后才能续费、加用户、升级。',
                      { n: box.years },
                    )
                  }}
                </p>
              </div>
              <button
                class="sc-btn sc-btn--pri"
                type="button"
                @click="bindOpen = true"
              >
                {{ t('绑定域名') }}
              </button>
            </div>
          </div>

          <template v-else>
            <div class="tb-blk">
              <h3>{{ t('续费') }}</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-promo-6')" />
                <div>
                  <b>
                    <template v-if="box.renew_price">
                      {{
                        t('¥{price} / 年（{n} 用户）', {
                          n: box.users,
                          price: money(box.renew_price),
                        })
                      }}
                    </template>
                    <template v-else>{{ t('暂时不能续费') }}</template>
                  </b>
                  <p class="sc-muted sc-small">
                    {{
                      t('现在到期日 {day}。续费后的到期时间不能超过 10 年。', {
                        day: fmtDay(box.expires_at) || t('未开通'),
                      })
                    }}
                  </p>
                </div>
                <button
                  class="sc-btn sc-btn--pri"
                  :disabled="!canRenew"
                  type="button"
                  @click="renewOpen = true"
                >
                  {{ t('续费') }}
                </button>
              </div>
            </div>

            <div class="tb-blk">
              <h3>{{ t('增加用户') }}</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-feature-6')" />
                <div>
                  <b>
                    {{
                      box.max_users
                        ? t('现在 {n} 个用户，最多 {max} 个', {
                            max: box.max_users,
                            n: box.users,
                          })
                        : t('现在 {n} 个用户', { n: box.users })
                    }}
                  </b>
                  <p class="sc-muted sc-small">
                    {{ t('新增的用户和现有的一起到期，按剩余时间折算')
                    }}<template v-if="box.prices">{{
                      t('，每用户 ¥{price} / 年', {
                        price: money(box.prices.per_user),
                      })
                    }}</template
                    >{{ t('。')
                    }}<template v-if="box.status === 'expired'">{{
                      t('邮箱已过期，要先续费。')
                    }}</template>
                  </p>
                </div>
                <button
                  class="sc-btn"
                  :disabled="!canChange"
                  type="button"
                  @click="usersOpen = true"
                >
                  {{ t('增加用户') }}
                </button>
              </div>
            </div>

            <div v-if="canUpgrade" class="tb-blk">
              <h3>{{ t('升级版本') }}</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-promo-5')" />
                <div>
                  <b>
                    {{
                      t('{edition} 可以升级到 {names}', {
                        edition: box.edition_title,
                        names: box.upgrade_to.map((u) => u.title).join(t('、')),
                      })
                    }}
                  </b>
                  <p class="sc-muted sc-small">
                    {{ t('按剩余时间补差价。只能升级，不能降回原来的版本。')
                    }}<template v-if="box.status === 'expired'">{{
                      t('邮箱已过期，要先续费。')
                    }}</template>
                  </p>
                </div>
                <button
                  class="sc-btn"
                  :disabled="!canChange"
                  type="button"
                  @click="upgradeOpen = true"
                >
                  {{ t('升级版本') }}
                </button>
              </div>
            </div>

            <div v-if="box.features.change_domain" class="tb-blk">
              <h3>{{ t('换绑域名') }}</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-product-4')" />
                <div>
                  <b>{{ t('现在绑定的是 {name}', { name: boxName(box) }) }}</b>
                  <p class="sc-muted sc-small">
                    {{
                      t(
                        '换成另一个域名，不收费。换绑后要给新域名重新添加解析记录。',
                      )
                    }}
                  </p>
                </div>
                <button
                  class="sc-btn"
                  :disabled="!active || busyOn('change_domain')"
                  type="button"
                  @click="bindOpen = true"
                >
                  {{ busyOn('change_domain') ? t('正在换绑') : t('换绑域名') }}
                </button>
              </div>
            </div>

            <div class="tb-blk">
              <h3>{{ t('自动续费') }}</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-feature-5')" />
                <div>
                  <b>{{ box.auto_renew ? t('已开启') : t('未开启') }}</b>
                  <p class="sc-muted sc-small">
                    {{
                      t(
                        '开启后，到期前系统自动续 1 年，从余额扣款。余额不够时不会续费，会发提醒，第二天再试。',
                      )
                    }}
                  </p>
                </div>
                <button
                  :aria-label="t('自动续费')"
                  :aria-checked="box.auto_renew"
                  class="sc-switch"
                  :class="{ on: box.auto_renew }"
                  :disabled="autoBusy || !renewable(box)"
                  role="switch"
                  type="button"
                  @click="toggleAuto"
                ></button>
              </div>
            </div>
          </template>
        </div>

        <!-- 操作记录 -->
        <div v-show="tab === 'tasks'" v-loading="tasks.loading.value">
          <div v-if="tasks.rows.value.length > 0" class="pg-scroll">
            <table class="sc-table sc-cards dd-tasks">
              <thead>
                <tr>
                  <th>{{ t('操作') }}</th>
                  <th>{{ t('状态') }}</th>
                  <th>{{ t('说明') }}</th>
                  <th>{{ t('提交时间') }}</th>
                  <th>{{ t('完成时间') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="row in tasks.rows.value" :key="row.id">
                  <td class="c-main">
                    {{ t(row.action_label || MAIL_ACTION[row.action] || '') }}
                    <div class="sc-mono sc-muted sc-small">
                      {{ row.task_no }}
                    </div>
                  </td>
                  <td class="c-state">
                    <span
                      class="sc-tag"
                      :class="`sc-tag--${taskStatus(row.status).kind}`"
                    >
                      {{ t(taskStatus(row.status).text) }}
                    </span>
                  </td>
                  <td :data-label="t('说明')">
                    {{
                      taskFailText(row) ||
                      (row.order_no
                        ? t('订单 {no}', { no: row.order_no })
                        : row.domain || '—')
                    }}
                  </td>
                  <td :data-label="t('提交时间')">
                    {{ fmtTime(row.created_at) }}
                  </td>
                  <td :data-label="t('完成时间')">
                    {{ fmtTime(row.finished_at) || '—' }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else-if="!tasks.loading.value" class="tb-none">
            {{ t('这个邮箱还没有操作记录。') }}
          </p>
          <Pager
            v-model:page="tasks.page.value"
            :limit="tasks.limit"
            :total="tasks.total.value"
          />
        </div>
      </section>

      <RenewDialog v-model="renewOpen" :boxes="[box]" :notice="notice" />
      <UsersDialog v-model="usersOpen" :box="box" :notice="notice" />
      <UpgradeDialog v-model="upgradeOpen" :box="box" :notice="notice" />
      <BindDialog
        v-model="bindOpen"
        :box="box"
        :notice="notice"
        @done="onBound"
      />
      <PasswordDialog v-model="passOpen" :box="box" @done="refresh" />
    </template>
  </div>
</template>

<style scoped src="../domain/parts/detail.css"></style>

<style scoped>
/* 提示条右边带一个按钮（待绑定域名、还没设密码） */
.md-pending {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 16px;
  align-items: center;
  justify-content: space-between;
}

.md-pending > div {
  flex: 1;
  min-width: 240px;
}

.md-pending b {
  font-weight: 600;
}

/* 提示条里的链接是带下划线、跟着文字颜色走的；这里放的是正经按钮，改回按钮的样子 */
.md-pending .sc-btn {
  color: hsl(var(--foreground));
  text-decoration: none;
}

.md-pending .sc-btn--pri {
  color: hsl(var(--primary-foreground));
}

.md-reason {
  color: var(--sc-err);
}

.md-gap {
  margin-bottom: 12px;
}

.md-notice {
  margin-top: 12px;
}

.md-url,
.md-account {
  word-break: break-all;
  white-space: normal;
}

.dd-fact .v small {
  margin-left: 2px;
  font-size: 13px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}
</style>
