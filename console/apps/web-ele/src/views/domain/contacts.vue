<script lang="ts" setup>
import type { Contact, ContactRegistrar } from '#/api/domain';

import { onMounted, ref } from 'vue';

import { ElMessage, ElMessageBox } from 'element-plus';

import { deleteContact, listContacts, refreshContact } from '#/api/domain';
import { iconUrl } from '#/console/lines';

import { CONTACT_TYPE, contactStatus, fmtTime } from './parts/shared';
import VerifyDialog from './parts/verify-dialog.vue';

import './parts/domain.css';

/**
 * 信息模板（域名持有人）。一个模板是一份持有人资料；
 * 每个注册商各自审核实名，所以每个模板下面按注册商各列一行状态：
 * 在哪个注册商通过，才能在那里注册、转入、过户。
 */
const loading = ref(true);
const list = ref<Contact[]>([]);
const busy = ref<Set<number>>(new Set());

async function load() {
  loading.value = true;
  try {
    list.value = await listContacts();
  } catch {
    list.value = [];
  } finally {
    loading.value = false;
  }
}

function put(next: Contact) {
  if (!next?.id) return load();
  list.value = list.value.map((c) => (c.id === next.id ? next : c));
}

async function withBusy(id: number, fn: () => Promise<void>) {
  busy.value = new Set(busy.value).add(id);
  try {
    await fn();
  } catch {
    /* 已提示 */
  } finally {
    const next = new Set(busy.value);
    next.delete(id);
    busy.value = next;
  }
}

/** 审核中的：立即向注册商问一次结果 */
function refresh(c: Contact) {
  withBusy(c.id, async () => {
    const next = await refreshContact(c.id);
    put(next);
    const waiting = next?.registrars?.some((r) => r.status === 'pending');
    ElMessage[waiting ? 'info' : 'success'](
      waiting ? '注册商还在审核' : '审核结果已更新',
    );
  });
}

async function remove(c: Contact) {
  try {
    await ElMessageBox.confirm(
      `删除信息模板「${c.owner}」？删除后不能恢复，要用得重新建、重新实名。`,
      '删除信息模板',
      { cancelButtonText: '取消', confirmButtonText: '删除', type: 'warning' },
    );
  } catch {
    return;
  }
  withBusy(c.id, async () => {
    await deleteContact(c.id);
    ElMessage.success('信息模板已删除');
    await load();
  });
}

/* ---------- 提交实名 ---------- */
const verifyOpen = ref(false);
const verifyContact = ref<Contact | null>(null);
const verifyRegistrar = ref<ContactRegistrar | null>(null);

function verify(c: Contact, r: ContactRegistrar) {
  verifyContact.value = c;
  verifyRegistrar.value = r;
  verifyOpen.value = true;
}

