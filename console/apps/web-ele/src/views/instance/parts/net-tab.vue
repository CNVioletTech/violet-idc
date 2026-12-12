<script lang="ts" setup>
import type {
  Capabilities,
  FirewallRule,
  IpAddress,
  NewFirewallRule,
} from '#/api/instance';

import { onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  addFirewallRule,
  attachIp,
  deleteFirewallRule,
  detachIp,
  listFirewall,
  listIps,
  setRdns,
} from '#/api/instance';
import { site } from '#/console/site';

/** 网络与防火墙：IP 列表、绑定和解绑附加 IP、反向解析、防火墙规则 */
const props = defineProps<{ caps: Capabilities; id: number }>();
const emit = defineEmits<{ changed: [] }>();

const ips = ref<IpAddress[]>([]);
const rules = ref<FirewallRule[]>([]);
const loading = ref(true);
const busy = ref(false);

async function load() {
  loading.value = true;
  const [i, f] = await Promise.allSettled([
    props.caps.ip || props.caps.rdns ? listIps(props.id) : Promise.resolve([]),
    props.caps.firewall ? listFirewall(props.id) : Promise.resolve([]),
  ]);
  ips.value = i.status === 'fulfilled' ? i.value : [];
  rules.value = f.status === 'fulfilled' ? f.value : [];
  loading.value = false;
}

async function run(fn: () => Promise<unknown>, done: string) {
  busy.value = true;
  try {
    await fn();
    ElMessage.success(done);
    emit('changed');
    await load();
    return true;
  } catch {
    return false;
  } finally {
    busy.value = false;
  }
}

async function editRdns(ip: IpAddress) {
  let name = '';
  try {
    const r = await ElMessageBox.prompt(
      `${ip.ip} 的反向解析要指向哪个域名？这个域名的正向解析也要指回这个 IP，否则邮件服务器不认。`,
      '改反向解析',
      {
        cancelButtonText: '取消',
        confirmButtonText: '保存',
        inputErrorMessage: '请填一个域名，如 mail.example.com',
        inputPattern: /^(?:[a-z\d](?:[a-z\d-]{0,61}[a-z\d])?\.)+[a-z]{2,}$/i,
        inputPlaceholder: 'mail.example.com',
        inputValue: ip.rdns || '',
      },
    );
    name = r.value.trim();
  } catch {
    return;
  }
  await run(
    () => setRdns(props.id, ip.ip, name),
    '反向解析已提交，生效需要几分钟',
  );
}

/* ---------- 附加 IP ---------- */
const ipDialog = ref(false);
const ipForm = reactive({ gateway: '', ip: '', prefix: '' });
const IPV4 =
  /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)$/;
const isIp = (v: string) =>
  IPV4.test(v) || (v.includes(':') && /^[\da-f:]+$/i.test(v));

function openIp() {
  Object.assign(ipForm, { gateway: '', ip: '', prefix: '' });
  ipDialog.value = true;
}

async function submitIp() {
  const ip = ipForm.ip.trim();
  const gateway = ipForm.gateway.trim();
  const prefix = Number(ipForm.prefix);
  if (!isIp(ip)) return ElMessage.warning('请填写正确的 IP 地址');
  if (gateway && !isIp(gateway))
    return ElMessage.warning('网关不是正确的 IP 地址');
  if (
    ipForm.prefix !== '' &&
    (!Number.isInteger(prefix) || prefix < 1 || prefix > 128)
  ) {
    return ElMessage.warning('掩码位数填 1 到 128 之间的整数，如 24');
  }
  const ok = await run(
    () =>
      attachIp(props.id, {
        gateway: gateway || undefined,
        ip,
        prefix: ipForm.prefix === '' ? undefined : prefix,
      }),
    '已绑定，实例下次启动时生效',
  );
  if (ok) ipDialog.value = false;
}

async function unbindIp(ip: IpAddress) {
  try {
    await ElMessageBox.confirm(
      `解绑后 ${ip.ip} 不再属于这台实例，指向它的访问会中断。实例下次启动时生效。`,
      '解绑附加 IP',
      { cancelButtonText: '取消', confirmButtonText: '解绑', type: 'warning' },
    );
  } catch {
    return;
  }
  await run(() => detachIp(props.id, ip.ip), '已解绑，实例下次启动时生效');
}

/* ---------- 防火墙 ---------- */
const DIRECTION: Record<string, string> = { in: '入', out: '出' };
const ACTION: Record<string, { kind: string; text: string }> = {
  ACCEPT: { kind: 'auto', text: '允许' },
  DROP: { kind: 'expired', text: '丢弃' },
  REJECT: { kind: 'expired', text: '拒绝' },
};

const dialog = ref(false);
const form = reactive<NewFirewallRule>({
  action: 'ACCEPT',
  comment: '',
  dport: '',
  enable: true,
  proto: 'tcp',
  source: '',
  type: 'in',
});

