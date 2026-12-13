<script lang="ts" setup>
import type {
  Capabilities,
  FirewallRule,
  IpAddress,
  NewFirewallRule,
} from '#/api/instance';

import { onDeactivated, onMounted, reactive, ref } from 'vue';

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
import { t } from '#/console/i18n';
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
      t(
        '{ip} 的反向解析要指向哪个域名？这个域名的正向解析也要指回这个 IP，否则邮件服务器不认。',
        { ip: ip.ip },
      ),
      t('改反向解析'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('保存'),
        inputErrorMessage: t('请填一个域名，如 mail.example.com'),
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
    t('反向解析已提交，生效需要几分钟'),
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
  if (!isIp(ip)) return ElMessage.warning(t('请填写正确的 IP 地址'));
  if (gateway && !isIp(gateway))
    return ElMessage.warning(t('网关不是正确的 IP 地址'));
  if (
    ipForm.prefix !== '' &&
    (!Number.isInteger(prefix) || prefix < 1 || prefix > 128)
  ) {
    return ElMessage.warning(t('掩码位数填 1 到 128 之间的整数，如 24'));
  }
  const ok = await run(
    () =>
      attachIp(props.id, {
        gateway: gateway || undefined,
        ip,
        prefix: ipForm.prefix === '' ? undefined : prefix,
      }),
    t('已绑定，实例下次启动时生效'),
  );
  if (ok) ipDialog.value = false;
}

