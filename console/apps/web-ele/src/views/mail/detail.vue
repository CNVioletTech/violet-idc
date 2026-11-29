<script lang="ts" setup>
import type { Mailbox, MailTask } from '#/api/mail';

import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  getMailbox,
  getMailLine,
  listMailboxTasks,
  setMailAutoRenew,
} from '#/api/mail';
import { money } from '#/api/shop';
import { iconUrl } from '#/console/lines';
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
const id = computed(() => Number(route.params.id));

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
  router.replace({ query: k === 'overview' ? {} : { tab: k } });
}

async function load() {
  loading.value = true;
  try {
    box.value = await getMailbox(id.value);
    missing.value = false;
    const want = String(route.query.tab ?? '') as Tab;
    tab.value = TABS.value.some((t) => t.key === want) ? want : 'overview';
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
    box.value = await getMailbox(id.value);
    if (!TABS.value.some((t) => t.key === tab.value)) tab.value = 'overview';
  } catch {
    /* 已提示 */
  }
  tasks.load();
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
      box.value = await getMailbox(id.value);
      tasks.load();
    } catch {
      /* 这一次没取到，下一次再试 */
    }
    watchProgress();
  }, 8000);
}

/* ---------- 操作记录 ---------- */
const tasks = usePaged<MailTask>(
  (p, l) => listMailboxTasks(id.value, p, l),
  10,
);
const recent = computed(() => tasks.rows.value.slice(0, 5));

/* ---------- 弹窗 ---------- */
const renewOpen = ref(false);
const usersOpen = ref(false);
const upgradeOpen = ref(false);
const bindOpen = ref(false);
const passOpen = ref(false);

function onBound(next: Mailbox) {
  box.value = next;
  if (!TABS.value.some((t) => t.key === tab.value)) tab.value = 'overview';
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
      ElMessage.warning(r.message || '没有设置成功');
    } else {
      box.value = { ...box.value, auto_renew: next };
      ElMessage.success(next ? '已开自动续费' : '已关自动续费');
    }
  } catch {
    /* 已提示 */
  } finally {
    autoBusy.value = false;
  }
}

async function copy(text: string, what: string) {
  if (await copyText(text)) ElMessage.success(`已复制${what}`);
  else ElMessage.warning('复制失败，请手动选择复制');
}

onMounted(async () => {
  getMailLine().then((l) => (notice.value = l.notice?.text ?? ''));
  await load();
  if (box.value) tasks.load();
});
onBeforeUnmount(() => clearTimeout(timer));
// 从一个邮箱直接跳到另一个（搜索结果等）：组件不会重建，要自己重新取
watch(id, async () => {
  polls = 0;
  await load();
  tasks.reset();
});
</script>

