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
import { iconUrl } from '#/console/lines';
import { featureOn } from '#/console/site';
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
const scopeText = (k: string) =>
  meta.value.scopes.find((s) => s.key === k)?.label ??
  SCOPES.find((s) => s.key === k)?.text ??
  k;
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
    formError.value = `来源 IP 最多 ${IP_MAX} 条，现在有 ${ips.length} 条`;
    return;
  }
  const bad = ips.find((v) => !looksLikeIp(v));
  if (bad) {
    formError.value = `「${bad}」不是 IP 或 CIDR`;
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
      ElMessage.success('已保存');
    } else {
      const created = await createAccessKey(body);
      dialog.value = false;
      showSecret(created, '密钥已创建');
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

async function copyText(text: string, what: string) {
  try {
    await navigator.clipboard.writeText(text);
    ElMessage.success(`已复制${what}`);
    return true;
  } catch {
    ElMessage.warning('复制失败，请手动选中复制');
    return false;
  }
}

async function copySecret() {
  if (!secret.value) return;
  if (await copyText(secret.value.secret, ' Secret')) copied.value = true;
}

async function copyBoth() {
  if (!secret.value) return;
  const text = `Key ID: ${secret.value.key_id}\nSecret: ${secret.value.secret}`;
  if (await copyText(text, ' Key ID 和 Secret')) copied.value = true;
}

/** 没复制过就关：再问一次，关了就再也看不到了 */
async function closeSecret(done?: () => void) {
  if (!copied.value) {
    try {
      await ElMessageBox.confirm(
        'Secret 关闭后不能再查看。还没复制的话，丢了只能重置。',
        '还没有复制 Secret',
        {
          cancelButtonText: '回去复制',
          confirmButtonText: '已经记下了，关闭',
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
        `停用后，用 ${k.key_id} 的程序会立刻调用失败。之后可以再启用。`,
        '停用密钥',
        {
          cancelButtonText: '取消',
          confirmButtonText: '停用',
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
    ElMessage.success(k.status === 1 ? '已停用' : '已启用');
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
      `重置后 ${k.key_id} 现在的 Secret 立即失效，正在用它的程序要换成新的才能继续调用。`,
      '重置 Secret',
      { cancelButtonText: '取消', confirmButtonText: '重置', type: 'warning' },
    );
  } catch {
    return;
  }
  acting.value = k.id;
  try {
    showSecret(await resetAccessKeySecret(k.id), 'Secret 已重置');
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
      `删除后 ${k.key_id} 不能恢复，用它的程序会立刻调用失败。`,
      '删除密钥',
      { cancelButtonText: '取消', confirmButtonText: '删除', type: 'warning' },
    );
  } catch {
    return;
  }
  acting.value = k.id;
  try {
    await deleteAccessKey(k.id);
    ElMessage.success('已删除');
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
function pickTab(t: 'keys' | 'logs') {
  tab.value = t;
  if (t === 'logs' && !logsLoaded) {
    logsLoaded = true;
    logs.load();
  }
}

/** 记录里的改动内容，拼成一句能读的话 */
function detailText(l: AccessKeyLog) {
  const d = l.detail ?? {};
  const parts: string[] = [];
  if (typeof d.remark === 'string') parts.push(`备注「${d.remark || '空'}」`);
  if (Array.isArray(d.scopes))
    parts.push(`范围 ${d.scopes.map((s) => scopeText(String(s))).join('、')}`);
  if (Array.isArray(d.ip_whitelist))
    parts.push(
      d.ip_whitelist.length > 0
        ? `来源 IP ${d.ip_whitelist.join('、')}`
        : '来源 IP 不限',
    );
  return parts.join('，');
}

/* ---------- 签名说明 ---------- */
const guide = ref(false);
const origin = window.location.origin;

onMounted(load);
</script>

<template>
  <div class="pg ak">
    <header class="pg-head">
      <h1>访问密钥</h1>
      <span v-if="meta.limit > 0" class="sc-muted sc-small">
        已用 {{ meta.used }} / {{ meta.limit }} 把
      </span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="guide = true">
        签名说明
      </button>
      <button
        class="sc-btn sc-btn--pri"
        :disabled="failed || full"
        :title="full ? '数量已达上限，删掉不用的再建' : ''"
        type="button"
        @click="openCreate"
      >
        创建密钥
      </button>
    </header>

    <section class="sc-card ak-intro">
      <img alt="" class="ak-art" :src="iconUrl('icons-feature-5')" />
      <div class="ak-intro-txt">
        <b>用程序管理你的资源</b>
        <p class="sc-muted">
          访问密钥用来调用开放
          API：查实例和订单、开关机、续费。每把密钥单独定能做什么、从哪些 IP
          调用，泄露了可以单独停用或重置，不影响别的。
        </p>
      </div>
      <ul class="ak-scopes">
        <li v-for="s in SCOPES" :key="s.key">
          <img alt="" :src="iconUrl(s.icon)" />
          <div>
            <b>{{ scopeText(s.key) }}</b>
            <span class="sc-muted sc-small">{{ s.desc }}</span>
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
          密钥
        </button>
        <button
          :aria-selected="tab === 'logs'"
          :class="{ on: tab === 'logs' }"
          role="tab"
          type="button"
          @click="pickTab('logs')"
        >
          操作记录
        </button>
      </div>

      <template v-if="tab === 'keys'">
        <div v-if="keys.length > 0" class="pg-scroll">
          <table class="sc-table" style="min-width: 1040px">
            <thead>
              <tr>
                <th>Key ID / 备注</th>
                <th>权限范围</th>
                <th>来源 IP</th>
                <th>状态</th>
                <th>最后使用</th>
                <th>创建</th>
                <th class="is-right">操作</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="k in keys" :key="k.id">
                <td>
                  <span class="ak-nowrap">
                    <span class="sc-mono ak-id">{{ k.key_id }}</span>
                    <button
                      class="sc-link sc-small ak-copy"
                      type="button"
                      @click="copyText(k.key_id, ' Key ID')"
                    >
                      复制
                    </button>
                  </span>
                  <div class="sc-muted sc-small">
                    {{ k.remark || '没有备注' }}
                    <span v-if="k.source === 'reseller'" class="ak-src">
                      代理商供货密钥
                    </span>
                  </div>
                </td>
                <td>
                  <span
                    v-for="s in k.scopes"
                    :key="s"
                    class="ak-scope"
                    :class="{ trade: s === 'trade' }"
                  >
                    {{ scopeText(s) }}
                  </span>
                </td>
                <td class="ak-nowrap">
                  <template v-if="k.ip_whitelist.length > 0">
                    <span class="sc-mono">{{ k.ip_whitelist[0] }}</span>
                    <span
                      v-if="k.ip_whitelist.length > 1"
                      class="sc-muted sc-small"
                      :title="k.ip_whitelist.join('\n')"
                    >
                      等 {{ k.ip_whitelist.length }} 条
                    </span>
                  </template>
                  <span v-else class="sc-muted">不限</span>
                </td>
                <td>
                  <span
                    class="sc-tag"
                    :class="k.status === 1 ? 'sc-tag--running' : 'sc-tag--off'"
                  >
                    {{ k.status === 1 ? '启用' : '已停用' }}
                  </span>
                  <div
                    v-if="k.status !== 1 && k.disabled_by === 'admin'"
                    class="sc-small ak-warn"
                  >
                    平台停用，请联系客服
                  </div>
                </td>
                <td class="ak-nowrap">
                  {{ fmtDate(k.last_used_at, true) || '从未使用' }}
                </td>
                <td class="ak-nowrap">
                  {{ fmtDate(k.created_at) }}
                  <div class="sc-muted sc-small">
                    {{ k.created_by?.name }}
                  </div>
                </td>
                <td>
                  <div v-if="k.source === 'reseller'" class="pg-acts">
                    <RouterLink
                      v-if="featureOn('reseller')"
                      class="sc-link"
                      to="/billing/reseller"
                    >
                      去代理商中心管理
                    </RouterLink>
                  </div>
                  <div v-else class="pg-acts">
                    <button
                      class="sc-link"
                      :disabled="!k.editable"
                      type="button"
                      @click="openEdit(k)"
                    >
                      修改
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
                      {{ k.status === 1 ? '停用' : '启用' }}
                    </button>
                    <button
                      class="sc-link"
                      :disabled="!k.editable || acting === k.id"
                      type="button"
                      @click="reset(k)"
                    >
                      重置
                    </button>
                    <button
                      class="sc-link ak-del"
                      :disabled="!k.editable || acting === k.id"
                      type="button"
                      @click="remove(k)"
                    >
                      删除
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
            <p>访问密钥暂时取不到</p>
            <p class="sc-small">稍后再试；一直不行请联系客服。</p>
            <button class="sc-btn" type="button" @click="load">重试</button>
          </template>
          <template v-else>
            <p>还没有访问密钥</p>
            <p class="sc-small">
              建一把密钥，就可以用程序查询和管理你的实例。Secret
              只在创建时显示一次。
            </p>
            <button
              class="sc-btn sc-btn--pri"
              type="button"
              @click="openCreate"
            >
              创建密钥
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
          <table class="sc-table" style="min-width: 760px">
            <thead>
              <tr>
                <th>时间</th>
                <th>操作</th>
                <th>密钥</th>
                <th>操作人</th>
                <th>来源 IP</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="l in logs.rows.value" :key="l.id">
                <td>{{ fmtDate(l.created_at, true) }}</td>
                <td>
                  {{ LOG_ACTION[l.action] ?? l.action }}
                  <div v-if="detailText(l)" class="sc-muted sc-small">
                    {{ detailText(l) }}
                  </div>
                </td>
                <td class="sc-mono">{{ l.target_label }}</td>
                <td>
                  {{ l.actor_type === 'admin' ? '平台' : l.actor_name }}
                </td>
                <td class="sc-mono">{{ l.ip }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else-if="!logs.loading.value" class="pg-empty">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <p>还没有操作记录</p>
          <p class="sc-small">创建、修改、停用、重置、删除密钥都会记在这里。</p>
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
      :title="editing ? `修改 ${editing.key_id}` : '创建访问密钥'"
      width="560px"
    >
      <form @submit.prevent="submit">
        <div class="fm-row ak-form">
          <label for="ak-remark">备注</label>
          <input
            id="ak-remark"
            v-model="form.remark"
            class="fm-input"
            maxlength="64"
            placeholder="选填，写明用途，如 对账脚本"
          />
        </div>
        <div class="fm-row ak-form">
          <span class="fm-label">权限范围</span>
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
                  {{ s.desc }}
                  <template v-if="s.key !== 'read' && !canGrant(s.key)">
                    你的角色不能授予这一项。
                  </template>
                </small>
              </span>
            </button>
          </div>
        </div>
        <div class="fm-row ak-form">
          <label for="ak-ips">来源 IP</label>
          <div>
            <textarea
              id="ak-ips"
              v-model="form.ips"
              class="fm-input sc-mono"
              placeholder="留空表示不限"
              rows="3"
            ></textarea>
            <p v-if="formError" class="fm-err">{{ formError }}</p>
            <p v-else class="fm-hint">
              一行一个 IP 或 CIDR，如 198.51.100.20 或 198.51.100.0/24，最多
              {{ IP_MAX }} 条。只有从这些地址发来的请求才被接受。
            </p>
          </div>
        </div>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            取消
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ editing ? '保存' : '创建' }}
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
        <p class="ak-once">
          <b>Secret 只显示这一次。</b
          >现在复制并保存到安全的地方；关掉这个窗口后不能再查看，丢了只能重置。
        </p>
        <dl>
          <dt>Key ID</dt>
          <dd>
            <code>{{ secret.key_id }}</code>
            <button
              class="sc-link sc-small"
              type="button"
              @click="copyText(secret.key_id, ' Key ID')"
            >
              复制
            </button>
          </dd>
          <dt>Secret</dt>
          <dd>
            <code class="ak-sec">{{ secret.secret }}</code>
            <button class="sc-link sc-small" type="button" @click="copySecret">
              复制
            </button>
          </dd>
        </dl>
        <div class="fm-foot">
          <button class="sc-btn" type="button" @click="copyBoth">
            复制 Key ID 和 Secret
          </button>
          <button
            class="sc-btn sc-btn--pri"
            type="button"
            @click="closeSecret()"
          >
            {{ copied ? '已保存，关闭' : '关闭' }}
          </button>
        </div>
      </div>
    </ElDialog>

    <!-- 签名说明 -->
    <ElDialog v-model="guide" append-to-body title="签名说明" width="640px">
      <div class="ak-guide">
        <p>
          开放 API 的地址以
          <code>{{ origin }}/api/open/v1</code>
          开头。每个请求带四个请求头：
        </p>
        <table class="sc-table">
          <tbody>
            <tr>
              <td><code>X-Api-Key</code></td>
              <td>Key ID</td>
            </tr>
            <tr>
              <td><code>X-Timestamp</code></td>
              <td>当前的 Unix 秒时间戳，和服务器相差 300 秒以内</td>
            </tr>
            <tr>
              <td><code>X-Nonce</code></td>
              <td>自己生成的随机串，16 到 64 字节，10 分钟内不能重复</td>
            </tr>
            <tr>
              <td><code>X-Api-Sign</code></td>
              <td>签名，算法见下</td>
            </tr>
          </tbody>
        </table>
        <pre>
sign = hex( HMAC-SHA256( secret,
         timestamp + nonce + METHOD + path + query + body ) )</pre
        >
        <ul>
          <li><code>METHOD</code>：大写的请求方法，如 GET、POST。</li>
          <li>
            <code>path</code>：不含查询串的路径，如
            <code>/api/open/v1/instances</code>。
          </li>
          <li>
            <code>query</code
            >：原始查询串，不带问号；没有就是空串。要和实际发出的地址逐字节一致。
          </li>
          <li><code>body</code>：请求体原文；GET 是空串。</li>
        </ul>
        <p class="sc-muted sc-small">
          签名不对回 401；来源 IP 不在名单里、密钥没有对应的权限范围回
          403。完整的接口清单和示例见开放 API 文档，可以
          <RouterLink
            class="sc-link"
            to="/support/tickets"
            @click="guide = false"
            >提交工单</RouterLink
          >
          向客服索取。
        </p>
      </div>
    </ElDialog>
  </div>
</template>

<style scoped>
.ak-intro {
  display: grid;
  grid-template-columns: 72px minmax(220px, 1fr) minmax(0, 2.2fr);
  gap: 16px;
  align-items: center;
  padding: 16px 20px;
  margin-bottom: 12px;
  background:
    radial-gradient(
      320px 180px at 0% 100%,
      hsl(var(--primary) / 8%),
      transparent 70%
    ),
    hsl(var(--card));
}

.ak-art {
  width: 72px;
  height: 72px;
  object-fit: contain;
}

.ak-intro-txt b {
  font-size: 15px;
  font-weight: 600;
}

.ak-intro-txt p {
  margin-top: 4px;
  font-size: 13px;
}

.ak-scopes {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.ak-scopes li {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  padding: 10px 12px;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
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

.ak-src {
  padding: 0 6px;
  margin-left: 4px;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 3px;
}

.ak-scope {
  display: inline-block;
  padding: 1px 8px;
  margin-right: 4px;
  font-size: 12px;
  color: hsl(var(--primary));
  white-space: nowrap;
  background: hsl(var(--primary) / 9%);
  border-radius: 3px;
}

.ak-scope.trade {
  color: #b4540a;
  background: #fdf1e3;
}

.ak-warn {
  color: #b4540a;
}

.ak-del:not(:disabled) {
  color: #c62f2f;
}

.ak-form {
  grid-template-columns: 76px 1fr;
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
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.ak-picks button i {
  position: relative;
  flex: none;
  width: 16px;
  height: 16px;
  margin-top: 3px;
  border: 1px solid hsl(var(--input));
  border-radius: 4px;
}

.ak-picks button.on {
  background: hsl(var(--primary) / 6%);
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

.ak-picks button.warn {
  background: #fdf1e3;
  border-color: #e0912f;
}

.ak-picks button.warn i {
  background: #d9822b;
  border-color: #d9822b;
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

.ak-once {
  padding: 10px 12px;
  margin-bottom: 14px;
  font-size: 13px;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 8px;
}

.ak-secret dl {
  display: grid;
  grid-template-columns: 64px minmax(0, 1fr);
  gap: 10px 12px;
  align-items: start;
}

.ak-secret dt {
  padding-top: 6px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.ak-secret dd {
  display: flex;
  gap: 10px;
  align-items: flex-start;
}

.ak-secret code {
  flex: 1;
  min-width: 0;
  padding: 6px 10px;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  font-size: 13px;
  overflow-wrap: anywhere;
  user-select: all;
  background: hsl(var(--muted) / 60%);
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ak-secret dd .sc-link {
  padding-top: 7px;
}

.ak-guide {
  font-size: 13px;
  line-height: 1.7;
}

.ak-guide code {
  padding: 1px 5px;
  font-family: ui-monospace, 'SF Mono', Menlo, monospace;
  font-size: 12px;
  background: hsl(var(--muted) / 70%);
  border-radius: 3px;
}

.ak-guide .sc-table {
  margin: 10px 0;
  border: 1px solid hsl(var(--border));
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
  background: hsl(var(--muted) / 60%);
  border-radius: 6px;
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

  .ak-art {
    width: 56px;
    height: 56px;
  }

  .ak-scopes {
    grid-column: 1 / -1;
  }
}

@media (width <= 700px) {
  .ak-scopes {
    grid-template-columns: 1fr;
  }
}
</style>
