<script lang="ts" setup>
import { computed, nextTick, ref, watch } from 'vue';
import { useRouter } from 'vue-router';

import { ElDrawer } from 'element-plus';

import { t } from '#/console/i18n';
import { groupIconUrl, legacyLinePath } from '#/console/lines';
import { clientGroups } from '#/console/menu-custom';

/**
 * 九宫格：全部产品与服务的目录。可搜索、可收藏，记最近访问。
 * 自己不带按钮，由外面调 show() 打开：窄侧栏底部的「全部」、顶栏搜索下拉里的「全部产品与服务」。
 * 收藏和最近访问存在浏览器本地，换设备不跟随；要跟账号走得等后端有对应接口。
 */
const FAV_KEY = 'smart-console:fav';
const RECENT_KEY = 'smart-console:recent';
const FAV_MAX = 10;
const RECENT_MAX = 5;

const router = useRouter();
const open = ref(false);
const keyword = ref('');
const inputRef = ref<HTMLInputElement>();

function load(key: string): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(key) || '[]');
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string') : [];
  } catch {
    return [];
  }
}
function save(key: string, list: string[]) {
  try {
    localStorage.setItem(key, JSON.stringify(list));
  } catch {
    /* 隐私模式下写不进去，忽略 */
  }
}

const favs = ref<string[]>(load(FAV_KEY));
const recents = ref<string[]>(load(RECENT_KEY));

/**
 * 2.5 时存下的路径是按开通渠道分线的（/rt-12/instances），换成业务线的路径再查目录。
 * 业务线还没取到、或者渠道已经不在了的，原样留着（查不到就不显示）。
 */
function current(path: string) {
  if (!/^\/rt-\d+/.test(path)) return path;
  const to = legacyLinePath(path);
  return to && to !== '/overview' && !to.startsWith('/instances/') ? to : path;
}
const uniq = (list: string[]) => [...new Set(list.map((p) => current(p)))];
const favSet = computed(() => new Set(uniq(favs.value)));

/**
 * path → { 分组名, 页面名 }，收藏和最近访问只存 path，名称随目录变。
 * 目录是套过「菜单定制」的那一份：改过的名字、藏起来的项、加的链接都算；
 * 后台关掉的功能已经不在里面（收藏、最近访问里存过的也一并不显示）。
 */
const index = computed(() => {
  const map = new Map<
    string,
    { group: string; href?: string; title: string }
  >();
  for (const g of clientGroups.value) {
    for (const it of g.items)
      map.set(it.path, {
        group: t(g.title),
        href: it.href,
        title: t(it.title),
      });
  }
  return map;
});

const filtered = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  // 名称先过词表（客户端切成英文时显示、搜索都按英文；中文时原样）
  return clientGroups.value
    .map((g) => ({ ...g, title: t(g.title) }))
    .map((g) => ({
      ...g,
      items: g.items
        .map((it) => ({ ...it, title: t(it.title) }))
        .filter((it) => !q || (g.title + it.title).toLowerCase().includes(q)),
    }))
    .filter((g) => g.items.length > 0);
});
const total = computed(() =>
  filtered.value.reduce((n, g) => n + g.items.length, 0),
);

const favItems = computed(() =>
  uniq(favs.value)
    .map((p) => ({ path: p, ...index.value.get(p) }))
    .filter((x) => x.title),
);
const recentItems = computed(() =>
  uniq(recents.value)
    .map((p) => ({ path: p, ...index.value.get(p) }))
    .filter((x) => x.title),
);

function toggleFav(path: string) {
  // 先把旧路径换成新的，免得同一页存两份、取消收藏取消不掉
  favs.value = uniq(favs.value);
  if (favs.value.includes(path)) {
    favs.value = favs.value.filter((p) => p !== path);
  } else if (favs.value.length < FAV_MAX) {
    favs.value = [...favs.value, path];
  }
  save(FAV_KEY, favs.value);
}

function go(path: string) {
  if (index.value.has(path)) {
    recents.value = [
      path,
      ...uniq(recents.value).filter((p) => p !== path),
    ].slice(0, RECENT_MAX);
    save(RECENT_KEY, recents.value);
  }
  open.value = false;
  // 运营加的外部链接：新标签页打开，不走控制台的路由
  const href = index.value.get(path)?.href;
  if (href) window.open(href, '_blank', 'noopener');
  else router.push(path);
}

watch(open, async (v) => {
  if (!v) return;
  keyword.value = '';
  await nextTick();
  inputRef.value?.focus();
});

defineExpose({ show: () => (open.value = true) });
</script>

