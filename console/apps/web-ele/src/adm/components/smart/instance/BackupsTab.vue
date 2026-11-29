<!-- 实例备份页签（用户端/管理端共用，前缀由 props.api 决定） -->
<template>
  <div>
    <div style="margin-bottom: 10px">
      <el-button
        size="small"
        type="success"
        :loading="backupCreating"
        @click="doCreateBackup"
        >{{ $t('创建备份') }}</el-button
      >
      <el-button size="small" @click="loadBackups">{{ $t('刷新') }}</el-button>
      <kit-text type="placeholder" size="xs" style="margin-left: 10px">{{
        $t('不停机备份，创建可能需要数分钟')
      }}</kit-text>
    </div>
    <el-table
      :data="backups"
      size="small"
      v-loading="backupLoading"
      :empty-text="$t('暂无备份')"
    >
      <el-table-column
        prop="id"
        :label="$t('备份')"
        min-width="240"
        show-overflow-tooltip
      />
      <el-table-column :label="$t('大小')" width="110">
        <template #default="{ row }">{{ fmtBytes(row.size_bytes) }}</template>
      </el-table-column>
      <el-table-column :label="$t('时间')" width="170">
        <template #default="{ row }">{{ unixTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="140" align="center">
        <template #default="{ row }">
          <el-popconfirm
            :width="300"
            :title="
              $t('恢复将用该备份覆盖当前磁盘，当前数据将丢失！确认恢复？')
            "
            @confirm="doRestore(row)"
          >
            <template #reference>
              <el-link type="warning" :underline="false">{{
                $t('恢复')
              }}</el-link>
            </template>
          </el-popconfirm>
          <el-divider direction="vertical" />
          <el-popconfirm
            :width="200"
            :title="$t('删除该备份？')"
            @confirm="doDelBackup(row)"
          >
            <template #reference>
              <el-link type="danger" :underline="false">{{
                $t('删除')
              }}</el-link>
            </template>
          </el-popconfirm>
        </template>
      </el-table-column>
    </el-table>
  </div>
</template>

<script setup lang="ts">
  import { ref } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { VmOpsApi, VMBackup } from '@/api/smart/vm-ops';
  import { unixTime, fmtBytes, useTabActivate } from './shared';

  defineOptions({ name: 'InstanceBackupsTab' });

  const props = withDefaults(
    defineProps<{
      instanceId: number;
      instanceName?: string;
      caps: Partial<Record<string, boolean>>;
      api: VmOpsApi;
      active?: boolean;
    }>(),
    { active: true }
  );
  const emit = defineEmits<{ (e: 'changed'): void }>();

  const { t } = useI18n();

  const backups = ref<VMBackup[]>([]);
  const backupLoading = ref(false);
  const backupCreating = ref(false);

  const loadBackups = () => {
    backupLoading.value = true;
    props.api
      .listBackups(props.instanceId)
      .then((l) => (backups.value = l))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (backupLoading.value = false));
  };
  const doCreateBackup = () => {
    backupCreating.value = true;
    props.api
      .createBackup(props.instanceId)
      .then(() => {
        KitMessage.success(t('备份已创建'));
        loadBackups();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('创建失败')))
      .finally(() => (backupCreating.value = false));
  };
  const doRestore = (row: VMBackup) =>
    props.api
      .restoreBackup(props.instanceId, row.id)
      .then(() => {
        KitMessage.success(t('恢复指令已下发'));
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('恢复失败')));
  const doDelBackup = (row: VMBackup) =>
    props.api
      .deleteBackup(props.instanceId, row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        loadBackups();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('删除失败')));

  useTabActivate(
    () => props.active,
    () => {
      if (!backups.value.length) loadBackups();
    }
  );

  defineExpose({ reload: loadBackups });
</script>
