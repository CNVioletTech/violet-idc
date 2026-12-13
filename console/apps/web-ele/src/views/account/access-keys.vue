<script lang="ts" setup>
import type {
  AccessKey,
  AccessKeyLog,
  AccessKeyMeta,
  AccessKeyWithSecret,
  KeyScope,
} from '#/api/access-key';

import { computed, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  createAccessKey,
  deleteAccessKey,
  disableAccessKey,
  enableAccessKey,
  listAccessKeyLogs,
  listAccessKeys,
  resetAccessKeySecret,
  updateAccessKey,
} from '#/api/access-key';
import { locale, t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { featureOn } from '#/console/site';
import { useTabPage } from '#/console/tab-cache';
import Pager from '#/views/billing/parts/pager.vue';
import { usePaged } from '#/views/billing/parts/use-paged';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 访问密钥：用程序调开放 API 管理自己的资源时用的凭据。
 * 可以建多把，每把单独定权限范围和来源 IP；Secret 只在创建和重置时显示一次。
 *
 * 代理商中心建的供货密钥（ak_ 开头）也列在这里，只读，要改去代理商中心。
 * 财务、只读子账号只看得到、只管得了自己建的，能授的范围也只有「只读」，这些由后端控制，
 * 页面按接口给的 editable、grantable_scopes 置灰。
 *
 * 下面的常量表（SCOPES、LOG_ACTION）留着中文原文，显示的地方再包一层 t()。
 */
const loading = ref(true);
const failed = ref(false);
const keys = ref<AccessKey[]>([]);
const meta = ref<AccessKeyMeta>({
  grantable_scopes: ['read'],
  limit: 0,
  scopes: [],
  used: 0,
});
const tab = ref<'keys' | 'logs'>('keys');

/** 权限范围的说明。名称以接口给的为准，这里补一句各自能做什么 */
const SCOPES: Array<{
  desc: string;
  icon: string;
  key: KeyScope;
  text: string;
  warn?: boolean;
}> = [
  {
    desc: '查询商品、订单、实例和它们的状态。每把密钥都有。',
    icon: 'icons-feature-5',
    key: 'read',
    text: '只读',
  },
  {
    desc: '开关机、重装系统、改密码、快照。不产生费用。',
    icon: 'icons-feature-2',
    key: 'manage',
    text: '管理资源',
  },
  {
    desc: '下单、支付、续费、升配、退订、开关自动续费。会动用账户余额。',
    icon: 'icons-promo-3',
    key: 'trade',
    text: '交易权限',
    warn: true,
  },
];
// 接口给的名称是中文的：英文下认识的三种用我们自己的词条，不认识的（以后新加的）按接口给的显示
function scopeText(k: string) {
  const known = SCOPES.find((s) => s.key === k)?.text;
  if (known && locale.value === 'en') return t(known);
  return meta.value.scopes.find((s) => s.key === k)?.label ?? t(known ?? k);
}
const canGrant = (k: string) => meta.value.grantable_scopes.includes(k);

const full = computed(
  () => meta.value.limit > 0 && meta.value.used >= meta.value.limit,
);

async function load() {
  loading.value = true;
  try {
    const d = await listAccessKeys();
    keys.value = d.list;
    meta.value = d.meta;
    failed.value = false;
  } catch {
    keys.value = [];
    failed.value = true;
  } finally {
    loading.value = false;
  }
}

/** 切回页签时悄悄重取（不转圈，取不到就留着原来的）：密钥列表，看过操作记录的话连它一起 */
async function refresh() {
  try {
    const d = await listAccessKeys();
    keys.value = d.list;
    meta.value = d.meta;
    failed.value = false;
  } catch {
    /* 留着原来的 */
  }
  if (logsLoaded) logs.refresh();
}

/* ---------- 创建 / 修改 ---------- */
const dialog = ref(false);
const busy = ref(false);
const editing = ref<AccessKey | null>(null);
const form = reactive({
  ips: '',
  remark: '',
  scopes: ['read'] as KeyScope[],
});
const formError = ref('');

/** 一行一个，也认逗号、空格、分号隔开的 */
const parseIps = (text: string) => [
  ...new Set(
    text
      .split(/[\s,;，；]+/)
      .map((s) => s.trim())
      .filter(Boolean),
  ),
];
const IP_MAX = 20;
/** 只挡明显不对的；合不合法以后端为准（它还会把 CIDR 规范成网络地址） */
const looksLikeIp = (v: string) =>
  /^(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2})?$/.test(v) ||
  /^[\da-f:]+(?:\/\d{1,3})?$/i.test(v);