const canSubmit = (r: ContactRegistrar) =>
  r.status === 'draft' || r.status === 'rejected';

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>信息模板</h1>
      <span class="sc-muted sc-small">域名持有人</span>
      <span class="sp"></span>
      <button class="sc-btn" type="button" @click="load">刷新</button>
      <RouterLink class="sc-btn sc-btn--pri" to="/domain/contacts/new">
        新建信息模板
      </RouterLink>
    </header>

    <section class="sc-card dc-intro">
      <img alt="" :src="iconUrl('icons-feature-6')" />
      <div>
        <b>注册域名要用实名审核通过的信息模板</b>
        <p class="sc-muted sc-small">
          模板是域名持有人的资料。每个注册商各自审核：在哪个注册商通过，才能在那里注册、转入和过户。证件照片只转交注册商，平台不保存。
        </p>
      </div>
    </section>

    <div v-loading="loading" class="dc-body">
      <section v-if="!loading && list.length === 0" class="sc-card pg-empty">
        <img alt="" :src="iconUrl('icons-feature-6')" />
        <p>还没有信息模板</p>
        <p class="sc-small">建一个模板并完成实名，结算域名时就能直接选它。</p>
        <RouterLink class="sc-btn sc-btn--pri" to="/domain/contacts/new">
          新建信息模板
        </RouterLink>
      </section>

      <div v-else class="dc-grid">
        <section v-for="c in list" :key="c.id" class="sc-card dc-card">
          <header class="dc-top">
            <img
              alt=""
              :src="
                iconUrl(
                  c.type === 'enterprise'
                    ? 'icons-product-5'
                    : 'icons-feature-6',
                )
              "
            />
            <div class="dc-who">
              <h2>
                {{ c.owner }}
                <span class="dm-badge dm-badge--no">
                  {{ CONTACT_TYPE[c.type] ?? c.type }}
                </span>
                <span v-if="c.usable" class="dm-badge dm-badge--ok">可用</span>
              </h2>
              <div class="sc-muted sc-small">
                <template v-if="c.alias">{{ c.alias }} · </template>
                证件 {{ c.id_number_masked || '未填' }}
                <template v-if="c.domain_count > 0">
                  · 已用于 {{ c.domain_count }} 个域名</template
                >
              </div>
            </div>
          </header>

          <div class="dc-info">
            <span>联系人 {{ c.contact || c.owner }}</span>
            <span>{{ c.phone }}</span>
            <span>{{ c.email }}</span>
            <span>{{ c.province }} {{ c.city }}</span>
          </div>

          <div class="dc-regs">
            <div class="dc-regs-h">各注册商的实名状态</div>
            <div v-for="r in c.registrars" :key="r.registrar" class="dc-reg">
              <div>
                <b>{{ r.registrar_title || r.registrar }}</b>
                <div class="sc-muted sc-small">
                  <template v-if="r.status === 'rejected' && r.reason">
                    原因：{{ r.reason }}
                  </template>
                  <template v-else-if="r.status === 'approved'">
                    {{ fmtTime(r.reviewed_at) }} 通过
                  </template>
                  <template v-else-if="r.status === 'pending'">
                    {{ fmtTime(r.submitted_at) }} 提交
                  </template>
                  <template v-else>
                    {{ r.need_documents ? '要传证件照片' : '只核对证件号' }}
                  </template>
                </div>
              </div>
              <span
                class="sc-tag"
                :class="`sc-tag--${contactStatus(r.status).kind}`"
              >
                {{ contactStatus(r.status).text }}
              </span>
              <button
                v-if="canSubmit(r)"
                class="sc-btn sc-btn--sm"
                :class="{ 'sc-btn--pri': r.status === 'draft' }"
                type="button"
                @click="verify(c, r)"
              >
                {{ r.status === 'rejected' ? '重新提交' : '提交实名' }}
              </button>
              <button
                v-else-if="r.status === 'pending'"
                class="sc-btn sc-btn--sm"
                :disabled="busy.has(c.id)"
                type="button"
                @click="refresh(c)"
              >
                查结果
              </button>
              <span v-else class="dc-reg-sp"></span>
            </div>
            <p v-if="c.registrars.length === 0" class="sc-muted sc-small">
              现在没有启用的注册商。
            </p>
          </div>

          <footer class="dc-foot">
            <span class="sc-muted sc-small">
              {{
                c.locked
                  ? '提交过实名：持有人和证件不能再改'
                  : '还没有提交过实名'
              }}
            </span>
            <span class="sp"></span>
            <RouterLink class="sc-link" :to="`/domain/contacts/${c.id}`">
              修改
            </RouterLink>
            <button
              class="sc-link"
              :disabled="busy.has(c.id) || c.domain_count > 0"
              :title="c.domain_count > 0 ? '有域名在用，不能删除' : ''"
              type="button"
              @click="remove(c)"
            >
              删除
            </button>
          </footer>
        </section>
      </div>
    </div>

    <VerifyDialog
      v-model="verifyOpen"
      :contact="verifyContact"
      :registrar="verifyRegistrar"
      @done="put"
    />
  </div>
</template>

<style scoped>
.dc-intro {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 14px 16px;
  margin-bottom: 12px;
  background: linear-gradient(
    100deg,
    hsl(var(--card)) 0 55%,
    hsl(var(--primary) / 9%) 100%
  );
}

.dc-intro img {
  flex: none;
  width: 48px;
  height: 48px;
  object-fit: contain;
}

.dc-intro b {
  font-weight: 600;
}

.dc-body {
  min-height: 200px;
}

.dc-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(420px, 1fr));
  gap: 12px;
  align-items: start;
}

.dc-card {
  display: flex;
  flex-direction: column;
  min-width: 0;
}

.dc-top {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 14px 16px 10px;
}

.dc-top img {
  flex: none;
  width: 44px;
  height: 44px;
  object-fit: contain;
}

.dc-who {
  min-width: 0;
}

.dc-who h2 {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  font-size: 15px;
  font-weight: 600;
  word-break: break-all;
}

.dc-who h2 .dm-badge {
  font-weight: 400;
}

.dc-info {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 16px;
  padding: 0 16px 12px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.dc-regs {
  padding: 10px 16px 6px;
  background: hsl(var(--muted) / 35%);
  border-top: 1px solid hsl(var(--border) / 60%);
}

.dc-regs-h {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.dc-reg {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 8px 0;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.dc-regs-h + .dc-reg {
  border-top: 0;
}

.dc-reg > div:first-child {
  flex: 1;
  min-width: 0;
}

.dc-reg b {
  font-weight: 600;
}

.dc-reg .sc-btn,
.dc-reg-sp {
  flex: none;
  justify-content: center;
  min-width: 76px;
}

.dc-foot {
  display: flex;
  gap: 14px;
  align-items: center;
  padding: 10px 16px;
  border-top: 1px solid hsl(var(--border) / 60%);
}

.dc-foot .sp {
  flex: 1;
}

@media (width <= 640px) {
  .dc-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .dc-reg {
    flex-wrap: wrap;
  }

  .dc-reg-sp {
    display: none;
  }
}
</style>
