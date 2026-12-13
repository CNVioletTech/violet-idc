<script lang="ts" setup>
import type { CatalogCategory, CatalogItem } from '#/api/shop';

import { computed, onMounted, ref } from 'vue';

import { cycleUnit, getCatalog, money } from '#/api/shop';
import { parseDesc } from '#/api/storefront';
import { isGuest } from '#/console/guest';
import { t } from '#/console/i18n';
import { useTabPage } from '#/console/tab-cache';

import { productIcon } from './parts/art';

/**
 * 选购产品：按分类看在售商品，点进去配置。
 * 一级分类做页签，二级分类归到所属的一级下面。
 *
 * 访客（没登录）也能看这一页，那时外面套的是官网的页头页脚（layouts/guest.vue），
 * 内容跟官网一样居中限宽；登录后在控制台里是平铺的。
 */
const guest = isGuest();
const loading = ref(true);
const categories = ref<CatalogCategory[]>([]);
const products = ref<CatalogItem[]>([]);
const active = ref(0);
const keyword = ref('');

/** 分类 id → 它所属的一级分类 id */
const rootOf = computed(() => {
  const parent = new Map(categories.value.map((c) => [c.id, c.parent_id]));
  const map = new Map<number, number>();
  for (const c of categories.value) {
    let id = c.id;
    for (let i = 0; i < 5 && (parent.get(id) ?? 0) > 0; i++)
      id = parent.get(id)!;
    map.set(c.id, id);
  }
  return map;
});

const tabs = computed(() => {
  const count = new Map<number, number>();
  for (const p of products.value) {
    const root = rootOf.value.get(p.category_id) ?? p.category_id;
    count.set(root, (count.get(root) ?? 0) + 1);
  }
  return categories.value
    .filter((c) => !c.parent_id && (count.get(c.id) ?? 0) > 0)
    .map((c) => ({ count: count.get(c.id)!, id: c.id, name: c.name }));
});

const list = computed(() => {
  const q = keyword.value.trim().toLowerCase();
  return products.value.filter((p) => {
    if (
      active.value &&
      (rootOf.value.get(p.category_id) ?? p.category_id) !== active.value
    )
      return false;
    return (
      !q || `${p.name} ${p.desc} ${p.category_name}`.toLowerCase().includes(q)
    );
  });
});

const iconFor = (p: CatalogItem) => productIcon(`${p.category_name} ${p.name}`);

/**
 * 商品简介拆开用：第一行是一句话介绍，后面的「名称：值」行是规格（官网商品卡的同一套写法）。
 * 没按这个格式写的商品只有介绍，没有规格格子。
 */
const cards = computed(() =>
  list.value.map((p) => {
    const d = parseDesc(p.desc);
    return {
      intro: d.intro,
      p,
      specs: [
        ...(d.region ? [{ name: t('地区'), value: d.region }] : []),
        ...d.specs,
      ].slice(0, 4),
    };
  }),
);

async function load() {
  try {
    const d = await getCatalog();
    categories.value = d.categories;
    products.value = d.products;
    // 选着的分类下架了：回到「全部」
    if (active.value && !d.categories.some((c) => c.id === active.value))
      active.value = 0;
  } catch {
    /* 已提示；切回页签时取不到就留着原来的 */
  } finally {
    loading.value = false;
  }
}

onMounted(load);
// 页签缓存（console/tab-cache.ts）：这页不看地址；切回来悄悄重取一次目录（上下架、价格可能变了），
// 选着的分类和搜索词不动。访客版式没有页签，这一句不起作用
useTabPage(load);
</script>

<template>
  <div class="ct" :class="{ 'ct--guest': guest }">
    <header class="ct-head">
      <h1>{{ t('选购产品') }}</h1>
      <span class="ct-sp"></span>
      <input
        v-model="keyword"
        :aria-label="t('搜索商品')"
        class="ct-search"
        :placeholder="t('搜索商品名称')"
      />
    </header>

    <section v-loading="loading" class="sc-card">
      <div v-if="tabs.length > 1" class="ct-tabs" role="tablist">
        <button
          :aria-selected="active === 0"
          :class="{ on: active === 0 }"
          role="tab"
          type="button"
          @click="active = 0"
        >
          {{ t('全部') }}<b>{{ products.length }}</b>
        </button>
        <button
          v-for="tab in tabs"
          :key="tab.id"
          :aria-selected="active === tab.id"
          :class="{ on: active === tab.id }"
          role="tab"
          type="button"
          @click="active = tab.id"
        >
          {{ tab.name }}<b>{{ tab.count }}</b>
        </button>
      </div>

      <div v-if="list.length > 0" class="ct-grid">
        <RouterLink
          v-for="{ p, intro, specs } in cards"
          :key="p.id"
          class="ct-item"
          :to="`/buy/${p.id}`"
        >
          <img :src="iconFor(p)" alt="" />
          <span class="ct-name"
            >{{ p.name }}<i v-if="p.hot">{{ t('热门') }}</i></span
          >
          <span class="sc-muted sc-small">{{ p.category_name }}</span>
          <span class="ct-desc sc-muted sc-small">{{ intro }}</span>
          <span v-if="specs.length > 0" class="ct-specs">
            <span v-for="sp in specs" :key="sp.name">
              <small>{{ sp.name }}</small
              >{{ sp.value }}
            </span>
          </span>
          <span class="ct-foot">
            <span v-if="p.price" class="ct-price">
              <small>¥</small>{{ money(p.price)
              }}<small v-if="cycleUnit(p.cycle)"
                >/{{ t(cycleUnit(p.cycle)) }}</small
              ><small> {{ t('起') }}</small>
            </span>
            <span v-else class="sc-muted">{{ t('价格见配置页') }}</span>
            <span class="sc-btn sc-btn--pri sc-btn--sm">{{ t('去配置') }}</span>
          </span>
        </RouterLink>
      </div>

      <div v-else-if="!loading" class="ct-empty">
        <template v-if="products.length === 0">
          {{ t('还没有上架的商品，请联系客服。') }}
        </template>
        <template v-else>{{
          t('没有找到「{keyword}」。换个词，或者清空搜索。', {
            keyword: keyword.trim(),
          })
        }}</template>
      </div>
    </section>
  </div>
