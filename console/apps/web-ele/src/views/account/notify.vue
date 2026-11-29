<script lang="ts" setup>
import type { PrefItem } from '#/api/account';

import { onMounted, ref } from 'vue';

import { ElMessage } from 'element-plus';

import { getMyRole, getNotifyPrefs, saveNotifyPrefs } from '#/api/account';

/**
 * 消息接收设置：哪些事情要通知、通过哪些方式通知。改一项存一项。
 * 这份设置是整个账号共用的（主账号和子账号看到的是同一份），所以只有主账号和管理员能改。
 */
const loading = ref(true);
const channels = ref<PrefItem[]>([]);
const events = ref<PrefItem[]>([]);
const canEdit = ref(true);
const saving = ref('');

async function toggle(item: PrefItem) {
  if (!canEdit.value || saving.value) return;
  const next = !item.enabled;
  saving.value = item.key;
  item.enabled = next;
  try {
    await saveNotifyPrefs({ [item.key]: next });
    ElMessage.success(`${item.label}：${next ? '已开启' : '已关闭'}`);
  } catch {
    item.enabled = !next;
  } finally {
    saving.value = '';
  }
}

onMounted(async () => {
  const [p, r] = await Promise.allSettled([getNotifyPrefs(), getMyRole()]);
  if (p.status === 'fulfilled') {
    channels.value = p.value.channels;
    events.value = p.value.events;
  }
  const role = r.status === 'fulfilled' ? r.value : 'owner';
  canEdit.value = role === 'owner' || role === 'admin';
  loading.value = false;
});
</script>

<template>
  <div v-loading="loading" class="pg">
    <header class="pg-head"><h1>消息接收设置</h1></header>

    <p v-if="!canEdit" class="nt-note">
      这份设置整个账号共用，你的角色只能查看，请联系主账号修改。
    </p>

    <section class="sc-card pg-sec">
      <h2>接收方式</h2>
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
      <p v-else-if="!loading" class="tb-none">平台还没有开通任何通知方式。</p>
    </section>

    <section class="sc-card pg-sec">
      <h2>通知哪些事情</h2>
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
      <p v-else-if="!loading" class="tb-none">没有可设置的通知项。</p>
    </section>

    <p class="sc-muted sc-small">
      通知发到「基本信息」里的联系手机和联系邮箱。到期和欠费提醒建议保持开启，关掉后服务到期不会再提醒。
    </p>
  </div>
</template>

<style scoped>
.nt-note {
  padding: 10px 12px;
  margin-bottom: 12px;
  font-size: 13px;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 6px;
}
</style>