function openAdd() {
  Object.assign(form, {
    action: 'ACCEPT',
    comment: '',
    dport: '',
    enable: true,
    proto: 'tcp',
    source: '',
    type: 'in',
  });
  dialog.value = true;
}

const PORTS = /^\d{1,5}(?:[:-]\d{1,5})?(?:,\d{1,5}(?:[:-]\d{1,5})?)*$/;

async function submitRule() {
  const dport = form.dport.trim();
  if (form.proto !== 'icmp' && dport && !PORTS.test(dport)) {
    ElMessage.warning('端口写法不对。单个 80，多个 80,443，一段 8000:8100');
    return;
  }
  const ok = await run(
    () =>
      addFirewallRule(props.id, {
        ...form,
        comment: form.comment.trim(),
        dport: form.proto === 'icmp' ? '' : dport,
        source: form.source.trim(),
      }),
    '规则已添加',
  );
  if (ok) dialog.value = false;
}

async function removeRule(r: FirewallRule) {
  try {
    await ElMessageBox.confirm('删除这条规则？删除后立即生效。', '删除规则', {
      cancelButtonText: '取消',
      confirmButtonText: '删除',
      type: 'warning',
    });
  } catch {
    return;
  }
  await run(() => deleteFirewallRule(props.id, r.pos), '规则已删除');
}

onMounted(load);
</script>

