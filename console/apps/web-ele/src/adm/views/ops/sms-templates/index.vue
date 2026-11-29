<!-- 短信模板：表格版式（编号 / 渠道模板ID / 标题 / 内容 / 状态） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['size']"
        :pagination="false"
        cache-key="OpsSmsTpl"
      >
        <template #toolbar>
          <div class="st-toolbar">
            <el-button type="success" @click="openEdit()">
              <el-icon><Plus /></el-icon>
              <span>{{ $t('创建模板') }}</span>
            </el-button>
            <el-input
              v-model="keyword"
              clearable
              :placeholder="$t('搜索标题 / 内容')"
              style="width: 220px"
              @keyup.enter="reload"
              @clear="reload"
            >
              <template #append>
                <el-button :icon="Search" @click="reload" />
              </template>
            </el-input>
            <el-tag v-if="channelState === 'off'" type="danger" effect="plain">
              {{ $t('短信渠道未启用：请到「插件管理」启用并配置阿里云短信') }}
            </el-tag>
            <el-tag
              v-else-if="channelState === 'on'"
              type="success"
              effect="plain"
            >
              {{ $t('短信渠道已启用') }}
            </el-tag>
            <kit-text type="secondary" size="xs">
              {{
                $t(
                  '短信正文由阿里云按「渠道模板ID」渲染，这里的内容仅作参考；变量名需与阿里云模板一致'
                )
              }}
            </kit-text>
            <!-- 客户踩过的坑：选了「验证码」类型，带中文称呼的变量整条被拒（isv.TEMPLATE_PARAMS_ILLEGAL） -->
            <kit-text type="warning" size="xs">
              {{
                $t(
                  '阿里云请选「通知短信」类型；「验证码」类型的变量值只能是字母或数字'
                )
              }}
            </kit-text>
          </div>
        </template>
        <template #category="{ row }">{{
          categoryLabel(row.category)
        }}</template>
        <template #name="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{
            row.name
          }}</el-link>
          <el-tag
            v-if="row.is_system"
            size="small"
            type="success"
            effect="plain"
            class="st-tag"
          >
            {{ $t('系统默认') }}
          </el-tag>
        </template>
        <template #event="{ row }">
          <span v-if="row.event">{{ eventLabel(row.event) }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #template_code="{ row }">
          <span v-if="row.template_code">{{ row.template_code }}</span>
          <el-tag v-else size="small" type="warning" effect="plain">{{
            $t('未配置')
          }}</el-tag>
        </template>
        <template #enabled="{ row }">
          <el-switch
            v-model="row.enabled"
            size="small"
            :loading="row._sw"
            @change="(v: any) => toggle(row, !!v)"
          />
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)">{{
            $t('编辑')
          }}</el-link>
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
      </kit-pro-table>
    </kit-card>
    <notify-template-modal
      v-model="visible"
      channel="sms"
      :data="current"
      @done="reload"
    />
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { Plus, Search } from '@element-plus/icons-vue';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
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

  defineOptions({ name: 'OpsSmsTemplates' });

  const { t: tr } = useI18n();
  const { eventLabel, categoryLabel } = useNotifyCatalog();
  const tableRef = ref<any>(null);
  const keyword = ref('');
  const visible = ref(false);
  const current = ref<NotifyTemplate | null>(null);
  const channelState = ref<'unknown' | 'on' | 'off'>('unknown');

  const columns = computed<Columns>(() => [
    { prop: 'id', label: tr('编号'), width: 70, align: 'center' },
    {
      columnKey: 'template_code',
      label: tr('渠道模板ID'),
      slot: 'template_code',
      width: 160
    },
    { columnKey: 'category', label: tr('分类'), slot: 'category', width: 100 },
    { columnKey: 'name', label: tr('模板标题'), slot: 'name', minWidth: 200 },
    { prop: 'content', label: tr('模板内容'), minWidth: 320 },
    { columnKey: 'event', label: tr('触发事件'), slot: 'event', width: 140 },
    {
      columnKey: 'enabled',
      label: tr('状态'),
      slot: 'enabled',
      width: 80,
      align: 'center'
    },
    {
      columnKey: 'action',
      label: tr('操作'),
      slot: 'action',
      width: 160,
      align: 'center'
    }
  ]);

  const ds: DatasourceFunction = async () => {
    try {
      return await listNotifyTpls({ channel: 'sms', keyword: keyword.value });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.();

  const loadChannel = async () => {
    try {
      const ps = await listPlugins('notification');
      channelState.value = ps.find((x: any) => x.name === 'sms')?.enabled
        ? 'on'
        : 'off';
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
      reload();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };
  const test = async (row: any) => {
    row._testing = true;
    try {
      const r: any = await testNotifyTpl(row.id);
      let msg = tr('测试短信已发送至 {v1}', { v1: r?.to?.phone || '' });
      // 模板没填渠道模板ID 时插件回落到「默认模板码」：测通的其实是那个模板，要说出来
      if (r?.default_template_code) {
        msg +=
          '；' +
          tr('本次使用的是插件默认模板码 {v1}', {
            v1: r.default_template_code
          });
      }
      KitMessage.success({ message: msg, duration: 6000 });
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      row._testing = false;
    }
  };

  onMounted(loadChannel);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) reload();
    activatedOnce = true;
  });
</script>

<style scoped>
  .st-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px;
  }
  .st-tag {
    margin-left: 8px;
    vertical-align: 1px;
  }
</style>
