<!-- 实例操作日志页签：GET {prefix}/{id}/logs 分页列表 -->
<template>
  <div>
    <div style="margin-bottom: 10px">
      <el-button size="small" :loading="loading" @click="load">{{
        $t('刷新')
      }}</el-button>
    </div>
    <el-table
      :data="rows"
      size="small"
      v-loading="loading"
      :empty-text="$t('暂无操作记录')"
    >
      <el-table-column :label="$t('时间')" width="170">
        <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column
        :label="$t('操作人')"
        min-width="140"
        show-overflow-tooltip
      >
        <template #default="{ row }">
          <el-tag size="small" effect="plain" style="margin-right: 6px">{{
            actorTypeText(row.actor_type)
          }}</el-tag>
          {{ row.actor_name || (row.actor_id ? `#${row.actor_id}` : '-') }}
        </template>
      </el-table-column>
      <el-table-column :label="$t('动作')" min-width="160">
        <template #default="{ row }">
          <!-- 自然语言展示；原始动作码留在悬浮里给排障用 -->
          <el-tooltip :content="row.action" placement="top">
            <el-tag size="small" :type="actionTagType(row.action)">{{
              actionText(row.action)
            }}</el-tag>
          </el-tooltip>
        </template>
      </el-table-column>
      <el-table-column :label="$t('结果')" width="80" align="center">
        <template #default="{ row }">
          <el-tooltip
            v-if="row.result !== 'ok'"
            :content="row.error || '-'"
            placement="top"
          >
            <el-tag size="small" type="danger">{{ $t('失败') }}</el-tag>
          </el-tooltip>
          <el-tag v-else size="small" type="success">{{ $t('成功') }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column :label="$t('耗时')" width="100" align="right">
        <template #default="{ row }">{{ row.duration_ms ?? 0 }} ms</template>
      </el-table-column>
      <el-table-column prop="ip" :label="$t('来源 IP')" min-width="130" />
    </el-table>
    <div class="log-pager">
      <el-pagination
        v-model:current-page="page"
        v-model:page-size="limit"
        :total="count"
        :page-sizes="[20, 50, 100]"
        layout="total, sizes, prev, pager, next"
        size="small"
        @change="load"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
  import { ref } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { actionText, actionTagType } from './action-text';
  import { KitMessage } from '#/admin/kit';
  import type { VmOpsApi, ActionLog } from '@/api/smart/vm-ops';
  import { fmtTime } from '@/api/smart/finance';
  import { useTabActivate } from './shared';

  defineOptions({ name: 'InstanceActionLogTab' });

  const props = withDefaults(
    defineProps<{
      instanceId: number;
      api: VmOpsApi;
      active?: boolean;
    }>(),
    { active: true }
  );

  const { t } = useI18n();

  const rows = ref<ActionLog[]>([]);
  const count = ref(0);
  const page = ref(1);
  const limit = ref(20);
  const loading = ref(false);
  const loaded = ref(false);

  const load = () => {
    loading.value = true;
    props.api
      .listLogs(props.instanceId, { page: page.value, limit: limit.value })
      .then((d) => {
        rows.value = d.list;
        count.value = d.count;
        loaded.value = true;
      })
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (loading.value = false));
  };

  const actorTypeText = (v: string) =>
    ({ admin: t('管理员'), user: t('用户'), system: t('系统') })[v] || v || '-';

  useTabActivate(
    () => props.active,
    () => {
      if (!loaded.value) load();
    }
  );

  defineExpose({ reload: load });
</script>

<style lang="scss" scoped>
  .log-pager {
    display: flex;
    justify-content: flex-end;
    margin-top: 12px;
  }
</style>