async function unbindIp(ip: IpAddress) {
  try {
    await ElMessageBox.confirm(
      t(
        '解绑后 {ip} 不再属于这台实例，指向它的访问会中断。实例下次启动时生效。',
        { ip: ip.ip },
      ),
      t('解绑附加 IP'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('解绑'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  await run(() => detachIp(props.id, ip.ip), t('已解绑，实例下次启动时生效'));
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
    ElMessage.warning(t('端口写法不对。单个 80，多个 80,443，一段 8000:8100'));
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
    t('规则已添加'),
  );
  if (ok) dialog.value = false;
}

async function removeRule(r: FirewallRule) {
  try {
    await ElMessageBox.confirm(
      t('删除这条规则？删除后立即生效。'),
      t('删除规则'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  await run(() => deleteFirewallRule(props.id, r.pos), t('规则已删除'));
}

onMounted(load);
// 详情页开着页签缓存：弹窗挂在 body 上，页面被切到后台时收起来，不然会盖在别的页面上
onDeactivated(() => {
  ipDialog.value = false;
  dialog.value = false;
});
</script>

<template>
  <div v-loading="loading">
    <!-- 安全提醒（#110 A13）：能看到这个页签的线路都显示；后台配了教程链接才带「查看教程」 -->
    <div class="sc-alert sc-alert--warn nt-warn" role="note">
      <span aria-hidden="true" class="nt-warn__icon">!</span>
      <p>
        <b>{{ t('安全提醒：') }}</b
        >{{
          t(
            '实例的端口默认全部对外开放，容易被扫描和暴力破解。建议只放行要用的端口，SSH（22）、远程桌面（3389）限制来源 IP。',
          )
        }}
      </p>
      <a
        v-if="site.firewallGuide"
        class="nt-warn__link"
        :href="site.firewallGuide"
        rel="noopener noreferrer"
        target="_blank"
      >
        {{ t('查看安全组配置教程 →') }}
      </a>
    </div>

    <div v-if="caps.ip || caps.rdns" class="tb-blk">
      <h3>
        {{ t('IP 地址') }}
        <span>
          {{ t('{n} 个', { n: ips.length }) }}
          <button
            v-if="caps.ip"
            class="sc-btn sc-btn--sm"
            :disabled="busy"
            type="button"
            @click="openIp"
          >
            {{ t('绑定附加 IP') }}
          </button>
        </span>
      </h3>
      <div v-if="ips.length > 0" class="tb-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('地址') }}</th>
              <th>{{ t('类型') }}</th>
              <th>{{ t('网关') }}</th>
              <th>{{ t('反向解析') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="ip in ips" :key="ip.ip">
              <td class="sc-mono c-main">
                {{ ip.ip
                }}<template v-if="ip.prefix">/{{ ip.prefix }}</template>
              </td>
              <td :data-label="t('类型')">
                <span>{{ ip.primary ? t('主 IP') : t('附加 IP') }}</span>
              </td>
              <td :data-label="t('网关')">
                <span class="sc-mono">{{ ip.gateway || '' }}</span>
              </td>
              <td :data-label="t('反向解析')">
                <span v-if="ip.rdns" class="sc-mono">{{ ip.rdns }}</span>
                <span v-else class="sc-muted">{{ t('未设置') }}</span>
              </td>
              <td class="c-ops">
                <div class="tb-acts">
                  <button
                    v-if="caps.rdns"
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="editRdns(ip)"
                  >
                    {{ t('改反向解析') }}
                  </button>
                  <button
                    v-if="caps.ip && !ip.primary"
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="unbindIp(ip)"
                  >
                    {{ t('解绑') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{ t('没有取到 IP 信息。') }}
      </p>
    </div>

    <div v-if="caps.firewall" class="tb-blk">
      <h3>
        {{ t('防火墙规则') }}
        <span>
          {{ t('{n} 条', { n: rules.length }) }}
          <button
            class="sc-btn sc-btn--sm"
            :disabled="busy"
            type="button"
            @click="openAdd"
          >
            {{ t('添加规则') }}
          </button>
        </span>
      </h3>
      <div v-if="rules.length > 0" class="tb-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('方向') }}</th>
              <th>{{ t('协议') }}</th>
              <th>{{ t('端口') }}</th>
              <th>{{ t('来源') }}</th>
              <th>{{ t('动作') }}</th>
              <th>{{ t('备注') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="r in rules"
              :key="r.pos"
              :class="{ 'tb-off': !r.enable }"
            >
              <td :data-label="t('方向')">
                <span>{{
                  DIRECTION[r.type] ? t(DIRECTION[r.type]!) : r.type
                }}</span>
              </td>
              <td :data-label="t('协议')">
                <span>{{ r.proto ? r.proto.toUpperCase() : t('全部') }}</span>
              </td>
              <td :data-label="t('端口')">
                <span class="sc-mono">{{ r.dport || t('全部') }}</span>
              </td>
              <td :data-label="t('来源')">
                <span class="sc-mono">{{ r.source || t('任意') }}</span>
              </td>
              <td :data-label="t('动作')">
                <span>
                  <span
                    class="sc-hint"
                    :class="`sc-hint--${ACTION[r.action]?.kind ?? 'soon'}`"
                  >
                    {{
                      ACTION[r.action] ? t(ACTION[r.action]!.text) : r.action
                    }}
                  </span>
                  <span v-if="!r.enable" class="sc-small sc-muted">{{
                    t('（已停用）')
                  }}</span>
                </span>
              </td>
              <td :data-label="t('备注')">
                <span>{{ r.comment }}</span>
              </td>
              <td class="c-ops">
                <div class="tb-acts">
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="removeRule(r)"
                  >
                    {{ t('删除') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{
          t(
            '还没有规则，所有端口都没有限制。建议至少限制 SSH / 远程桌面的来源地址。',
          )
        }}
      </p>
    </div>

    <ElDialog
      v-model="ipDialog"
      append-to-body
      :title="t('绑定附加 IP')"
      width="460px"
    >
      <form class="fw" @submit.prevent="submitIp">
        <p class="sc-muted sc-small">
          {{
            t(
              '填服务商分配给你的附加 IP。能绑定的数量由购买的规格决定，网络配置在实例下次启动时生效。',
            )
          }}
        </p>
        <label class="fw-row">
          <span>{{ t('IP 地址') }}</span>
          <input
            v-model="ipForm.ip"
            class="fm-input"
            :placeholder="t('如 203.0.113.11')"
          />
        </label>
        <label class="fw-row">
          <span>{{ t('掩码位数') }}</span>
          <input
            v-model="ipForm.prefix"
            class="fm-input"
            inputmode="numeric"
            :placeholder="t('选填，如 24')"
          />
        </label>
        <label class="fw-row">
          <span>{{ t('网关') }}</span>
          <input
            v-model="ipForm.gateway"
            class="fm-input"
            :placeholder="t('选填')"
          />
        </label>
        <div class="fw-foot">
          <button class="sc-btn" type="button" @click="ipDialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('绑定') }}
          </button>
        </div>
      </form>
    </ElDialog>

    <ElDialog
      v-model="dialog"
      append-to-body
      :title="t('添加防火墙规则')"
      width="460px"
    >
      <form class="fw" @submit.prevent="submitRule">
        <div class="fw-row">
          <span>{{ t('方向') }}</span>
          <div class="fw-seg">
            <button
              :class="{ on: form.type === 'in' }"
              type="button"
              @click="form.type = 'in'"
            >
              {{ t('入方向') }}
            </button>
            <button
              :class="{ on: form.type === 'out' }"
              type="button"
              @click="form.type = 'out'"
            >
              {{ t('出方向') }}
            </button>
          </div>
        </div>
        <div class="fw-row">
          <span>{{ t('动作') }}</span>
          <div class="fw-seg">
            <button
              v-for="a in ['ACCEPT', 'DROP', 'REJECT']"
              :key="a"
              :class="{ on: form.action === a }"
              type="button"
              @click="form.action = a"
            >
              {{ t(ACTION[a]!.text) }}
            </button>
          </div>
        </div>
        <div class="fw-row">
          <span>{{ t('协议') }}</span>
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
          <span>{{ t('端口') }}</span>
          <input
            v-model="form.dport"
            class="fm-input"
            :placeholder="t('留空表示全部；如 80,443 或 8000:8100')"
          />
        </label>
        <label class="fw-row">
          <span>{{ t('来源地址') }}</span>
          <input
            v-model="form.source"
            class="fm-input"
            :placeholder="t('留空表示任意；如 198.51.100.0/24')"
          />
        </label>
        <label class="fw-row">
          <span>{{ t('备注') }}</span>
          <input
            v-model="form.comment"
            class="fm-input"
            maxlength="60"
            :placeholder="t('选填，方便以后认出这条规则')"
          />
        </label>
        <div class="fw-foot">
          <button class="sc-btn" type="button" @click="dialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('添加规则') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
/* 安全提醒横幅（#110 A13）：颜色用公共的 sc-alert--warn，这里只管图标和链接的摆放 */
.nt-warn {
  flex-wrap: nowrap;
  gap: 10px;
  align-items: flex-start;
}

.nt-warn__icon {
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 16px;
  height: 16px;
  margin-top: 3px;
  font-size: 12px;
  font-weight: 700;
  line-height: 1;
  color: #fff;
  background: #faad14;
  border-radius: 50%;
}

.nt-warn p {
  flex: 1;
  min-width: 0;
  margin: 0;
}

.nt-warn__link {
  flex: none;
  color: hsl(var(--primary));
  white-space: nowrap;
}

.nt-warn__link:hover {
  color: hsl(var(--primary) / 80%);
}

.tb-off td {
  color: hsl(var(--muted-foreground));
}

.fw {
  font-size: 14px;
}

.fw-row {
  display: grid;
  grid-template-columns: 76px minmax(0, 1fr);
  gap: 12px;
  align-items: center;
  margin-bottom: 14px;
}

/* 英文标签比中文长（Source address） */
:global(html[lang^='en'] .fw-row) {
  grid-template-columns: 112px minmax(0, 1fr);
}

.fw-row > span {
  color: var(--sc-text);
}

.fw-seg {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.fw-seg button {
  min-width: 72px;
  padding: 4px 15px;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line);
  border-radius: var(--sc-radius);
  transition:
    color 0.2s,
    border-color 0.2s;
}

.fw-seg button:hover {
  color: hsl(var(--primary) / 80%);
  border-color: hsl(var(--primary) / 80%);
}

/* 选中：只描主色边，不铺底色 */
.fw-seg button.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.fw-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 20px;
}

@media (width <= 640px) {
  /* 横幅：教程链接折到正文下面 */
  .nt-warn {
    flex-wrap: wrap;
  }

  .nt-warn p {
    flex-basis: calc(100% - 26px);
  }

  .nt-warn__link {
    margin-left: 26px;
  }

  .tb-blk > h3 {
    flex-wrap: wrap;
  }

  .fw-row,
  :global(html[lang^='en'] .fw-row) {
    grid-template-columns: 1fr;
    gap: 4px;
  }
}
</style>
