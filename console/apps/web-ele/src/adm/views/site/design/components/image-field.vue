<!--
  官网配图上传。

  没有复用 @/components/ImageUpload：那条链路最终打的是 /file/upload，
  而本后端只有 /api/v1/upload（用户 JWT）和 /v1/admin/site/upload（管理员 JWT），
  后台带的是管理员令牌，走 ImageUpload 只会 401。这里直接接管上传请求。
-->
<template>
  <div class="site-image-field">
    <el-upload
      :show-file-list="false"
      :before-upload="beforeUpload"
      :http-request="doUpload"
      accept="image/png,image/jpeg,image/webp,image/gif"
      drag
    >
      <div class="site-image-box" :style="{ height: height + 'px' }">
        <!-- 官网首屏轮播的出厂背景是视频（/assets/video/hero-N.mp4），预览要能放 -->
        <video
          v-if="modelValue && isVideo(modelValue)"
          :src="modelValue"
          class="site-image-pic"
          muted
          autoplay
          loop
          playsinline
        />
        <img
          v-else-if="modelValue"
          :src="modelValue"
          class="site-image-pic"
          alt=""
        />
        <div v-else class="site-image-empty">
          <el-icon :size="22"><Plus /></el-icon>
          <span>{{ placeholder }}</span>
        </div>
        <div v-if="uploading" class="site-image-mask">上传中…</div>
      </div>
    </el-upload>
    <div class="site-image-ops">
      <el-input
        :model-value="modelValue"
        :placeholder="$t('或直接填站内路径，如 /uploads/2026/08/x.png')"
        size="small"
        clearable
        @update:model-value="(v: string) => emit('update:modelValue', v)"
      />
      <el-button
        v-if="modelValue"
        link
        type="danger"
        size="small"
        @click="clear"
      >
        移除
      </el-button>
    </div>
  </div>
</template>

<script lang="ts" setup>
  import { ref } from 'vue';
  import { Plus } from '@element-plus/icons-vue';
  import { KitMessage } from '#/admin/kit';
  import type { UploadRequestOptions } from 'element-plus';
  import { uploadSiteImage, SITE_IMAGE_MAX_MB } from '@/api/smart/site-cms';

  defineOptions({ name: 'SiteImageField' });

  const props = withDefaults(
    defineProps<{
      modelValue?: string;
      /** 预览框高度 */
      height?: number;
      placeholder?: string;
      /** 体积上限（MB），默认与后端真实能收下的上限一致，见 SITE_IMAGE_MAX_MB */
      maxSize?: number;
    }>(),
    {
      modelValue: '',
      height: 128,
      placeholder: '点击或拖拽上传',
      maxSize: SITE_IMAGE_MAX_MB
    }
  );

  const isVideo = (v: string) => /\.(mp4|webm|ogg)(\?|#|$)/i.test(v);

  const emit = defineEmits<{
    (e: 'update:modelValue', value: string): void;
  }>();

  const uploading = ref(false);

  /** 与后端 siteImageTypes 保持一致：不含 svg（同源下可执行脚本 = 存储型 XSS） */
  const ACCEPT_TYPES = ['image/png', 'image/jpeg', 'image/webp', 'image/gif'];

  /** 前端先挡一道，省得把 20MB 的原图传上去再被后端退回来 */
  function beforeUpload(file: File) {
    // accept 只约束文件选择框，拖拽进来的文件不受它限制，
    // 所以类型必须在这里再判一次，否则拖个 svg 进来要等后端退回才有反馈
    if (!ACCEPT_TYPES.includes(file.type)) {
      KitMessage.error('只支持 jpg / png / webp / gif 格式的图片');
      return false;
    }
    if (file.size > props.maxSize * 1024 * 1024) {
      KitMessage.error(`图片不能超过 ${props.maxSize} MB`);
      return false;
    }
    return true;
  }

  async function doUpload(opt: UploadRequestOptions) {
    uploading.value = true;
    try {
      const res = await uploadSiteImage(opt.file);
      emit('update:modelValue', res.url);
      KitMessage.success('已上传');
      // 必须回调，否则 el-upload 内部这一条会永远停在 uploading，
      // 连传几次它的 fileList 就一直往上堆
      opt.onSuccess?.(res);
    } catch (e: any) {
      KitMessage.error(e.message || '上传失败');
      opt.onError?.(e);
    } finally {
      uploading.value = false;
    }
  }

  function clear() {
    emit('update:modelValue', '');
  }
</script>

<style lang="scss" scoped>
  .site-image-box {
    position: relative;
    display: flex;
    align-items: center;
    justify-content: center;
    width: 100%;
    overflow: hidden;
    border-radius: 6px;
    background: var(--el-fill-color-lighter);
  }

  .site-image-pic {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .site-image-empty {
    display: flex;
    flex-direction: column;
    gap: 6px;
    align-items: center;
    color: var(--el-text-color-placeholder);
    font-size: 13px;
  }

  .site-image-mask {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    color: #fff;
    background: rgba(0, 0, 0, 0.45);
    font-size: 13px;
  }

  .site-image-ops {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-top: 8px;
  }

  /* el-upload 的 drag 容器默认不撑满，图片框会缩成一小条 */
  .site-image-field :deep(.el-upload),
  .site-image-field :deep(.el-upload-dragger) {
    width: 100%;
    padding: 0;
    border-radius: 6px;
  }
</style>
