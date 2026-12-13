<script lang="ts" setup>
import type { ResellerInfo, ResellerKey } from '#/api/partner';

import { computed, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

import {
  applyReseller,
  createResellerKey,
  createZjmfKeypair,
  deleteResellerKey,
  getReseller,
  getZjmfInfo,
  listResellerKeys,
  rotateResellerSecret,
} from '#/api/partner';
import { locale, t } from '#/console/i18n';
import { iconUrl } from '#/console/lines';
import { useTabPage } from '#/console/tab-cache';
import { fmtDate } from '#/views/instance/parts/shared';

/**
 * 代理商中心（商业版）：申请成为代理商 → 审核 → 通过后看等级和折扣、管理开放供货接口的 API 密钥、
 * 拿魔方（v10）对接要填的几样。
 * 2026-12 从借用的旧后台页（adm/views/market/reseller）重写成用户端写法，功能一比一。
 *
 * 资格状态：0 没申请过 1 审核中 2 已通过 3 被驳回 4 已停用；-1 是还没取到 / 取不到。
 */
const my = ref<ResellerInfo>({ status: -1 });
const loaded = ref(false);
/** 被驳回后点了「重新申请」：先看表单，切回页签时悄悄重取不把它冲回「被驳回」 */
const reapplying = ref(false);
const status = computed(() => (reapplying.value ? 0 : my.value.status));

const form = reactive({
  company_name: '',
  contact: '',
  description: '',
  phone: '',
});
const applying = ref(false);

const keys = ref<ResellerKey[]>([]);
const keyName = ref('');
const creating = ref(false);
const removing = ref(0);

async function loadKeys() {
  try {
    keys.value = await listResellerKeys();
  } catch {
    /* 留着原来的 */
  }
}

async function load() {
  try {
    const d = await getReseller();
    if (d) my.value = d;
    if (my.value.status === 2) loadKeys();
  } catch {
    /* 取不到：显示「暂时无法获取」（第一次）或留着原来的（切回页签时） */
  } finally {
    loaded.value = true;
  }
}

// 页签缓存：切回来时悄悄重取资格和密钥；填了一半的申请表、开着的弹窗不动
useTabPage(load);

async function apply() {
  applying.value = true;
  try {
    await applyReseller({ ...form });
    ElMessage.success(t('申请已提交'));
    reapplying.value = false;
    await load();
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    applying.value = false;
  }
}

/** 折扣怎么说：中文「8.5 折」，英文「15% off」 */
const discountText = computed(() => {
  const d = Number(my.value.discount);
  if (!d) return '';
  const n =
    locale.value === 'en'
      ? String(Math.round((1 - d) * 1000) / 10)
      : (d * 10).toFixed(1);
  return t('采购享 {n} 折', { n });
});

/* ---------- API 密钥 ---------- */

const secretOpen = ref(false);
const newKey = reactive({ key_id: '', secret: '' });

async function createKey() {
  creating.value = true;
  try {
    const d = await createResellerKey(keyName.value);
    newKey.key_id = d?.key_id ?? '';
    newKey.secret = d?.secret ?? '';
    secretOpen.value = true;
    keyName.value = '';
    loadKeys();
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    creating.value = false;
  }
}

async function removeKey(k: ResellerKey) {
  try {
    await ElMessageBox.confirm(
      t('删除后使用该密钥的对接立即失效，确认？'),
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
  removing.value = k.id;
  try {
    await deleteResellerKey(k.id);
    ElMessage.success(t('已删除'));
    loadKeys();
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    removing.value = 0;
  }
}

function copy(text: string) {
  navigator.clipboard
    ?.writeText(text)
    .then(() => ElMessage.success(t('已复制')))
    .catch(() => ElMessage.warning(t('复制失败，请手动选择复制')));
}

/* ---------- 魔方 v10 对接 ---------- */

const zjmfOpen = ref(false);
const zjmfKey = ref<null | ResellerKey>(null);
const zjmf = reactive({
  has_keypair: false,
  key_created_at: '',
  key_id: '',
  supplier_url: '',
  username: '',
});
const zjmfSecret = ref('');
const zjmfPrivateKey = ref('');
const rotating = ref(false);
const generating = ref(false);

async function openZjmf(k: ResellerKey) {
  zjmfKey.value = k;
  zjmfSecret.value = '';
  zjmfPrivateKey.value = '';
  try {
    const d = await getZjmfInfo(k.id);
    zjmf.has_keypair = !!d?.has_keypair;
    zjmf.key_created_at = d?.key_created_at ?? '';
    zjmf.key_id = d?.key_id ?? '';
    zjmf.supplier_url = d?.supplier_url ?? '';
    zjmf.username = d?.username ?? '';
    zjmfOpen.value = true;
  } catch {
    /* 失败原因已由请求层提示 */
  }
}

async function rotateSecret() {
  if (!zjmfKey.value) return;
  try {
    await ElMessageBox.confirm(
      t('重置后旧 Secret 立即失效，所有用它的对接都要改，确认？'),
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
  rotating.value = true;
  try {
    const d = await rotateResellerSecret(zjmfKey.value.id);
    zjmfSecret.value = d?.secret ?? '';
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    rotating.value = false;
  }
}

async function genKeypair() {
  if (!zjmfKey.value) return;
  generating.value = true;
  try {
    const d = await createZjmfKeypair(zjmfKey.value.id);
    zjmfPrivateKey.value = d?.private_key ?? '';
    zjmf.has_keypair = true;
    zjmf.key_created_at = t('刚刚');
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    generating.value = false;
  }
}

onMounted(load);
</script>

<template>
  <div class="pg">
    <header class="pg-head">
      <h1>{{ t('代理商中心') }}</h1>
    </header>

    <!-- 资格：没取回前不落到任何一种状态，免得闪一下 -->
    <section v-loading="!loaded" class="sc-card rs-card">
      <template v-if="!loaded">
        <div class="rs-wait"></div>
      </template>

      <!-- 没申请过（或被驳回后重新申请）：申请表 -->
      <template v-else-if="status === 0">
        <p class="sc-alert">
          {{
            t(
              '成为代理商，享受采购折扣，并可通过开放 API 对接你自己的销售系统进行分销',
            )
          }}
        </p>
        <form class="rs-form" @submit.prevent="apply">
          <div class="fm-row">
            <label for="rs-company">{{ t('公司名称') }}</label>
            <input
              id="rs-company"
              v-model="form.company_name"
              class="fm-input"
            />
          </div>
          <div class="fm-row">
            <label for="rs-contact">{{ t('联系人') }}</label>
            <input id="rs-contact" v-model="form.contact" class="fm-input" />
          </div>
          <div class="fm-row">
            <label for="rs-phone">{{ t('联系电话') }}</label>
            <input id="rs-phone" v-model="form.phone" class="fm-input" />
          </div>
          <div class="fm-row">
            <label for="rs-desc">{{ t('业务说明') }}</label>
            <textarea
              id="rs-desc"
              v-model="form.description"
              class="fm-input"
              :placeholder="t('简述你的分销业务/渠道')"
              rows="3"
            ></textarea>
          </div>
          <div class="fm-row">
            <span></span>
            <div>
              <button
                class="sc-btn sc-btn--pri"
                :disabled="applying"
                type="submit"
              >
                {{ t('提交申请') }}
              </button>
            </div>
          </div>
        </form>
      </template>

      <template v-else-if="status === 1">
        <div class="pg-empty rs-result">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <p class="rs-title">{{ t('申请审核中') }}</p>
          <p class="sc-small">{{ t('平台将尽快审核你的代理申请') }}</p>
        </div>
      </template>

      <template v-else-if="status === 3">
        <div class="pg-empty rs-result">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <p class="rs-title rs-title--warn">{{ t('申请被驳回') }}</p>
          <p v-if="my.reject_reason" class="sc-small">
            {{ my.reject_reason }}
          </p>
          <button
            class="sc-btn sc-btn--pri"
            type="button"
            @click="reapplying = true"
          >
            {{ t('重新申请') }}
          </button>
        </div>
      </template>

      <template v-else-if="status === 4">
        <div class="pg-empty rs-result">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <p class="rs-title rs-title--err">{{ t('代理资格已停用') }}</p>
          <p class="sc-small">{{ t('如有疑问请提交工单联系平台') }}</p>
        </div>
      </template>

      <!-- 已通过：等级、折扣、编号 -->
      <template v-else-if="status === 2">
        <div class="rs-row">
          <span class="sc-hint sc-hint--soon rs-level">
            {{ t('{level}代理', { level: my.level_name ?? '' }) }}
          </span>
          <span v-if="discountText" class="rs-discount">
            {{ discountText }}
          </span>
          <span class="rs-no">
            {{ t('代理编号 {no}', { no: my.reseller_no ?? '' }) }}
          </span>
        </div>
        <p class="rs-note">
          {{
            t(
              '所有订购/续费自动按代理价计费；可创建 API密钥，用你自己的系统对接供货接口分销',
            )
          }}
        </p>
      </template>

      <template v-else>
        <div class="pg-empty rs-result">
          <img :src="iconUrl('icons-promo-6')" alt="" />
          <p>{{ t('暂时无法获取代理资格信息，请稍后重试') }}</p>
        </div>
      </template>
    </section>

    <!-- API 密钥：通过了才有 -->
    <section v-if="loaded && status === 2" class="sc-card pg-card rs-keys">
      <h2 class="rs-h">{{ t('API 密钥（开放供货接口）') }}</h2>
      <form class="rs-new" @submit.prevent="createKey">
        <input
          v-model="keyName"
          :aria-label="t('密钥用途备注')"
          class="fm-input"
          :placeholder="t('密钥用途备注')"
        />
        <button class="sc-btn sc-btn--pri" :disabled="creating" type="submit">
          {{ t('创建密钥') }}
        </button>
        <span class="sc-muted sc-small">
          {{ t('最多 5 个；对接文档可提交工单向平台索取') }}
        </span>
      </form>

      <div v-if="keys.length > 0" class="pg-scroll">
        <table class="sc-table sc-cards" style="min-width: 760px">
          <thead>
            <tr>
              <th>Key ID</th>
              <th>{{ t('备注') }}</th>
              <th>{{ t('最后使用') }}</th>
              <th>{{ t('创建时间') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="k in keys" :key="k.id">
              <td class="sc-mono c-main">{{ k.key_id }}</td>
              <td :data-label="t('备注')">
                <span>{{ k.name || '-' }}</span>
              </td>
              <td :data-label="t('最后使用')">
                <span>{{ fmtDate(k.last_used_at, true) || '-' }}</span>
              </td>
              <td :data-label="t('创建时间')">
                <span>{{ fmtDate(k.created_at, true) || '-' }}</span>
              </td>
              <td class="c-ops">
                <div class="pg-acts">
                  <button class="sc-link" type="button" @click="openZjmf(k)">
                    {{ t('魔方对接') }}
                  </button>
                  <button
                    class="sc-link rs-danger"
                    :disabled="removing === k.id"
                    type="button"
                    @click="removeKey(k)"
                  >
                    {{ t('删除') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <div v-else class="pg-empty">
        <img :src="iconUrl('icons-feature-6')" alt="" />
        <p>{{ t('还没有密钥，创建后即可用自己的系统调用供货接口') }}</p>
      </div>
    </section>

    <!-- 新密钥只显示这一次 -->
    <ElDialog
      v-model="secretOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="t('密钥创建成功（仅展示一次）')"
      width="560px"
    >
      <p class="sc-alert sc-alert--warn">
        {{ t('secret 只展示这一次，请立即复制保存；丢失只能删除重建') }}
      </p>
      <div class="fm-row rs-kv">
        <span class="fm-label">Key ID</span>
        <input class="fm-input sc-mono" readonly :value="newKey.key_id" />
      </div>
      <div class="fm-row rs-kv">
        <span class="fm-label">Secret</span>
        <textarea
          class="fm-input sc-mono"
          readonly
          rows="2"
          :value="newKey.secret"
        ></textarea>
      </div>
      <template #footer>
        <div class="fm-foot">
          <button
            class="sc-btn sc-btn--pri"
            type="button"
            @click="copy(newKey.secret)"
          >
            {{ t('复制 Secret') }}
          </button>
          <button class="sc-btn" type="button" @click="secretOpen = false">
            {{ t('我已保存') }}
          </button>
        </div>
      </template>
    </ElDialog>

    <!-- 魔方 v10 对接：供应商地址、用户名、密码 / Token、回推用的密钥对 -->
    <ElDialog
      v-model="zjmfOpen"
      append-to-body
      :close-on-click-modal="false"
      :title="t('对接魔方业务管理系统（v10）')"
      width="640px"
    >
      <p class="rs-tip">
        {{
          t(
            '在你的魔方后台「供应商」里新增一条，类型选默认（魔方 v10），按下面填写；导入产品后即可转售，无需安装模块',
          )
        }}
      </p>
      <div class="fm-row rs-kv rs-kv--wide">
        <span class="fm-label">{{ t('供应商地址') }}</span>
        <div class="rs-line">
          <input class="fm-input sc-mono" readonly :value="zjmf.supplier_url" />
          <button class="sc-btn" type="button" @click="copy(zjmf.supplier_url)">
            {{ t('复制') }}
          </button>
        </div>
      </div>
      <div class="fm-row rs-kv rs-kv--wide">
        <span class="fm-label">{{ t('用户名') }}</span>
        <input class="fm-input sc-mono" readonly :value="zjmf.username" />
      </div>
      <div class="fm-row rs-kv rs-kv--wide">
        <span class="fm-label">{{ t('密码/Token') }}</span>
        <div>
          <div class="rs-inline">
            <span>{{
              t('填创建密钥时保存的 Secret（Key ID：{id}）', {
                id: zjmf.key_id,
              })
            }}</span>
            <button
              class="sc-btn sc-btn--sm"
              :disabled="rotating"
              type="button"
              @click="rotateSecret"
            >
              {{ t('丢了？重置 Secret') }}
            </button>
          </div>
          <template v-if="zjmfSecret">
            <div class="rs-line rs-gap">
              <input class="fm-input sc-mono" readonly :value="zjmfSecret" />
              <button class="sc-btn" type="button" @click="copy(zjmfSecret)">
                {{ t('复制') }}
              </button>
            </div>
            <p class="fm-hint rs-warn">
              {{
                t('新 Secret 只展示这一次，请立即复制到魔方供应商的密码/Token')
              }}
            </p>
          </template>
        </div>
      </div>
      <div class="fm-row rs-kv rs-kv--wide">
        <span class="fm-label">{{ t('Secret 密钥') }}</span>
        <div>
          <div class="rs-inline">
            <span v-if="zjmf.has_keypair" class="sc-hint sc-hint--auto">
              {{ t('已生成') }} {{ zjmf.key_created_at }}
            </span>
            <span v-else class="sc-hint sc-hint--plain">{{ t('未生成') }}</span>
            <button
              class="sc-btn sc-btn--sm sc-btn--pri"
              :disabled="generating"
              type="button"
              @click="genKeypair"
            >
              {{ zjmf.has_keypair ? t('重新生成') : t('生成密钥对') }}
            </button>
          </div>
          <p class="fm-hint">
            {{
              t(
                '平台用它把开通结果、到期日、暂停/删除主动回推给你的魔方；私钥只展示一次，填进魔方供应商的「secret」。重新生成后旧私钥失效',
              )
            }}
          </p>
          <textarea
            v-if="zjmfPrivateKey"
            class="fm-input sc-mono rs-gap"
            readonly
            rows="6"
            :value="zjmfPrivateKey"
          ></textarea>
        </div>
      </div>
      <template #footer>
        <div class="fm-foot">
          <button
            v-if="zjmfPrivateKey"
            class="sc-btn sc-btn--pri"
            type="button"
            @click="copy(zjmfPrivateKey)"
          >
            {{ t('复制私钥') }}
          </button>
          <button class="sc-btn" type="button" @click="zjmfOpen = false">
            {{ t('关闭') }}
          </button>
        </div>
      </template>
    </ElDialog>
  </div>
</template>

<style scoped>
.rs-card {
  padding: 24px;
  margin-bottom: 16px;
}

.rs-wait {
  min-height: 120px;
}

.rs-form {
  max-width: 560px;
  margin-top: 4px;
}

.rs-form textarea,
.rs-kv textarea {
  resize: vertical;
}

.rs-result {
  padding: 32px 16px;
}

.rs-title {
  font-size: 16px;
  font-weight: 600;
  color: var(--sc-text);
}

.rs-title--warn {
  color: var(--sc-warn);
}

.rs-title--err {
  color: var(--sc-err);
}

.rs-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 14px;
  align-items: center;
}

.rs-level {
  padding: 2px 10px;
  font-size: 14px;
  font-weight: 600;
}

.rs-discount {
  font-weight: 600;
  color: var(--sc-ok);
}

.rs-no {
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.rs-note {
  margin-top: 8px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.rs-h {
  padding: 16px 24px 0;
  font-size: 16px;
  font-weight: 600;
  line-height: 24px;
}

.rs-new {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  align-items: center;
  padding: 16px 24px;
}

.rs-new input {
  width: 220px;
  max-width: 100%;
}

.rs-danger:not(:disabled) {
  color: #ff4d4f;
}

/* ---- 弹窗里（弹窗挂在 body 上，scoped 样式照样带得到） ---- */
.rs-tip {
  margin-bottom: 14px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.rs-kv {
  grid-template-columns: 72px minmax(0, 1fr);
}

.rs-kv--wide {
  grid-template-columns: 96px minmax(0, 1fr);
}

:global(html[lang^='en'] .rs-kv--wide) {
  grid-template-columns: 128px minmax(0, 1fr);
}

.rs-line {
  display: flex;
  gap: 8px;
}

.rs-line input {
  flex: 1;
  min-width: 0;
}

.rs-inline {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 10px;
  align-items: center;
  min-height: 32px;
  font-size: 13px;
}

.rs-gap {
  margin-top: 8px;
}

.rs-warn {
  color: var(--sc-warn);
}

@media (width <= 640px) {
  .rs-card {
    padding: 16px;
  }

  .rs-h {
    padding: 12px 16px 0;
  }

  .rs-new {
    padding: 12px 16px;
  }

  .rs-new input {
    flex: 1;
    width: auto;
    min-width: 0;
  }

  .rs-kv,
  .rs-kv--wide,
  :global(html[lang^='en'] .rs-kv--wide) {
    grid-template-columns: 1fr;
  }
}
</style>
