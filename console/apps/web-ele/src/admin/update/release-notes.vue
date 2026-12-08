<script setup lang="ts">
import { computed, ref, watch } from 'vue';

import { t } from '#/admin/kit/i18n';

import { linkParts, parseReleaseNotes } from './release-notes';

/**
 * 更新说明的四块样式：每块左边图标 + 名称，右边编号条目（编号四块之间连续，见 release-notes.ts）。
 * 「新版本发布」弹窗和在线更新页共用。
 *
 * 认不出块的（老格式）整段原文显示。字一律当文本放进模板，不用 v-html：
 * 发布记录来自授权服务器，那台服务器出问题时这里不能成为往每个后台注入脚本的口子。
 *
 * history：在线更新页要看完整的更新日志——分隔线之后的历史放在「更早版本的更新说明」里，默认收着；
 * historyOpen 为真时直接展开（从弹窗点「查看完整更新日志」进来）。
 */
const props = defineProps<{
  history?: boolean;
  historyOpen?: boolean;
  notes?: null | string;
}>();

const parsed = computed(() => parseReleaseNotes(props.notes));
const open = ref(!!props.historyOpen);
watch(
  () => props.historyOpen,
  (v) => {
    if (v) open.value = true;
  },
);
const segments = computed(() => [
  parsed.value.current,
  ...(props.history && open.value ? parsed.value.history : []),
]);
const hasHistory = computed(
  () => !!props.history && parsed.value.history.length > 0,
);
</script>

<template>
  <div class="rn">
    <template v-for="(seg, i) in segments" :key="i">
      <!-- 历史：前面是「更早版本的更新说明」开关，每段标题是分隔线上的字 -->
      <section :class="i === 0 ? 'rn-seg' : 'rn-seg rn-seg--history'">
        <div v-if="seg.title" class="rn-seg__title">{{ seg.title }}</div>
        <template v-if="seg.sections.length > 0">
          <div
            v-for="s in seg.sections"
            :key="s.kind"
            class="rn-block"
            :data-kind="s.kind"
          >
            <div class="rn-block__head">
              <span class="rn-block__icon" aria-hidden="true">
                <!-- 新增功能：方块 -->
                <svg v-if="s.kind === 'feature'" viewBox="0 0 24 24">
                  <path
                    d="M12 2.6 20.4 7.3v9.4L12 21.4l-8.4-4.7V7.3z"
                    fill="currentColor"
                    opacity=".32"
                  />
                  <path
                    d="M8.3 9.4 12 11.6l3.7-2.2M12 11.6v4.6"
                    fill="none"
                    stroke="currentColor"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    stroke-width="2.2"
                  />
                </svg>
                <!-- 问题修复：虫子 -->
                <svg v-else-if="s.kind === 'fix'" viewBox="0 0 24 24">
                  <path d="M8.6 7.2a3.4 3.4 0 0 1 6.8 0z" fill="currentColor" />
                  <rect
                    x="7.2"
                    y="8.2"
                    width="9.6"
                    height="12.2"
                    rx="4.8"
                    fill="currentColor"
                  />
                  <path
                    d="M12 9.6v9.4"
                    stroke="var(--rn-icon-bg)"
                    stroke-width="1.4"
                  />
                  <path
                    d="M3.6 9.2 7.2 11M20.4 9.2 16.8 11M3 14.4h4.2M21 14.4h-4.2M4.2 19.6l3.4-2.4M19.8 19.6l-3.4-2.4M9.6 3.4l1 1.6M14.4 3.4l-1 1.6"
                    fill="none"
                    stroke="currentColor"
                    stroke-linecap="round"
                    stroke-width="1.8"
                  />
                </svg>
                <!-- 优化：仪表盘 -->
                <svg v-else-if="s.kind === 'improve'" viewBox="0 0 24 24">
                  <circle
                    cx="12"
                    cy="12"
                    r="9.6"
                    fill="currentColor"
                    opacity=".32"
                  />
                  <path
                    d="M12 13.6 15.2 7.6"
                    stroke="currentColor"
                    stroke-linecap="round"
                    stroke-width="2.2"
                  />
                  <circle cx="12" cy="13.6" r="2.3" fill="currentColor" />
                </svg>
                <!-- 升级注意事项：i -->
                <svg v-else viewBox="0 0 24 24">
                  <circle
                    cx="12"
                    cy="12"
                    r="9.6"
                    fill="currentColor"
                    opacity=".32"
                  />
                  <rect
                    x="10.7"
                    y="10.2"
                    width="2.6"
                    height="7.4"
                    rx="1.3"
                    fill="currentColor"
                  />
                  <circle cx="12" cy="7.2" r="1.5" fill="currentColor" />
                </svg>
              </span>
              <span class="rn-block__name">{{ t(s.title) }}</span>
            </div>
            <ol class="rn-block__items">
              <li v-for="it in s.items" :key="it.no" class="rn-item">
                <span class="rn-item__no">{{ it.no }}.</span>
                <span class="rn-item__text"
                  ><template v-for="(p, k) in linkParts(it.text)" :key="k"
                    ><a
                      v-if="p.href"
                      :href="p.href"
                      rel="noopener noreferrer"
                      target="_blank"
                      >{{ p.text }}</a
                    ><template v-else>{{ p.text }}</template></template
                  ></span
                >
              </li>
            </ol>
          </div>
        </template>
        <div v-else-if="seg.raw" class="rn-raw">{{ seg.raw }}</div>
        <div v-else class="rn-empty">{{ t('暂无更新说明') }}</div>
      </section>
      <button
        v-if="i === 0 && hasHistory"
        class="rn-history__toggle"
        type="button"
        @click="open = !open"
      >
        {{
          open
            ? t('收起更早版本的更新说明')
            : t('更早版本的更新说明（{n} 段）', { n: parsed.history.length })
        }}
      </button>
    </template>
  </div>
