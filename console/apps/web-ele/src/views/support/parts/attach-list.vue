<script lang="ts" setup>
import type { Attachment } from '#/api/attachment';

import { computed, ref } from 'vue';

import { ElImageViewer, ElMessage } from 'element-plus';

import { t } from '#/admin/kit/i18n';
import {
  attachmentUrl,
  fmtFileSize,
  getAttachmentLink,
} from '#/api/attachment';

/**
 * 一条消息带的附件：图片排成缩略图，点了放大看；别的文件点了下载。
 * 图片地址是带登录态的接口（登录态在 Cookie 里，浏览器自己带），下载用现签的短期地址——
 * 附件不在公开目录里，不能拼 /uploads/ 地址。老格式的附件只有一个公开地址，照原样给。
 */
const props = defineProps<{ admin?: boolean; items: Attachment[] }>();

const srcOf = (a: Attachment) =>
  a.id ? attachmentUrl(a.id, props.admin) : (a.url ?? '');

const images = computed(() =>
  props.items.filter((a) => a.kind === 'image' && srcOf(a)),
);
const files = computed(() =>
  props.items.filter((a) => !images.value.includes(a)),
);

const viewing = ref(-1);
const urls = computed(() => images.value.map((a) => srcOf(a)));
/** 加载不出来的图片（没权限、已清理）：换成文件的样子 */
const broken = ref<Set<number>>(new Set());

const busy = ref(0);
async function download(a: Attachment) {
  let url = a.url ?? '';
  if (a.id) {
    busy.value = a.id;
    try {
      url = await getAttachmentLink(a.id, props.admin);
    } catch {
      return;
    } finally {
      busy.value = 0;
    }
  }
  if (!url) {
    ElMessage.warning(t('这个附件暂时下载不了'));
    return;
  }
  const link = document.createElement('a');
  link.href = url;
  link.download = a.name;
  link.rel = 'noopener';
  document.body.append(link);
  link.click();
  link.remove();
}

const extOf = (name: string) =>
  name.includes('.') ? name.slice(name.lastIndexOf('.') + 1).slice(0, 4) : '';
</script>

<template>
  <div v-if="items.length > 0" class="al">
    <div v-if="images.length > 0" class="al-imgs">
      <template v-for="(a, i) in images" :key="a.id || a.url">
        <button
          v-if="!broken.has(i)"
          :title="t('{v1}，点击放大', { v1: a.name })"
          type="button"
          @click="viewing = i"
        >
          <img
            :alt="a.name"
            loading="lazy"
            :src="srcOf(a)"
            @error="broken = new Set(broken).add(i)"
          />
        </button>
        <span v-else class="al-file al-gone">
          {{ t('{v1}（看不了）', { v1: a.name }) }}
        </span>
      </template>
    </div>
    <div v-if="files.length > 0" class="al-files">
      <button
        v-for="a in files"
        :key="a.id || a.url"
        class="al-file"
        :disabled="busy === a.id && a.id > 0"
        :title="t('下载 {v1}', { v1: a.name })"
        type="button"
        @click="download(a)"
      >
        <i>{{ extOf(a.name) }}</i>
        <span>{{ a.name }}</span>
        <small v-if="a.size > 0">{{ fmtFileSize(a.size) }}</small>
        <svg aria-hidden="true" viewBox="0 0 16 16">
          <path
            d="M8 2v8m0 0L5 7m3 3 3-3M3 13h10"
            fill="none"
            stroke="currentColor"
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="1.5"
          />
        </svg>
      </button>
    </div>
    <ElImageViewer
      v-if="viewing >= 0"
      hide-on-click-modal
      :initial-index="viewing"
      teleported
      :url-list="urls"
      @close="viewing = -1"
    />
  </div>
</template>

<style scoped>
.al {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-top: 8px;
}

.al-imgs,
.al-files {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.al-imgs button {
  width: 96px;
  height: 72px;
  padding: 0;
  overflow: hidden;
  cursor: zoom-in;
  background: hsl(var(--muted));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.al-imgs button:hover {
  border-color: hsl(var(--primary));
}

.al-imgs img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}

.al-file {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  max-width: 100%;
  padding: 4px 8px 4px 4px;
  font-size: 13px;
  color: hsl(var(--foreground));
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

button.al-file:hover {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.al-file i {
  min-width: 30px;
  padding: 2px 4px;
  font-size: 10px;
  font-style: normal;
  font-weight: 600;
  color: hsl(var(--primary));
  text-align: center;
  text-transform: uppercase;
  background: hsl(var(--primary) / 9%);
  border-radius: 3px;
}

.al-file span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.al-file small {
  flex: none;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.al-file svg {
  flex: none;
  width: 14px;
  height: 14px;
}

.al-gone {
  padding: 4px 8px;
  color: hsl(var(--muted-foreground));
  cursor: default;
}

/* ---------- 用户端（小诺 / Ant Design 的样子） ----------
 * 这个组件后台也在用：后台的 <html> 上有 adm-shell，下面这些只对用户端生效，后台保持原样。 */
html:not(.adm-shell) .al-imgs button {
  background: var(--sc-fill);
  border-color: var(--sc-line);
  border-radius: var(--sc-radius);
}

html:not(.adm-shell) .al-imgs button:hover {
  border-color: hsl(var(--primary));
}

html:not(.adm-shell) .al-file {
  color: var(--sc-text);
  border-color: var(--sc-line);
  border-radius: var(--sc-radius);
}

html:not(.adm-shell) button.al-file:hover {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

html:not(.adm-shell) .al-file i {
  background: hsl(var(--primary) / 6%);
  border-radius: var(--sc-radius);
}
</style>
