<!-- 客户分组（管理端）：手动分组，与按消费自动升的会员等级是两回事；租户资料里选组，列表按组筛 -->
<template>
  <kit-page>
    <kit-card>
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 12px"
        :title="
          $t(
            '分组由人工指定（在租户详情 → 资料 里选择），用于按业务口径归类客户：渠道客户、重点跟进、钻石代理……不参与折扣计算；营销推送与租户列表可按分组筛选。'
          )
        "
      />
      <el-space style="margin-bottom: 12px">
        <el-button
          type="success"
          v-permission="'admin:customer-groups:post'"
          @click="openEdit()"
          >{{ $t('新建分组') }}</el-button
        >
      </el-space>
      <el-table :data="list" border v-loading="loading">
        <el-table-column prop="id" label="ID" width="70" align="center" />
        <el-table-column :label="$t('名称')" min-width="160">
          <template #default="{ row }">
            <el-tag
              :type="row.color || 'primary'"
              size="small"
              effect="plain"
              >{{ row.name }}</el-tag
            >
          </template>
        </el-table-column>
        <el-table-column :label="$t('客户数')" width="100" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              @click="router.push(`/customer/tenants?group_id=${row.id}`)"
              >{{ row.tenant_count }}</el-link
            >
          </template>
        </el-table-column>
        <el-table-column
          prop="sort_order"
          :label="$t('排序')"
          width="80"
          align="center"
        />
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
          min-width="180"
          show-overflow-tooltip
          :formatter="(r: any) => r.remark || '-'"
        />
        <el-table-column
          prop="created_at"
          :label="$t('创建时间')"
          width="165"
        />
        <el-table-column :label="$t('操作')" width="120" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              v-permission="'admin:customer-groups::put'"
              @click="openEdit(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="t('确认删除分组「{v1}」？', { v1: row.name })"
              width="230"
              @confirm="remove(row)"
            >
              <template #reference>
                <el-link
                  type="danger"
                  :underline="false"
                  v-permission="'admin:customer-groups::delete'"
                  >{{ $t('删除') }}</el-link
                >
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <kit-modal
      v-model="visible"
      :title="form.id ? $t('编辑分组') : $t('新建分组')"
      width="460px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('名称')" required>
          <el-input v-model="form.name" maxlength="64" />
        </el-form-item>
        <el-form-item :label="$t('颜色')">
          <el-radio-group v-model="form.color">
            <el-radio-button v-for="c in GROUP_COLORS" :key="c" :value="c">
              <el-tag :type="c as any" size="small" effect="plain">{{
                form.name || $t('示例')
              }}</el-tag>
            </el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('排序')">
          <el-input-number v-model="form.sort_order" :min="0" :max="9999" />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input v-model="form.remark" maxlength="255" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="visible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { useRouter } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import {
    listCustomerGroups,
    createCustomerGroup,
    updateCustomerGroup,
    deleteCustomerGroup,
    GROUP_COLORS,
    type CustomerGroup
  } from '@/api/smart/crm';

  defineOptions({ name: 'CustomerGroups' });

  const { t } = useI18n();
  const router = useRouter();
  const loading = ref(false);
  const list = ref<CustomerGroup[]>([]);

  const load = async () => {
    loading.value = true;
    try {
      list.value = await listCustomerGroups();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };

  const visible = ref(false);
  const saving = ref(false);
  const form = reactive<any>({
    id: 0,
    name: '',
    color: 'primary',
    sort_order: 0,
    remark: ''
  });
  const openEdit = (row?: CustomerGroup) => {
    Object.assign(form, {
      id: row?.id || 0,
      name: row?.name || '',
      color: row?.color || 'primary',
      sort_order: row?.sort_order || 0,
      remark: row?.remark || ''
    });
    visible.value = true;
  };
  const submit = async () => {
    if (!form.name.trim()) {
      KitMessage.error(t('请填写名称'));
      return;
    }
    saving.value = true;
    try {
      const body = {
        name: form.name.trim(),
        color: form.color,
        sort_order: form.sort_order,
        remark: form.remark
      };
      if (form.id) await updateCustomerGroup(form.id, body);
      else await createCustomerGroup(body);
      KitMessage.success(t('已保存'));
      visible.value = false;
      load();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };
  const toggle = (row: CustomerGroup, on: boolean) =>
    updateCustomerGroup(row.id, { status: on ? 1 : 2 })
      .then(() => load())
      .catch((e: Error) => KitMessage.error(e.message));
  const remove = (row: CustomerGroup) =>
    deleteCustomerGroup(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  onMounted(load);
</script>
