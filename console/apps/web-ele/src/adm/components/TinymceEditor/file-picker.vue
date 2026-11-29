<!--
  富文本编辑器的「选文件」弹窗：在编辑器的「插入图片」「插入链接」对话框里点浏览按钮时打开。
  可以现传一张，也可以从最近传过的里面挑，选中后把地址填回编辑器的对话框。

  后台没有文件库的列表接口，只有上传接口（POST /v1/admin/site/upload，只收图片）。
  所以这里列出来的是「这台电脑上最近传过的」，记在浏览器本地；换一台电脑、清了浏览器数据就看不到了，
  图片本身还在服务器上。等后端有了文件库接口，把 recent 的来源换成接口即可。
-->
<template>
  <el-dialog
    v-model="open"
    append-to-body
    class="tiny-fp"
    :title="t('选择文件')"
    width="760px"
    :z-index="6000"
    @closed="finish(null)"
  >
    <div
      class="tiny-fp__drop"
      :class="{ over: dragging }"
      @dragover.prevent="dragging = true"
      @dragleave.prevent="dragging = false"
      @drop.prevent="onDrop"
    >
      <el-button type="primary" :loading="uploading" @click="input?.click()">
        {{ t('上传图片') }}
      </el-button>
      <span>
        {{ t('也可以把图片拖到这里。') }}
        {{
          t('支持 jpg / png / webp / gif，单张不超过 {v1} MB', {
            v1: SITE_IMAGE_MAX_MB
          })
        }}
      </span>
      <input
        ref="input"
        accept="image/jpeg,image/png,image/webp,image/gif"
        hidden
        multiple
        type="file"
        @change="onPick"
      />
    </div>

    <p class="tiny-fp__note">
      {{
        t(
          '下面是这台电脑上最近传过的图片。后台还没有文件库，换一台电脑看不到这份清单，图片本身还在。'
        )
      }}
    </p>

    <div v-if="recent.length" class="tiny-fp__grid">
      <div
        v-for="it in recent"
        :key="it.url"
        class="tiny-fp__item"
        :class="{ on: picked === it.url }"
        role="button"
        tabindex="0"
        @click="picked = it.url"
        @dblclick="finish(it)"
        @keydown.enter="finish(it)"
      >
        <img :alt="it.name" loading="lazy" :src="it.url" />
        <span :title="it.name">{{ it.name }}</span>
        <button
          :aria-label="t('从清单里去掉')"
          class="tiny-fp__del"
          :title="t('从清单里去掉')"
          type="button"
          @click.stop="forget(it.url)"
        >
          ×
        </button>
      </div>
    </div>
    <p v-else class="tiny-fp__empty">{{ t('还没有传过图片') }}</p>

    <template #footer>
      <el-button @click="open = false">{{ t('取消') }}</el-button>
      <el-button
        type="primary"
        :disabled="!picked"
        @click="finish(recent.find((r) => r.url === picked) ?? null)"
      >
        {{ kind === 'image' ? t('插入图片') : t('用作链接地址') }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script lang="ts" setup>
  import { ref } from 'vue';

  import { KitMessage, t } from '#/admin/kit';
  import { SITE_IMAGE_MAX_MB, uploadSiteImage } from '@/api/smart/site-cms';

  defineOptions({ name: 'TinymceFilePicker' });

  interface PickedFile {
    name: string;
    url: string;
  }

  /** 最近传过的图片，记在浏览器本地。只存地址和文件名 */
  const KEY = 'smart_admin_recent_uploads';
  const MAX = 40;

  function load(): PickedFile[] {
    try {
      const list = JSON.parse(localStorage.getItem(KEY) || '[]');
      return Array.isArray(list)
        ? list.filter((x) => x && typeof x.url === 'string' && x.url)
        : [];
    } catch {
      return [];
    }
  }
  function save(list: PickedFile[]) {
    try {
      localStorage.setItem(KEY, JSON.stringify(list.slice(0, MAX)));
    } catch {
      /* 存不下不影响这一次选用 */
    }
  }

  const open = ref(false);
  /** image：给「插入图片」用；file：给「插入链接」用 */
  const kind = ref<'file' | 'image'>('image');
  const recent = ref<PickedFile[]>([]);
  const picked = ref('');
  const uploading = ref(false);
  const dragging = ref(false);
  const input = ref<HTMLInputElement>();

  let resolver: ((file: null | PickedFile) => void) | undefined;

  /** 打开弹窗，等人选一张。关掉或取消返回 null */
  function choose(filetype: string): Promise<null | PickedFile> {
    // 上一次还没结束就又打开的：先按取消了结
    resolver?.(null);
    kind.value = filetype === 'image' ? 'image' : 'file';
    recent.value = load();
    picked.value = '';
    open.value = true;
    return new Promise((resolve) => (resolver = resolve));
  }

  function finish(file: null | PickedFile) {
    const done = resolver;
    resolver = undefined;
    if (file) open.value = false;
    done?.(file);
  }

  /**
   * 上传接口返回的可能是站内路径（/uploads/…）。编辑器主要用来写邮件模板，
   * 邮件里的图片必须是完整网址，所以统一补成带域名的。
   */
  const absolute = (url: string) => new URL(url, window.location.href).href;

  async function upload(files: File[]) {
    const images = files.filter((f) => /^image\/(jpeg|png|webp|gif)$/.test(f.type));
    if (images.length < files.length)
      KitMessage.warning(t('只能上传 jpg / png / webp / gif 图片'));
    if (!images.length) return;
    uploading.value = true;
    try {
      for (const f of images) {
        if (f.size > SITE_IMAGE_MAX_MB * 1024 * 1024) {
          KitMessage.warning(
            t('{v1} 超过 {v2} MB，没有上传', { v1: f.name, v2: SITE_IMAGE_MAX_MB })
          );
          continue;
        }
        try {
          const { url } = await uploadSiteImage(f);
          const item = { name: f.name, url: absolute(url) };
          recent.value = [item, ...recent.value.filter((r) => r.url !== item.url)];
          picked.value = item.url;
        } catch (e: any) {
          KitMessage.error(e?.message || t('上传失败'));
        }
      }
      save(recent.value);
    } finally {
      uploading.value = false;
    }
  }

  function onPick(e: Event) {
    const el = e.target as HTMLInputElement;
    const files = Array.from(el.files ?? []);
    // 清空，否则再选同一个文件不会触发 change
    el.value = '';
    upload(files);
  }

  function onDrop(e: DragEvent) {
    dragging.value = false;
    upload(Array.from(e.dataTransfer?.files ?? []));
  }

  /** 只是从这份本地清单里去掉，服务器上的图片不动 */
  function forget(url: string) {
    recent.value = recent.value.filter((r) => r.url !== url);
    if (picked.value === url) picked.value = '';
    save(recent.value);
  }

  defineExpose({ choose });
</script>

<style>
  /* 弹窗挂在 body 上，不在组件的作用域里，所以不用 scoped，靠 tiny-fp 前缀隔开 */
  .tiny-fp__drop {
    display: flex;
    gap: 12px;
    align-items: center;
    padding: 14px 16px;
    font-size: 13px;
    color: var(--el-text-color-secondary);
    border: 1px dashed var(--el-border-color);
    border-radius: 8px;
  }

  .tiny-fp__drop.over {
    background: var(--el-color-primary-light-9);
    border-color: var(--el-color-primary);
  }

  .tiny-fp__note {
    margin: 14px 0 10px;
    font-size: 12px;
    color: var(--el-text-color-placeholder);
  }

  .tiny-fp__grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(128px, 1fr));
    gap: 10px;
    max-height: 340px;
    padding: 2px;
    overflow: auto;
  }

  .tiny-fp__item {
    position: relative;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 6px;
    font-size: 12px;
    cursor: pointer;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 8px;
    outline: 0;
  }

  .tiny-fp__item:hover,
  .tiny-fp__item:focus-visible {
    border-color: var(--el-color-primary-light-5);
  }

  .tiny-fp__item.on {
    border-color: var(--el-color-primary);
    box-shadow: 0 0 0 1px var(--el-color-primary) inset;
  }

  .tiny-fp__item img {
    width: 100%;
    height: 84px;
    object-fit: contain;
    background: var(--el-fill-color-light);
    border-radius: 4px;
  }

  .tiny-fp__item span {
    overflow: hidden;
    text-overflow: ellipsis;
    color: var(--el-text-color-regular);
    white-space: nowrap;
  }

  .tiny-fp__del {
    position: absolute;
    top: 2px;
    right: 2px;
    display: none;
    width: 20px;
    height: 20px;
    line-height: 18px;
    color: #fff;
    cursor: pointer;
    background: rgb(0 0 0 / 55%);
    border: 0;
    border-radius: 50%;
  }

  .tiny-fp__item:hover .tiny-fp__del,
  .tiny-fp__item:focus-within .tiny-fp__del {
    display: block;
  }

  .tiny-fp__empty {
    padding: 36px 0;
    color: var(--el-text-color-placeholder);
    text-align: center;
  }
</style>
