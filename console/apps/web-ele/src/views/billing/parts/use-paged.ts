import type { Ref } from 'vue';

import type { Paged } from '#/api/billing';

import { ref, shallowRef, watch } from 'vue';

/**
 * 分页列表的取数逻辑：页码一变就重新取，筛选条件变了回到第一页。
 * 取数失败时列表置空（失败原因由请求层提示）。
 */
export function usePaged<T>(
  fetcher: (page: number, limit: number) => Promise<Paged<T>>,
  limit = 20,
) {
  const page = ref(1);
  // shallowRef：行数据整批替换，不需要深层响应；也避开泛型在 ref 里被展开成 UnwrapRef 的类型问题
  const rows: Ref<T[]> = shallowRef<T[]>([]);
  const total = ref(0);
  const loading = ref(true);
  let seq = 0;

  async function load() {
    const mine = ++seq;
    loading.value = true;
    try {
      const d = await fetcher(page.value, limit);
      if (mine !== seq) return;
      rows.value = d.list;
      total.value = d.count;
    } catch {
      if (mine !== seq) return;
      rows.value = [];
      total.value = 0;
    } finally {
      if (mine === seq) loading.value = false;
    }
  }

  /**
   * 悄悄重新取当前这一页：不转圈，取不到就留着原来的。
   * 页签缓存的页面切回来时用（console/tab-cache.ts 的 useTabPage(refresh)）。
   */
  async function refresh() {
    const mine = ++seq;
    try {
      const d = await fetcher(page.value, limit);
      if (mine !== seq) return;
      rows.value = d.list;
      total.value = d.count;
    } catch {
      /* 留着原来的 */
    } finally {
      // 正转着圈的那次取数被这次顶掉了：圈要收掉
      if (mine === seq) loading.value = false;
    }
  }

  /** 筛选条件变了：回到第一页重新取 */
  function reset() {
    if (page.value === 1) load();
    else page.value = 1;
  }

  watch(page, load);

  return { limit, load, loading, page, refresh, reset, rows, total };
}
