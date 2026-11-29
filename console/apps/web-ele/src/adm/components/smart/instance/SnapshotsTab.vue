<!-- 实例快照页签（用户端/管理端共用，前缀由 props.api 决定） -->
<template>
  <div>
    <div style="margin-bottom: 10px">
      <el-button size="small" type="success" @click="snapVisible = true">{{
        $t('创建快照')
      }}</el-button>
      <el-button size="small" @click="loadSnaps">{{ $t('刷新') }}</el-button>
    </div>
    <el-table
      :data="snaps"
      size="small"
      v-loading="snapLoading"
      :empty-text="$t('暂无快照')"
    >
      <el-table-column prop="name" :label="$t('名称')" min-width="140" />
      <el-table-column prop="description" :label="$t('描述')" min-width="160" />
      <el-table-column :label="$t('创建时间')" width="170">
        <template #default="{ row }">{{ unixTime(row.created_at) }}</template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="140" align="center">
        <template #default="{ row }">
          <el-popconfirm
            :width="280"
            :title="
              t('回滚到「{name}」？快照之后的数据将全部丢失！', {
                name: row.name
              })
            "
            @confirm="doRollback(row)"
          >
            <template #reference>
              <el-link type="warning" :underline="false">{{
                $t('回滚')
              }}</el-link>
            </template>
          </el-popconfirm>
          <el-divider direction="vertical" />
          <el-popconfirm
            :width="220"
            :title="t('删除快照「{name}」？', { name: row.name })"
            @confirm="doDelSnap(row)"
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

    <kit-modal v-model="snapVisible" :title="$t('创建快照')" width="420px">
      <el-form label-width="70px">
        <el-form-item :label="$t('名称')" required>
          <el-input
            v-model="snapForm.name"
            :placeholder="$t('字母开头，可含数字/下划线/连字符')"
          />
        </el-form-item>
        <el-form-item :label="$t('描述')">
          <el-input v-model="snapForm.description" :placeholder="$t('可选')" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="snapVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="snapCreating" @click="doCreateSnap">{{
          $t('创建')
        }}</el-button>
      </template>
    </kit-modal>
  </div>
</template>

<script setup lang="ts">
  import { ref, reactive } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { VmOpsApi, VMSnapshot } from '@/api/smart/vm-ops';
  import { unixTime, useTabActivate } from './shared';

  defineOptions({ name: 'InstanceSnapshotsTab' });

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

  const snaps = ref<VMSnapshot[]>([]);
  const snapLoading = ref(false);
  const snapVisible = ref(false);
  const snapCreating = ref(false);
  const snapForm = reactive({ name: '', description: '' });

  const loadSnaps = () => {
    snapLoading.value = true;
    props.api
      .listSnapshots(props.instanceId)
      .then((l) => (snaps.value = l))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (snapLoading.value = false));
  };
  const doCreateSnap = () => {
    if (!/^[A-Za-z][A-Za-z0-9_-]{0,39}$/.test(snapForm.name)) {
      KitMessage.warning(t('名称需字母开头，仅含字母数字下划线连字符'));
      return;
    }
    snapCreating.value = true;
    props.api
      .createSnapshot(
        props.instanceId,
        snapForm.name,
        snapForm.description || undefined
      )
      .then(() => {
        KitMessage.success(t('快照已创建'));
        snapVisible.value = false;
        snapForm.name = '';
        snapForm.description = '';
        loadSnaps();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('创建失败')))
      .finally(() => (snapCreating.value = false));
  };
  const doRollback = (row: VMSnapshot) =>
    props.api
      .rollbackSnapshot(props.instanceId, row.name)
      .then(() => {
        KitMessage.success(t('已回滚'));
        loadSnaps();
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('回滚失败')));
  const doDelSnap = (row: VMSnapshot) =>
    props.api
      .deleteSnapshot(props.instanceId, row.name)
      .then(() => {
        KitMessage.success(t('已删除'));
        loadSnaps();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('删除失败')));

  useTabActivate(
    () => props.active,
    () => {
      if (!snaps.value.length) loadSnaps();
    }
  );

  defineExpose({ reload: loadSnaps });
</script>
