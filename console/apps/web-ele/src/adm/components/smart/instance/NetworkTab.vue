<!-- 实例网络页签：附加 IP 与反解 -->
<template>
  <div>
    <div style="margin-bottom: 10px">
      <el-button
        v-if="caps.ip"
        size="small"
        type="success"
        @click="ipVisible = true"
        >{{ $t('绑定附加 IP') }}</el-button
      >
      <el-button size="small" :loading="ipLoading" @click="loadIPs">{{
        $t('刷新')
      }}</el-button>
      <kit-text type="placeholder" size="xs" style="margin-left: 8px">
        {{ $t('网络配置在实例下次启动时生效') }}
      </kit-text>
    </div>
    <el-table
      :data="ips"
      size="small"
      v-loading="ipLoading"
      :empty-text="$t('暂无 IP')"
    >
      <el-table-column prop="ip" label="IP" min-width="150" />
      <el-table-column :label="$t('掩码')" width="80">
        <template #default="{ row }">{{
          row.prefix ? '/' + row.prefix : '-'
        }}</template>
      </el-table-column>
      <el-table-column :label="$t('网关')" min-width="130">
        <template #default="{ row }">{{ row.gateway || '-' }}</template>
      </el-table-column>
      <el-table-column :label="$t('类型')" width="80">
        <template #default="{ row }">
          <el-tag size="small" :type="row.primary ? 'primary' : 'info'">
            {{ row.primary ? t('主 IP') : t('附加') }}
          </el-tag>
        </template>
      </el-table-column>
      <el-table-column v-if="caps.rdns" :label="$t('反解')" min-width="160">
        <template #default="{ row }">{{ row.rdns || '-' }}</template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="150" align="center">
        <template #default="{ row }">
          <el-link
            v-if="caps.rdns"
            type="primary"
            :underline="false"
            @click="openRDNS(row)"
            >{{ $t('设反解') }}</el-link
          >
          <el-popconfirm
            v-if="caps.ip && !row.primary"
            :width="220"
            :title="$t('解绑该附加 IP？')"
            @confirm="doDetachIP(row)"
          >
            <template #reference>
              <el-link
                type="danger"
                :underline="false"
                style="margin-left: 10px"
                >{{ $t('解绑') }}</el-link
              >
            </template>
          </el-popconfirm>
        </template>
      </el-table-column>
    </el-table>

    <kit-modal v-model="ipVisible" :title="$t('绑定附加 IP')" width="420px">
      <el-form label-width="80px">
        <el-form-item label="IP" required>
          <el-input v-model="ipForm.ip" :placeholder="$t('如 203.0.113.11')" />
        </el-form-item>
        <el-form-item :label="$t('掩码位')">
          <el-input-number v-model="ipForm.prefix" :min="1" :max="128" />
        </el-form-item>
        <el-form-item :label="$t('网关')">
          <el-input v-model="ipForm.gateway" :placeholder="$t('可选')" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="ipVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="ipBusy" @click="doAttachIP">{{
          $t('绑定')
        }}</el-button>
      </template>
    </kit-modal>
    <kit-modal v-model="rdnsVisible" :title="$t('设置反向解析')" width="420px">
      <el-form label-width="80px">
        <el-form-item label="IP">
          <el-input v-model="rdnsForm.ip" disabled />
        </el-form-item>
        <el-form-item :label="$t('域名')">
          <el-input
            v-model="rdnsForm.name"
            :placeholder="$t('留空则清除反解')"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="rdnsVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="rdnsBusy" @click="doSetRDNS">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>
  </div>
</template>

<script setup lang="ts">
  import { ref, reactive } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { VmOpsApi, VMIPAddress } from '@/api/smart/vm-ops';
  import { useTabActivate } from './shared';

  defineOptions({ name: 'InstanceNetworkTab' });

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

  const ips = ref<VMIPAddress[]>([]);
  const ipLoading = ref(false);
  const ipVisible = ref(false);
  const ipBusy = ref(false);
  const ipForm = reactive({ ip: '', gateway: '', prefix: 24 });
  const rdnsVisible = ref(false);
  const rdnsBusy = ref(false);
  const rdnsForm = reactive({ ip: '', name: '' });

  const loadIPs = () => {
    ipLoading.value = true;
    props.api
      .listInstanceIPs(props.instanceId)
      .then((l) => (ips.value = l))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (ipLoading.value = false));
  };
  const doAttachIP = () => {
    if (!ipForm.ip.trim()) {
      KitMessage.warning(t('请填写 IP'));
      return;
    }
    ipBusy.value = true;
    props.api
      .attachInstanceIP(props.instanceId, { ...ipForm, ip: ipForm.ip.trim() })
      .then(() => {
        KitMessage.success(t('已绑定，重启实例后生效'));
        ipVisible.value = false;
        ipForm.ip = '';
        ipForm.gateway = '';
        loadIPs();
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('绑定失败')))
      .finally(() => (ipBusy.value = false));
  };
  const doDetachIP = (row: VMIPAddress) =>
    props.api
      .detachInstanceIP(props.instanceId, row.ip)
      .then(() => {
        KitMessage.success(t('已解绑'));
        loadIPs();
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('解绑失败')));
  const openRDNS = (row: VMIPAddress) => {
    rdnsForm.ip = row.ip;
    rdnsForm.name = row.rdns || '';
    rdnsVisible.value = true;
  };
  const doSetRDNS = () => {
    rdnsBusy.value = true;
    props.api
      .setInstanceRDNS(props.instanceId, rdnsForm.ip, rdnsForm.name.trim())
      .then(() => {
        KitMessage.success(t('已提交'));
        rdnsVisible.value = false;
        loadIPs();
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('设置失败')))
      .finally(() => (rdnsBusy.value = false));
  };

  useTabActivate(
    () => props.active,
    () => {
      if (!ips.value.length) loadIPs();
    }
  );

  defineExpose({ reload: loadIPs });
</script>
