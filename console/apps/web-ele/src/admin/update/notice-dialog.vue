<script setup lang="ts">
import type { UpdateCheck } from '#/adm/api/smart/update';

import { computed } from 'vue';

import { Close } from '@element-plus/icons-vue';
import { ElAlert, ElButton, ElDialog, ElTag } from 'element-plus';

import { art } from '#/admin/kit/art';
import { t } from '#/admin/kit/i18n';

import { skippedVersions } from './release-notes';
import ReleaseNotes from './release-notes.vue';

/**
 * 「新版本发布」弹窗，样式照主人给的截图（reports/update-notice-2026-12/样式参考-主人给的截图.png）：
 * 左上喇叭 + 标题 + 副标题，右上关闭；浅蓝信息条：当前版本 → 最新版本、新版本发布时间、右边升级图标；
 * 「更新内容」四块（release-notes.vue）；底部「稍后处理」「查看完整更新日志」「立即升级」。
 *
 * 只管显示，点了什么交给外面（notice-host.vue）：later（稍后处理、右上角关闭、按 Esc 都算）、log、upgrade。
 * 「立即升级」不在这里直接升：升级会重启服务，要到在线更新页走原来的升级确认。
 */
const props = defineProps<{
  data: UpdateCheck;
  modelValue: boolean;
}>();
const emit = defineEmits<{
  later: [];
  log: [];
  upgrade: [];
}>();

const info = computed(() => props.data.info);
/** 版本号下面的小字：社区版标一下；社区版换成商业版的包时标「商业版」 */
const currentEdition = computed(() =>
  props.data.edition === 'community' ? t('社区版') : '',
);
const latestEdition = computed(() => {
  if (info.value?.switch_edition) return t('商业版');
  return info.value?.edition === 'community' ? t('社区版') : '';
});
/**
 * 跨版本升级（2.5.x 直接升 2.6.0.1）时中间跳过的版本：它们的「升级注意事项」（升级后行为会变的地方）
 * 只在完整更新日志里，弹窗里点名提醒先去看
 */
const skipped = computed(() =>
  skippedVersions(info.value?.notes, props.data.version),
);
</script>

