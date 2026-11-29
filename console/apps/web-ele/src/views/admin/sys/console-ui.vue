<script lang="ts" setup>
import type { ConsoleUi, ConsoleUiState } from '#/api/console-ui';

import { computed, onMounted, ref } from 'vue';

import {
  ElAlert,
  ElButton,
  ElMessage,
  ElMessageBox,
  ElTag,
} from 'element-plus';

import { art, KitCard, KitPage, t } from '#/admin/kit';
import { getConsoleUi, setConsoleUi } from '#/api/console-ui';

/**
 * 控制台版本：全站用新版控制台还是经典版控制台（只有带经典版的商业版有这一页，
 * 菜单在 features.classic_console 为 true 时才出现）。
 *
 * 切到经典版以后，经典版页面右下角有后端注入的「切换到新版控制台」，指向
 * /console/sys/console-ui?ui=new，所以两种状态下都进得来。切换成功后直接跳到接口给的 redirect。
 */
defineOptions({ name: 'AdminConsoleUi' });

interface Option {
  art: string;
  desc: string;
  key: ConsoleUi;
  path: string;
  title: string;
}

const loading = ref(true);
const saving = ref<'' | ConsoleUi>('');
const state = ref<ConsoleUiState | null>(null);
const loadError = ref('');

const NAMES: Record<ConsoleUi, string> = {
  classic: '经典版控制台',
  new: '新版控制台',
};

const options = computed((): Option[] => [
  {
    art: 'icons-feature-3',
    desc: t(
      '现在这一套：窄侧栏加九宫格，客户端和管理后台都在这里，新功能只加在这一套。',
    ),
    key: 'new',
    path: state.value?.paths?.new || '/console/',
    title: t(NAMES.new),
  },
  {
    art: 'icons-product-6',
    desc: t(
      '原来那一套，已经冻结，不再加新功能。新版里新加的页面在经典版里没有入口。',
    ),
    key: 'classic',
    path: state.value?.paths?.classic || '/classic/',
    title: t(NAMES.classic),
  },
]);

/** 本浏览器临时选的那一套（地址带过 ?ui=），跟随全站时为空 */
const browserPick = computed(() => state.value?.browser_ui || '');

async function load() {
  loading.value = true;
  loadError.value = '';
  try {
    state.value = await getConsoleUi();
  } catch (error: any) {
    state.value = null;
    loadError.value = error?.message || t('数据加载失败，请稍后再试');
  } finally {
    loading.value = false;
  }
}

async function switchTo(opt: Option) {
  const toClassic = opt.key === 'classic';
  try {
    await ElMessageBox.confirm(
      toClassic
        ? t(
            '全站切到经典版以后，所有管理员和客户打开控制台都会进经典版。经典版页面右下角有「切换到新版控制台」，可以随时切回来。',
          )
        : t('全站切回新版控制台，所有管理员和客户打开控制台都会进新版。'),
      toClassic ? t('全站切到经典版？') : t('全站切回新版？'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('切换'),
        type: 'warning',
      },
    );
  } catch {
    return;
  }
  saving.value = opt.key;
  try {
    const r = await setConsoleUi(opt.key);
    ElMessage.success(t('已切换，正在打开{v1}…', { v1: t(NAMES[opt.key]) }));
    // 后端给的地址直接跳（/console/ 或 /classic/）；没给就留在这一页刷新状态
    if (r?.redirect) {
      window.location.href = r.redirect;
      return;
    }
    state.value = r;
  } catch (error: any) {
    ElMessage.error(error?.message || t('切换失败'));
  } finally {
    saving.value = '';
  }
}

/** 本浏览器恢复跟随全站：任意页面带 ?ui=auto，后端清掉 Cookie */
function followSite() {
  const url = new URL(window.location.href);
  url.searchParams.set('ui', 'auto');
  window.location.href = url.toString();
}

onMounted(load);
</script>

