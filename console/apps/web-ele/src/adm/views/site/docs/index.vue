<template>
  <kit-page>
    <template #actions>
      <el-radio-group v-model="mode">
        <el-radio-button value="doc">{{ $t('开发文档') }}</el-radio-button>
        <el-radio-button value="api">{{ $t('接口文档') }}</el-radio-button>
      </el-radio-group>
    </template>
    <kit-card>

      <!-- ============ 开发文档 ============ -->
      <div v-if="mode === 'doc'" class="doc-layout">
        <div class="doc-side">
          <div
            v-for="(items, group) in groupedDocs"
            :key="group"
            class="doc-group"
          >
            <div class="doc-group-title">{{ group }}</div>
            <div
              v-for="d in items"
              :key="d.name"
              class="doc-item"
              :class="{ active: current === d.name }"
              @click="openDoc(d.name)"
            >
              {{ d.title }}
            </div>
          </div>
          <el-empty
            v-if="!docs.length && !loading"
            :description="$t('暂无文档')"
            :image-size="60"
          />
        </div>

        <div class="doc-main" v-loading="loading">
          <div v-if="content" class="markdown-body" v-html="renderedHtml"></div>
          <el-empty v-else :description="$t('从左侧选择一篇文档')" />
        </div>
      </div>

      <!-- ============ 接口文档 ============ -->
      <div v-else class="doc-layout">
        <div class="doc-side">
          <el-input
            v-model="apiKeyword"
            :placeholder="$t('搜索路径 / 说明')"
            clearable
            size="small"
            style="margin-bottom: 8px"
          />
          <div class="doc-group-title">
            共 {{ filteredApis.length }} 个接口
          </div>
          <div
            v-for="(a, i) in filteredApis.slice(0, 300)"
            :key="i"
            class="doc-item api-item"
            :class="{ active: currentApi === a.key }"
            @click="currentApi = a.key"
          >
            <span class="api-method" :class="'m-' + a.method">
              {{ a.method.toUpperCase() }}
            </span>
            <span class="api-path">{{ a.path }}</span>
          </div>
        </div>

        <div class="doc-main" v-loading="apiLoading">
          <template v-if="activeApi">
            <h2 style="margin-top: 0">
              <span class="api-method" :class="'m-' + activeApi.method">
                {{ activeApi.method.toUpperCase() }}
              </span>
              <span style="font-family: monospace; margin-left: 8px">
                {{ activeApi.path }}
              </span>
            </h2>
            <p v-if="activeApi.summary" style="color: #666">
              {{ activeApi.summary }}
            </p>
            <p
              v-if="activeApi.description"
              style="color: #888; font-size: 13px"
            >
              {{ activeApi.description }}
            </p>

            <el-descriptions :column="1" border style="margin-top: 16px">
              <el-descriptions-item :label="$t('标签')">
                {{ (activeApi.tags || []).join(', ') || '-' }}
              </el-descriptions-item>
            </el-descriptions>

            <h4 v-if="activeApi.parameters?.length">{{ $t('请求参数') }}</h4>
            <el-table
              v-if="activeApi.parameters?.length"
              :data="activeApi.parameters"
              size="small"
              border
            >
              <el-table-column prop="name" :label="$t('名称')" width="180" />
              <el-table-column prop="in" :label="$t('位置')" width="90" />
              <el-table-column prop="type" :label="$t('类型')" width="100" />
              <el-table-column :label="$t('必填')" width="70">
                <template #default="{ row }">{{
                  row.required ? t('是') : t('否')
                }}</template>
              </el-table-column>
              <el-table-column
                prop="description"
                :label="$t('说明')"
                min-width="160"
              />
            </el-table>

            <h4>{{ $t('响应') }}</h4>
            <el-table :data="responseRows" size="small" border>
              <el-table-column prop="code" :label="$t('状态码')" width="100" />
              <el-table-column
                prop="description"
                :label="$t('说明')"
                min-width="200"
              />
            </el-table>
          </template>
          <el-empty v-else :description="$t('从左侧选择一个接口')" />
        </div>
      </div>
    </kit-card>
  </kit-page>
</template>

