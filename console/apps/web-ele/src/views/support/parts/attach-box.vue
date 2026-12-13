<script lang="ts" setup>
import type { Attachment, AttachmentPolicy } from '#/api/attachment';

import { computed, onBeforeUnmount, onMounted, ref } from 'vue';

import { t } from '#/admin/kit/i18n';
import {
  DEFAULT_POLICY,
  fmtFileSize,
  getAttachmentPolicy,
  uploadAttachment,
} from '#/api/attachment';

/**
 * 工单附件的上传框：可以点选、拖进来，也可以由外面把粘贴板里的文件交进来（addFiles）。
 * 选了就传，传完拿到附件 ID；提交工单 / 回复时由外面取 ids()。
 * 大小、数量、类型先在这里按后端给的限制挡一道，后端还会再校验。
 *
 * 客户端和管理端都用（管理端传 admin，走管理端那套接口）。
 * 文字都过一遍 t()（客户端和后台是同一个 t，各用各的英文词表：后台的在 adm/i18n/lang/en-console.ts，
 * 客户端的在 console/lang/en-support.ts，两边的英文保持一样）。
 */
const props = defineProps<{ admin?: boolean }>();

interface Item {
  /** 上传成功后的附件 */
  done?: Attachment;
  error?: string;
  file: File;
  key: number;
  /** 图片的本地预览地址 */
  preview?: string;
  uploading: boolean;
}

const policy = ref<AttachmentPolicy>(DEFAULT_POLICY);
const items = ref<Item[]>([]);
const over = ref(false);
const notice = ref('');
const picker = ref<HTMLInputElement>();
let seed = 0;

const exts = computed(() => [
  ...policy.value.image_exts,
  ...policy.value.doc_exts,
]);
const accept = computed(() => exts.value.map((e) => `.${e}`).join(','));
const full = computed(() => items.value.length >= policy.value.max_count);
const busy = computed(() => items.value.some((i) => i.uploading));

const extOf = (name: string) =>
  name.includes('.') ? name.slice(name.lastIndexOf('.') + 1).toLowerCase() : '';
const isImage = (f: File) => policy.value.image_exts.includes(extOf(f.name));

async function upload(item: Item) {
  item.uploading = true;
  item.error = '';
  try {
    item.done = await uploadAttachment(item.file, props.admin);
  } catch (error) {
    item.error = (error as Error)?.message || t('上传失败');
  } finally {
    item.uploading = false;
  }
}

function addFiles(list: File[] | FileList | null | undefined) {
  const files = [...(list ?? [])];
  if (files.length === 0) return;
  const problems: string[] = [];
  for (const file of files) {
    if (items.value.length >= policy.value.max_count) {
      problems.push(
        t('最多带 {v1} 个附件，多出来的没有加', { v1: policy.value.max_count }),
      );
      break;
    }
    if (!exts.value.includes(extOf(file.name))) {
      problems.push(t('「{v1}」的类型不支持', { v1: file.name }));
      continue;
    }
    if (file.size > policy.value.max_size_bytes) {
      problems.push(
        t('「{v1}」有 {v2}，超过 {v3} MB 的上限', {
          v1: file.name,
          v2: fmtFileSize(file.size),
          v3: policy.value.max_size_mb,
        }),
      );
      continue;
    }
    const item: Item = {
      file,
      key: ++seed,
      preview: isImage(file) ? URL.createObjectURL(file) : undefined,
      uploading: false,
    };
    items.value = [...items.value, item];
    // 取数组里的那个（响应式的）再传，上传状态的变化才会反映到界面上
    upload(items.value.at(-1)!);
  }
  notice.value = problems.join(t('；'));
}

function remove(item: Item) {
  if (item.preview) URL.revokeObjectURL(item.preview);
  items.value = items.value.filter((i) => i !== item);
  notice.value = '';
}

function onPick(e: Event) {
  const el = e.target as HTMLInputElement;
  addFiles(el.files);
  // 清掉，不然再选同一个文件不会触发 change
  el.value = '';
}

function onDrop(e: DragEvent) {
  over.value = false;
  addFiles(e.dataTransfer?.files);
}

function reset() {
  for (const i of items.value) if (i.preview) URL.revokeObjectURL(i.preview);
  items.value = [];
  notice.value = '';
}

/** 已经传好的附件 ID */
const ids = () => items.value.filter((i) => i.done).map((i) => i.done!.id);
/** 还有没传好的（传的过程中、传失败的）：提交前要处理掉 */
const pending = () => items.value.some((i) => !i.done);

onMounted(async () => {
  policy.value = await getAttachmentPolicy(props.admin);
});
onBeforeUnmount(reset);

defineExpose({ addFiles, busy, ids, pending, reset });
</script>

