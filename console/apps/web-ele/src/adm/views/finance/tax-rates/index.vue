<!-- 税率设置（管理端）：启用中的第一条为当前生效税率，出账引擎按其计税 -->
<template>
  <kit-page>
    <kit-card>
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 12px"
        :title="$t('启用中的第一条税率为当前生效税率')"
        :description="$t('价内税：账单总额已含税，仅拆分显示税额；价外税：在费用之上额外加收税额')"
      />
      <el-space style="margin-bottom: 12px">
        <el-button type="success" @click="openEdit()">{{ $t('新建税率') }}</el-button>
      </el-space>
      <el-table
        :data="list"
        border
        v-loading="loading"
        :empty-text="$t('还没有配置税率，点击上方「新建税率」添加')"
      >
        <el-table-column prop="id" label="ID" width="70" align="center" />
        <el-table-column prop="name" :label="$t('名称')" min-width="180">
          <template #default="{ row }">
            <span>{{ row.name }}</span>
            <!-- 生效规则藏在顶部说明里，直接标在行上省得用户自己数 -->
            <el-tag
              v-if="row.id === activeId"
              type="success"
              size="small"
              style="margin-left: 6px"
            >
              {{ $t('当前生效') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('税率')"
          width="100"
          align="center"
          class-name="num-cell num-cell-key"
        >
          <template #default="{ row }"
            >{{ (Number(row.rate) * 100).toFixed(2) }}%</template
          >
        </el-table-column>
        <el-table-column :label="$t('计税方式')" width="100" align="center">
          <template #default="{ row }">{{
            row.is_inclusive ? t('价内税') : t('价外税')
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('状态')" width="90" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.status === 1"
              @change="(v: any) => toggle(row, !!v)"
            />
          </template>
        </el-table-column>
        <el-table-column
          prop="remark"
          :label="$t('备注')"
          min-width="140"
          show-overflow-tooltip
          :formatter="(r: any) => r.remark || '-'"
        />
        <el-table-column :label="$t('操作')" width="110" align="center">
          <template #default="{ row }">
            <el-link type="primary" :underline="false" @click="openEdit(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              width="240"
              :confirm-button-text="$t('删除')"
              confirm-button-type="danger"
              :title="t('删除税率「{v1}」？删除后出账不再使用该税率', { v1: row.name })"
              @confirm="remove(row)"
            >
              <template #reference
                ><el-link type="danger" :underline="false"
                  >{{ $t('删除') }}</el-link
                ></template
              >
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑税率') : t('新建税率')"
      width="440px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('名称')" required
          ><el-input v-model="form.name" :placeholder="$t('如: 增值税 6%')"
        /></el-form-item>
        <el-form-item :label="$t('税率(%)')" required>
          <el-input-number
            v-model="form.ratePct"
            :min="0"
            :max="100"
            :precision="2"
            :step="1"
          />
        </el-form-item>
        <el-form-item :label="$t('计税方式')">
          <el-radio-group v-model="form.is_inclusive">
            <el-radio-button :value="true">{{ $t('价内税') }}</el-radio-button>
            <el-radio-button :value="false">{{ $t('价外税') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('启用') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('停用') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('备注')"
          ><el-input v-model="form.remark"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!form.name.trim()"
          @click="submit"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';

  defineOptions({ name: 'AdminTaxRates' });

  const { t } = useI18n();

  interface TaxRate {
    id: number;
    name: string;
    rate: string;
    is_inclusive: boolean;
    status: number;
    remark: string;
  }

  const list = ref<TaxRate[]>([]);
  // 初值为 true：首屏在请求发出前就该是加载态，否则会先闪一下"还没有配置税率"
  const loading = ref(true);
  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive<any>({
    id: 0,
    name: '',
    ratePct: 6,
    is_inclusive: true,
    status: 1,
    remark: ''
  });

  // 与顶部说明保持同一口径：启用中的第一条即出账使用的税率
  const activeId = computed(
    () => list.value.find((r) => r.status === 1)?.id ?? 0
  );

  const load = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<{ list: TaxRate[] }>>(
        '/v1/admin/tax-rates'
      );
      list.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } finally {
      loading.value = false;
    }
  };

  const openEdit = (row?: TaxRate) => {
    if (row)
      Object.assign(form, {
        id: row.id,
        name: row.name,
        ratePct: Number(row.rate) * 100,
        is_inclusive: row.is_inclusive,
        status: row.status,
        remark: row.remark
      });
    else
      Object.assign(form, {
        id: 0,
        name: '',
        ratePct: 6,
        is_inclusive: true,
        status: 1,
        remark: ''
      });
    editVisible.value = true;
  };

  const save = async (body: Record<string, unknown>, id?: number) => {
    const r = id
      ? await request.put<ApiResult<any>>(`/v1/admin/tax-rates/${id}`, body)
      : await request.post<ApiResult<any>>('/v1/admin/tax-rates', body);
    if (r.data.code !== 0) throw new Error(r.data.message);
  };

  const submit = () => {
    saving.value = true;
    const body = {
      name: form.name,
      rate: (form.ratePct / 100).toFixed(4),
      is_inclusive: form.is_inclusive,
      status: form.status,
      remark: form.remark
    };
    save(body, form.id || undefined)
      .then(() => {
        KitMessage.success(t('已保存'));
        editVisible.value = false;
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (saving.value = false));
  };

  const toggle = (row: TaxRate, on: boolean) =>
    save({ status: on ? 1 : 2 }, row.id)
      .then(load)
      .catch((e: Error) => KitMessage.error(e.message));

  const remove = async (row: TaxRate) => {
    const r = await request.delete<ApiResult<any>>(
      `/v1/admin/tax-rates/${row.id}`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已删除'));
      load();
    } else KitMessage.error(r.data.message);
  };

  onMounted(load);
</script>