<script lang="ts" setup>
  import { useI18n } from '#/admin/kit';
  import { ref, computed, onMounted, watch } from 'vue';
  import { KitMessage } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import 'github-markdown-css/github-markdown-light.css';
  import { renderMarkdown } from '@/utils/markdown';

  const { t } = useI18n();

  const mode = ref<'doc' | 'api'>('doc');

  /* ==================== 开发文档 ==================== */
  interface DocItem {
    name: string;
    title: string;
    group: string;
    size: number;
  }

  const docs = ref<DocItem[]>([]);
  const current = ref('');
  const content = ref('');
  const loading = ref(false);

  const groupedDocs = computed(() => {
    const g: Record<string, DocItem[]> = {};
    docs.value.forEach((d) => {
      (g[d.group] = g[d.group] || []).push(d);
    });
    return g;
  });

  /**
   * 极简 Markdown 渲染。
   * 只覆盖文档里实际用到的语法（标题/表格/代码块/列表/强调/链接），
   * 不引第三方渲染器：文档由本仓库维护、内容可信，够用即可。
   */
  const renderedHtml = computed(() => renderMarkdown(content.value));

  // 渲染与转义统一走 @/utils/markdown（见该文件顶部的安全说明）。
  // 原先这里有一份本地实现，链接地址是在 escapeHtml **之后**才插进
  // href 的，而那个 escapeHtml 不转引号 —— 属性注入和 javascript: 伪协议
  // 都能过。抽成公共实现是为了只有一份、且有安全测试盯着。

  async function loadDocs() {
    loading.value = true;
    try {
      const res =
        await request.get<ApiResult<{ list: DocItem[] }>>('/v1/admin/docs');
      if (res.data.code === 0) {
        docs.value = res.data.data?.list || [];
        if (docs.value.length && !current.value) openDoc(docs.value[0].name);
      }
    } catch (e: any) {
      KitMessage.error(e.message || t('加载文档列表失败'));
    } finally {
      loading.value = false;
    }
  }

  async function openDoc(name: string) {
    current.value = name;
    loading.value = true;
    try {
      const res = await request.get<ApiResult<{ content: string }>>(
        `/v1/admin/docs/${encodeURIComponent(name)}`
      );
      content.value = res.data.code === 0 ? res.data.data?.content || '' : '';
    } catch (e: any) {
      KitMessage.error(e.message || t('加载文档失败'));
      content.value = '';
    } finally {
      loading.value = false;
    }
  }

  /* ==================== 接口文档 ==================== */
  interface ApiEntry {
    key: string;
    path: string;
    method: string;
    summary?: string;
    description?: string;
    tags?: string[];
    parameters?: any[];
    responses?: Record<string, any>;
  }

  const apis = ref<ApiEntry[]>([]);
  const apiLoading = ref(false);
  const apiKeyword = ref('');
  const currentApi = ref('');

  const filteredApis = computed(() => {
    const kw = apiKeyword.value.trim().toLowerCase();
    if (!kw) return apis.value;
    return apis.value.filter(
      (a) =>
        a.path.toLowerCase().includes(kw) ||
        (a.summary || '').toLowerCase().includes(kw) ||
        (a.tags || []).join(',').toLowerCase().includes(kw)
    );
  });

  const activeApi = computed(() =>
    apis.value.find((a) => a.key === currentApi.value)
  );

  const responseRows = computed(() => {
    const r = activeApi.value?.responses || {};
    return Object.keys(r).map((code) => ({
      code,
      description: r[code]?.description || ''
    }));
  });

  async function loadSwagger() {
    apiLoading.value = true;
    try {
      const res = await request.get<any>('/v1/admin/docs-swagger');
      const spec = res.data;
      const list: ApiEntry[] = [];
      Object.keys(spec.paths || {}).forEach((p) => {
        Object.keys(spec.paths[p]).forEach((m) => {
          const op = spec.paths[p][m];
          list.push({
            key: `${m}:${p}`,
            path: p,
            method: m,
            summary: op.summary,
            description: op.description,
            tags: op.tags,
            parameters: op.parameters,
            responses: op.responses
          });
        });
      });
      list.sort((a, b) => a.path.localeCompare(b.path));
      apis.value = list;
    } catch (e: any) {
      KitMessage.error(e.message || t('加载接口文档失败'));
    } finally {
      apiLoading.value = false;
    }
  }

  watch(mode, (m) => {
    if (m === 'api' && !apis.value.length) loadSwagger();
  });

  onMounted(loadDocs);
</script>

<style lang="scss" scoped>
  .doc-layout {
    display: flex;
    gap: 16px;
    min-height: 560px;
  }
  .doc-side {
    width: 260px;
    flex-shrink: 0;
    border-right: 1px solid var(--el-border-color-lighter);
    padding-right: 12px;
    max-height: 72vh;
    overflow-y: auto;
  }
  .doc-main {
    flex: 1;
    min-width: 0;
    max-height: 72vh;
    overflow-y: auto;
    padding: 0 8px;
  }
  /* 手机宽度：目录在上（最高 200px，自己滚）、正文在下占满宽——左右并排时正文只剩几十像素，一个字一行 */
  @media (max-width: 768px) {
    .doc-layout {
      flex-direction: column;
      gap: 12px;
    }
    .doc-side {
      width: 100%;
      max-height: 200px;
      padding-right: 0;
      padding-bottom: 8px;
      border-right: 0;
      border-bottom: 1px solid var(--el-border-color-lighter);
    }
    .doc-main {
      max-height: none;
      padding: 0;
    }
  }
  .doc-group {
    margin-bottom: 14px;
  }
  .doc-group-title {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    padding: 4px 8px;
  }
  .doc-item {
    padding: 7px 10px;
    border-radius: 6px;
    cursor: pointer;
    font-size: 14px;
    &:hover {
      background: var(--el-fill-color-light);
    }
    &.active {
      background: var(--el-color-primary-light-9);
      color: var(--el-color-primary);
      font-weight: 600;
    }
  }
  .api-item {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
  }
  .api-path {
    font-family: monospace;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .api-method {
    display: inline-block;
    padding: 1px 6px;
    border-radius: 4px;
    font-size: 11px;
    font-weight: 700;
    color: #fff;
    flex-shrink: 0;
    &.m-get {
      background: #1657e0;
    }
    &.m-post {
      background: #0ea371;
    }
    &.m-put {
      background: #f59e0b;
    }
    &.m-delete {
      background: #ef4444;
    }
  }
  :deep(.markdown-body) {
    font-size: 14px;
    table {
      display: table;
      width: 100%;
    }
  }
</style>
