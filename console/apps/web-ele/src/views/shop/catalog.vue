<script lang="ts" setup>
import type { CatalogCategory, CatalogItem } from '#/api/shop';

import { computed, onMounted, ref } from 'vue';

import { cycleUnit, getCatalog, money } from '#/api/shop';
import { parseDesc } from '#/api/storefront';
import { isGuest } from '#/console/guest';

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
        ...(d.region ? [{ name: '地区', value: d.region }] : []),
        ...d.specs,
      ].slice(0, 4),
    };
  }),
);

onMounted(async () => {
  try {
    const d = await getCatalog();
    categories.value = d.categories;
    products.value = d.products;
  } catch {
    /* 已提示 */
  } finally {
    loading.value = false;
  }
});
</script>

<template>
  <div class="ct" :class="{ 'ct--guest': guest }">
    <header class="ct-head">
      <h1>选购产品</h1>
      <span class="ct-sp"></span>
      <input
        v-model="keyword"
        aria-label="搜索商品"
        class="ct-search"
        placeholder="搜索商品名称"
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
          全部<b>{{ products.length }}</b>
        </button>
        <button
          v-for="t in tabs"
          :key="t.id"
          :aria-selected="active === t.id"
          :class="{ on: active === t.id }"
          role="tab"
          type="button"
          @click="active = t.id"
        >
          {{ t.name }}<b>{{ t.count }}</b>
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
          <span class="ct-name">{{ p.name }}<i v-if="p.hot">热门</i></span>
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
                >/{{ cycleUnit(p.cycle) }}</small
              ><small> 起</small>
            </span>
            <span v-else class="sc-muted">价格见配置页</span>
            <span class="sc-btn sc-btn--pri sc-btn--sm">去配置</span>
          </span>
        </RouterLink>
      </div>

      <div v-else-if="!loading" class="ct-empty">
        <template v-if="products.length === 0">
          还没有上架的商品，请联系客服。
        </template>
        <template v-else
          >没有找到「{{ keyword.trim() }}」。换个词，或者清空搜索。</template
        >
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
  margin-bottom: 12px;
}

.ct-head h1 {
  font-size: 18px;
  font-weight: 600;
}

.ct-sp {
  flex: 1;
}

.ct-search {
  width: 260px;
  max-width: 50vw;
  height: 32px;
  padding: 0 10px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid hsl(var(--border));
  border-radius: 6px;
}

.ct-search:focus {
  border-color: hsl(var(--primary));
}

.ct-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  padding: 10px 12px 0;
  overflow: hidden;
  border-bottom: 1px solid hsl(var(--border));
}

.ct-tabs button {
  padding: 8px 12px;
  margin-bottom: -1px;
  color: hsl(var(--muted-foreground));
  cursor: pointer;
  background: none;
  border: 0;
  border-bottom: 2px solid transparent;
}

.ct-tabs button b {
  margin-left: 4px;
  font-weight: 400;
}

.ct-tabs button.on {
  font-weight: 600;
  color: hsl(var(--primary));
  border-bottom-color: hsl(var(--primary));
}

.ct-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: 12px;
  padding: 16px;
}

.ct-item {
  position: relative;
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-height: 150px;
  padding: 14px 16px;
  color: hsl(var(--foreground));
  border: 1px solid hsl(var(--border));
  border-radius: 8px;
}

.ct-item:hover {
  border-color: hsl(var(--primary));
  box-shadow: 0 4px 14px hsl(var(--primary) / 10%);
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
  font-size: 15px;
  font-weight: 600;
}

.ct-name i {
  padding: 0 6px;
  margin-left: 6px;
  font-size: 11px;
  font-style: normal;
  font-weight: 400;
  color: #b4540a;
  background: #fdf1e3;
  border-radius: 3px;
}

.ct-desc {
  display: -webkit-box;
  margin-top: 4px;
  overflow: hidden;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
}

.ct-specs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 6px;
  margin-top: 10px;
}

.ct-specs > span {
  padding: 5px 8px;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  background: hsl(var(--muted) / 55%);
  border-radius: 6px;
}

.ct-specs small {
  display: block;
  font-size: 11px;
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
  color: #c62f2f;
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
</style>
