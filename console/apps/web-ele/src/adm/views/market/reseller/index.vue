<!-- 代理商中心（用户端） -->
<template>
  <kit-page>
    <!-- 状态卡 -->
    <kit-card>
      <template #header>{{ $t('代理商中心') }}</template>
      <!-- 资格未取回前不能落到代理卡分支，否则会闪出「NaN 折」 -->
      <template v-if="!loaded">
        <el-skeleton :rows="4" animated />
      </template>
      <template v-else-if="my.status === 0">
        <el-alert
          type="info"
          :closable="false"
          :title="
            $t(
              '成为代理商，享受采购折扣，并可通过开放 API 对接你自己的销售系统进行分销'
            )
          "
          style="margin-bottom: 14px"
        />
        <el-form label-width="90px" style="max-width: 460px">
          <el-form-item :label="$t('公司名称')"
            ><el-input v-model="applyForm.company_name"
          /></el-form-item>
          <el-form-item :label="$t('联系人')"
            ><el-input v-model="applyForm.contact"
          /></el-form-item>
          <el-form-item :label="$t('联系电话')"
            ><el-input v-model="applyForm.phone"
          /></el-form-item>
          <el-form-item :label="$t('业务说明')"
            ><el-input
              v-model="applyForm.description"
              type="textarea"
              :rows="3"
              :placeholder="$t('简述你的分销业务/渠道')"
          /></el-form-item>
          <el-form-item>
            <el-button type="primary" :loading="applying" @click="apply">{{
              $t('提交申请')
            }}</el-button>
          </el-form-item>
        </el-form>
      </template>
      <template v-else-if="my.status === 1">
        <el-result
          icon="info"
          :title="$t('申请审核中')"
          :sub-title="$t('平台将尽快审核你的代理申请')"
        />
      </template>
      <template v-else-if="my.status === 3">
        <el-result
          icon="warning"
          :title="$t('申请被驳回')"
          :sub-title="my.reject_reason || ''"
        >
          <template #extra
            ><el-button type="primary" @click="my.status = 0">{{
              $t('重新申请')
            }}</el-button></template
          >
        </el-result>
      </template>
      <template v-else-if="my.status === 4">
        <el-result
          icon="error"
          :title="$t('代理资格已停用')"
          :sub-title="$t('如有疑问请提交工单联系平台')"
        />
      </template>
      <template v-else-if="my.status === 2">
        <div class="rs-row">
          <el-tag type="warning" size="large" effect="dark"
            >{{ my.level_name }}代理</el-tag
          >
          <span v-if="my.discount" class="rs-discount">
            采购享 {{ (Number(my.discount) * 10).toFixed(1) }} 折
          </span>
          <span class="rs-no">代理编号 {{ my.reseller_no }}</span>
        </div>
        <kit-text
          type="placeholder"
          size="sm"
          style="display: block; margin-top: 8px"
        >
          {{
            $t(
              '所有订购/续费自动按代理价计费；可创建 API密钥，用你自己的系统对接供货接口分销'
            )
          }}
        </kit-text>
      </template>
      <template v-else>
        <el-empty :description="$t('暂时无法获取代理资格信息，请稍后重试')" />
      </template>
    </kit-card>

    <!-- API 密钥（已通过才显示） -->
    <kit-card v-if="my.status === 2" style="margin-top: 12px">
      <template #header>{{ $t('API 密钥（开放供货接口）') }}</template>
      <el-space wrap style="margin-bottom: 10px">
        <el-input
          v-model="newKeyName"
          :placeholder="$t('密钥用途备注')"
          style="width: 200px"
        />
        <el-button type="success" :loading="creatingKey" @click="createKey">{{
          $t('创建密钥')
        }}</el-button>
        <kit-text type="placeholder" size="sm">{{
          $t('最多 5 个；对接文档可提交工单向平台索取')
        }}</kit-text>
      </el-space>
      <el-table :data="keys" border size="small" :show-overflow-tooltip="true">
        <el-table-column prop="key_id" label="Key ID" min-width="220" />
        <el-table-column
          prop="name"
          :label="$t('用途')"
          width="140"
          :formatter="(r: any) => r.name || '-'"
        />
        <el-table-column
          prop="last_used_at"
          :label="$t('最后使用')"
          width="165"
          :formatter="(r: any) => fmtTime(r.last_used_at)"
        />
        <el-table-column
          prop="created_at"
          :label="$t('创建时间')"
          width="165"
          :formatter="(r: any) => fmtTime(r.created_at)"
        />
        <el-table-column :label="$t('操作')" width="150" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              style="margin-right: 10px"
              @click="openZjmf(row)"
              >{{ $t('魔方对接') }}</el-link
            >
            <el-popconfirm
              :title="$t('删除后使用该密钥的对接立即失效，确认？')"
              @confirm="removeKey(row)"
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
            :description="$t('还没有密钥，创建后即可用自己的系统调用供货接口')"
          />
        </template>
      </el-table>
    </kit-card>

    <!-- 新密钥一次性展示 -->
    <kit-modal
      v-model="secretVisible"
      :title="$t('密钥创建成功（仅展示一次）')"
      width="560px"
      :close-on-click-modal="false"
    >
      <el-alert
        type="warning"
        :closable="false"
        :title="$t('secret 只展示这一次，请立即复制保存；丢失只能删除重建')"
        style="margin-bottom: 12px"
      />
      <el-form label-width="70px">
        <el-form-item label="Key ID"
          ><el-input :model-value="newKey.key_id" readonly
        /></el-form-item>
        <el-form-item label="Secret"
          ><el-input
            :model-value="newKey.secret"
            readonly
            type="textarea"
            :rows="2"
        /></el-form-item>
      </el-form>
      <template #footer>
        <el-button type="primary" @click="copySecret">{{
          $t('复制 Secret')
        }}</el-button>
        <el-button @click="secretVisible = false">{{
          $t('我已保存')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 魔方 v10 对接：供应商地址 / 账号 / 回推密钥 -->
    <kit-modal
      v-model="zjmfVisible"
      :title="$t('对接魔方业务管理系统（v10）')"
      width="640px"
      :close-on-click-modal="false"
    >
      <kit-text
        type="placeholder"
        size="sm"
        style="display: block; margin-bottom: 10px"
      >
        {{
          $t(
            '在你的魔方后台「供应商」里新增一条，类型选默认（魔方 v10），按下面填写；导入产品后即可转售，无需安装模块'
          )
        }}
      </kit-text>
      <el-form label-width="90px">
        <el-form-item :label="$t('供应商地址')"
          ><el-input :model-value="zjmfInfo.supplier_url" readonly>
            <template #append
              ><el-button @click="copyText(zjmfInfo.supplier_url)">{{
                $t('复制')
              }}</el-button></template
            >
          </el-input></el-form-item
        >
        <el-form-item :label="$t('用户名')"
          ><el-input :model-value="zjmfInfo.username" readonly
        /></el-form-item>
        <el-form-item :label="$t('密码/Token')">
          <div style="width: 100%">
            <el-space wrap>
              <kit-text size="sm">{{
                $t('填创建密钥时保存的 Secret（Key ID：') +
                zjmfInfo.key_id +
                '）'
              }}</kit-text>
              <el-popconfirm
                :title="
                  $t('重置后旧 Secret 立即失效，所有用它的对接都要改，确认？')
                "
                @confirm="rotateSecret"
              >
                <template #reference>
                  <el-button size="small" :loading="zjmfRotating">{{
                    $t('丢了？重置 Secret')
                  }}</el-button>
                </template>
              </el-popconfirm>
            </el-space>
            <el-input
              v-if="zjmfNewSecret"
              :model-value="zjmfNewSecret"
              readonly
              style="margin-top: 8px"
            >
              <template #append
                ><el-button @click="copyText(zjmfNewSecret)">{{
                  $t('复制')
                }}</el-button></template
              >
            </el-input>
            <kit-text
              v-if="zjmfNewSecret"
              type="warning"
              size="xs"
              style="display: block; margin-top: 4px"
              >{{
                $t('新 Secret 只展示这一次，请立即复制到魔方供应商的密码/Token')
              }}</kit-text
            >
          </div>
        </el-form-item>
        <el-form-item :label="$t('Secret 密钥')">
          <div style="width: 100%">
            <el-space wrap>
              <el-tag v-if="zjmfInfo.has_keypair" type="success" size="small"
                >{{ $t('已生成') }} {{ zjmfInfo.key_created_at }}</el-tag
              >
              <el-tag v-else type="info" size="small">{{
                $t('未生成')
              }}</el-tag>
              <el-button
                size="small"
                type="primary"
                :loading="zjmfGenerating"
                @click="genZjmfKey"
                >{{
                  zjmfInfo.has_keypair ? $t('重新生成') : $t('生成密钥对')
                }}</el-button
              >
            </el-space>
            <kit-text
              type="placeholder"
              size="xs"
              style="display: block; margin-top: 4px"
            >
              {{
                $t(
                  '平台用它把开通结果、到期日、暂停/删除主动回推给你的魔方；私钥只展示一次，填进魔方供应商的「secret」。重新生成后旧私钥失效'
                )
              }}
            </kit-text>
            <el-input
              v-if="zjmfPrivateKey"
              :model-value="zjmfPrivateKey"
              readonly
              type="textarea"
              :rows="6"
              style="margin-top: 8px"
            />
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button
          v-if="zjmfPrivateKey"
          type="primary"
          @click="copyText(zjmfPrivateKey)"
          >{{ $t('复制私钥') }}</el-button
        >
        <el-button @click="zjmfVisible = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'MyReseller' });

  const { t } = useI18n();

  const my = ref<any>({ status: -1 });
  const loaded = ref(false);
  const applyForm = reactive({
    company_name: '',
    contact: '',
    phone: '',
    description: ''
  });
  const applying = ref(false);
  const keys = ref<any[]>([]);
  const newKeyName = ref('');
  const creatingKey = ref(false);
  const secretVisible = ref(false);
  const newKey = reactive({ key_id: '', secret: '' });
  const zjmfVisible = ref(false);
  const zjmfGenerating = ref(false);
  const zjmfPrivateKey = ref('');
  const zjmfNewSecret = ref('');
  const zjmfRotating = ref(false);
  const zjmfKeyRow = ref<any>(null);
  const zjmfInfo = reactive({
    supplier_url: '',
    username: '',
    key_id: '',
    has_keypair: false,
    key_created_at: ''
  });

  const load = async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/reseller/my');
      if (r.data.code === 0 && r.data.data) my.value = r.data.data;
      if (my.value.status === 2) loadKeys();
    } catch {
      /* 忽略 */
    } finally {
      loaded.value = true;
    }
  };
  const loadKeys = async () => {
    try {
      const r = await request.get<ApiResult<any>>('/v1/reseller/api-keys');
      keys.value =
        r.data.code === 0 && r.data.data ? (r.data.data.list ?? []) : [];
    } catch {
      /* 忽略 */
    }
  };

  const apply = async () => {
    applying.value = true;
    try {
      const r = await request.post<ApiResult<any>>('/v1/reseller/apply', {
        ...applyForm
      });
      if (r.data.code !== 0) throw new Error(r.data.message);
      KitMessage.success(t('申请已提交'));
      load();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      applying.value = false;
    }
  };

  const createKey = async () => {
    creatingKey.value = true;
    try {
      const r = await request.post<ApiResult<any>>('/v1/reseller/api-keys', {
        name: newKeyName.value
      });
      if (r.data.code !== 0) throw new Error(r.data.message);
      Object.assign(newKey, r.data.data);
      secretVisible.value = true;
      newKeyName.value = '';
      loadKeys();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      creatingKey.value = false;
    }
  };
  const copySecret = async () => {
    try {
      await navigator.clipboard.writeText(newKey.secret);
      KitMessage.success(t('已复制'));
    } catch {
      KitMessage.error(t('复制失败，请手动复制'));
    }
  };
  const openZjmf = async (row: any) => {
    zjmfKeyRow.value = row;
    zjmfPrivateKey.value = '';
    zjmfNewSecret.value = '';
    try {
      const r = await request.get<ApiResult<any>>(
        `/v1/reseller/api-keys/${row.id}/zjmf`
      );
      if (r.data.code !== 0) throw new Error(r.data.message);
      Object.assign(zjmfInfo, r.data.data);
      zjmfVisible.value = true;
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };
  const genZjmfKey = async () => {
    if (!zjmfKeyRow.value) return;
    zjmfGenerating.value = true;
    try {
      const r = await request.post<ApiResult<any>>(
        `/v1/reseller/api-keys/${zjmfKeyRow.value.id}/zjmf-keypair`
      );
      if (r.data.code !== 0) throw new Error(r.data.message);
      zjmfPrivateKey.value = r.data.data.private_key;
      zjmfInfo.has_keypair = true;
      zjmfInfo.key_created_at = t('刚刚');
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      zjmfGenerating.value = false;
    }
  };
  const rotateSecret = async () => {
    if (!zjmfKeyRow.value) return;
    zjmfRotating.value = true;
    try {
      const r = await request.post<ApiResult<any>>(
        `/v1/reseller/api-keys/${zjmfKeyRow.value.id}/rotate-secret`
      );
      if (r.data.code !== 0) throw new Error(r.data.message);
      zjmfNewSecret.value = r.data.data.secret;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      zjmfRotating.value = false;
    }
  };
  const copyText = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      KitMessage.success(t('已复制'));
    } catch {
      KitMessage.error(t('复制失败，请手动复制'));
    }
  };
  const removeKey = async (row: any) => {
    const r = await request.delete<ApiResult<any>>(
      `/v1/reseller/api-keys/${row.id}`
    );
    if (r.data.code === 0) {
      KitMessage.success(t('已删除'));
      loadKeys();
    } else KitMessage.error(r.data.message);
  };

  onMounted(load);
</script>

<style lang="scss" scoped>
  .rs-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 14px;
  }
  .rs-discount {
    color: var(--el-color-success);
    font-weight: 600;
  }
  .rs-no {
    color: var(--el-text-color-secondary);
    font-size: 13px;
  }
</style>