</template>

<style scoped>
.rn {
  --rn-icon-bg: var(--el-color-primary-light-9);

  font-size: 14px;
  color: var(--el-text-color-regular);
}

.rn-seg + .rn-seg {
  margin-top: 14px;
}

.rn-seg__title {
  margin-bottom: 8px;
  font-size: 13px;
  font-weight: 600;
  color: var(--el-text-color-secondary);
}

/* 一块：左边图标 + 名称，竖线隔开，右边编号条目 */
.rn-block {
  display: flex;
  align-items: stretch;
  padding: 10px 16px;
  background: var(--el-fill-color-light);
  border-radius: 4px;
}

.rn-block + .rn-block {
  margin-top: 8px;
}

.rn-block__head {
  display: flex;
  flex: none;
  gap: 12px;
  align-items: center;
  width: 196px;
  padding-right: 12px;
  border-right: 1px solid var(--el-border-color-lighter);
}

.rn-block__icon {
  display: inline-grid;
  flex: none;
  place-items: center;
  width: 38px;
  height: 38px;
  color: var(--el-color-primary);
  background: var(--rn-icon-bg);
  border-radius: 4px;
}

.rn-block__icon svg {
  width: 20px;
  height: 20px;
}

.rn-block__name {
  font-size: 15px;
  font-weight: 600;
  color: var(--el-text-color-primary);
}

.rn-block__items {
  flex: 1;
  min-width: 0;
  padding: 0 0 0 24px;
  margin: 0;
  list-style: none;
}

.rn-item {
  display: flex;
  gap: 4px;
  margin: 4px 0;
  line-height: 1.7;
}

.rn-item__no {
  flex: none;
}

.rn-item__text {
  min-width: 0;
  overflow-wrap: anywhere;
  white-space: pre-line;
}

.rn-item__text a {
  color: var(--el-color-primary);
  text-decoration: underline;
  text-underline-offset: 2px;
}

/* 认不出块的老格式：照原文的样子 */
.rn-raw {
  padding: 12px 16px;
  line-height: 1.8;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
  background: var(--el-fill-color-light);
  border-radius: 4px;
}

.rn-empty {
  color: var(--el-text-color-placeholder);
}

.rn-history__toggle {
  padding: 0;
  margin-top: 12px;
  font-size: 13px;
  color: var(--el-color-primary);
  cursor: pointer;
  background: none;
  border: 0;
}

.rn-history__toggle:hover {
  text-decoration: underline;
}

/* 窄屏：名称放到条目上面 */
@media (max-width: 640px) {
  .rn-block {
    flex-direction: column;
    gap: 8px;
  }

  .rn-block__head {
    width: auto;
    padding: 0 0 8px;
    border-right: 0;
    border-bottom: 1px solid var(--el-border-color-lighter);
  }

  .rn-block__items {
    padding-left: 0;
  }
}
</style>
