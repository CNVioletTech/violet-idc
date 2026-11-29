<!-- 风控管理（smart 计费后端）：黑名单 + 拦截事件。注册/下单前置检查在后端强制 -->
<template>
  <kit-page :flex-table="true">
    <kit-card :flex-table="true" :body-style="{ paddingTop: '8px' }">
      <el-tabs v-model="tab">
        <el-tab-pane :label="$t('黑名单')" name="blacklist" />
        <el-tab-pane :label="$t('风控事件')" name="events" />
      </el-tabs>
      <!-- 黑名单 -->
      <kit-pro-table
        v-if="tab === 'blacklist'"
        ref="blTableRef"
        row-key="id"
        :columns="blColumns"
        :datasource="blDatasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="RiskBlacklistTable"
      >
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="blWhere.kind"
              :placeholder="$t('类型')"
              clearable
              style="width: 110px"
            >
              <el-option
                v-for="(txt, k) in RISK_KINDS"
                :key="k"
                :value="k"
                :label="txt"
              />
            </el-select>
            <el-button type="primary" @click="reloadBl">{{ $t('查询') }}</el-button>
            <el-button
              v-permission="'admin:risk:blacklists:post'"
              type="success"
              @click="addVisible = true"
              >{{ $t('加入黑名单') }}</el-button
            >
          </el-space>
        </template>
        <template #kind="{ row }">
          <el-tag size="small" disable-transitions>{{
            RISK_KINDS[row.kind] || row.kind
          }}</el-tag>
        </template>
        <template #action="{ row }">
          <el-popconfirm
            :width="240"
            :title="t('移出黑名单「{v1}」？', { v1: row.value })"
            @confirm="removeBl(row)"
          >
            <template #reference>
              <el-link
                v-permission="'admin:risk:blacklists::delete'"
                type="danger"
                :underline="false"
                >{{ $t('移除') }}</el-link
              >
            </template>
          </el-popconfirm>
        </template>
      </kit-pro-table>
      <!-- 风控事件 -->
      <kit-pro-table
        v-else
        ref="evTableRef"
        row-key="id"
        :columns="evColumns"
        :datasource="evDatasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="RiskEventsTable"
      >
        <template #toolbar>
          <el-space wrap>
            <el-select
              v-model="evWhere.blocked"
              :placeholder="$t('结果')"
              clearable
              style="width: 120px"
            >
              <el-option :label="$t('已拦截')" value="1" />
              <el-option :label="$t('已放行')" value="0" />
            </el-select>
            <el-button type="primary" @click="reloadEv">{{ $t('查询') }}</el-button>
          </el-space>
        </template>
        <template #blocked="{ row }">
          <el-tag size="small" :type="row.blocked ? 'danger' : 'success'">
            {{ row.blocked ? t('拦截') : t('放行') }}
          </el-tag>
        </template>
      </kit-pro-table>
    </kit-card>
    <!-- 加黑名单 -->
    <kit-modal v-model="addVisible" :title="$t('加入黑名单')" width="440px">
      <el-form label-width="70px">
        <el-form-item :label="$t('类型')">
          <el-select v-model="addForm.kind" style="width: 100%">
            <el-option
              v-for="(txt, k) in RISK_KINDS"
              :key="k"
              :value="k"
              :label="txt"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('值')">
          <el-input
            v-model="addForm.value"
            :placeholder="
              addForm.kind === 'ip'
                ? t('完整 IP，或以 . 结尾的网段前缀（如 1.2.3.）') : t('精确匹配，不区分大小写')
            "
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input v-model="addForm.note" :placeholder="$t('可选，拉黑原因')" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="addVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="adding" @click="submitAdd"
          >{{ $t('确认拉黑') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listRiskBlacklists,
    createRiskBlacklist,
    deleteRiskBlacklist,
    listRiskEvents,
    RISK_KINDS
  } from '@/api/smart/admin-ops';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'PlatformRisk' });

  const { t } = useI18n();

  const tab = ref('blacklist');
  const blTableRef = ref<any>(null);
  const evTableRef = ref<any>(null);
  const blWhere = reactive<{ kind?: string }>({});
  const evWhere = reactive<{ blocked?: string }>({});
  const addVisible = ref(false);
  const adding = ref(false);
  const addForm = reactive({ kind: 'ip', value: '', note: '' });

  const blColumns = computed<Columns>(() => [
    { columnKey: 'kind', label: t('类型'), slot: 'kind', width: 90 },
    { prop: 'value', label: t('值'), minWidth: 180 },
    {
      prop: 'note',
      label: t('备注'),
      minWidth: 150,
      formatter: (r: any) => r.note || '-'
    },
    {
      prop: 'created_at',
      label: t('拉黑时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 90,
      align: 'center',
      slot: 'action'
    }
  ]);

  const evColumns = computed<Columns>(() => [
    {
      prop: 'kind',
      label: t('事件'),
      width: 90,
      formatter: (r: any) => (r.kind === 'register' ? t('注册') : t('下单'))
    },
    { prop: 'ip', label: t('来源 IP'), minWidth: 130 },
    {
      prop: 'user_id',
      label: t('用户'),
      width: 90,
      align: 'center',
      formatter: (r: any) => (r.user_id ? `#${r.user_id}` : '-')
    },
    {
      columnKey: 'blocked',
      label: t('结果'),
      slot: 'blocked',
      width: 80,
      align: 'center'
    },
    {
      prop: 'reason',
      label: t('拦截原因'),
      minWidth: 150,
      formatter: (r: any) => r.reason || '-'
    },
    {
      prop: 'created_at',
      label: t('时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    }
  ]);

  const blDatasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listRiskBlacklists({ page, limit, ...blWhere });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };
  const evDatasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listRiskEvents({ page, limit, ...evWhere });
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const reloadBl = () => blTableRef.value?.reload?.({ page: 1 });
  const reloadEv = () => evTableRef.value?.reload?.({ page: 1 });

  const submitAdd = () => {
    if (!addForm.value.trim()) {
      KitMessage.warning(t('请填写要拉黑的值'));
      return;
    }
    adding.value = true;
    createRiskBlacklist({
      kind: addForm.kind,
      value: addForm.value.trim(),
      note: addForm.note.trim() || undefined
    })
      .then(() => {
        KitMessage.success(t('已加入黑名单'));
        addVisible.value = false;
        addForm.value = '';
        addForm.note = '';
        reloadBl();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (adding.value = false));
  };

  const removeBl = (row: any) =>
    deleteRiskBlacklist(row.id)
      .then(() => {
        KitMessage.success(t('已移除'));
        reloadBl();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')));
</script>