function openCreate() {
  editing.value = null;
  Object.assign(form, { ips: '', remark: '', scopes: ['read'] });
  formError.value = '';
  dialog.value = true;
}

function openEdit(k: AccessKey) {
  editing.value = k;
  Object.assign(form, {
    ips: k.ip_whitelist.join('\n'),
    remark: k.remark,
    scopes: [...new Set(['read', ...k.scopes])],
  });
  formError.value = '';
  dialog.value = true;
}

function toggleScope(k: KeyScope) {
  if (k === 'read' || !canGrant(k)) return;
  form.scopes = form.scopes.includes(k)
    ? form.scopes.filter((s) => s !== k)
    : [...form.scopes, k];
}

async function submit() {
  const ips = parseIps(form.ips);
  if (ips.length > IP_MAX) {
    formError.value = t('来源 IP 最多 {max} 条，现在有 {n} 条', {
      max: IP_MAX,
      n: ips.length,
    });
    return;
  }
  const bad = ips.find((v) => !looksLikeIp(v));
  if (bad) {
    formError.value = t('「{ip}」不是 IP 或 CIDR', { ip: bad });
    return;
  }
  formError.value = '';
  busy.value = true;
  const body = {
    ip_whitelist: ips,
    remark: form.remark.trim(),
    scopes: form.scopes,
  };
  try {
    if (editing.value) {
      await updateAccessKey(editing.value.id, body);
      dialog.value = false;
      ElMessage.success(t('已保存'));
    } else {
      const created = await createAccessKey(body);
      dialog.value = false;
      showSecret(created, t('密钥已创建'));
    }
    load();
  } catch {
    /* 已提示 */
  } finally {
    busy.value = false;
  }
}

/* ---------- Secret 只显示一次 ---------- */
const secretOpen = ref(false);
const secretTitle = ref('');
const secret = ref<AccessKeyWithSecret | null>(null);
const copied = ref(false);

function showSecret(k: AccessKeyWithSecret, title: string) {
  secret.value = k;
  secretTitle.value = title;
  copied.value = false;
  secretOpen.value = true;
}

/** done 是复制成功后提示的整句（已经过 t()） */
async function copyText(text: string, done: string) {
  try {
    await navigator.clipboard.writeText(text);
    ElMessage.success(done);
    return true;
  } catch {
    ElMessage.warning(t('复制失败，请手动选中复制'));
    return false;
  }
}

async function copySecret() {
  if (!secret.value) return;
  if (await copyText(secret.value.secret, t('已复制 Secret')))
    copied.value = true;
}

async function copyBoth() {
  if (!secret.value) return;
  const text = `Key ID: ${secret.value.key_id}\nSecret: ${secret.value.secret}`;
  if (await copyText(text, t('已复制 Key ID 和 Secret'))) copied.value = true;
}

