<!-- 实例系统页签：重装 + 光驱，两个都改系统盘相关的东西，放一起 -->
<template>
  <div>
    <template v-if="caps.reinstall">
      <div class="sys-block">
        <div class="sys-title">{{ $t('重装系统') }}</div>
        <el-alert
          type="error"
          :closable="false"
          show-icon
          :title="$t('重装会清空系统盘，数据无法找回；快照与备份也会随之删除')"
          style="margin-bottom: 10px"
        />
        <el-space wrap>
          <el-select
            v-model="reImage"
            :placeholder="$t('选择系统镜像')"
            style="width: 260px"
            :loading="osLoading"
          >
            <el-option
              v-for="o in osImages"
              :key="o.id"
              :label="o.name"
              :value="o.id"
            />
          </el-select>
          <el-button
            type="danger"
            :disabled="!reImage"
            @click="reConfirmVisible = true"
            >{{ $t('重装') }}</el-button
          >
        </el-space>
      </div>
    </template>

    <template v-if="caps.iso">
      <div class="sys-block">
        <div class="sys-title">{{ $t('光驱（ISO）') }}</div>
        <div class="sys-hint">
          {{ t('当前挂载') }}：{{ isoCurrent || t('未挂载') }}
          <span v-if="isoCurrent">
            {{ $t('· 装机完成后记得卸载，否则可能又从光盘启动') }}</span
          >
        </div>
        <el-space wrap>
          <el-select
            v-model="isoPick"
            :placeholder="$t('选择镜像')"
            style="width: 260px"
            :loading="isoLoading"
          >
            <el-option
              v-for="i in isos"
              :key="i.id"
              :label="`${i.name} (${fmtBytes(i.size_bytes)})`"
              :value="i.id"
            />
          </el-select>
          <el-button
            type="primary"
            :disabled="!isoPick"
            :loading="isoBusy"
            @click="doAttachISO"
            >{{ $t('挂载') }}</el-button
          >
          <el-button :disabled="!isoCurrent" :loading="isoBusy" @click="doDetachISO">{{
            $t('卸载')
          }}</el-button>
          <el-button :loading="isoLoading" @click="loadISOs">{{
            $t('刷新')
          }}</el-button>
        </el-space>
      </div>
    </template>

    <!-- 重装二次确认：要求手输实例名，避免"点两下就把机器清了" -->
    <kit-modal
      v-model="reConfirmVisible"
      :title="$t('确认重装系统')"
      width="460px"
    >
      <el-alert
        type="error"
        :closable="false"
        show-icon
        :title="$t('系统盘会被清空，数据、快照与备份都无法找回')"
        style="margin-bottom: 12px"
      />
      <div class="sys-hint" style="margin-bottom: 10px">
        {{ t('目标镜像') }}：{{
          osImages.find((o) => o.id === reImage)?.name || reImage
        }}
      </div>
      <el-form label-width="120px">
        <el-form-item :label="$t('输入实例名确认')">
          <el-input
            v-model="reConfirmText"
            :placeholder="instanceName"
            @keyup.enter="doReinstall"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="reConfirmVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="danger"
          :loading="reBusy"
          :disabled="reConfirmText !== instanceName"
          @click="doReinstall"
          >{{ $t('确认重装') }}</el-button
        >
      </template>
    </kit-modal>
  </div>
</template>

<script setup lang="ts">
  import { ref } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { VmOpsApi, VMOSImage, VMISOImage } from '@/api/smart/vm-ops';
  import { fmtBytes, useTabActivate } from './shared';

  defineOptions({ name: 'InstanceSystemTab' });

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

  // ---- 重装系统 ----
  const osImages = ref<VMOSImage[]>([]);
  const osLoading = ref(false);
  const reImage = ref('');
  const reConfirmVisible = ref(false);
  const reConfirmText = ref('');
  const reBusy = ref(false);
  const loadOSImages = () => {
    osLoading.value = true;
    props.api
      .listOSImages(props.instanceId)
      .then((l) => (osImages.value = l))
      .catch((e: Error) => KitMessage.error(e.message || t('加载镜像失败')))
      .finally(() => (osLoading.value = false));
  };
  const doReinstall = () => {
    if (reConfirmText.value !== props.instanceName) return;
    reBusy.value = true;
    props.api
      .reinstallInstance(props.instanceId, reImage.value)
      .then((access) => {
        reConfirmVisible.value = false;
        reConfirmText.value = '';
        // 新初始密码只回一次，用不会自动消失的弹窗兜住
        const pwd = access?.ci_password || access?.password;
        if (pwd) {
          KitMessage.success(t('重装已开始'));
          window.alert(
            `重装完成后的初始密码：${pwd}\n\n只显示这一次，请立即保存。`
          );
        } else {
          KitMessage.success(t('重装指令已下发'));
        }
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('重装失败')))
      .finally(() => (reBusy.value = false));
  };

  // ---- ISO ----
  const isos = ref<VMISOImage[]>([]);
  const isoCurrent = ref('');
  const isoPick = ref('');
  const isoLoading = ref(false);
  const isoBusy = ref(false);
  const loadISOs = () => {
    isoLoading.value = true;
    props.api
      .listISOs(props.instanceId)
      .then((d) => {
        isos.value = d.list;
        isoCurrent.value = d.current;
      })
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (isoLoading.value = false));
  };
  const doAttachISO = () => {
    isoBusy.value = true;
    props.api
      .attachISO(props.instanceId, isoPick.value)
      .then(() => {
        KitMessage.success(t('已挂载，重启后从光盘启动'));
        loadISOs();
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('挂载失败')))
      .finally(() => (isoBusy.value = false));
  };
  const doDetachISO = () => {
    isoBusy.value = true;
    props.api
      .detachISO(props.instanceId)
      .then(() => {
        KitMessage.success(t('已卸载'));
        loadISOs();
        emit('changed');
      })
      .catch((e: Error) => KitMessage.error(e.message || t('卸载失败')))
      .finally(() => (isoBusy.value = false));
  };

  useTabActivate(
    () => props.active,
    () => {
      if (props.caps.reinstall && !osImages.value.length) loadOSImages();
      if (props.caps.iso && !isos.value.length) loadISOs();
    }
  );

  defineExpose({
    reload: () => {
      if (props.caps.reinstall) loadOSImages();
      if (props.caps.iso) loadISOs();
    }
  });
</script>

<style lang="scss" scoped>
  .sys-block {
    padding: 4px 0 18px;
  }
  .sys-block + .sys-block {
    border-top: 1px solid var(--el-border-color-lighter);
    padding-top: 16px;
  }
  .sys-title {
    font-weight: 600;
    margin-bottom: 8px;
  }
  .sys-hint {
    font-size: 13px;
    color: var(--el-text-color-regular);
    margin-bottom: 10px;
  }
</style>
