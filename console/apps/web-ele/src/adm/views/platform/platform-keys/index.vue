<!-- 平台只读 API（管理端）：给外部系统读平台级汇总数据（渠道码、渠道统计）用的 Key -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <el-alert type="info" :closable="false" style="margin-bottom: 10px">
        <template #title>{{
          $t(
            '平台只读 Key 不属于任何客户，只能读取勾选范围内的汇总数据，不能下单、不能改数据，也读不到客户的手机号、邮箱、实名'
          )
        }}</template>
        <div class="pk-tip">
          {{
            $t(
              '签名方式与「开放供货 API」相同（X-Api-Key / X-Timestamp / X-Nonce / X-Api-Sign）；代理商的 Key 调不了这些接口。接口文档见开发者文档「平台级只读接口」。'
            )
          }}
        </div>
      </el-alert>
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :pagination="false"
        :tools="['reload', 'size']"
        cache-key="AdminPlatformKeysTable"
      >
        <template #toolbar>
          <el-button type="success" @click="openEdit()">{{
            $t('生成 Key')
          }}</el-button>
        </template>
        <template #key_id="{ row }">
          <span class="pk-mono">{{ row.key_id }}</span>
        </template>
        <template #scopes="{ row }">
          <el-tag
            v-for="s in row.scopes"
            :key="s"
            size="small"
            effect="plain"
            style="margin-right: 4px"
            >{{ scopeLabel(s) }}</el-tag
          >
        </template>
        <template #rate="{ row }">
          {{ row.rate_limit || defaultRate }} {{ $t('次/分钟') }}
        </template>
        <template #status="{ row }">
          <el-tag size="small" :type="row.status === 1 ? 'success' : 'info'">{{
            row.status === 1 ? t('启用') : t('已吊销')
          }}</el-tag>
        </template>
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openLogs(row)">{{
            $t('调用日志')
          }}</el-link>
          <template v-if="row.status === 1">
            <el-divider direction="vertical" />
            <el-link type="primary" :underline="false" @click="openEdit(row)">{{
              $t('编辑')
            }}</el-link>
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="t('吊销后立即失效、不能恢复，确认吊销？')"
              @confirm="doRevoke(row)"
            >
              <template #reference>
                <el-link type="danger" :underline="false">{{
                  $t('吊销')
                }}</el-link>
              </template>
            </el-popconfirm>
          </template>
        </template>
      </kit-pro-table>
    </kit-card>

    <!-- 生成 / 编辑 -->
    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑 Key') : t('生成 Key')"
      width="520px"
    >
      <el-form label-width="96px">
        <el-form-item :label="$t('名称')" required>
          <el-input
            v-model="form.name"
            maxlength="64"
            :placeholder="$t('谁在用这把 Key，如 获客系统')"
          />
        </el-form-item>
        <el-form-item :label="$t('权限范围')" required>
          <el-checkbox-group v-model="form.scopes">
            <el-checkbox v-for="s in scopes" :key="s" :value="s">
              {{ scopeLabel(s) }}
              <kit-text type="placeholder" size="xs">{{ s }}</kit-text>
            </el-checkbox>
          </el-checkbox-group>
        </el-form-item>
        <el-form-item :label="$t('限流')">
          <el-input-number
            v-model="form.rate_limit"
            :min="0"
            :max="maxRate"
            :step="10"
          />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            t('次/分钟，0 = 默认 {n}', { n: defaultRate })
          }}</kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!form.name.trim() || !form.scopes.length"
          @click="submit"
          >{{ form.id ? $t('保存') : $t('生成') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 新 Key：secret 只显示这一次 -->
    <kit-modal
      v-model="secretVisible"
      :title="t('Key 已生成')"
      width="560px"
      :close-on-click-modal="false"
    >
      <el-alert
        type="warning"
        :closable="false"
        :title="t('Secret 只显示这一次，关掉就看不到了，请现在复制保存')"
        style="margin-bottom: 12px"
      />
      <el-form label-width="90px">
        <el-form-item label="Key ID">
          <span class="pk-mono">{{ created.key_id }}</span>
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 8px"
            @click="copy(created.key_id)"
            >{{ $t('复制') }}</el-link
          >
        </el-form-item>
        <el-form-item label="Secret">
          <span class="pk-mono pk-secret">{{ created.secret }}</span>
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 8px"
            @click="copy(created.secret)"
            >{{ $t('复制') }}</el-link
          >
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button type="primary" @click="secretVisible = false">{{
          $t('我已保存')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 调用日志 -->
    <kit-drawer
      v-model="logsVisible"
      :title="logsRow ? `${logsRow.name}（${logsRow.key_id}）` : ''"
      :size="760"
    >
      <el-table v-loading="logsLoading" :data="logs" size="small">
        <el-table-column :label="$t('时间')" width="160">
          <template #default="{ row }">{{ fmtTime(row.created_at) }}</template>
        </el-table-column>
        <el-table-column :label="$t('接口')" min-width="220">
          <template #default="{ row }">
            <span class="pk-mono">{{ row.method }} {{ row.path }}</span>
          </template>
        </el-table-column>
        <el-table-column :label="$t('结果')" width="150">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status_code === 200 ? 'success' : 'danger'"
              effect="plain"
              >{{ row.status_code }}</el-tag
            >
            <span v-if="row.error" class="pk-err">{{ row.error }}</span>
          </template>
        </el-table-column>
        <el-table-column
          prop="duration_ms"
          :label="$t('耗时(ms)')"
          width="80"
          align="right"
        />
        <el-table-column prop="client_ip" label="IP" width="130" />
      </el-table>
      <el-pagination
        v-if="logsTotal > logsLimit"
        v-model:current-page="logsPage"
        :page-size="logsLimit"
        :total="logsTotal"
        layout="prev, pager, next, total"
        small
        style="margin-top: 8px; justify-content: flex-end"
        @current-change="loadLogs"
      />
    </kit-drawer>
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
    listPlatformKeys,
    createPlatformKey,
    updatePlatformKey,
    revokePlatformKey,
    listPlatformKeyLogs
  } from '@/api/smart/channel';
  import type { PlatformApiKey, PlatformCallLog } from '@/api/smart/channel';

  defineOptions({ name: 'AdminPlatformKeys' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const scopes = ref<string[]>(['channel:read', 'stats:read']);
  const defaultRate = ref(60);
  const maxRate = ref(600);

  /** 2026-11-24T13:01:00+08:00 → 2026-11-24 13:01:00（后端统一给北京时间） */
  const fmtTime = (s: string) => (s ? s.replace('T', ' ').slice(0, 19) : '');

  const scopeLabel = (s: string) =>
    ({ 'channel:read': t('读渠道码'), 'stats:read': t('读渠道统计') })[s] || s;

  const columns = computed<Columns>(() => [
    { prop: 'name', label: t('名称'), minWidth: 100 },
    { columnKey: 'key_id', label: 'Key ID', slot: 'key_id', minWidth: 180 },
    {
      columnKey: 'scopes',
      label: t('权限范围'),
      slot: 'scopes',
      minWidth: 170
    },
    { columnKey: 'rate', label: t('限流'), slot: 'rate', width: 110 },
    {
      prop: 'calls_24h',
      label: t('近24小时调用'),
      width: 110,
      align: 'right'
    },
    {
      prop: 'last_used_at',
      label: t('最后调用'),
      width: 170,
      formatter: (r: PlatformApiKey) => fmtTime(r.last_used_at) || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 80,
      align: 'center'
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 1440 宽时八列一屏放下（状态列原来被操作列挡住）：调用日志 / 编辑 / 吊销 三个动作 172 够放
      width: 172,
      align: 'center',
      slot: 'action',
      fixed: 'right'
    }
  ]);

  const datasource: DatasourceFunction = async () => {
    try {
      const d = await listPlatformKeys();
      if (d.scopes?.length) scopes.value = d.scopes;
      if (d.default_rate_limit) defaultRate.value = d.default_rate_limit;
      if (d.max_rate_limit) maxRate.value = d.max_rate_limit;
      return { list: d.list ?? [], count: d.list?.length ?? 0 };
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.();

  const copy = async (s: string) => {
    try {
      await navigator.clipboard.writeText(s);
      KitMessage.success(t('已复制'));
    } catch {
      KitMessage.info(s);
    }
  };

  // ---------- 生成 / 编辑 ----------
  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive({
    id: 0,
    name: '',
    scopes: [] as string[],
    rate_limit: 0
  });
  const openEdit = (row?: PlatformApiKey) => {
    Object.assign(
      form,
      row
        ? {
            id: row.id,
            name: row.name,
            scopes: [...row.scopes],
            rate_limit: row.rate_limit
          }
        : { id: 0, name: '', scopes: [...scopes.value], rate_limit: 0 }
    );
    editVisible.value = true;
  };

  const secretVisible = ref(false);
  const created = reactive({ key_id: '', secret: '' });

  const submit = async () => {
    saving.value = true;
    const body = {
      name: form.name.trim(),
      scopes: form.scopes,
      rate_limit: form.rate_limit || 0
    };
    try {
      if (form.id) {
        await updatePlatformKey(form.id, body);
        KitMessage.success(t('已保存'));
      } else {
        const r = await createPlatformKey(body);
        Object.assign(created, { key_id: r.key_id, secret: r.secret });
        secretVisible.value = true;
      }
      editVisible.value = false;
      reload();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };
  const doRevoke = async (row: PlatformApiKey) => {
    try {
      await revokePlatformKey(row.id);
      KitMessage.success(t('已吊销'));
      reload();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };

  // ---------- 调用日志 ----------
  const logsVisible = ref(false);
  const logsRow = ref<PlatformApiKey | null>(null);
  const logs = ref<PlatformCallLog[]>([]);
  const logsLoading = ref(false);
  const logsPage = ref(1);
  const logsTotal = ref(0);
  const logsLimit = 20;
  const loadLogs = async () => {
    if (!logsRow.value) return;
    logsLoading.value = true;
    try {
      const d = await listPlatformKeyLogs(
        logsRow.value.id,
        logsPage.value,
        logsLimit
      );
      logs.value = d.list ?? [];
      logsTotal.value = d.count ?? 0;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      logsLoading.value = false;
    }
  };
  const openLogs = (row: PlatformApiKey) => {
    logsRow.value = row;
    logsPage.value = 1;
    logs.value = [];
    logsVisible.value = true;
    loadLogs();
  };
</script>

<style lang="scss" scoped>
  .pk-tip {
    margin-top: 4px;
    line-height: 1.7;
  }
  .pk-mono {
    font-family: var(--el-font-family-mono, ui-monospace, monospace);
    font-size: 12px;
  }
  .pk-secret {
    word-break: break-all;
  }
  .pk-err {
    margin-left: 6px;
    font-size: 12px;
    color: var(--el-color-danger);
  }
</style>
