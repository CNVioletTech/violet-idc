<script lang="ts" setup>
import type { DnsRecord, Domain } from '#/api/domain';

import { computed, onDeactivated, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  addRecord,
  deleteRecord,
  listRecords,
  RECORD_TYPES,
  updateRecord,
} from '#/api/domain';
import { t } from '#/console/i18n';

/**
 * 解析记录：管理的是注册商自带的免费解析，平台自己不做 DNS。
 * 注册商不支持时这个页签不出现（由详情页按 features.dns 决定）。
 * 域名改用自定义 DNS 后，这里的记录还在，但不生效——页面上要说清楚。
 */
const props = defineProps<{ domain: Domain }>();

const loading = ref(true);
const rows = ref<DnsRecord[]>([]);
const failed = ref(false);

async function load() {
  loading.value = true;
  failed.value = false;
  try {
    rows.value = await listRecords(props.domain.id);
  } catch {
    rows.value = [];
    failed.value = true;
  } finally {
    loading.value = false;
  }
}

/* ---------- 新增 / 修改 ---------- */
const open = ref(false);
const saving = ref(false);
const editing = ref('');
const form = reactive({
  host: '@',
  priority: 10,
  ttl: 600,
  type: 'A',
  value: '',
});
const error = ref('');

const VALUE_HINT: Record<string, string> = {
  A: 'IPv4 地址，如 198.51.100.10',
  AAAA: 'IPv6 地址，如 2001:db8::10',
  CAA: '如 0 issue "letsencrypt.org"',
  CNAME: '另一个域名，如 www.example.com',
  MX: '邮件服务器的主机名，如 mx.example.com',
  NS: 'DNS 服务器的主机名，如 ns1.example.com',
  SRV: '权重 端口 目标，如 5 5060 sip.example.com',
  TXT: '任意文本，如 v=spf1 include:example.com ~all',
};
const needPriority = computed(() => form.type === 'MX' || form.type === 'SRV');

function openAdd() {
  editing.value = '';
  Object.assign(form, {
    host: '@',
    priority: 10,
    ttl: 600,
    type: 'A',
    value: '',
  });
  error.value = '';
  open.value = true;
}

function openEdit(r: DnsRecord) {
  editing.value = r.id;
  Object.assign(form, {
    host: r.host,
    priority: r.priority ?? 0,
    ttl: r.ttl ?? 600,
    type: r.type,
    value: r.value,
  });
  error.value = '';
  open.value = true;
}

const IPV4 =
  /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)$/;

/** 提交前先查最容易填错的几样；更细的规则以后端和注册商为准 */
function check() {
  const value = form.value.trim();
  if (!form.host.trim()) return t('主机记录不能空着，根域名填 @');
  if (!value) return t('记录值不能空着');
  if (form.type === 'A' && !IPV4.test(value)) return t('A 记录要填 IPv4 地址');
  if (form.type === 'AAAA' && !value.includes(':'))
    return t('AAAA 记录要填 IPv6 地址');
  const ttl = Number(form.ttl);
  if (!Number.isInteger(ttl) || (ttl !== 0 && (ttl < 60 || ttl > 86_400)))
    return t('TTL 填 60 到 86400 之间的整数，0 表示用注册商的默认值');
  if (needPriority.value) {
    const p = Number(form.priority);
    if (!Number.isInteger(p) || p < 0 || p > 65_535)
      return t('优先级填 0 到 65535 之间的整数');
  }
  return '';
}

async function save() {
  error.value = check();
  if (error.value) return;
  const body = {
    host: form.host.trim(),
    priority: needPriority.value ? Number(form.priority) : 0,
    ttl: Number(form.ttl),
    type: form.type,
    value: form.value.trim(),
  };
  saving.value = true;
  try {
    await (editing.value
      ? updateRecord(props.domain.id, { ...body, id: editing.value })
      : addRecord(props.domain.id, body));
    ElMessage.success(editing.value ? t('记录已修改') : t('记录已添加'));
    open.value = false;
    await load();
  } catch {
    /* 校验不过或注册商拒绝的原因已由请求层提示 */
  } finally {
    saving.value = false;
  }
}

