<!-- 帮助文档（用户端知识库） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="KbListTable"
      >
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.keyword"
              :placeholder="$t('搜索标题')"
              clearable
              style="width: 200px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-button type="primary" @click="reload">{{ $t('搜索') }}</el-button>
          </el-space>
        </template>
        <template #title="{ row }">
          <el-link
            type="primary"
            :underline="false"
            @click="openArticle(row.id)"
            >{{ row.title }}</el-link
          >
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 定宽上限 + 窄屏占满：55% 在手机上只剩两百来像素，正文没法看 -->
    <el-drawer
      v-model="drawerVisible"
      :title="article?.title || ''"
      :size="mobile ? '92%' : '880px'"
    >
      <div v-if="article" class="kb-article">
        <div class="kb-meta">
          <el-tag v-if="article.category" size="small" effect="plain">{{
            article.category
          }}</el-tag>
          <span>浏览 {{ article.views }}</span>
          <span>更新于 {{ article.updated_at }}</span>
        </div>
        <div class="kb-content">{{ article.content }}</div>
      </div>
    </el-drawer>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listKbArticles,
    getKbArticle,
    type KbArticleItem
  } from '@/api/smart/ticket';
  import { useMobile } from '@/utils/use-mobile';

  defineOptions({ name: 'KbList' });

  const { t } = useI18n();

  const { mobile } = useMobile();
  const tableRef = ref<any>(null);
  const where = reactive<{ keyword?: string }>({});
  const drawerVisible = ref(false);
  const article = ref<KbArticleItem | null>(null);

  const columns = computed<Columns>(() => [
    { columnKey: 'title', label: t('标题'), slot: 'title', minWidth: 280 },
    {
      prop: 'category',
      label: t('分类'),
      width: 130,
      formatter: (r: any) => r.category || '-'
    },
    { prop: 'views', label: t('浏览'), width: 90, align: 'center' },
    { prop: 'updated_at', label: t('更新时间'), width: 165 }
  ]);

  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listKbArticles({ page, limit, ...where });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });

  const openArticle = (id: number) => {
    getKbArticle(id)
      .then((a) => {
        article.value = a;
        drawerVisible.value = true;
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };

  // 地址上带 ?id=文章ID 时直接打开这一篇（顶栏搜索点进来的）
  const route = useRoute();
  watch(
    () => Number(route.query.id) || 0,
    (id) => id && openArticle(id),
    { immediate: true }
  );
</script>

<style lang="scss" scoped>
  .kb-meta {
    display: flex;
    align-items: center;
    gap: 12px;
    color: var(--el-text-color-secondary);
    font-size: 13px;
    margin-bottom: 16px;
  }
  .kb-content {
    white-space: pre-wrap;
    line-height: 1.8;
    color: var(--el-text-color-regular);
    // 文档里常有长链接/命令，不断行会横向撑破抽屉
    overflow-wrap: break-word;
  }
</style>