<template>
  <ElDialog
    :model-value="modelValue"
    :before-close="() => emit('later')"
    :close-on-click-modal="false"
    :show-close="false"
    align-center
    append-to-body
    class="un-dialog"
    width="min(760px, 94vw)"
  >
    <template #header>
      <div class="un-head">
        <img :src="art('icons-promo-4')" alt="" class="un-head__icon" />
        <div class="un-head__main">
          <div class="un-head__title">
            {{ t('新版本发布') }}
            <ElTag
              v-if="info?.security"
              class="un-head__tag"
              effect="dark"
              size="small"
              type="danger"
            >
              {{ t('安全更新') }}
            </ElTag>
          </div>
          <div class="un-head__sub">
            {{
              info?.security
                ? t('这是一次安全更新，修复了安全问题，建议尽快升级。')
                : t('系统已发布新版本，请及时升级。')
            }}
          </div>
        </div>
        <button
          :aria-label="t('关闭')"
          class="un-head__close"
          type="button"
          @click="emit('later')"
        >
          <Close />
        </button>
      </div>
    </template>

    <div class="un-body">
      <!-- 浅蓝信息条：当前版本 → 最新版本 | ● 新版本发布时间 -->
      <div class="un-bar">
        <div class="un-bar__ver">
          <div class="un-bar__label">{{ t('当前版本') }}</div>
          <div class="un-bar__num">{{ data.version }}</div>
          <div v-if="currentEdition" class="un-bar__ed">
            {{ currentEdition }}
          </div>
        </div>
        <svg aria-hidden="true" class="un-bar__arrow" viewBox="0 0 28 16">
          <path
            d="M2 13c4-6 10-8 16-6"
            fill="none"
            stroke="var(--el-text-color-placeholder)"
            stroke-linecap="round"
            stroke-width="2"
          />
          <path d="m17 2.5 8 5.2-8 4.6z" fill="var(--el-text-color-primary)" />
        </svg>
        <div class="un-bar__ver">
          <div class="un-bar__label">{{ t('最新版本') }}</div>
          <div class="un-bar__num un-bar__num--new">{{ info?.version }}</div>
          <div v-if="latestEdition" class="un-bar__ed">{{ latestEdition }}</div>
        </div>
        <div class="un-bar__sep"></div>
        <div class="un-bar__time">
          <div class="un-bar__label">
            <i class="un-bar__dot"></i>{{ t('新版本发布时间') }}
          </div>
          <div class="un-bar__when">{{ info?.published_at || '-' }}</div>
        </div>
        <!-- 右边的升级图标：三层叠起来、上面一个向上的箭头 -->
        <svg aria-hidden="true" class="un-bar__art" viewBox="0 0 120 112">
          <defs>
            <linearGradient id="un-face" x1="0" x2="1" y1="0" y2="1">
              <stop offset="0" stop-color="#6db4ff" />
              <stop offset="1" stop-color="#1f6bf2" />
            </linearGradient>
            <linearGradient id="un-side" x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stop-color="#1a5ad8" />
              <stop offset="1" stop-color="#0d3d9f" />
            </linearGradient>
            <linearGradient id="un-mid" x1="0" x2="1" y1="0" y2="0">
              <stop offset="0" stop-color="#d6e7ff" />
              <stop offset="1" stop-color="#9cc5ff" />
            </linearGradient>
            <linearGradient id="un-up" x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stop-color="#ffffff" />
              <stop offset="1" stop-color="#dcebff" />
            </linearGradient>
          </defs>
          <path d="M60 70 110 92 60 112 10 92z" fill="url(#un-side)" />
          <path d="M60 62 110 84 60 104 10 84z" fill="url(#un-face)" />
          <path
            d="M60 48 110 70 60 90 10 70z"
            fill="url(#un-mid)"
            opacity=".85"
          />
          <path d="M60 36 110 58 60 78 10 58z" fill="url(#un-side)" />
          <path d="M60 28 110 50 60 70 10 50z" fill="url(#un-face)" />
          <path
            d="M60 4 82 26H70v18H50V26H38z"
            fill="#0d3d9f"
            opacity=".35"
            transform="translate(0 4)"
          />
          <path d="M60 4 82 26H70v18H50V26H38z" fill="url(#un-up)" />
        </svg>
      </div>

      <div v-if="data.switch_notice" class="un-switch">
        {{ data.switch_notice }}
      </div>

      <ElAlert
        v-if="skipped.length > 0"
        :closable="false"
        class="un-skip"
        show-icon
        style="margin-top: 12px"
        type="warning"
        :title="
          t(
            '从 {v1} 直接升到 {v2}，中间跳过了 {v3}。这些版本的「升级注意事项」不在下面，升级前请先点「查看完整更新日志」看完。',
            { v1: data.version, v2: info?.version, v3: skipped.join('、') },
          )
        "
      />

      <div class="un-title">{{ t('更新内容') }}</div>
      <ReleaseNotes :notes="info?.notes" />
    </div>

    <template #footer>
      <div class="un-foot">
        <ElButton class="un-foot__later" @click="emit('later')">
          {{ t('稍后处理') }}
        </ElButton>
        <ElButton class="un-foot__log" @click="emit('log')">
          {{ t('查看完整更新日志') }}
        </ElButton>
        <ElButton class="un-foot__go" type="primary" @click="emit('upgrade')">
          {{ t('立即升级') }}
        </ElButton>
      </div>
    </template>
  </ElDialog>
</template>

<style>
/*
 * el-dialog 是 append-to-body 出去的，样式不能 scoped。
 * 后台外壳给所有弹窗、按钮定了样式（admin/shell/shell.css 的 html.adm-shell.adm-ui .el-dialog__footer，
 * admin/kit/theme.css 的 .adm-ui .el-button:not(:is(.el-button--primary, …))），选择器要比它们具体才盖得住。
 */
.un-dialog {
  --el-dialog-padding-primary: 0;

  padding: 0;
  overflow: hidden;
  border-radius: 8px;
}

.el-overlay-dialog .el-dialog.un-dialog .el-dialog__header {
  padding: 22px 24px 16px;
  margin: 0;
}

.el-overlay-dialog .el-dialog.un-dialog .el-dialog__body {
  max-height: calc(100vh - 260px);
  padding: 0 24px 16px;
  overflow: auto;
}

.el-overlay-dialog .el-dialog.un-dialog .el-dialog__footer {
  padding: 12px 24px;
  border-top: 1px solid var(--el-border-color-lighter);
}