/** 没复制过就关：再问一次，关了就再也看不到了 */
async function closeSecret(done?: () => void) {
  if (!copied.value) {
    try {
      await ElMessageBox.confirm(
        t('Secret 关闭后不能再查看。还没复制的话，丢了只能重置。'),
        t('还没有复制 Secret'),
        {
          cancelButtonText: t('回去复制'),
          confirmButtonText: t('已经记下了，关闭'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  secretOpen.value = false;
  secret.value = null;
  done?.();
}

/* ---------- 行内操作 ---------- */
const acting = ref(0);

async function toggle(k: AccessKey) {
  if (k.status === 1) {
    try {
      await ElMessageBox.confirm(
        t('停用后，用 {id} 的程序会立刻调用失败。之后可以再启用。', {
          id: k.key_id,
        }),
        t('停用密钥'),
        {
          cancelButtonText: t('取消'),
          confirmButtonText: t('停用'),
          type: 'warning',
        },
      );
    } catch {
      return;
    }
  }
  acting.value = k.id;
  try {
    await (k.status === 1 ? disableAccessKey(k.id) : enableAccessKey(k.id));
    ElMessage.success(k.status === 1 ? t('已停用') : t('已启用'));
    load();
  } catch {
    /* 已提示 */
  } finally {
    acting.value = 0;
  }
}

async function reset(k: AccessKey) {
  try {
    await ElMessageBox.confirm(
      t(
        '重置后 {id} 现在的 Secret 立即失效，正在用它的程序要换成新的才能继续调用。',
        { id: k.key_id },
      ),
      t('重置 Secret'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('重置'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  acting.value = k.id;
  try {
    showSecret(await resetAccessKeySecret(k.id), t('Secret 已重置'));
    load();
  } catch {
    /* 已提示 */
  } finally {
    acting.value = 0;
  }
}

async function remove(k: AccessKey) {
  try {
    await ElMessageBox.confirm(
      t('删除后 {id} 不能恢复，用它的程序会立刻调用失败。', { id: k.key_id }),
      t('删除密钥'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  acting.value = k.id;
  try {
    await deleteAccessKey(k.id);
    ElMessage.success(t('已删除'));
    load();
  } catch {
    /* 已提示 */
  } finally {
    acting.value = 0;
  }
}

/* ---------- 操作记录 ---------- */
const LOG_ACTION: Record<string, string> = {
  admin_disable: '平台停用',
  admin_enable: '平台恢复',
  create: '创建',
  delete: '删除',
  disable: '停用',
  enable: '启用',
  reset_secret: '重置 Secret',
  update: '修改',
};
const logs = usePaged<AccessKeyLog>((p, l) => listAccessKeyLogs(p, l));
let logsLoaded = false;
function pickTab(next: 'keys' | 'logs') {
  tab.value = next;
  if (next === 'logs' && !logsLoaded) {
    logsLoaded = true;
    logs.load();
  }
}

/** 记录里的改动内容，拼成一句能读的话 */
function detailText(l: AccessKeyLog) {
  const d = l.detail ?? {};
  const parts: string[] = [];
  if (typeof d.remark === 'string')
    parts.push(t('备注「{text}」', { text: d.remark || t('空') }));
  if (Array.isArray(d.scopes))
    parts.push(
      t('范围 {list}', {
        list: d.scopes.map((s) => scopeText(String(s))).join(t('、')),
      }),
    );
  if (Array.isArray(d.ip_whitelist))
    parts.push(
      d.ip_whitelist.length > 0
        ? t('来源 IP {list}', { list: d.ip_whitelist.join(t('、')) })
        : t('来源 IP 不限'),
    );
  return parts.join(t('，'));
}

/* ---------- 签名说明 ---------- */
const guide = ref(false);
const origin = window.location.origin;

onMounted(load);
useTabPage(refresh);
</script>

<template>
  <div class="pg ak">
    <header class="pg-head">
      <h1>{{ t('访问密钥') }}</h1>
      <span v-if="meta.limit > 0" class="sc-muted sc-small">
        {{
          t('已用 {used} / {limit} 把', { limit: meta.limit, used: meta.used })
        }}
      </span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="guide = true">
        {{ t('签名说明') }}
      </button>
      <button
        class="sc-btn sc-btn--pri"
        :disabled="failed || full"
        :title="full ? t('数量已达上限，删掉不用的再建') : ''"
        type="button"
        @click="openCreate"
      >
        {{ t('创建密钥') }}
      </button>
    </header>

    <section class="sc-card ak-intro">
      <img alt="" class="ak-art" :src="iconUrl('icons-feature-5')" />
      <div class="ak-intro-txt">
        <b>{{ t('用程序管理你的资源') }}</b>
        <p class="sc-muted">
          {{
            t(
              '访问密钥用来调用开放 API：查实例和订单、开关机、续费。每把密钥单独定能做什么、从哪些 IP 调用，泄露了可以单独停用或重置，不影响别的。',
            )
          }}
        </p>
      </div>
      <ul class="ak-scopes">
        <li v-for="s in SCOPES" :key="s.key">
          <img alt="" :src="iconUrl(s.icon)" />
          <div>
            <b>{{ scopeText(s.key) }}</b>
            <span class="sc-muted sc-small">{{ t(s.desc) }}</span>
          </div>
        </li>
      </ul>
    </section>

    <section v-loading="loading" class="sc-card pg-card">
      <div class="pg-tabs" role="tablist">
        <button
          :aria-selected="tab === 'keys'"
          :class="{ on: tab === 'keys' }"
          role="tab"
          type="button"
          @click="pickTab('keys')"
        >
          {{ t('密钥') }}
        </button>
        <button
          :aria-selected="tab === 'logs'"
          :class="{ on: tab === 'logs' }"
          role="tab"
          type="button"
          @click="pickTab('logs')"
        >
          {{ t('操作记录') }}
        </button>
      </div>

      <template v-if="tab === 'keys'">
        <div v-if="keys.length > 0" class="pg-scroll">
          <table class="sc-table sc-cards" style="min-width: 1040px">
            <thead>
              <tr>
                <th>{{ t('Key ID / 备注') }}</th>
                <th>{{ t('权限范围') }}</th>
                <th>{{ t('来源 IP') }}</th>
                <th>{{ t('状态') }}</th>
                <th>{{ t('最后使用') }}</th>
                <th>{{ t('创建时间') }}</th>
                <th class="is-right">{{ t('操作') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="k in keys" :key="k.id">
                <td class="c-main">
                  <span class="ak-nowrap">
                    <span class="sc-mono ak-id">{{ k.key_id }}</span>
                    <button
                      class="sc-link sc-small ak-copy"
                      type="button"
                      @click="copyText(k.key_id, t('已复制 Key ID'))"
                    >
                      {{ t('复制') }}
                    </button>
                  </span>
                  <div class="sc-muted sc-small ak-remark">
                    {{ k.remark || t('没有备注') }}
                    <span v-if="k.source === 'reseller'" class="ak-src">
                      {{ t('代理商供货密钥') }}
                    </span>
                  </div>
                </td>
                <td :data-label="t('权限范围')">
                  <span class="ak-scope-list">
                    <span
                      v-for="s in k.scopes"
                      :key="s"
                      class="ak-scope"
                      :class="{ trade: s === 'trade' }"
                    >
                      {{ scopeText(s) }}
                    </span>
                  </span>
                </td>
                <td class="ak-nowrap" :data-label="t('来源 IP')">
                  <span v-if="k.ip_whitelist.length > 0">
                    <span class="sc-mono">{{ k.ip_whitelist[0] }}</span>
                    <span
                      v-if="k.ip_whitelist.length > 1"
                      class="sc-muted sc-small"
                      :title="k.ip_whitelist.join('\n')"
                    >
                      {{ t('等 {n} 条', { n: k.ip_whitelist.length }) }}
                    </span>
                  </span>
                  <span v-else class="sc-muted">{{ t('不限') }}</span>
                </td>
                <td :data-label="t('状态')">
                  <span>
                    <span
                      class="sc-tag"
                      :class="
                        k.status === 1 ? 'sc-tag--running' : 'sc-tag--off'
                      "
                    >
                      {{ k.status === 1 ? t('已启用') : t('已停用') }}
                    </span>
                  </span>
                  <div
                    v-if="k.status !== 1 && k.disabled_by === 'admin'"
                    class="sc-small ak-warn"
                  >
                    {{ t('平台停用，请联系客服') }}
                  </div>
                </td>
                <td class="ak-nowrap" :data-label="t('最后使用')">
                  <span>{{
                    fmtDate(k.last_used_at, true) || t('从未使用')
                  }}</span>
                </td>
                <td class="ak-nowrap" :data-label="t('创建时间')">
                  <span>{{ fmtDate(k.created_at) }}</span>
                  <div class="sc-muted sc-small">
                    {{ k.created_by?.name }}
                  </div>
                </td>
                <td class="c-ops">
                  <div v-if="k.source === 'reseller'" class="pg-acts">
                    <RouterLink
                      v-if="featureOn('reseller')"
                      class="sc-link"
                      to="/billing/reseller"
                    >
                      {{ t('去代理商中心管理') }}
                    </RouterLink>
                  </div>
                  <div v-else class="pg-acts">
                    <button
                      class="sc-link"
                      :disabled="!k.editable"
                      type="button"
                      @click="openEdit(k)"
                    >
                      {{ t('修改') }}
                    </button>
                    <button
                      class="sc-link"
                      :disabled="
                        !k.editable ||
                        acting === k.id ||
                        (k.status !== 1 && k.disabled_by === 'admin')
                      "
                      type="button"
                      @click="toggle(k)"
                    >
                      {{ k.status === 1 ? t('停用') : t('启用') }}
                    </button>
                    <button
                      class="sc-link"
                      :disabled="!k.editable || acting === k.id"
                      type="button"
                      @click="reset(k)"
                    >
                      {{ t('重置') }}
                    </button>
                    <button
                      class="sc-link ak-del"
                      :disabled="!k.editable || acting === k.id"
                      type="button"
                      @click="remove(k)"
                    >
                      {{ t('删除') }}
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!loading" class="pg-empty">
          <img :src="iconUrl('icons-feature-5')" alt="" />
          <template v-if="failed">
            <p>{{ t('访问密钥暂时取不到') }}</p>
            <p class="sc-small">{{ t('稍后再试；一直不行请联系客服。') }}</p>
            <button class="sc-btn" type="button" @click="load">
              {{ t('重试') }}
            </button>
          </template>
          <template v-else>
            <p>{{ t('还没有访问密钥') }}</p>
            <p class="sc-small">
              {{
                t(
                  '建一把密钥，就可以用程序查询和管理你的实例。Secret 只在创建时显示一次。',
                )
              }}
            </p>
            <button
              class="sc-btn sc-btn--pri"
              type="button"
              @click="openCreate"
            >
              {{ t('创建密钥') }}
            </button>
          </template>
        </div>
      </template>

      <template v-else>
        <div
          v-if="logs.rows.value.length > 0"
          v-loading="logs.loading.value"
          class="pg-scroll"
        >
          <table class="sc-table sc-cards" style="min-width: 760px">
            <thead>
              <tr>
                <th>{{ t('时间') }}</th>
                <th>{{ t('操作') }}</th>
                <th>{{ t('密钥') }}</th>
                <th>{{ t('操作人') }}</th>
                <th>{{ t('来源 IP') }}</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="l in logs.rows.value" :key="l.id">
                <td :data-label="t('时间')">
                  <span>{{ fmtDate(l.created_at, true) }}</span>
                </td>
                <td :data-label="t('操作')">
                  <span>{{ t(LOG_ACTION[l.action] ?? l.action) }}</span>
                  <div v-if="detailText(l)" class="sc-muted sc-small">
                    {{ detailText(l) }}
                  </div>
                </td>
                <td class="sc-mono" :data-label="t('密钥')">
                  <span>{{ l.target_label }}</span>
                </td>
                <td :data-label="t('操作人')">
                  <span>{{
                    l.actor_type === 'admin' ? t('平台') : l.actor_name
                  }}</span>
                </td>
                <td class="sc-mono" :data-label="t('来源 IP')">
                  <span>{{ l.ip }}</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!logs.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <p>{{ t('还没有操作记录') }}</p>
          <p class="sc-small">
            {{ t('创建、修改、停用、重置、删除密钥都会记在这里。') }}
          </p>
        </div>
        <Pager
          v-model:page="logs.page.value"
          :limit="logs.limit"
          :total="logs.total.value"
        />
      </template>
    </section>

    <!-- 创建 / 修改 -->
    <ElDialog
      v-model="dialog"
      append-to-body
      :title="
        editing ? t('修改 {id}', { id: editing.key_id }) : t('创建访问密钥')
      "
      width="560px"
    >
      <form @submit.prevent="submit">
        <div class="fm-row ak-form">
          <label for="ak-remark">{{ t('备注') }}</label>
          <input
            id="ak-remark"
            v-model="form.remark"
            class="fm-input"
            maxlength="64"
            :placeholder="t('选填，写明用途，如 对账脚本')"
          />
        </div>
        <div class="fm-row ak-form">
          <span class="fm-label">{{ t('权限范围') }}</span>
          <div class="ak-picks">
            <button
              v-for="s in SCOPES"
              :key="s.key"
              :aria-checked="form.scopes.includes(s.key)"
              :class="{
                on: form.scopes.includes(s.key),
                warn: s.warn && form.scopes.includes(s.key),
              }"
              :disabled="s.key === 'read' || !canGrant(s.key)"
              role="checkbox"
              type="button"
              @click="toggleScope(s.key)"
            >
              <i aria-hidden="true"></i>
              <span>
                <b>{{ scopeText(s.key) }}</b>
                <small>
                  {{ t(s.desc) }}
                  <template v-if="s.key !== 'read' && !canGrant(s.key)">
                    {{ t('你的角色不能授予这一项。') }}
                  </template>
                </small>
              </span>
            </button>
          </div>
        </div>
        <div class="fm-row ak-form">
          <label for="ak-ips">{{ t('来源 IP') }}</label>
          <div>
            <textarea
              id="ak-ips"
              v-model="form.ips"
              class="fm-input sc-mono"
              :placeholder="t('留空表示不限')"
              rows="3"
            ></textarea>
            <p v-if="formError" class="fm-err">{{ formError }}</p>
            <p v-else class="fm-hint">
              {{
                t(
                  '一行一个 IP 或 CIDR，如 198.51.100.20 或 198.51.100.0/24，最多 {max} 条。只有从这些地址发来的请求才被接受。',
                  { max: IP_MAX },
                )
              }}
            </p>
          </div>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ editing ? t('保存') : t('创建') }}
          </button>
        </div>
      </form>
    </ElDialog>

    <!-- Secret：只显示这一次 -->
    <ElDialog
      v-model="secretOpen"
      append-to-body
      :before-close="closeSecret"
      :close-on-click-modal="false"
      :close-on-press-escape="false"
      :title="secretTitle"
      width="560px"
    >
      <div v-if="secret" class="ak-secret">
        <p class="sc-alert sc-alert--warn">
          <b>{{ t('Secret 只显示这一次。') }}</b>
          {{
            t(
              '现在复制并保存到安全的地方；关掉这个窗口后不能再查看，丢了只能重置。',
            )
          }}
        </p>
        <dl>
          <dt>Key ID</dt>
          <dd>
            <code>{{ secret.key_id }}</code>
            <button
              class="sc-link sc-small"
              type="button"
              @click="copyText(secret.key_id, t('已复制 Key ID'))"
            >
              {{ t('复制') }}
            </button>
          </dd>
          <dt>Secret</dt>
          <dd>
            <code class="ak-sec">{{ secret.secret }}</code>
            <button class="sc-link sc-small" type="button" @click="copySecret">
              {{ t('复制') }}
            </button>
          </dd>
        </dl>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="copyBoth">
            {{ t('复制 Key ID 和 Secret') }}
          </button>
          <button
            class="sc-btn sc-btn--pri"
            type="button"
            @click="closeSecret()"
          >
            {{ copied ? t('已保存，关闭') : t('关闭') }}
          </button>
        </div>
      </div>
    </ElDialog>

    <!-- 签名说明 -->
    <ElDialog
      v-model="guide"
      append-to-body
      :title="t('签名说明')"
      width="640px"
    >
      <div class="ak-guide">
        <p>
          {{ t('开放 API 的地址开头是') }}
          <code>{{ origin }}/api/open/v1</code>
          {{ t('。每个请求带四个请求头：') }}
        </p>
        <table class="sc-table">
          <tbody>
            <tr>
              <td><code>X-Api-Key</code></td>
              <td>Key ID</td>
            </tr>
            <tr>
              <td><code>X-Timestamp</code></td>
              <td>{{ t('当前的 Unix 秒时间戳，和服务器相差 300 秒以内') }}</td>
            </tr>
            <tr>
              <td><code>X-Nonce</code></td>
              <td>
                {{ t('自己生成的随机串，16 到 64 字节，10 分钟内不能重复') }}
              </td>
            </tr>
            <tr>
              <td><code>X-Api-Sign</code></td>
              <td>{{ t('签名，算法见下') }}</td>
            </tr>
          </tbody>
        </table>
        <pre>
sign = hex( HMAC-SHA256( secret,
         timestamp + nonce + METHOD + path + query + body ) )</pre
        >
        <ul>
          <li>
            <code>METHOD</code>
            {{ t('：大写的请求方法，如 GET、POST。') }}
          </li>
          <li>
            <code>path</code>
            {{ t('：不含查询串的路径，如') }}
            <code>/api/open/v1/instances</code>
          </li>
          <li>
            <code>query</code>
            {{
              t(
                '：原始查询串，不带问号；没有就是空串。要和实际发出的地址逐字节一致。',
              )
            }}
          </li>
          <li>
            <code>body</code>
            {{ t('：请求体原文；GET 是空串。') }}
          </li>
        </ul>
        <p class="sc-muted sc-small">
          {{
            t(
              '签名不对回 401；来源 IP 不在名单里、密钥没有对应的权限范围回 403。完整的接口清单和示例见开放 API 文档。',
            )
          }}
          <RouterLink
            class="sc-link"
            to="/support/tickets"
            @click="guide = false"
          >
            {{ t('提交工单向客服索取') }}
          </RouterLink>
        </p>
      </div>
    </ElDialog>
  </div>
</template>

<style scoped>
/* 顶上的说明：一张白卡片，左边一句话，右边三种权限并排。格子没有底色和边框，中间用竖线隔开 */
.ak-intro {
  display: grid;
  grid-template-columns: 56px minmax(220px, 1fr) minmax(0, 2.2fr);
  gap: 16px;
  align-items: center;
  padding: 20px 24px;
  margin-bottom: 16px;
}

.ak-art {
  width: 56px;
  height: 56px;
  object-fit: contain;
}

.ak-intro-txt b {
  font-size: 16px;
  font-weight: 600;
}

.ak-intro-txt p {
  margin-top: 4px;
  font-size: 13px;
}

.ak-scopes {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
}

.ak-scopes li {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  padding: 4px 16px;
  border-left: 1px solid var(--sc-split);
}

.ak-scopes img {
  flex: none;
  width: 32px;
  height: 32px;
  object-fit: contain;
}

.ak-scopes b {
  display: block;
  font-weight: 600;
}

.ak-id {
  font-weight: 600;
}

/* Key ID 和「复制」、时间、IP 都不折行：折开了不好认 */
.ak-nowrap {
  white-space: nowrap;
}

.ak-copy {
  margin-left: 6px;
  color: hsl(var(--muted-foreground));
}

.ak-copy:hover {
  color: hsl(var(--primary));
}

.ak-remark {
  font-weight: 400;
}

/* 小标签：和状态标签一样带边框 */
.ak-src,
.ak-scope {
  display: inline-block;
  padding: 0 7px;
  font-size: 12px;
  line-height: 20px;
  white-space: nowrap;
  border: 1px solid transparent;
  border-radius: var(--sc-radius);
}

.ak-src {
  margin-left: 4px;
  color: var(--sc-warn);
  background: var(--sc-warn-bg);
  border-color: var(--sc-warn-bd);
}

.ak-scope-list {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

.ak-scope {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 6%);
  border-color: hsl(var(--primary) / 30%);
}

.ak-scope.trade {
  color: var(--sc-warn);
  background: var(--sc-warn-bg);
  border-color: var(--sc-warn-bd);
}

.ak-warn {
  color: var(--sc-warn);
}

.ak-del:not(:disabled) {
  color: #ff4d4f;
}

.ak-form {
  grid-template-columns: 76px 1fr;
}

html[lang^='en'] .ak-form {
  grid-template-columns: 88px 1fr;
}

.ak-picks {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.ak-picks button {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  padding: 9px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition: border-color 0.2s;
}

.ak-picks button i {
  position: relative;
  flex: none;
  width: 16px;
  height: 16px;
  margin-top: 3px;
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
}

.ak-picks button.on {
  border-color: hsl(var(--primary));
}

.ak-picks button.on i {
  background: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.ak-picks button.on i::after {
  position: absolute;
  top: 2px;
  left: 5px;
  width: 4px;
  height: 8px;
  content: '';
  border: solid #fff;
  border-width: 0 2px 2px 0;
  transform: rotate(45deg);
}

/* 交易权限会动用余额：勾上以后用提醒色 */
.ak-picks button.warn {
  background: #fffbe6;
  border-color: #faad14;
}

.ak-picks button.warn i {
  background: #faad14;
  border-color: #faad14;
}

.ak-picks button:disabled {
  cursor: not-allowed;
  opacity: 0.7;
}

.ak-picks b {
  display: block;
  font-weight: 600;
}

.ak-picks small {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ak-secret dl {
  display: grid;
  grid-template-columns: 64px minmax(0, 1fr);
  gap: 10px 12px;
  align-items: start;
}

.ak-secret dt {
  padding-top: 6px;
  font-size: 14px;
  color: var(--sc-text);
}

.ak-secret dd {
  display: flex;
  gap: 10px;
  align-items: flex-start;
}

.ak-secret code {
  flex: 1;
  min-width: 0;
  padding: 5px 11px;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  font-size: 13px;
  overflow-wrap: anywhere;
  user-select: all;
  background: var(--sc-fill);
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
}

.ak-secret dd .sc-link {
  padding-top: 7px;
}

.ak-guide {
  font-size: 14px;
  line-height: 1.7;
}

.ak-guide code {
  padding: 1px 5px;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  font-size: 12px;
  background: rgb(0 0 0 / 4%);
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.ak-guide .sc-table {
  margin: 10px 0;
  border: 1px solid var(--sc-split);
}

.ak-guide .sc-table td {
  padding: 7px 10px;
}

/* 请求头的名字不折行：手机上弹窗窄，X-Timestamp 会被拆成两行 */
.ak-guide .sc-table td:first-child {
  white-space: nowrap;
}

.ak-guide pre {
  padding: 10px 12px;
  margin: 10px 0;
  overflow-x: auto;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  font-size: 12px;
  background: var(--sc-fill);
  border: 1px solid var(--sc-split);
  border-radius: var(--sc-radius);
}

.ak-guide ul {
  padding-left: 18px;
  margin-bottom: 10px;
  list-style: disc;
}

@media (width <= 1100px) {
  .ak-intro {
    grid-template-columns: 56px minmax(0, 1fr);
  }

  .ak-scopes {
    grid-column: 1 / -1;
    padding-top: 12px;
    border-top: 1px solid var(--sc-split);
  }

  .ak-scopes li:first-child {
    padding-left: 0;
    border-left: 0;
  }
}

@media (width <= 700px) {
  .ak-intro {
    padding: 16px;
  }

  .ak-scopes {
    grid-template-columns: 1fr;
    gap: 12px;
  }

  .ak-scopes li {
    padding: 0;
    border-left: 0;
  }
}

@media (width <= 640px) {
  .ak-form,
  html[lang^='en'] .ak-form {
    grid-template-columns: 1fr;
  }

  /* 卡片里 Key ID 长，允许折行 */
  .ak-nowrap {
    white-space: normal;
  }

  .ak-id {
    overflow-wrap: anywhere;
  }
}
</style>
