<!-- 服务状态（租户端）：公开状态页数据渲染 -->
<template>
  <kit-page>
    <kit-card v-loading="loading">
      <template #header>
        <div
          style="
            display: flex;
            align-items: center;
            justify-content: space-between;
          "
        >
          <span>{{ $t('服务状态') }}</span>
          <el-button size="small" @click="load">{{ $t('刷新') }}</el-button>
        </div>
      </template>
      <el-alert
        :type="overall === 1 ? 'success' : overall === 2 ? 'warning' : 'error'"
        :closable="false"
        show-icon
        :title="
          overall === 1
            ? '全部系统运行正常'
            : overall === 2
              ? t('部分系统性能下降') : t('存在服务中断')
        "
        style="margin-bottom: 14px"
      />
      <kit-text type="secondary" style="display: block; margin-bottom: 14px">
        近 90 天可用性 {{ uptime }}% · 更新于 {{ updatedAt }}
      </kit-text>
      <el-table :data="components" size="default" :empty-text="$t('暂无监控组件')">
        <el-table-column prop="name" :label="$t('组件')" min-width="160" />
        <el-table-column :label="$t('状态')" width="140">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="
                row.status === 1
                  ? 'success'
                  : row.status === 2
                    ? 'warning'
                    : 'danger'
              "
            >
              {{
                row.status === 1 ? '正常' : row.status === 2 ? t('降级') : t('故障')
              }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="description"
          :label="$t('说明')"
          min-width="200"
          :formatter="(r: any) => r.description || '-'"
        />
      </el-table>
      <template v-if="incidents.length">
        <h4 style="margin: 18px 0 8px">{{ $t('近期事件') }}</h4>
        <div v-for="ic in incidents" :key="ic.id" class="st-incident">
          <div style="font-weight: 600">{{ ic.title }}</div>
          <kit-text type="secondary" size="sm">{{
            ic.content || ic.description
          }}</kit-text>
        </div>
      </template>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { useI18n } from '#/admin/kit';
  import { ref, onMounted } from 'vue';
  import request from '@/utils/request';

  defineOptions({ name: 'SupportStatus' });

  const { t } = useI18n();

  const loading = ref(false);
  const overall = ref(1);
  const uptime = ref('100.00');
  const updatedAt = ref('');
  const components = ref<any[]>([]);
  const incidents = ref<any[]>([]);

  const load = () => {
    loading.value = true;
    request
      .get('/v1/status')
      .then((res: any) => {
        const d = res.data?.data || {};
        overall.value = d.overall_status ?? 1;
        uptime.value = d.uptime_90d ?? '100.00';
        updatedAt.value = d.updated_at ?? '';
        components.value = d.components ?? [];
        incidents.value = d.incidents ?? [];
      })
      .finally(() => (loading.value = false));
  };

  onMounted(load);
</script>

<style scoped>
  .st-incident {
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    padding: 10px 14px;
    margin-bottom: 8px;
  }
</style>
