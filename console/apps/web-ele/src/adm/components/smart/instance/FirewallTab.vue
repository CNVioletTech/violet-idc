<!-- 实例防火墙页签（用户端/管理端共用，前缀由 props.api 决定） -->
<template>
  <div>
    <div style="margin-bottom: 10px">
      <el-button size="small" type="success" @click="fwVisible = true">{{
        $t('添加规则')
      }}</el-button>
      <el-button size="small" @click="loadFw">{{ $t('刷新') }}</el-button>
    </div>
    <el-table
      :data="fwRules"
      size="small"
      v-loading="fwLoading"
      :empty-text="$t('暂无规则')"
    >
      <el-table-column :label="$t('方向')" width="70">
        <template #default="{ row }">{{
          row.type === 'out' ? t('出') : t('入')
        }}</template>
      </el-table-column>
      <el-table-column prop="action" :label="$t('动作')" width="90" />
      <el-table-column :label="$t('协议')" width="80">
        <template #default="{ row }">{{ row.proto || t('全部') }}</template>
      </el-table-column>
      <el-table-column :label="$t('源')" min-width="120">
        <template #default="{ row }">{{ row.source || t('任意') }}</template>
      </el-table-column>
      <el-table-column :label="$t('端口')" width="110">
        <template #default="{ row }">{{ row.dport || '-' }}</template>
      </el-table-column>
      <el-table-column prop="comment" :label="$t('备注')" min-width="110" />
      <el-table-column :label="$t('状态')" width="70" align="center">
        <template #default="{ row }">
          <el-tag size="small" :type="row.enable ? 'success' : 'info'">{{
            row.enable ? t('启用') : t('停用')
          }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="80" align="center">
        <template #default="{ row }">
          <el-popconfirm
            :width="200"
            :title="$t('删除该规则？')"
            @confirm="doDelFw(row)"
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

    <kit-modal v-model="fwVisible" :title="$t('添加防火墙规则')" width="460px">
      <el-form label-width="80px">
        <el-form-item :label="$t('方向')">
          <el-radio-group v-model="fwForm.type">
            <el-radio value="in">{{ $t('入方向') }}</el-radio>
            <el-radio value="out">{{ $t('出方向') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('动作')">
          <el-radio-group v-model="fwForm.action">
            <el-radio value="ACCEPT">{{ $t('放行') }}</el-radio>
            <el-radio value="DROP">{{ $t('丢弃') }}</el-radio>
            <el-radio value="REJECT">{{ $t('拒绝') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('协议')">
          <el-select
            v-model="fwForm.proto"
            clearable
            :placeholder="$t('全部')"
            style="width: 100%"
          >
            <el-option value="tcp" label="TCP" />
            <el-option value="udp" label="UDP" />
            <el-option value="icmp" label="ICMP" />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('源地址')">
          <el-input
            v-model="fwForm.source"
            :placeholder="$t('IP 或网段，空=任意')"
          />
        </el-form-item>
        <el-form-item :label="$t('目标端口')">
          <el-input
            v-model="fwForm.dport"
            :placeholder="$t('如 22 或 8000:9000')"
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input v-model="fwForm.comment" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="fwVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="fwAdding" @click="doAddFw">{{
          $t('添加')
        }}</el-button>
      </template>
    </kit-modal>
  </div>
</template>

<script setup lang="ts">
  import { ref, reactive } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { VmOpsApi, VMFirewallRule } from '@/api/smart/vm-ops';
  import { useTabActivate } from './shared';

  defineOptions({ name: 'InstanceFirewallTab' });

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
  defineEmits<{ (e: 'changed'): void }>();

  const { t } = useI18n();

  const fwRules = ref<VMFirewallRule[]>([]);
  const fwLoading = ref(false);
  const fwVisible = ref(false);
  const fwAdding = ref(false);
  const fwForm = reactive({
    type: 'in',
    action: 'ACCEPT',
    proto: '',
    source: '',
    dport: '',
    comment: ''
  });

  const loadFw = () => {
    fwLoading.value = true;
    props.api
      .listFirewallRules(props.instanceId)
      .then((l) => (fwRules.value = l))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (fwLoading.value = false));
  };
  const doAddFw = () => {
    fwAdding.value = true;
    props.api
      .addFirewallRule(props.instanceId, { ...fwForm, enable: true })
      .then(() => {
        KitMessage.success(t('规则已添加'));
        fwVisible.value = false;
        loadFw();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('添加失败')))
      .finally(() => (fwAdding.value = false));
  };
  const doDelFw = (row: VMFirewallRule) =>
    props.api
      .deleteFirewallRule(props.instanceId, row.pos)
      .then(() => {
        KitMessage.success(t('已删除'));
        loadFw();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('删除失败')));

  useTabActivate(
    () => props.active,
    () => {
      if (!fwRules.value.length) loadFw();
    }
  );

  defineExpose({ reload: loadFw });
</script>
