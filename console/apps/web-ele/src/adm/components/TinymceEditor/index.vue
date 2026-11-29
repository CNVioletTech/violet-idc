<!-- 富文本编辑器（邮件模板正文用）。对 TinyMCE 的一层薄封装 -->
<template>
  <div class="tiny-editor">
    <textarea :id="elementId"></textarea>
    <!-- 「插入图片」「插入链接」对话框里的浏览按钮打开它：传图片，或者从最近传过的里面挑 -->
    <FilePicker ref="pickerRef" />
  </div>
</template>

<script lang="ts" setup>
  import { onBeforeUnmount, onMounted, shallowRef, watch } from 'vue';

  import tinymce from 'tinymce/tinymce';

  import 'tinymce/themes/silver';
  import 'tinymce/icons/default';
  import 'tinymce/plugins/code';
  import 'tinymce/plugins/fullscreen';
  import 'tinymce/plugins/image';
  import 'tinymce/plugins/link';
  import 'tinymce/plugins/lists';
  import 'tinymce/plugins/paste';
  import 'tinymce/plugins/table';

  import { locale } from '#/admin/kit';
  import request from '@/utils/request';
  import { useThemeStore } from '@/store/modules/theme';

  import FilePicker from './file-picker.vue';

  defineOptions({ name: 'TinymceEditor' });

  const props = defineProps<{
    disabled?: boolean;
    /** 追加或覆盖编辑器的初始化选项，如 { height: 380 } */
    init?: Record<string, any>;
    modelValue?: string;
  }>();

  const emit = defineEmits<{ 'update:modelValue': [value: string] }>();

  const elementId = `tiny-${Math.random().toString(36).slice(2, 10)}`;
  /** 编辑器实例。页面用它在光标处插入模板变量 */
  const editorIns = shallowRef<any>(null);
  const pickerRef = shallowRef<InstanceType<typeof FilePicker>>();
  const themeStore = useThemeStore();
  /** 皮肤和语言包是静态文件，放在 public/tinymce 下 */
  const assets = `${import.meta.env.BASE_URL}tinymce`;

  /** 贴图、插图时把图片传到后台的站点上传接口，返回图片地址 */
  async function uploadImage(file: Blob, name: string): Promise<string> {
    const body = new FormData();
    body.append('file', file, name);
    const res = await request.post('/v1/admin/site/upload', body);
    // 邮件里的图片要用完整网址，接口返回站内路径时补上域名
    if (res.data?.code === 0 && res.data.data?.url)
      return new URL(res.data.data.url, window.location.href).href;
    throw new Error(res.data?.message || '图片上传失败');
  }

  function create() {
    const dark = themeStore.darkMode;
    tinymce.init({
      branding: false,
      content_css: `${assets}/skins/content/${dark ? 'dark' : 'default'}/content.min.css`,
      convert_urls: false,
      // 图片、链接对话框里显示浏览按钮（媒体不给：后台的上传接口只收图片）
      file_picker_types: 'image file',
      height: 320,
      // 后台切成英文时用编辑器自带的英文界面，不加载中文语言包
      ...(locale.value === 'en'
        ? {}
        : { language: 'zh_CN', language_url: `${assets}/langs/zh_CN.js` }),
      menubar: false,
      plugins: 'code fullscreen image link lists paste table',
      skin_url: `${assets}/skins/ui/${dark ? 'oxide-dark' : 'oxide'}`,
      toolbar:
        'undo redo | formatselect | bold italic underline forecolor | alignleft aligncenter alignright | bullist numlist | link image table | code fullscreen',
      ...props.init,
      file_picker_callback: (
        callback: (url: string, meta?: Record<string, string>) => void,
        _value: string,
        meta: { filetype?: string },
      ) => {
        pickerRef.value?.choose(meta.filetype ?? 'file').then((file) => {
          if (!file) return;
          // 图片对话框填「替代文字」，链接对话框填「显示的文字」
          callback(
            file.url,
            meta.filetype === 'image' ? { alt: file.name } : { text: file.name },
          );
        });
      },
      images_upload_handler: (
        blobInfo: any,
        success: (url: string) => void,
        failure: (message: string) => void,
      ) => {
        uploadImage(blobInfo.blob(), blobInfo.filename())
          .then(success)
          .catch((error: Error) => failure(error.message));
      },
      readonly: props.disabled,
      selector: `#${elementId}`,
      setup: (editor: any) => {
        editorIns.value = editor;
        editor.on('init', () => editor.setContent(props.modelValue ?? ''));
        editor.on('change keyup undo redo', () =>
          emit('update:modelValue', editor.getContent()),
        );
      },
    } as any);
  }

  function destroy() {
    editorIns.value?.destroy?.();
    editorIns.value = null;
  }

  // 外面改了内容（切换模板、恢复默认）时同步进编辑器；自己输入引起的变化不回写
  watch(
    () => props.modelValue,
    (value) => {
      const editor = editorIns.value;
      if (editor?.initialized && (value ?? '') !== editor.getContent()) {
        editor.setContent(value ?? '');
      }
    },
  );
  watch(
    () => props.disabled,
    (disabled) => editorIns.value?.mode?.set?.(disabled ? 'readonly' : 'design'),
  );
  // 深浅色切换：皮肤是初始化时定的，重建一次
  watch(
    () => themeStore.darkMode,
    () => {
      destroy();
      create();
    },
  );

  onMounted(create);
  onBeforeUnmount(destroy);

  defineExpose({ editorIns });
</script>

<style>
  /* 编辑器的浮层（下拉、对话框）要盖在弹窗上面 */
  .tox.tox-tinymce-aux {
    z-index: 5000;
  }
</style>
