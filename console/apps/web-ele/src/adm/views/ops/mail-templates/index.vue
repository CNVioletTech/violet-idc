<!-- 邮件模板：按分类分组展示，魔方同款版式 -->
<template>
  <kit-page>
    <kit-card :body-style="{ paddingBottom: '8px' }">
      <kit-text type="secondary" size="sm">
        {{
          $t(
            '默认的邮件模板用于相应的系统事件通知；也可自行创建模板，在「发送设置」中指定给某个事件使用。正文支持 HTML 与 {ph} 占位符。',
            { ph: '{变量}' }
          )
        }}
      </kit-text>
      <div class="mt-toolbar">
        <el-button type="success" @click="openEdit()">
          <el-icon><Plus /></el-icon>
          <span>{{ $t('添加邮件模板') }}</span>
        </el-button>
        <el-input
          v-model="keyword"
          clearable
          :placeholder="$t('搜索模板名称 / 主题')"
          style="width: 240px"
          @keyup.enter="load"
          @clear="load"
        >
          <template #append>
            <el-button :icon="Search" @click="load" />
          </template>
        </el-input>
        <el-tag v-if="channelState === 'off'" type="danger" effect="plain">
          {{ $t('邮件渠道未启用：请到「插件管理」启用并配置 SMTP') }}
        </el-tag>
        <el-tag v-else-if="channelState === 'on'" type="success" effect="plain">
          {{ $t('邮件渠道已启用') }}
        </el-tag>
        <el-button
          text
          type="primary"
          @click="$router.push('/ops/notify-settings')"
        >
          {{ $t('发送设置') }}
        </el-button>
      </div>
    </kit-card>

    <div v-loading="loading" class="mt-grid">
      <kit-card
        v-for="c in categories"
        :key="c.key"
        :header="c.label + '（' + grouped(c.key).length + '）'"
        :body-style="{ padding: 0 }"
        class="mt-card"
      >
        <el-table
          :data="grouped(c.key)"
          size="small"
          :empty-text="$t('暂无模板')"
        >
          <el-table-column prop="id" label="ID" width="64" align="center" />
          <el-table-column :label="$t('状态')" width="80" align="center">
            <template #default="{ row }">
              <el-switch
                v-model="row.enabled"
                size="small"
                :loading="row._sw"
                @change="(v: any) => toggle(row, !!v)"
              />
            </template>
          </el-table-column>
          <el-table-column :label="$t('模板名称')" min-width="220">
            <template #default="{ row }">
              <el-link type="primary" :underline="false" @click="openEdit(row)">
                {{ row.name }}
              </el-link>
              <el-tag
                v-if="row.is_system"
                size="small"
                type="success"
                effect="plain"
                class="mt-tag"
              >
                {{ $t('系统默认') }}
              </el-tag>
              <el-tag
                v-else-if="row.event"
                size="small"
                type="info"
                effect="plain"
                class="mt-tag"
              >
                {{ eventLabel(row.event) }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column :label="$t('操作')" width="150" align="center">
            <template #default="{ row }">
              <el-link type="primary" :underline="false" @click="openEdit(row)">
                {{ $t('编辑') }}
              </el-link>
              <el-divider direction="vertical" />
              <el-link
                type="primary"
                :underline="false"
                :disabled="row._testing"
                @click="test(row)"
              >
                {{ $t('测试') }}
              </el-link>
              <el-divider direction="vertical" />
              <el-popconfirm
                v-if="!row.is_system"
                :width="240"
                :title="tr('删除模板「{v1}」？', { v1: row.name })"
                @confirm="rm(row)"
              >
                <template #reference>
                  <el-link type="danger" :underline="false">{{
                    $t('删除')
                  }}</el-link>
                </template>
              </el-popconfirm>
              <el-link v-else type="info" :underline="false" disabled>{{
                $t('删除')
              }}</el-link>
            </template>
          </el-table-column>
        </el-table>
      </kit-card>
    </div>

    <notify-template-modal
      v-model="visible"
      channel="email"
      :data="current"
      @done="load"
    />
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { Plus, Search } from '@element-plus/icons-vue';
  import {
    listNotifyTpls,
    toggleNotifyTpl,
    deleteNotifyTpl,
    testNotifyTpl,
    listPlugins,
    type NotifyTemplate
  } from '@/api/smart/admin-system';
  import NotifyTemplateModal from '../notify-template-modal.vue';
  import { useNotifyCatalog } from '../notify-common';

  defineOptions({ name: 'OpsMailTemplates' });

  const { t: tr } = useI18n();
  const { categories, eventLabel } = useNotifyCatalog();
  const list = ref<any[]>([]);
  const loading = ref(false);
  const keyword = ref('');
  const visible = ref(false);
  const current = ref<NotifyTemplate | null>(null);
  const channelState = ref<'unknown' | 'on' | 'off'>('unknown');

  const grouped = (cat: string) =>
    list.value.filter((t) => (t.category || '') === cat);

  const load = async () => {
    loading.value = true;
    try {
      const r = await listNotifyTpls({
        channel: 'email',
        keyword: keyword.value
      });
      list.value = r.list || [];
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };

  // keep-alive 页签：去「插件管理」启用了邮件插件再切回来，这里要重新问一次，
  // 不然横幅一直是「未启用」——内测客户报的就是这个。
  onActivated(() => {
    loadChannel();
  });

  const loadChannel = async () => {
    try {
      const ps = await listPlugins('notification');
      const p = ps.find((x: any) => x.name === 'email');
      channelState.value = p?.enabled ? 'on' : 'off';
    } catch {
      channelState.value = 'unknown';
    }
  };

  const openEdit = (row?: any) => {
    current.value = row ? { ...row } : null;
    visible.value = true;
  };

  const toggle = async (row: any, v: boolean) => {
    row._sw = true;
    try {
      await toggleNotifyTpl(row.id, v);
    } catch (e: any) {
      row.enabled = !v;
      KitMessage.error(e.message);
    } finally {
      row._sw = false;
    }
  };

  const rm = async (row: any) => {
    try {
      await deleteNotifyTpl(row.id);
      KitMessage.success(tr('删除成功'));
      load();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };

  const test = async (row: any) => {
    row._testing = true;
    try {
      const r: any = await testNotifyTpl(row.id);
      const to = r?.to?.email || '';
      KitMessage.success(tr('测试邮件已发送至 {v1}', { v1: to }));
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      row._testing = false;
    }
  };

  onMounted(() => {
    load();
    loadChannel();
  });
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) load();
    activatedOnce = true;
  });
</script>

<style scoped>
  .mt-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px;
    margin-top: 12px;
  }
  .mt-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
    align-items: start;
  }
  .mt-card {
    margin-bottom: 0 !important;
  }
  .mt-tag {
    margin-left: 8px;
    vertical-align: 1px;
  }
  @media (max-width: 1100px) {
    .mt-grid {
      grid-template-columns: 1fr;
    }
  }
</style>
