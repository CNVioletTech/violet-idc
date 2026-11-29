<!-- 会员等级（管理端）：租户累计消费达门槛自动升级，折扣作用于订购/续费计价 -->
<template>
  <kit-page>
    <kit-card>
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 12px"
        :title="
          $t(
            '租户累计消费达到升级门槛自动升级（只升不降，每日凌晨兜底校准）；折扣叠加规则：原价 × 周期折扣 × 会员折扣 − 优惠券'
          )
        "
      />
      <el-space style="margin-bottom: 12px">
        <el-button type="success" @click="openEdit()">{{
          $t('新建等级')
        }}</el-button>
      </el-space>
      <el-table :data="list" border v-loading="loading">
        <el-table-column
          prop="level"
          :label="$t('等级')"
          width="70"
          align="center"
        />
        <el-table-column
          prop="name"
          :label="$t('名称')"
          min-width="130"
          show-overflow-tooltip
        />
        <el-table-column :label="$t('会员折扣')" width="100" align="center">
          <template #default="{ row }">
            <span class="num-cell ml-strong">{{
              (Number(row.discount) * 10).toFixed(1)
            }}</span>
            {{ $t('折') }}
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('升级门槛(累计消费)')"
          width="160"
          align="right"
        >
          <template #default="{ row }">
            <span class="num-cell"
              >{{ curSymbol }}{{ fmtMoney(row.upgrade_threshold) }}</span
            >
          </template>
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
        <el-table-column :label="$t('操作')" width="190" align="center">
          <template #default="{ row }">
            <el-link type="primary" :underline="false" @click="openEdit(row)">{{
              $t('编辑')
            }}</el-link>
            <el-divider direction="vertical" />
            <el-link
              type="primary"
              :underline="false"
              @click="openDiscount(row)"
              >{{ $t('商品折扣') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="t('确认删除等级「{v1}」？', { v1: row.name })"
              width="230"
              @confirm="remove(row)"
            >
              <template #reference
                ><el-link type="danger" :underline="false">{{
                  $t('删除')
                }}</el-link></template
              >
            </el-popconfirm>
          </template>
        </el-table-column>
        <template #empty>
          <el-empty
            :image-size="60"
            :description="$t('还没有会员等级，点击「新建等级」配置第一个等级')"
          />
        </template>
      </el-table>
    </kit-card>

    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑等级') : t('新建等级')"
      width="440px"
    >
      <el-form label-width="120px">
        <el-form-item :label="$t('等级数值')" required>
          <el-input-number
            v-model="form.level"
            :min="1"
            :max="99"
            :disabled="!!form.id"
          />
          <kit-text type="placeholder" size="xs" style="display: block">{{
            $t('数值越大等级越高，唯一')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('名称')" required
          ><el-input v-model="form.name" :placeholder="$t('如: 白银会员')"
        /></el-form-item>
        <el-form-item :label="$t('折扣(折)')" required>
          <el-input-number
            v-model="form.discountZhe"
            :min="1"
            :max="10"
            :precision="1"
            :step="0.5"
          />
          <kit-text type="placeholder" size="xs" style="display: block">{{
            $t('9.5 = 95折')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('升级门槛(元)')" required>
          <el-input-number
            v-model="form.threshold"
            :min="0"
            :precision="2"
            :step="100"
          />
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
    <level-discount-modal
      v-model="discountVisible"
      :kind="1"
      :level="discountLevel"
    />
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import { fmtMoney } from '@/api/smart/finance';
  import LevelDiscountModal from '../components/level-discount-modal.vue';

  defineOptions({ name: 'AdminMembership' });

  const { t } = useI18n();

  interface Level {
    id: number;
    level: number;
    name: string;
    discount: string;
    upgrade_threshold: string;
    status: number;
    remark: string;
  }

  const list = ref<Level[]>([]);
  /** 商品/分类专属折扣弹窗 */
  const discountVisible = ref(false);
  const discountLevel = ref<Level | null>(null);
  const openDiscount = (row: Level) => {
    discountLevel.value = row;
    discountVisible.value = true;
  };
  const loading = ref(false);
  const editVisible = ref(false);
  const saving = ref(false);
  const form = reactive<any>({
    id: 0,
    level: 1,
    name: '',
    discountZhe: 9.5,
    threshold: 0,
    status: 1,
    remark: ''
  });

  const load = async () => {
    loading.value = true;
    try {
      const r = await request.get<ApiResult<{ list: Level[] }>>(
        '/v1/admin/membership-levels'
      );
      const l =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
      list.value = l.sort((a, b) => a.level - b.level);
    } finally {
      loading.value = false;
    }
  };

  const openEdit = (row?: Level) => {
    if (row)
      Object.assign(form, {
        id: row.id,
        level: row.level,
        name: row.name,
        discountZhe: Number(row.discount) * 10,
        threshold: Number(row.upgrade_threshold),
        status: row.status,
        remark: row.remark
      });
    else
      Object.assign(form, {
        id: 0,
        level: (list.value[list.value.length - 1]?.level || 0) + 1,
        name: '',
        discountZhe: 9.5,
        threshold: 0,
        status: 1,
        remark: ''
      });
    editVisible.value = true;
  };

  const save = async (body: Record<string, unknown>, id?: number) => {
    const r = id
      ? await request.put<ApiResult<any>>(
          `/v1/admin/membership-levels/${id}`,
          body
        )
      : await request.post<ApiResult<any>>('/v1/admin/membership-levels', body);
    if (r.data.code !== 0) throw new Error(r.data.message);
  };

  const submit = () => {
    saving.value = true;
    const body: Record<string, unknown> = {
      level: form.level,
      name: form.name,
      discount: (form.discountZhe / 10).toFixed(4),
      upgrade_threshold: form.threshold.toFixed(2),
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

  const toggle = (row: Level, on: boolean) =>
    save({ status: on ? 1 : 2 }, row.id)
      .then(load)
      .catch((e: Error) => KitMessage.error(e.message));

  const remove = async (row: Level) => {
    const r = await request.delete<ApiResult<any>>(
      `/v1/admin/membership-levels/${row.id}`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已删除'));
      load();
    } else KitMessage.error(r.data.message);
  };

  onMounted(load);
</script>

<style lang="scss" scoped>
  .ml-strong {
    font-size: 15px;
    font-weight: 600;
    color: var(--el-color-primary);
  }
</style>