.un-head {
  position: relative;
  display: flex;
  gap: 14px;
  align-items: center;
  padding-right: 32px;
}

.un-head__icon {
  flex: none;
  width: 48px;
  height: 48px;
  object-fit: contain;
}

.un-head__title {
  display: flex;
  gap: 10px;
  align-items: center;
  font-size: 22px;
  font-weight: 700;
  line-height: 1.3;
  color: var(--el-text-color-primary);
}

.un-head__sub {
  margin-top: 4px;
  font-size: 14px;
  color: var(--el-text-color-secondary);
}

.un-head__close {
  position: absolute;
  top: -4px;
  right: -6px;
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  padding: 6px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  background: none;
  border: 0;
  border-radius: 4px;
}

.un-head__close:hover {
  background: var(--el-fill-color);
}

/* 浅蓝信息条 */
.un-bar {
  position: relative;
  display: flex;
  gap: 22px;
  align-items: center;
  min-height: 86px;
  padding: 14px 128px 14px 18px;
  background: linear-gradient(
    90deg,
    var(--el-color-primary-light-9),
    var(--el-color-primary-light-8)
  );
  border-radius: 4px;
}

.un-bar__label {
  display: flex;
  gap: 6px;
  align-items: center;
  font-size: 13px;
  color: var(--el-text-color-regular);
  white-space: nowrap;
}

.un-bar__num {
  margin-top: 2px;
  font-size: 26px;
  font-weight: 700;
  line-height: 1.25;
  color: var(--el-text-color-primary);
  white-space: nowrap;
}

.un-bar__num--new {
  color: var(--el-color-primary);
}

.un-bar__ed {
  font-size: 12px;
  color: var(--el-text-color-secondary);
}

.un-bar__arrow {
  flex: none;
  width: 22px;
  height: 14px;
  margin-top: 18px;
}

.un-bar__sep {
  flex: none;
  align-self: stretch;
  width: 1px;
  margin: 4px 0;
  background: var(--el-border-color);
}

.un-bar__dot {
  display: inline-block;
  width: 8px;
  height: 8px;
  background: var(--el-color-success);
  border-radius: 50%;
}

.un-bar__when {
  margin-top: 8px;
  font-size: 15px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--el-text-color-primary);
  white-space: nowrap;
}

.un-bar__art {
  position: absolute;
  top: 50%;
  right: 22px;
  width: 84px;
  height: 78px;
  transform: translateY(-50%);
}

.un-switch {
  padding: 8px 12px;
  margin-top: 10px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--el-color-warning-dark-2);
  background: var(--el-color-warning-light-9);
  border-radius: 4px;
}

/* 「更新内容」：左边一道蓝竖条 */
.un-title {
  padding-left: 10px;
  margin: 20px 0 12px;
  font-size: 16px;
  font-weight: 600;
  line-height: 18px;
  color: var(--el-text-color-primary);
  border-left: 3px solid var(--el-color-primary);
}

.un-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  justify-content: flex-end;
}

.el-dialog.un-dialog .un-foot .el-button {
  min-width: 96px;
  height: 36px;
  padding: 0 18px;
  margin: 0;
  font-size: 15px;
}

.el-dialog.un-dialog .un-foot .el-button.un-foot__later {
  --el-button-bg-color: var(--el-fill-color);
  --el-button-border-color: var(--el-fill-color);
  --el-button-hover-bg-color: var(--el-fill-color-dark);
  --el-button-hover-border-color: var(--el-fill-color-dark);
  --el-button-hover-text-color: var(--el-text-color-primary);
}

.el-dialog.un-dialog .un-foot .el-button.un-foot__log {
  --el-button-text-color: var(--el-color-primary);
  --el-button-border-color: var(--el-color-primary);
  --el-button-hover-text-color: var(--el-color-primary);
  --el-button-hover-bg-color: var(--el-color-primary-light-9);
  --el-button-hover-border-color: var(--el-color-primary);
}

/* 窄屏：信息条竖着排，不放右边的大图标 */
@media (max-width: 640px) {
  .un-bar {
    flex-wrap: wrap;
    gap: 12px 16px;
    padding-right: 18px;
  }

  .un-bar__sep,
  .un-bar__art {
    display: none;
  }

  .un-bar__time {
    flex-basis: 100%;
  }
}
</style>