<template>
  <div v-loading="loading">
    <!-- 安全提醒（#110 A13）：能看到这个页签的线路都显示；后台配了教程链接才带「查看教程」 -->
    <div class="nt-warn" role="note">
      <span aria-hidden="true" class="nt-warn__icon">!</span>
      <p>
        <b>安全提醒：</b
        >实例的端口默认全部对外开放，容易被扫描和暴力破解。建议只放行要用的端口，SSH（22）、远程桌面（3389）限制来源
        IP。
      </p>
      <a
        v-if="site.firewallGuide"
        class="nt-warn__link"
        :href="site.firewallGuide"
        rel="noopener noreferrer"
        target="_blank"
      >
        查看安全组配置教程 →
      </a>
    </div>

    <div v-if="caps.ip || caps.rdns" class="tb-blk">
      <h3>
        IP 地址
        <span>
          {{ ips.length }} 个
          <button
            v-if="caps.ip"
            class="sc-btn sc-btn--sm"
            :disabled="busy"
            type="button"
            @click="openIp"
          >
            绑定附加 IP
          </button>
        </span>
      </h3>
      <div v-if="ips.length > 0" class="tb-scroll">
        <table class="sc-table">
          <thead>
            <tr>
              <th>地址</th>
              <th>类型</th>
              <th>网关</th>
              <th>反向解析</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="ip in ips" :key="ip.ip">
              <td class="sc-mono">
                {{ ip.ip
                }}<template v-if="ip.prefix">/{{ ip.prefix }}</template>
              </td>
              <td>{{ ip.primary ? '主 IP' : '附加 IP' }}</td>
              <td class="sc-mono">{{ ip.gateway || '' }}</td>
              <td>
                <span v-if="ip.rdns" class="sc-mono">{{ ip.rdns }}</span>
                <span v-else class="sc-muted">未设置</span>
              </td>
              <td>
                <div class="tb-acts">
                  <button
                    v-if="caps.rdns"
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="editRdns(ip)"
                  >
                    改反向解析
                  </button>
                  <button
                    v-if="caps.ip && !ip.primary"
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="unbindIp(ip)"
                  >
                    解绑
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">没有取到 IP 信息。</p>
    </div>

    <div v-if="caps.firewall" class="tb-blk">
      <h3>
        防火墙规则
        <span>
          {{ rules.length }} 条
          <button
            class="sc-btn sc-btn--sm"
            :disabled="busy"
            type="button"
            @click="openAdd"
          >
            添加规则
          </button>
        </span>
      </h3>
      <div v-if="rules.length > 0" class="tb-scroll">
        <table class="sc-table">
          <thead>
            <tr>
              <th>方向</th>
              <th>协议</th>
              <th>端口</th>
              <th>来源</th>
              <th>动作</th>
              <th>备注</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in rules"
              :key="r.pos"
              :class="{ 'tb-off': !r.enable }"
            >
              <td>{{ DIRECTION[r.type] ?? r.type }}</td>
              <td>{{ (r.proto || '全部').toUpperCase() }}</td>
              <td class="sc-mono">{{ r.dport || '全部' }}</td>
              <td class="sc-mono">{{ r.source || '任意' }}</td>
              <td>
                <span
                  class="sc-hint"
                  :class="`sc-hint--${ACTION[r.action]?.kind ?? 'soon'}`"
                >
                  {{ ACTION[r.action]?.text ?? r.action }}
                </span>
                <span v-if="!r.enable" class="sc-small sc-muted"
                  >（已停用）</span
                >
              </td>
              <td>{{ r.comment }}</td>
              <td>
                <div class="tb-acts">
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="removeRule(r)"
                  >
                    删除
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        还没有规则，所有端口都没有限制。建议至少限制 SSH / 远程桌面的来源地址。
      </p>
    </div>

    <ElDialog
      v-model="ipDialog"
      append-to-body
      title="绑定附加 IP"
      width="460px"
    >
      <form class="fw" @submit.prevent="submitIp">
        <p class="sc-muted sc-small">
          填服务商分配给你的附加
          IP。能绑定的数量由购买的规格决定，网络配置在实例下次启动时生效。
        </p>
        <label class="fw-row">
          <span>IP 地址</span>
          <input v-model="ipForm.ip" placeholder="如 203.0.113.11" />
        </label>
        <label class="fw-row">
          <span>掩码位数</span>
          <input
            v-model="ipForm.prefix"
            inputmode="numeric"
            placeholder="选填，如 24"
          />
        </label>
        <label class="fw-row">
          <span>网关</span>
          <input v-model="ipForm.gateway" placeholder="选填" />
        </label>
        <div class="fw-foot">
          <button class="sc-btn" type="button" @click="ipDialog = false">
            取消
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            绑定
          </button>
        </div>
      </form>
    </ElDialog>

    <ElDialog
      v-model="dialog"
      append-to-body
      title="添加防火墙规则"
      width="460px"
    >
      <form class="fw" @submit.prevent="submitRule">
        <div class="fw-row">
          <span>方向</span>
          <div class="fw-seg">
            <button
              :class="{ on: form.type === 'in' }"
              type="button"
              @click="form.type = 'in'"
            >
              入方向
            </button>
            <button
              :class="{ on: form.type === 'out' }"
              type="button"
              @click="form.type = 'out'"
            >
              出方向
            </button>
          </div>
        </div>
        <div class="fw-row">
          <span>动作</span>
          <div class="fw-seg">
            <button
              v-for="a in ['ACCEPT', 'DROP', 'REJECT']"
              :key="a"
              :class="{ on: form.action === a }"
              type="button"
              @click="form.action = a"
            >
              {{ ACTION[a]!.text }}
            </button>
          </div>
        </div>
        <div class="fw-row">
          <span>协议</span>
          <div class="fw-seg">
            <button
              v-for="p in ['tcp', 'udp', 'icmp']"
              :key="p"
              :class="{ on: form.proto === p }"
              type="button"
              @click="form.proto = p"
            >
              {{ p.toUpperCase() }}
            </button>
          </div>
        </div>
        <label v-if="form.proto !== 'icmp'" class="fw-row">
          <span>端口</span>
          <input
            v-model="form.dport"
            placeholder="留空表示全部；如 80,443 或 8000:8100"
          />
        </label>
        <label class="fw-row">
          <span>来源地址</span>
          <input
            v-model="form.source"
            placeholder="留空表示任意；如 198.51.100.0/24"
          />
        </label>
        <label class="fw-row">
          <span>备注</span>
          <input
            v-model="form.comment"
            maxlength="60"
            placeholder="选填，方便以后认出这条规则"
          />
        </label>
        <div class="fw-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            取消
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            添加规则
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
/* 安全提醒横幅（#110 A13） */
.nt-warn {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  padding: 10px 14px;
  margin-bottom: 12px;
  font-size: 13px;
  line-height: 1.6;
  color: #7a4d00;
  background: #fff8e6;
  border: 1px solid #f3d38a;
  border-radius: 8px;
}

.nt-warn__icon {
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 18px;
  height: 18px;
  margin-top: 2px;
  font-size: 12px;
  font-weight: 700;
  color: #fff;
  background: #e6a23c;
  border-radius: 50%;
}

.nt-warn p {
  flex: 1;
  margin: 0;
}

.nt-warn__link {
  flex: none;
  font-weight: 600;
  color: hsl(var(--primary));
  white-space: nowrap;
}

.nt-warn__link:hover {
  text-decoration: underline;
}

.tb-off td {
  color: hsl(var(--muted-foreground));
}

.fw {
  font-size: 14px;
}

.fw-row {
  display: grid;
  grid-template-columns: 76px 1fr;
  gap: 12px;
  align-items: center;
  margin-bottom: 14px;
}

.fw-row > span {
  color: hsl(var(--muted-foreground));
}

.fw-row input {
  height: 34px;
  padding: 0 10px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.fw-row input:focus {
  border-color: hsl(var(--primary));
}

.fw-seg {
  display: flex;
  gap: 8px;
}

.fw-seg button {
  min-width: 72px;
  padding: 5px 14px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.fw-seg button.on {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 9%);
  border-color: hsl(var(--primary));
  box-shadow: inset 0 0 0 1px hsl(var(--primary));
}

.fw-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 20px;
}
</style>