<template>
  <ElDrawer
    v-model="open"
    :show-close="false"
    :with-header="false"
    append-to-body
    direction="ltr"
    size="min(880px, 94vw)"
    body-class="sw-drawer-body"
  >
    <div class="sw">
      <div class="sw-head">
        <input
          ref="inputRef"
          v-model="keyword"
          :aria-label="t('搜索服务')"
          :placeholder="t('搜索服务，如 续费、充值、工单')"
        />
        <a href="javascript:;" @click="go('/overview')">{{
          t('控制台总览')
        }}</a>
        <button
          :aria-label="t('关闭')"
          class="sw-x"
          type="button"
          @click="open = false"
        >
          ×
        </button>
      </div>

      <div v-if="recentItems.length > 0" class="sw-recent">
        {{ t('最近访问') }}
        <button
          v-for="it in recentItems"
          :key="it.path"
          class="sw-chip"
          type="button"
          @click="go(it.path)"
        >
          {{ it.group }} / {{ it.title }}
        </button>
      </div>

      <div class="sw-body">
        <aside class="sw-side">
          <h3>
            <svg viewBox="0 0 16 16" aria-hidden="true">
              <path
                d="M8 1.6l1.9 4 4.4.6-3.2 3 .8 4.3L8 11.4l-3.9 2.1.8-4.3-3.2-3 4.4-.6z"
                fill="#e0a100"
              />
            </svg>
            {{ t('我的收藏') }}
            <span class="sw-count">{{ favItems.length }}/{{ FAV_MAX }}</span>
          </h3>
          <div class="sw-fav">
            <a
              v-for="it in favItems"
              :key="it.path"
              href="javascript:;"
              @click="go(it.path)"
            >
              {{ it.group }} / {{ it.title }}
            </a>
            <p v-if="favItems.length === 0">
              {{ t('点服务右边的星标收藏，会固定在这里。') }}
            </p>
          </div>
        </aside>

        <div class="sw-cols">
          <div v-for="g in filtered" :key="g.key" class="sw-group">
            <h4><img :src="groupIconUrl(g)" alt="" />{{ g.title }}</h4>
            <div v-for="it in g.items" :key="it.path" class="sw-item">
              <a href="javascript:;" @click="go(it.path)">{{ it.title }}</a>
              <button
                :aria-label="favSet.has(it.path) ? t('取消收藏') : t('收藏')"
                :aria-pressed="favSet.has(it.path)"
                class="sw-star"
                :class="{ on: favSet.has(it.path) }"
                type="button"
                @click="toggleFav(it.path)"
              >
                ★
              </button>
            </div>
          </div>
          <p v-if="filtered.length === 0" class="sw-none">
            {{
              t('没有找到「{v1}」。换个词，或者提交工单问我们。', {
                v1: keyword,
              })
            }}
          </p>
        </div>
      </div>

      <div class="sw-foot">
        <span>{{ t('共 {n} 项服务', { n: total }) }}</span>
        <a href="javascript:;" @click="go('/support/tickets')">
          {{ t('找不到服务？提交工单') }}
        </a>
      </div>
    </div>
  </ElDrawer>
</template>

<style>
/* 抽屉挂在 body 上，scoped 样式够不着它的 body 容器 */
.sw-drawer-body {
  padding: 0 !important;
}
</style>

<style scoped>
.sw {
  display: flex;
  flex-direction: column;
  height: 100%;
  font-size: 14px;
  color: hsl(var(--foreground));
}

.sw a {
  color: hsl(var(--primary));
}

.sw-head {
  display: flex;
  gap: 12px;
  align-items: center;
  padding: 14px 16px;
  border-bottom: 1px solid hsl(var(--border));
}

.sw-head input {
  flex: 1;
  height: 36px;
  padding: 0 12px;
  color: inherit;
  outline: 0;
  background: hsl(var(--muted));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.sw-head input:focus {
  background: hsl(var(--card));
  border-color: hsl(var(--primary));
}

.sw-x {
  padding: 4px 8px;
  font-size: 20px;
  line-height: 1;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
}

.sw-recent {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 10px 16px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  border-bottom: 1px solid hsl(var(--border));
}

.sw-chip {
  padding: 2px 10px;
  font-size: 12px;
  color: hsl(var(--foreground));
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 99px;
}

.sw-chip:hover {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.sw-body {
  display: grid;
  flex: 1;
  grid-template-columns: 190px 1fr;
  min-height: 0;
}

.sw-side {
  padding: 12px 8px;
  overflow: auto;
  background: hsl(var(--muted) / 50%);
  border-right: 1px solid hsl(var(--border));
}

.sw-side h3 {
  display: flex;
  gap: 6px;
  align-items: center;
  padding: 6px 8px;
  font-size: 12px;
  font-weight: 500;
  color: hsl(var(--muted-foreground));
}

.sw-side h3 svg {
  flex: none;
  width: 14px;
  height: 14px;
}

.sw-count {
  margin-left: auto;
}

.sw-fav {
  padding: 0 8px 10px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.sw-fav a {
  display: block;
  padding: 4px 0;
  color: hsl(var(--foreground));
}

.sw-fav a:hover {
  color: hsl(var(--primary));
}

.sw-cols {
  column-gap: 24px;
  padding: 16px 20px;
  overflow: auto;
  columns: 3 200px;
}

.sw-group {
  margin-bottom: 18px;
  break-inside: avoid;
}

.sw-group h4 {
  display: flex;
  gap: 8px;
  align-items: center;
  padding-bottom: 6px;
  margin-bottom: 4px;
  font-size: 13px;
  font-weight: 600;
  border-bottom: 1px solid hsl(var(--border));
}

.sw-group h4 img {
  width: 22px;
  height: 22px;
  object-fit: contain;
}

.sw-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin: 0 -6px;
  border-radius: 4px;
}

.sw-item:hover {
  background: hsl(var(--primary) / 8%);
}

.sw-item a {
  flex: 1;
  padding: 4px 6px;
  color: hsl(var(--foreground));
}

.sw-item:hover a {
  color: hsl(var(--primary));
}

.sw-star {
  padding: 0 8px;
  font-size: 14px;
  color: hsl(var(--border));
  cursor: pointer;
  background: none;
  border: 0;
}

.sw-star.on {
  color: #e0a100;
}

.sw-none {
  padding: 24px 0;
  color: hsl(var(--muted-foreground));
}

.sw-foot {
  display: flex;
  justify-content: space-between;
  padding: 8px 16px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
  border-top: 1px solid hsl(var(--border));
}

@media (width <= 720px) {
  .sw-body {
    grid-template-columns: 1fr;
  }

  .sw-side {
    display: none;
  }

  /* 窄屏只排得下一栏：多栏布局在限高的容器里放不下时会往右再开新栏，变成横着滚。改成一栏竖着滚 */
  .sw-cols {
    columns: auto;
  }
}
</style>