async function remove(r: DnsRecord) {
  try {
    await ElMessageBox.confirm(
      t('删除 {type} 记录「{host}」？删除后这条解析马上失效。', {
        host: r.host,
        type: r.type,
      }),
      t('删除解析记录'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('删除'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  try {
    await deleteRecord(props.domain.id, r.id);
    ElMessage.success(t('记录已删除'));
    await load();
  } catch {
    /* 已提示 */
  }
}

// 详情页被页签缓存到后台时：开着的弹窗收起来（弹窗挂在页面外面，不关会盖在别的页面上）
onDeactivated(() => {
  open.value = false;
});

onMounted(load);
</script>

<template>
  <div>
    <p
      v-if="domain.dns_mode === 'custom'"
      class="dm-note dm-note--warn rt-note"
    >
      {{
        t(
          '这个域名现在用的是自定义 DNS 服务器，下面的记录不生效。要用这里的解析，先把 DNS 服务器改回注册商默认。',
        )
      }}
    </p>
    <div v-loading="loading" class="tb-blk">
      <h3>
        {{ t('解析记录') }}
        <span>
          {{
            t('{registrar}提供的解析', { registrar: domain.registrar_title })
          }}
          <button class="sc-btn sc-btn--sm" type="button" @click="load">
            {{ t('刷新') }}
          </button>
          <button
            class="sc-btn sc-btn--sm sc-btn--pri"
            type="button"
            @click="openAdd"
          >
            {{ t('添加记录') }}
          </button>
        </span>
      </h3>
      <div v-if="rows.length > 0" class="tb-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('主机记录') }}</th>
              <th>{{ t('类型') }}</th>
              <th>{{ t('记录值') }}</th>
              <th>TTL</th>
              <th>{{ t('优先级') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="r in rows" :key="r.id">
              <td class="c-main">
                <b class="sc-mono">{{ r.host }}</b>
              </td>
              <td class="c-state">
                <span class="dm-badge dm-badge--no">{{ r.type }}</span>
              </td>
              <td class="sc-mono rt-value" :data-label="t('记录值')">
                <span>{{ r.value }}</span>
              </td>
              <td data-label="TTL">
                <span>
                  {{ r.ttl ? t('{n} 秒', { n: r.ttl }) : t('默认') }}
                </span>
              </td>
              <td :data-label="t('优先级')">
                <span>
                  {{ r.type === 'MX' || r.type === 'SRV' ? r.priority : '—' }}
                </span>
              </td>
              <td class="c-ops">
                <div class="tb-acts">
                  <button class="sc-link" type="button" @click="openEdit(r)">
                    {{ t('修改') }}
                  </button>
                  <button class="sc-link" type="button" @click="remove(r)">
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
          failed
            ? t('解析记录没有取到，点右上角「刷新」再试。')
            : t('还没有解析记录。添加一条 A 记录，把域名指到你的服务器。')
        }}
      </p>
    </div>

    <ElDialog
      v-model="open"
      append-to-body
      :title="editing ? t('修改解析记录') : t('添加解析记录')"
      width="520px"
    >
      <form class="rt-form" @submit.prevent="save">
        <div class="fm-row">
          <label for="rt-type">{{ t('类型') }}</label>
          <select id="rt-type" v-model="form.type" class="fm-input">
            <option v-for="rt in RECORD_TYPES" :key="rt" :value="rt">
              {{ rt }}
            </option>
          </select>
        </div>
        <div class="fm-row">
          <label for="rt-host">{{ t('主机记录') }}</label>
          <div>
            <input
              id="rt-host"
              v-model="form.host"
              autocomplete="off"
              class="fm-input"
              placeholder="@"
              spellcheck="false"
            />
            <p class="fm-hint">
              {{
                t(
                  '@ 表示 {name} 本身，www 表示 www.{name}，* 表示所有子域名。',
                  {
                    name: domain.unicode_name,
                  },
                )
              }}
            </p>
          </div>
        </div>
        <div class="fm-row">
          <label for="rt-value">{{ t('记录值') }}</label>
          <div>
            <input
              id="rt-value"
              v-model="form.value"
              autocomplete="off"
              class="fm-input"
              :placeholder="t(VALUE_HINT[form.type] ?? '')"
              spellcheck="false"
            />
          </div>
        </div>
        <div v-if="needPriority" class="fm-row">
          <label for="rt-pri">{{ t('优先级') }}</label>
          <div>
            <input
              id="rt-pri"
              v-model="form.priority"
              class="fm-input"
              inputmode="numeric"
            />
            <p class="fm-hint">{{ t('数字越小越优先，0 到 65535。') }}</p>
          </div>
        </div>
        <div class="fm-row">
          <label for="rt-ttl">{{ t('TTL（秒）') }}</label>
          <div>
            <input
              id="rt-ttl"
              v-model="form.ttl"
              class="fm-input"
              inputmode="numeric"
            />
            <p class="fm-hint">
              {{ t('60 到 86400，填 0 用注册商的默认值。') }}
            </p>
          </div>
        </div>
        <p v-if="error" class="fm-err">{{ error }}</p>
        <div class="dm-foot">
          <button class="sc-btn" type="button" @click="open = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="saving" type="submit">
            {{ t('保存') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
.rt-note {
  margin-bottom: 12px;
}

.rt-value {
  max-width: 420px;
  word-break: break-all;
}

.rt-form .fm-row {
  grid-template-columns: 84px minmax(0, 1fr);
}

@media (width <= 640px) {
  .rt-form .fm-row {
    grid-template-columns: 1fr;
  }

  .rt-value {
    max-width: none;
  }
}
</style>