<template>
  <KitPage>
    <template #actions>
      <ElButton :loading="loading" @click="load">{{ t('刷新') }}</ElButton>
    </template>

    <ElAlert
      v-if="loadError"
      :closable="false"
      :title="loadError"
      show-icon
      style="margin-bottom: 12px"
      type="error"
    />

    <template v-if="state">
      <div class="kit-facts">
        <div class="kit-fact">
          <div class="kit-fact__k">{{ t('全站在用') }}</div>
          <div class="kit-fact__v">{{ t(NAMES[state.ui]) }}</div>
          <div class="kit-fact__s">
            {{ t('管理员和客户打开控制台时进的那一套') }}
          </div>
        </div>
        <div class="kit-fact">
          <div class="kit-fact__k">{{ t('这个浏览器') }}</div>
          <div class="kit-fact__v">
            {{ browserPick ? t(NAMES[browserPick]) : t('跟随全站') }}
          </div>
          <div class="kit-fact__s">
            {{
              browserPick
                ? t('地址里带过 ?ui=，只影响这个浏览器')
                : t('没有单独选过')
            }}
          </div>
        </div>
        <div class="kit-fact">
          <div class="kit-fact__k">{{ t('经典版') }}</div>
          <div class="kit-fact__v">
            <ElTag
              :type="state.classic_available ? 'success' : 'info'"
              size="small"
            >
              {{ state.classic_available ? t('已内嵌') : t('没有') }}
            </ElTag>
          </div>
          <div class="kit-fact__s">
            {{
              state.classic_available
                ? t('程序里带着经典版控制台，挂在 {v1}', {
                    v1: state.paths?.classic || '/classic/',
                  })
                : t('这个程序里没有经典版，只能用新版')
            }}
          </div>
        </div>
      </div>

      <ElAlert
        v-if="browserPick && browserPick !== state.ui"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
        type="info"
      >
        <template #title>
          {{
            t('这个浏览器临时用的是{v1}，全站用的是{v2}', {
              v1: t(NAMES[browserPick]),
              v2: t(NAMES[state.ui]),
            })
          }}
        </template>
        <ElButton link type="primary" @click="followSite">
          {{ t('恢复跟随全站') }}
        </ElButton>
      </ElAlert>

      <div class="cu-options">
        <div
          v-for="opt in options"
          :key="opt.key"
          :class="{ 'is-on': state.ui === opt.key }"
          class="cu-option"
        >
          <img :src="art(opt.art)" alt="" />
          <div class="cu-option__main">
            <div class="cu-option__title">
              {{ opt.title }}
              <ElTag v-if="state.ui === opt.key" size="small" type="success">
                {{ t('全站在用') }}
              </ElTag>
              <ElTag
                v-if="state.current_ui === opt.key && state.ui !== opt.key"
                effect="plain"
                size="small"
              >
                {{ t('这个浏览器在用') }}
              </ElTag>
            </div>
            <div class="cu-option__desc">{{ opt.desc }}</div>
            <div class="cu-option__path">{{ opt.path }}</div>
          </div>
          <div class="cu-option__ops">
            <ElButton
              :disabled="
                state.ui === opt.key ||
                (opt.key === 'classic' && !state.classic_available) ||
                !!saving
              "
              :loading="saving === opt.key"
              :type="state.ui === opt.key ? 'default' : 'primary'"
              @click="switchTo(opt)"
            >
              {{ state.ui === opt.key ? t('全站在用') : t('全站切换到这一套') }}
            </ElButton>
          </div>
        </div>
      </div>

      <KitCard :header="t('说明')">
        <ul class="cu-notes">
          <li>
            {{
              t(
                '全站切到经典版以后，经典版页面右下角有「切换到新版控制台」，点它回到这一页再切回来。',
              )
            }}
          </li>
          <li>
            {{
              t(
                '只想自己先看看：在控制台地址后面加 ?ui=classic 或 ?ui=new，只影响这个浏览器；加 ?ui=auto 恢复跟随全站。',
              )
            }}
          </li>
          <li>
            {{
              t('切换只换页面，不动数据：两套控制台用的是同一套后端和数据。')
            }}
          </li>
        </ul>
      </KitCard>
    </template>

    <KitCard v-else-if="loading" v-loading="true" style="min-height: 200px" />
  </KitPage>
</template>

<style scoped>
.cu-options {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(320px, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

.cu-option {
  display: flex;
  gap: 16px;
  align-items: flex-start;
  min-width: 0;
  padding: 18px 20px;
  background: var(--k-surface, hsl(var(--card)));
  border: 1px solid var(--k-line, hsl(var(--border)));
  border-radius: 8px;
}

.cu-option.is-on {
  background: linear-gradient(
    100deg,
    hsl(var(--card)) 0 55%,
    hsl(var(--primary) / 9%) 100%
  );
  border-color: hsl(var(--primary) / 45%);
}

.cu-option > img {
  flex: none;
  width: 64px;
  height: 64px;
  object-fit: contain;
}

.cu-option__main {
  flex: 1;
  min-width: 0;
}

.cu-option__title {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  font-size: 16px;
  font-weight: 600;
  line-height: 1.5;
}

.cu-option__desc {
  margin-top: 4px;
  font-size: 13px;
  line-height: 1.7;
  color: var(--k-ink-2, #4b5263);
}

.cu-option__path {
  margin-top: 6px;
  font-family: ui-monospace, monospace;
  font-size: 12px;
  color: var(--k-ink-3, #6a7181);
}

.cu-option__ops {
  flex: none;
  align-self: center;
}

.cu-notes {
  padding-left: 1.2em;
  margin: 0;
  font-size: 13px;
  line-height: 1.9;
  color: var(--k-ink-2, #4b5263);
  list-style: disc;
}

@media (max-width: 640px) {
  .cu-option {
    flex-wrap: wrap;
  }

  .cu-option__ops {
    align-self: flex-start;
    width: 100%;
  }
}
</style>