<template>
  <div class="ab">
    <div
      class="ab-drop"
      :class="{ over, full }"
      role="button"
      tabindex="0"
      @click="!full && picker?.click()"
      @dragenter.prevent="over = true"
      @dragleave.prevent="over = false"
      @dragover.prevent="over = true"
      @drop.prevent="onDrop"
      @keydown.enter.prevent="!full && picker?.click()"
    >
      <svg aria-hidden="true" viewBox="0 0 24 24">
        <path
          d="M12 16V5m0 0-4 4m4-4 4 4M5 15v3a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-3"
          fill="none"
          stroke="currentColor"
          stroke-linecap="round"
          stroke-linejoin="round"
          stroke-width="1.6"
        />
      </svg>
      <span v-if="full">
        {{ t('已经加满 {v1} 个附件', { v1: policy.max_count }) }}
      </span>
      <span v-else>
        {{ t('把文件拖到这里，或') }}<b>{{ t('点击选择') }}</b
        >{{ t('；截图可以直接粘贴') }}
      </span>
      <small>
        {{
          t('最多 {v1} 个，单个不超过 {v2} MB。支持图片和 {v3}', {
            v1: policy.max_count,
            v2: policy.max_size_mb,
            v3: policy.doc_exts.join(' / '),
          })
        }}
      </small>
      <input
        ref="picker"
        :accept="accept"
        hidden
        multiple
        type="file"
        @change="onPick"
      />
    </div>

    <p v-if="notice" class="fm-err">{{ notice }}</p>

    <ul v-if="items.length > 0" class="ab-list">
      <li v-for="it in items" :key="it.key" :class="{ bad: it.error }">
        <img v-if="it.preview" alt="" class="ab-thumb" :src="it.preview" />
        <span v-else class="ab-thumb ab-ext">
          {{ it.file.name.split('.').pop()?.slice(0, 4) }}
        </span>
        <span class="ab-name">
          <b :title="it.file.name">{{ it.file.name }}</b>
          <small v-if="it.error" class="ab-err">{{ it.error }}</small>
          <small v-else-if="it.uploading">{{ t('正在上传…') }}</small>
          <small v-else>{{ fmtFileSize(it.file.size) }}</small>
        </span>
        <button
          v-if="it.error"
          class="sc-link sc-small"
          type="button"
          @click="upload(it)"
        >
          {{ t('重试') }}
        </button>
        <button
          :aria-label="t('移除 {v1}', { v1: it.file.name })"
          class="ab-x"
          type="button"
          @click="remove(it)"
        >
          ×
        </button>
      </li>
    </ul>
  </div>
</template>

<style scoped>
.ab-drop {
  display: flex;
  flex-direction: column;
  gap: 2px;
  align-items: center;
  padding: 14px 12px;
  font-size: 13px;
  color: hsl(var(--muted-foreground));
  text-align: center;
  cursor: pointer;
  background: hsl(var(--muted) / 30%);
  border: 1px dashed hsl(var(--input));
  border-radius: 8px;
}

.ab-drop:hover,
.ab-drop.over {
  color: hsl(var(--primary));
  background: hsl(var(--primary) / 5%);
  border-color: hsl(var(--primary));
}

.ab-drop.full {
  cursor: default;
}

.ab-drop svg {
  width: 22px;
  height: 22px;
}

.ab-drop b {
  font-weight: 600;
  color: hsl(var(--primary));
}

.ab-drop small {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ab-list {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
  gap: 8px;
  margin-top: 8px;
}

.ab-list li {
  display: flex;
  gap: 8px;
  align-items: center;
  min-width: 0;
  padding: 6px 6px 6px 8px;
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.ab-list li.bad {
  background: #fdecec;
  border-color: #f0b8b8;
}

.ab-thumb {
  flex: none;
  width: 36px;
  height: 36px;
  object-fit: cover;
  border-radius: 4px;
}

.ab-ext {
  display: grid;
  place-items: center;
  font-size: 10px;
  font-weight: 600;
  color: hsl(var(--primary));
  text-transform: uppercase;
  background: hsl(var(--primary) / 9%);
}

.ab-name {
  display: flex;
  flex: 1;
  flex-direction: column;
  min-width: 0;
}

.ab-name b {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
}

.ab-name small {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.ab-name small.ab-err {
  color: #c62f2f;
}

.ab-x {
  flex: none;
  width: 22px;
  height: 22px;
  font-size: 16px;
  line-height: 1;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.ab-x:hover {
  color: hsl(var(--foreground));
  background: hsl(var(--muted));
}

/* ---------- 用户端（小诺 / Ant Design 的样子） ----------
 * 这个组件后台也在用：后台的 <html> 上有 adm-shell，下面这些只对用户端生效，后台保持原样。 */
html:not(.adm-shell) .ab-drop {
  padding: 16px 12px;
  font-size: 14px;
  background: var(--sc-fill);
  border-color: var(--sc-line);
  border-radius: var(--sc-radius);
  transition: border-color 0.2s;
}

html:not(.adm-shell) .ab-drop:hover,
html:not(.adm-shell) .ab-drop.over {
  color: hsl(var(--muted-foreground));
  background: var(--sc-fill);
  border-color: hsl(var(--primary));
}

html:not(.adm-shell) .ab-drop.full,
html:not(.adm-shell) .ab-drop.full:hover {
  border-color: var(--sc-line);
}

html:not(.adm-shell) .ab-drop svg {
  color: hsl(var(--primary));
}

html:not(.adm-shell) .ab-drop b {
  font-weight: 400;
}

html:not(.adm-shell) .ab-list li {
  border-color: var(--sc-line);
  border-radius: var(--sc-radius);
}

html:not(.adm-shell) .ab-list li.bad {
  background: none;
  border-color: #ff4d4f;
}

html:not(.adm-shell) .ab-thumb,
html:not(.adm-shell) .ab-x {
  border-radius: var(--sc-radius);
}

html:not(.adm-shell) .ab-ext {
  background: hsl(var(--primary) / 6%);
}

html:not(.adm-shell) .ab-name small.ab-err {
  color: #ff4d4f;
}

@media (width <= 640px) {
  html:not(.adm-shell) .ab-list {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
