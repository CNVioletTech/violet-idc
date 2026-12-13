<script lang="ts" setup>
import type { PrefItem } from '#/api/account';

import { onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import {
  getMyRole,
  getNotifyLocale,
  getNotifyPrefs,
  saveNotifyLocale,
  saveNotifyPrefs,
} from '#/api/account';
import { t } from '#/console/i18n';
import { useTabPage } from '#/console/tab-cache';

/**
 * 消息接收设置：哪些事情要通知、通过哪些方式通知、通知用什么语言。改一项存一项。
 * 这份设置是整个账号共用的（主账号和子账号看到的是同一份），所以只有主账号和管理员能改。
 *
 * 通知项的名字（label）是后端给的，不翻。
 */
const loading = ref(true);
const channels = ref<PrefItem[]>([]);
const events = ref<PrefItem[]>([]);
const canEdit = ref(true);
const saving = ref('');

/**
 * 通知语言：邮件、短信、站内信用的语言（后端 GET / PUT /v1/locale，整个账号共用）。
 * 和界面语言是两回事：界面语言记在浏览器里，在顶栏右上角切。
 * 语言的名字用它自己的写法（English 不翻成「英语」），后端以后加了别的语言就显示代号。
 */
const LANG_NAME: Record<string, string> = { en: 'English', zh: '简体中文' };
const langs = ref<string[]>([]);
const lang = ref('');
const langSaving = ref(false);

async function pickLang(next: string) {
  if (!canEdit.value || langSaving.value || next === lang.value) return;
  const before = lang.value;
  langSaving.value = true;
  lang.value = next;
  try {
    await saveNotifyLocale(next);
    ElMessage.success(
      t('通知语言已改为 {name}', { name: LANG_NAME[next] ?? next }),
    );
  } catch {
    lang.value = before;
  } finally {
    langSaving.value = false;
  }
}

async function toggle(item: PrefItem) {
  if (!canEdit.value || saving.value) return;
  const next = !item.enabled;
  saving.value = item.key;
  item.enabled = next;
  try {
    await saveNotifyPrefs({ [item.key]: next });
    ElMessage.success(
      next
        ? t('{label}：已开启', { label: item.label })
        : t('{label}：已关闭', { label: item.label }),
    );
  } catch {
    item.enabled = !next;
  } finally {
    saving.value = '';
  }
}

/** 取一遍设置。切回页签时也调（不转圈）：别的子账号可能改过，正在存的那一下不打断 */
async function load() {
  const [p, r, l] = await Promise.allSettled([
    getNotifyPrefs(),
    getMyRole(),
    getNotifyLocale(),
  ]);
  if (p.status === 'fulfilled' && !saving.value) {
    channels.value = p.value.channels;
    events.value = p.value.events;
  }
  if (l.status === 'fulfilled' && !langSaving.value) {
    langs.value = l.value.available;
    lang.value = l.value.locale;
  }
  const role = r.status === 'fulfilled' ? r.value : 'owner';
  canEdit.value = role === 'owner' || role === 'admin';
  loading.value = false;
}

onMounted(load);
useTabPage(load);
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head">
      <h1>{{ t('消息接收设置') }}</h1>
    </header>

    <p v-if="!canEdit" class="sc-alert sc-alert--warn">
      {{ t('这份设置整个账号共用，你的角色只能查看，请联系主账号修改。') }}
    </p>

    <section class="sc-card pg-sec">
      <h2>{{ t('接收方式') }}</h2>
      <div v-if="channels.length > 0">
        <div v-for="c in channels" :key="c.key" class="st-row">
          <div>
            <b>{{ c.label }}</b>
          </div>
          <button
            :aria-checked="c.enabled"
            :aria-label="c.label"
            class="sc-switch"
            :class="{ on: c.enabled }"
            :disabled="!canEdit || saving === c.key"
            role="switch"
            type="button"
            @click="toggle(c)"
          ></button>
        </div>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{ t('平台还没有开通任何通知方式。') }}
      </p>
    </section>

    <section class="sc-card pg-sec">
      <h2>{{ t('通知哪些事情') }}</h2>
      <div v-if="events.length > 0">
        <div v-for="e in events" :key="e.key" class="st-row">
          <div>
            <b>{{ e.label }}</b>
          </div>
          <button
            :aria-checked="e.enabled"
            :aria-label="e.label"
            class="sc-switch"
            :class="{ on: e.enabled }"
            :disabled="!canEdit || saving === e.key"
            role="switch"
            type="button"
            @click="toggle(e)"
          ></button>
        </div>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{ t('没有可设置的通知项。') }}
      </p>
    </section>

    <section v-if="langs.length > 0" class="sc-card pg-sec">
      <h2>{{ t('通知语言') }}</h2>
      <div class="st-row">
        <div>
          <b>{{ t('邮件、短信、站内信用的语言') }}</b>
          <div class="st-desc">
            {{
              t(
                '整个账号共用，主账号和子账号收到的通知都按这里选的语言发。界面语言在顶栏右上角切换，和这里互不影响。',
              )
            }}
          </div>
        </div>
        <div class="fm-seg nt-langs" role="radiogroup">
          <button
            v-for="code in langs"
            :key="code"
            :aria-checked="lang === code"
            :class="{ on: lang === code }"
            :disabled="!canEdit || langSaving"
            role="radio"
            type="button"
            @click="pickLang(code)"
          >
            {{ LANG_NAME[code] ?? code }}
          </button>
        </div>
      </div>
    </section>

    <p class="sc-muted sc-small">
      {{
        t(
          '通知发到「基本信息」里的联系手机和联系邮箱。到期和欠费提醒建议保持开启，关掉后服务到期不会再提醒。',
        )
      }}
    </p>
  </div>
</template>

<style scoped>
.nt-langs {
  flex: none;
}

.nt-langs button:disabled {
  cursor: not-allowed;
  opacity: 0.6;
}
</style>