<template>
  <div v-loading="loading" class="dd">
    <nav class="dd-crumb">
      <RouterLink to="/mail/list">邮箱列表</RouterLink>
      <template v-if="box"> / {{ boxName(box) }}</template>
    </nav>

    <div v-if="missing" class="sc-card pg-empty">
      <p>没有找到这个邮箱</p>
      <p class="sc-small">它可能已经删除，或者不属于当前账号。</p>
      <RouterLink class="sc-btn" to="/mail/list">回到邮箱列表</RouterLink>
    </div>

    <template v-else-if="box">
      <section class="sc-card dd-hero">
        <img alt="" :src="iconUrl('icons-product-mail')" />
        <div class="dd-title">
          <h1>
            {{ boxName(box) }}
            <span class="sc-tag" :class="`sc-tag--${st.kind}`">{{
              st.text
            }}</span>
          </h1>
          <div class="dd-meta">
            <span v-if="box.unicode_domain !== box.domain" class="sc-mono">
              {{ box.domain }}
            </span>
            <span>{{ box.edition_title }}</span>
            <span>{{ box.users }} 用户</span>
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
            绑定域名
          </button>
          <a
            v-else-if="active && box.webmail_url"
            class="sc-btn sc-btn--pri"
            :href="box.webmail_url"
            rel="noopener noreferrer"
            target="_blank"
          >
            登录邮箱
          </a>
          <button
            v-if="!pending"
            class="sc-btn"
            :disabled="!canRenew"
            type="button"
            @click="renewOpen = true"
          >
            续费
          </button>
          <button class="sc-btn" type="button" @click="refresh">刷新</button>
        </div>
      </section>

      <!-- 待绑定：钱已经付了，绑定域名后才开通 -->
      <div v-if="pending" class="dm-note dm-note--warn dd-note md-pending">
        <div>
          <b>已付款，还没绑定域名。</b>
          绑定域名后才向服务商开通，到期时间从开通那天算（{{ box.years }}
          年）。
          <div v-if="box.fail_reason" class="md-reason">
            上一次没有开通成功：{{ box.fail_reason }}。换一个域名再绑定。
          </div>
          <div v-if="notice">{{ notice }}</div>
        </div>
      </div>
      <p
        v-else-if="box.status === 'opening'"
        class="dm-note dm-note--info dd-note"
      >
        正在向服务商开通，一般几分钟内完成，页面会自己更新。进度在「操作记录」里。
      </p>
      <p
        v-else-if="box.status === 'expired'"
        class="dm-note dm-note--warn dd-note"
      >
        邮箱已过期，收发信可能已经停止。现在还能续费；过了保留期邮箱会被关闭，关闭后不能再续费。
      </p>
      <p
        v-else-if="box.status === 'closed'"
        class="dm-note dm-note--bad dd-note"
      >
        邮箱过期太久，已经关闭，不能再续费。还要用的话需要重新购买。
      </p>
      <p
        v-else-if="box.status === 'failed'"
        class="dm-note dm-note--bad dd-note"
      >
        这个邮箱没有开通成功，款项已退回余额。<template v-if="box.fail_reason"
          >原因：{{ box.fail_reason }}</template
        >
      </p>
      <div
        v-else-if="active && !box.password_set"
        class="dm-note dm-note--warn dd-note md-pending"
      >
        <div>
          <b>还没有设置管理员密码。</b>
          开通时用的是随机密码，平台不保存。先重置一次密码，才能用管理员账号登录、添加成员。
        </div>
        <button class="sc-btn" type="button" @click="passOpen = true">
          设置密码
        </button>
      </div>
      <p v-if="busyOn('change_domain')" class="dm-note dm-note--info dd-note">
        换绑域名正在处理，出结果后域名和登录地址会更新。
      </p>

      <section class="dd-facts">
        <div class="sc-card dd-fact">
          <div class="k">到期时间</div>
          <div class="v">
            {{ fmtDay(box.expires_at) || '未开通' }}
            <span v-if="hint" class="sc-hint" :class="`sc-hint--${hint.kind}`">
              {{ hint.text }}
            </span>
          </div>
          <div class="s">
            <template v-if="box.days_left !== null && box.days_left >= 0">
              还有 {{ box.days_left }} 天
            </template>
            <template v-else-if="!box.expires_at">
              开通后算 {{ box.years }} 年
            </template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">版本</div>
          <div class="v">{{ box.edition_title }}</div>
          <div class="s">
            <button
              v-if="canUpgrade && active"
              class="sc-link"
              :disabled="!canChange"
              type="button"
              @click="upgradeOpen = true"
            >
              可以升级到
              {{ box.upgrade_to.map((u) => u.title).join('、') }}
            </button>
            <template v-else>{{ box.provider_title }}</template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">用户数</div>
          <div class="v">{{ box.users }}<small>个</small></div>
          <div class="s">
            <button
              v-if="active"
              class="sc-link"
              :disabled="!canChange"
              type="button"
              @click="usersOpen = true"
            >
              增加用户
            </button>
            <template v-if="box.max_users">
              <template v-if="active"> · </template>最多 {{ box.max_users }} 个
            </template>
          </div>
        </div>
        <div class="sc-card dd-fact">
          <div class="k">自动续费</div>
          <div class="v">
            <button
              aria-label="自动续费"
              :aria-checked="box.auto_renew"
              class="sc-switch"
              :class="{ on: box.auto_renew }"
              :disabled="autoBusy || !renewable(box)"
              role="switch"
              type="button"
              @click="toggleAuto"
            ></button>
            {{ box.auto_renew ? '已开启' : '未开启' }}
          </div>
          <div class="s">
            {{
              box.auto_renew
                ? '到期前自动续 1 年，从余额扣款'
                : '到期要自己续费'
            }}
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
                  <span>邮箱域名</span>
                  <span>
                    <template v-if="box.domain">{{ boxName(box) }}</template>
                    <button
                      v-else
                      class="sc-link"
                      type="button"
                      @click="bindOpen = true"
                    >
                      还没绑定，去绑定
                    </button>
                  </span>
                </div>
                <div class="dm-kv">
                  <span>状态</span>
                  <span>
                    {{ st.text
                    }}<span
                      v-if="box.upstream_status"
                      class="sc-muted sc-small"
                    >
                      （服务商状态 {{ box.upstream_status }}）</span
                    >
                  </span>
                </div>
                <div class="dm-kv">
                  <span>版本</span><span>{{ box.edition_title }}</span>
                </div>
                <div class="dm-kv">
                  <span>用户数</span><span>{{ box.users }} 个</span>
                </div>
                <div class="dm-kv">
                  <span>购买时间</span>
                  <span>{{ fmtTime(box.created_at) || '—' }}</span>
                </div>
                <div class="dm-kv">
                  <span>开通时间</span>
                  <span>{{ fmtTime(box.opened_at) || '还没开通' }}</span>
                </div>
                <div class="dm-kv">
                  <span>到期时间</span>
                  <span>
                    {{ fmtTime(box.expires_at) || `开通后算 ${box.years} 年` }}
                  </span>
                </div>
                <div class="dm-kv">
                  <span>续费价</span>
                  <span>
                    <template v-if="box.renew_price">
                      ¥{{ money(box.renew_price) }} / 年<template
                        v-if="box.prices"
                        >（{{ box.users }} 用户 × ¥{{
                          money(box.prices.renew)
                        }}）</template
                      >
                    </template>
                    <template v-else>暂时没有</template>
                  </span>
                </div>
                <div class="dm-kv">
                  <span>服务商</span>
                  <span>{{ box.provider_title || box.provider }}</span>
                </div>
                <div v-if="box.last_synced_at" class="dm-kv">
                  <span>上次同步</span>
                  <span>{{ fmtTime(box.last_synced_at) }}</span>
                </div>
              </div>
            </div>

            <div>
              <div v-if="box.domain" class="tb-blk">
                <h3>
                  登录邮箱
                  <span>
                    <button
                      class="sc-link"
                      type="button"
                      @click="setTab('login')"
                    >
                      登录与密码
                    </button>
                  </span>
                </h3>
                <div class="dd-kvs">
                  <div class="dm-kv">
                    <span>网页邮箱</span>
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
                            ? '开通后才有'
                            : '服务商没有提供'
                        }}
                      </template>
                    </span>
                  </div>
                  <div class="dm-kv">
                    <span>管理员账号</span>
                    <span class="sc-mono">
                      {{ box.admin_account || '开通后才有' }}
                    </span>
                  </div>
                  <div class="dm-kv">
                    <span>管理员密码</span>
                    <span>
                      {{ box.password_set ? '已设置过' : '还没有设置' }}
                    </span>
                  </div>
                </div>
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
                    <span>{{ t.action_label || MAIL_ACTION[t.action] }}</span>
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
          <p v-if="notice && !pending" class="dm-note dm-note--warn md-notice">
            {{ notice }}
          </p>
        </div>

        <!-- 登录与密码 -->
        <div v-if="tab === 'login' && box.domain" class="dd-pane">
          <div class="tb-blk">
            <h3>网页邮箱</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-mail')" />
              <div>
                <template v-if="box.webmail_url">
                  <b class="md-url">{{ box.webmail_url }}</b>
                  <p class="sc-muted sc-small">
                    在浏览器里收发信、管理成员。地址由服务商提供。
                  </p>
                </template>
                <template v-else>
                  <b>
                    {{
                      box.status === 'opening'
                        ? '开通后才有登录地址'
                        : '服务商没有提供网页登录地址'
                    }}
                  </b>
                  <p class="sc-muted sc-small">
                    可以用邮件客户端收发信，服务器地址见「解析记录」。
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
                登录邮箱
              </a>
            </div>
          </div>
          <div class="tb-blk">
            <h3>管理员账号</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-feature-6')" />
              <div>
                <b class="sc-mono md-account">
                  {{ box.admin_account || '开通后才有' }}
                </b>
                <p class="sc-muted sc-small">
                  用它登录网页邮箱，在里面添加、管理其他成员的邮箱账号。
                </p>
              </div>
              <button
                v-if="box.admin_account"
                class="sc-btn"
                type="button"
                @click="copy(box.admin_account, '账号')"
              >
                复制
              </button>
            </div>
          </div>
          <div class="tb-blk">
            <h3>管理员密码</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-6')" />
              <div>
                <b>{{ box.password_set ? '已设置过' : '还没有设置' }}</b>
                <p class="sc-muted sc-small">
                  平台不保存邮箱密码，忘了只能重置。可以自己设，也可以让平台生成一个，生成的密码只显示一次。
                </p>
              </div>
              <button
                class="sc-btn"
                :class="{ 'sc-btn--pri': !box.password_set }"
                :disabled="!renewable(box)"
                type="button"
                @click="passOpen = true"
              >
                {{ box.password_set ? '重置密码' : '设置密码' }}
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
            邮箱还在开通。可以先把解析记录加上，开通后就能收发信。
          </p>
          <DnsTab :box="box" />
        </div>

        <!-- 续费与变更 -->
        <div v-show="tab === 'change'" class="dd-pane">
          <p v-if="changing(box)" class="dm-note dm-note--info md-gap">
            有一笔续费、加用户或升级正在处理或等待支付，完成后才能再做别的变更。待支付的订单在
            <RouterLink to="/billing/orders">订单管理</RouterLink>
            里付款或取消。
          </p>
          <p v-if="notice" class="dm-note dm-note--warn md-gap">
            {{ notice }}
          </p>

          <div v-if="pending" class="tb-blk">
            <h3>绑定域名</h3>
            <div class="dd-act">
              <img alt="" :src="iconUrl('icons-product-4')" />
              <div>
                <b>还没绑定域名</b>
                <p class="sc-muted sc-small">
                  绑定后马上开通，到期时间从开通那天算（{{ box.years }}
                  年）。开通以后才能续费、加用户、升级。
                </p>
              </div>
              <button
                class="sc-btn sc-btn--pri"
                type="button"
                @click="bindOpen = true"
              >
                绑定域名
              </button>
            </div>
          </div>

          <template v-else>
            <div class="tb-blk">
              <h3>续费</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-promo-6')" />
                <div>
                  <b>
                    <template v-if="box.renew_price">
                      ¥{{ money(box.renew_price) }} / 年（{{ box.users }}
                      用户）
                    </template>
                    <template v-else>暂时不能续费</template>
                  </b>
                  <p class="sc-muted sc-small">
                    现在到期日
                    {{
                      fmtDay(box.expires_at) || '未开通'
                    }}。续费后的到期时间不能超过 10 年。
                  </p>
                </div>
                <button
                  class="sc-btn sc-btn--pri"
                  :disabled="!canRenew"
                  type="button"
                  @click="renewOpen = true"
                >
                  续费
                </button>
              </div>
            </div>

            <div class="tb-blk">
              <h3>增加用户</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-feature-6')" />
                <div>
                  <b>
                    现在 {{ box.users }} 个用户<template v-if="box.max_users"
                      >，最多 {{ box.max_users }} 个</template
                    >
                  </b>
                  <p class="sc-muted sc-small">
                    新增的用户和现有的一起到期，按剩余时间折算<template
                      v-if="box.prices"
                      >，每用户 ¥{{ money(box.prices.per_user) }} / 年</template
                    >。<template v-if="box.status === 'expired'"
                      >邮箱已过期，要先续费。</template
                    >
                  </p>
                </div>
                <button
                  class="sc-btn"
                  :disabled="!canChange"
                  type="button"
                  @click="usersOpen = true"
                >
                  增加用户
                </button>
              </div>
            </div>

            <div v-if="canUpgrade" class="tb-blk">
              <h3>升级版本</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-promo-5')" />
                <div>
                  <b>
                    {{ box.edition_title }} 可以升级到
                    {{ box.upgrade_to.map((u) => u.title).join('、') }}
                  </b>
                  <p class="sc-muted sc-small">
                    按剩余时间补差价。只能升级，不能降回原来的版本。<template
                      v-if="box.status === 'expired'"
                      >邮箱已过期，要先续费。</template
                    >
                  </p>
                </div>
                <button
                  class="sc-btn"
                  :disabled="!canChange"
                  type="button"
                  @click="upgradeOpen = true"
                >
                  升级版本
                </button>
              </div>
            </div>

            <div v-if="box.features.change_domain" class="tb-blk">
              <h3>换绑域名</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-product-4')" />
                <div>
                  <b>现在绑定的是 {{ boxName(box) }}</b>
                  <p class="sc-muted sc-small">
                    换成另一个域名，不收费。换绑后要给新域名重新添加解析记录。
                  </p>
                </div>
                <button
                  class="sc-btn"
                  :disabled="!active || busyOn('change_domain')"
                  type="button"
                  @click="bindOpen = true"
                >
                  {{ busyOn('change_domain') ? '正在换绑' : '换绑域名' }}
                </button>
              </div>
            </div>

            <div class="tb-blk">
              <h3>自动续费</h3>
              <div class="dd-act">
                <img alt="" :src="iconUrl('icons-feature-5')" />
                <div>
                  <b>{{ box.auto_renew ? '已开启' : '未开启' }}</b>
                  <p class="sc-muted sc-small">
                    开启后，到期前系统自动续 1
                    年，从余额扣款。余额不够时不会续费，会发提醒，第二天再试。
                  </p>
                </div>
                <button
                  aria-label="自动续费"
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
                    {{ t.action_label || MAIL_ACTION[t.action] }}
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
                      taskFailText(t) ||
                      (t.order_no ? `订单 ${t.order_no}` : t.domain || '—')
                    }}
                  </td>
                  <td>{{ fmtTime(t.created_at) }}</td>
                  <td>{{ fmtTime(t.finished_at) || '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <p v-else-if="!tasks.loading.value" class="tb-none">
            这个邮箱还没有操作记录。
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
  color: #c62f2f;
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
