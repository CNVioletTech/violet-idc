<!-- 资源池管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="t"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['reload', 'size']"
        cache-key="ResPools"
      >
        <template #toolbar
          ><el-button type="success" @click="openEdit()"
            >{{ $t('新建资源池') }}</el-button
          ></template
        >
        <template #name="{ row }">
          <div class="rp-name">{{ row.name }}</div>
          <div v-if="row.code" class="rp-code">{{ row.code }}</div>
        </template>
        <template #type="{ row }">{{
          typeMap[row.resource_type] || row.resource_type || '-'
        }}</template>
        <!-- 水位是这张表最该一眼看到的信息，纯数字看不出紧张程度，配进度条 -->
        <template #capacity="{ row }">
          <template v-if="Number(row.total_capacity) > 0">
            <div class="rp-cap-txt">
              <span class="rp-cap-used">{{ fmtNum(row.used_capacity) }}</span>
              <span
                >/ {{ numUnit(row.total_capacity, row.capacity_unit) }}</span
              >
              <span class="rp-cap-pct" :class="`is-${capLevel(row)}`"
                >{{ capPct(row) }}%</span
              >
            </div>
            <el-progress
              :percentage="capPct(row)"
              :status="capStatus(row)"
              :stroke-width="5"
              :show-text="false"
            />
          </template>
          <span v-else class="rp-cap-none"
            >已用 {{ numUnit(row.used_capacity, row.capacity_unit) }} ·
            未设置总容量</span
          >
        </template>
        <template #status="{ row }"
          ><el-tag
            size="small"
            :type="(POOL_STATUS[row.status]?.type as any) || 'info'"
            >{{ POOL_STATUS[row.status]?.text || row.status }}</el-tag
          ></template
        >
        <template #action="{ row }">
          <el-link type="primary" :underline="false" @click="openEdit(row)"
            >{{ $t('编辑') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm
            :width="260"
            :title="tr('确定删除资源池「{v1}」吗？删除后不可恢复', { v1: row.name })"
            :confirm-button-text="$t('删除')"
            confirm-button-type="danger"
            @confirm="rm(row)"
          >
            <template #reference
              ><el-link type="danger" :underline="false"
                >{{ $t('删除') }}</el-link
              ></template
            >
          </el-popconfirm>
        </template>
        <template #empty>
          <el-empty
            :image-size="60"
            :description="$t('暂无资源池，点击左上角「新建资源池」创建第一个')"
          />
        </template>
      </kit-pro-table>
    </kit-card>
    <kit-modal
      v-model="vis"
      :title="f.id ? tr('编辑资源池') : tr('新建资源池')"
      width="500px"
    >
      <el-form ref="fr" :model="f" :rules="rules" label-width="90px">
        <el-form-item :label="$t('所属资源域')" prop="domain_id">
          <el-select
            v-model="f.domain_id"
            filterable
            :placeholder="$t('请选择资源域')"
            style="width: 100%"
            ><el-option
              v-for="d in domains"
              :key="d.id"
              :label="d.name"
              :value="d.id"
          /></el-select>
        </el-form-item>
        <el-form-item :label="$t('名称')" prop="name"
          ><el-input v-model="f.name" :placeholder="$t('如 华东-通用计算池')"
        /></el-form-item>
        <el-form-item :label="$t('编码')" prop="code">
          <el-input
            v-model="f.code"
            :disabled="!!f.id"
            :placeholder="$t('唯一标识，如 pool-cn-east-a')"
          />
          <div class="rp-tip">{{
            f.id
              ? tr('编码创建后不可修改') : tr('创建后不可修改，建议使用小写字母、数字和短横线')
          }}</div>
        </el-form-item>
        <el-form-item :label="$t('资源类型')" prop="resource_type">
          <el-select
            v-model="f.resource_type"
            style="width: 100%"
            :placeholder="$t('请选择云资源类型')"
          >
            <el-option
              v-for="rt in resTypes"
              :key="rt.id"
              :label="rt.name"
              :value="rt.code"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('总容量')">
          <el-input-number
            v-model="f.total_capacity"
            :min="0"
            controls-position="right"
            style="width: 160px"
          />
          <div class="rp-tip">{{ $t('可分配的资源总量，列表按它计算水位') }}</div>
        </el-form-item>
        <el-form-item :label="$t('容量单位')"
          ><el-input
            v-model="f.capacity_unit"
            :placeholder="$t('如 core / GB / 台')"
            style="width: 160px"
        /></el-form-item>
        <el-form-item :label="$t('状态')"
          ><el-radio-group v-model="f.status"
            ><el-radio-button :value="1">{{ $t('正常') }}</el-radio-button
            ><el-radio-button :value="4">{{ $t('禁用') }}</el-radio-button></el-radio-group
          ></el-form-item
        >
      </el-form>
      <template #footer
        ><el-button @click="vis = false">{{ $t('取消') }}</el-button
        ><el-button type="primary" :loading="sv" @click="submit"
          >{{ $t('保存') }}</el-button
        ></template
      >
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed, nextTick, onMounted, onActivated } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listResourcePools,
    createResourcePool,
    updateResourcePool,
    deleteResourcePool,
    listResourceDomains,
    POOL_STATUS
  } from '@/api/smart/admin-resource';
  import { adminListResourceTypes } from '@/api/smart/admin-catalog';
  import { fmtTime } from '@/api/smart/finance';
  defineOptions({ name: 'ResourcePools' });

  const { t: tr } = useI18n();
  const t = ref<any>(null);
  const fr = ref<FormInstance>();
  const vis = ref(false);
  const sv = ref(false);
  const domains = ref<any[]>([]);
  const resTypes = ref<any[]>([]);
  const f = reactive<any>({
    id: 0,
    domain_id: undefined,
    name: '',
    code: '',
    resource_type: '',
    total_capacity: 0,
    capacity_unit: '',
    status: 1
  });
  const rules: FormRules = {
    domain_id: [
      { required: true, message: tr('请选择所属资源域'), trigger: 'change' }
    ],
    name: [{ required: true, message: tr('请输入资源池名称'), trigger: 'blur' }],
    code: [{ required: true, message: tr('请输入资源池编码'), trigger: 'blur' }],
    resource_type: [
      { required: true, message: tr('请选择资源类型'), trigger: ['blur', 'change'] }
    ]
  };
  /** 列表里 resource_type 存的是编码，查出类型名再展示，不把编码甩给用户 */
  const typeMap = computed<Record<string, string>>(() => {
    const m: Record<string, string> = {};
    resTypes.value.forEach((rt: any) => {
      if (rt?.code) m[rt.code] = rt.name;
    });
    return m;
  });
  const fmtNum = (v: any) => {
    const n = Number(v ?? 0);
    return Number.isFinite(n)
      ? n.toLocaleString('zh-CN', { maximumFractionDigits: 2 })
      : String(v ?? '-');
  };
  /** 数值 + 单位，单位为空时不留多余空格 */
  const numUnit = (v: any, unit?: string) =>
    unit ? `${fmtNum(v)} ${unit}` : fmtNum(v);
  const capPct = (row: any) => {
    const total = Number(row.total_capacity || 0);
    if (!(total > 0)) return 0;
    const p = (Number(row.used_capacity || 0) / total) * 100;
    return Math.min(100, Math.max(0, Math.round(p * 10) / 10));
  };
  const capLevel = (row: any): 'normal' | 'warning' | 'danger' => {
    const p = capPct(row);
    return p >= 90 ? 'danger' : p >= 70 ? 'warning' : 'normal';
  };
  const capStatus = (row: any): '' | 'warning' | 'exception' => {
    const l = capLevel(row);
    return l === 'danger' ? 'exception' : l === 'warning' ? 'warning' : '';
  };
  const columns = computed<Columns>(() => [
    {
      prop: 'id',
      label: 'ID',
      width: 70,
      align: 'center',
      className: 'num-cell'
    },
    {
      prop: 'name',
      label: tr('名称'),
      minWidth: 180,
      slot: 'name',
      showOverflowTooltip: false
    },
    {
      prop: 'domain_name',
      label: tr('资源域'),
      width: 130,
      formatter: (r: any) => r.domain_name || '-'
    },
    { prop: 'resource_type', label: tr('类型'), width: 110, slot: 'type' },
    {
      prop: 'used_capacity',
      label: tr('容量水位'),
      width: 200,
      slot: 'capacity',
      showOverflowTooltip: false,
      formatter: (r: any) =>
        `${r.used_capacity || 0}/${r.total_capacity || 0} ${r.capacity_unit || ''}`
    },
    {
      columnKey: 'status',
      label: tr('状态'),
      slot: 'status',
      width: 80,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: tr('创建时间'),
      width: 165,
      className: 'num-cell',
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: tr('操作'),
      width: 120,
      align: 'center',
      slot: 'action'
    }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listResourcePools({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => t.value?.reload?.({ page: 1 });
  // 表单实例复用，不清校验状态的话上次的红字会带到下次打开
  const openEdit = (row?: any) => {
    if (row)
      Object.assign(f, {
        id: row.id,
        domain_id: row.domain_id,
        name: row.name,
        code: row.code,
        resource_type: row.resource_type,
        total_capacity: Number(row.total_capacity || 0),
        capacity_unit: row.capacity_unit || '',
        status: row.status
      });
    else
      Object.assign(f, {
        id: 0,
        domain_id: undefined,
        name: '',
        code: '',
        resource_type: '',
        total_capacity: 0,
        capacity_unit: '',
        status: 1
      });
    vis.value = true;
    nextTick(() => fr.value?.clearValidate?.());
  };
  const submit = () =>
    fr.value?.validate?.((v) => {
      if (!v) return;
      sv.value = true;
      const b = {
        domain_id: f.domain_id,
        name: f.name,
        code: f.code,
        resource_type: f.resource_type,
        total_capacity: String(f.total_capacity),
        capacity_unit: f.capacity_unit || undefined,
        status: f.status
      };
      (f.id ? updateResourcePool(f.id, b) : createResourcePool(b))
        .then(() => {
          KitMessage.success(tr('已保存'));
          vis.value = false;
          reload();
        })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (sv.value = false));
    });
  const rm = (row: any) =>
    deleteResourcePool(row.id)
      .then(() => {
        KitMessage.success(tr('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  // 页签 keep-alive：资源域/资源类型在别的页签新建后切回来要能选到 → 重新激活时再拉
  const loadOptions = () => {
    listResourceDomains()
      .then((d) => (domains.value = d))
      .catch(() => {});
    adminListResourceTypes({ page: 1, limit: 100 })
      .then((d) => (resTypes.value = d.list))
      .catch(() => {});
  };
  onMounted(loadOptions);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) loadOptions();
    activatedOnce = true;
  });
</script>
<style lang="scss" scoped>
  .rp-name {
    overflow: hidden;
    color: var(--el-text-color-primary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .rp-code {
    overflow: hidden;
    font-size: 12px;
    line-height: 18px;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .rp-cap-txt {
    display: flex;
    gap: 4px;
    align-items: baseline;
    margin-bottom: 4px;
    font-size: 12px;
    line-height: 18px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }

  .rp-cap-used {
    font-size: 13px;
    font-weight: 600;
    color: var(--el-text-color-primary);
  }

  .rp-cap-pct {
    margin-left: auto;
    font-weight: 600;

    &.is-normal {
      color: var(--el-text-color-secondary);
    }

    &.is-warning {
      color: var(--el-color-warning);
    }

    &.is-danger {
      color: var(--el-color-danger);
    }
  }

  .rp-cap-none {
    font-size: 12px;
    color: var(--el-text-color-placeholder);
  }

  .rp-tip {
    width: 100%;
    margin-top: 2px;
    font-size: 12px;
    line-height: 18px;
    color: var(--el-text-color-secondary);
  }
</style>