</template>

<style scoped>
.ct {
  padding: 16px;
  font-size: 14px;
}

.ct--guest {
  box-sizing: border-box;
  max-width: 1280px;
  padding: 24px clamp(16px, 4vw, 48px) 56px;
  margin: 0 auto;
}

.ct-head {
  display: flex;
  gap: 8px;
  align-items: center;
  min-height: 32px;
  margin-bottom: 16px;
}

.ct-head h1 {
  font-size: 16px;
  font-weight: 600;
}

.ct-sp {
  flex: 1;
}

.ct-search {
  width: 260px;
  max-width: 50vw;
  height: 32px;
  padding: 4px 11px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
  transition:
    border-color 0.2s,
    box-shadow 0.2s;
}

.ct-search:hover {
  border-color: hsl(var(--primary) / 80%);
}

.ct-search:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

/* 分类页签：和各中心的线条页签（pg-tabs）一个样 */
.ct-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 0 32px;
  padding: 0 24px;
  overflow: hidden;
  border-bottom: 1px solid var(--sc-split, hsl(var(--border)));
}

.ct-tabs button {
  padding: 12px 0;
  margin-bottom: -1px;
  color: var(--sc-text, inherit);
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
}

.ct-tabs button:hover {
  color: hsl(var(--primary) / 80%);
}

.ct-tabs button b {
  margin-left: 4px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.ct-tabs button.on {
  color: hsl(var(--primary));
  text-shadow: 0 0 0.25px currentcolor;
  border-bottom-color: hsl(var(--primary));
}

.ct-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 16px;
  padding: 24px;
}

.ct-item {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-height: 150px;
  padding: 16px;
  color: hsl(var(--foreground));
  border: 1px solid var(--sc-split, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
  transition:
    border-color 0.2s,
    box-shadow 0.2s;
}

.ct-item:hover {
  border-color: hsl(var(--primary));
  box-shadow: 0 2px 8px rgb(0 0 0 / 9%);
}

.ct-item img {
  position: absolute;
  top: 12px;
  right: 12px;
  width: 48px;
  height: 48px;
  object-fit: contain;
}

.ct-name {
  padding-right: 56px;
  font-size: 16px;
  font-weight: 600;
}

.ct-name i {
  padding: 0 7px;
  margin-left: 6px;
  font-size: 12px;
  font-style: normal;
  font-weight: 400;
  line-height: 20px;
  vertical-align: 1px;
  color: var(--sc-warn, #d46b08);
  background: var(--sc-warn-bg, #fff7e6);
  border: 1px solid var(--sc-warn-bd, #ffd591);
  border-radius: var(--sc-radius, 2px);
}

.ct-desc {
  display: -webkit-box;
  margin-top: 4px;
  overflow: hidden;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}

/* 规格格子：不铺底色，上面一条细线和介绍隔开 */
.ct-specs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px 12px;
  padding-top: 10px;
  margin-top: 10px;
  border-top: 1px solid var(--sc-split, hsl(var(--border)));
}

.ct-specs > span {
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 14px;
  font-weight: 600;
  white-space: nowrap;
}

.ct-specs small {
  display: block;
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.ct-foot {
  display: flex;
  gap: 8px;
  align-items: flex-end;
  justify-content: space-between;
  padding-top: 12px;
  margin-top: auto;
}

.ct-price {
  font-size: 22px;
  font-weight: 600;
  line-height: 1.2;
  color: var(--sc-err, #cf1322);
}

.ct-price small {
  font-size: 12px;
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

.ct-empty {
  padding: 56px 16px;
  color: hsl(var(--muted-foreground));
  text-align: center;
}

@media (width <= 640px) {
  .ct:not(.ct--guest) {
    padding: 8px;
  }

  .ct-head {
    flex-wrap: wrap;
    padding: 4px 4px 0;
    margin-bottom: 8px;
  }

  .ct-search {
    flex: 1 1 160px;
    width: auto;
    max-width: none;
  }

  .ct-tabs {
    gap: 0 20px;
    padding: 0 16px;
  }

  .ct-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 12px;
    padding: 12px;
  }
}
</style>
