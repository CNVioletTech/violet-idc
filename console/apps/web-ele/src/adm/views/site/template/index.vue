<template>
  <kit-page>
    <!-- 各页面域的总览：不用逐个点进去就能看出哪里还没配模板 -->
    <el-row :gutter="16" style="margin-bottom: 16px">
      <el-col
        v-for="s in TEMPLATE_SCOPES"
        :key="s.value"
        :xs="24"
        :sm="12"
        :lg="6"
      >
        <kit-card
          :body-style="{ padding: '16px' }"
          :style="{
            cursor: 'pointer',
            marginBottom: '16px',
            borderColor:
              scope === s.value ? 'var(--el-color-primary)' : undefined
          }"
          @click="switchScope(s.value)"
        >
          <div
            style="
              display: flex;
              align-items: center;
              justify-content: space-between;
            "
          >
            <span style="font-weight: 600">{{ s.label }}</span>
            <el-tag v-if="!s.open" type="info" size="small">
              {{ $t('暂未开放') }}
            </el-tag>
            <el-tag v-else-if="overview[s.value]" type="success" size="small">
              {{ $t('使用中') }}
            </el-tag>
            <el-tag v-else type="info" size="small">{{ $t('默认') }}</el-tag>
          </div>
          <div
            style="
              font-size: 12px;
              color: var(--el-text-color-secondary);
              margin-top: 6px;
              min-height: 32px;
            "
          >
            {{ s.desc }}
          </div>
          <div style="font-size: 13px; margin-top: 8px">
            {{
              !s.open
                ? $t('当前版本这个页面域的模板还不生效')
                : overview[s.value] || $t('未启用自定义模板，使用内置样式')
            }}
          </div>
        </kit-card>
      </el-col>
    </el-row>

    <kit-card :header="t('模板管理 · {v1}', { v1: currentScope.label })">
      <template #extra>
        <div style="display: flex; gap: 8px; align-items: center">
          <el-radio-group v-model="scope" size="small" @change="reload">
            <el-radio-button
              v-for="s in TEMPLATE_SCOPES"
              :key="s.value"
              :value="s.value"
            >
              {{ s.label }}
            </el-radio-button>
          </el-radio-group>
          <el-upload
            :show-file-list="false"
            :before-upload="onUpload"
            accept=".zip"
          >
            <el-button type="primary" :loading="uploading">{{ $t('上传模板包') }}</el-button>
          </el-upload>
        </div>
      </template>

      <el-alert
        type="warning"
        show-icon
        :closable="false"
        style="margin-bottom: 16px"
      >
        <template #title>{{ $t('模板包内含会被浏览器执行的 HTML/JS') }}</template>
        {{ $t('启用后将直接对所有访客生效，请只上传来源可信的模板包。上传与启用均会记录操作日志。') }}
        <div style="margin-top: 4px">
          {{ $t('曾经用过的第三方模板会在页面加载时回连作者服务器做域名授权校验，换域名即失效并把访客弹去登录页。上传前请确认模板包里没有这类逻辑。') }}
        </div>
        <div style="margin-top: 4px">
          {{ $t('模板包里的 key 不能与内置模板冲突（列表中带「内置」标签的那些），冲突会导致上传失败或覆盖不生效。') }}
        </div>
      </el-alert>

      <div
        style="
          margin-bottom: 12px;
          font-size: 13px;
          color: var(--el-text-color-secondary);
        "
      >
        {{ $t('当前页面域：') }}<b>{{ currentScope.label }}</b> —— {{ currentScope.desc }}
      </div>

      <el-alert
        v-if="!currentScope.open"
        type="info"
        show-icon
        :closable="false"
        style="margin-bottom: 16px"
        :title="t('「{v1}」页面域暂未开放', { v1: currentScope.label })"
      >
        {{
          $t(
            '当前版本只有「独立商店」的模板会生效，这个页面域不支持上传新模板；以前传过的保留在下面，启用了也不会改变页面。'
          )
        }}
      </el-alert>

      <!-- 官网上的选购入口默认进控制台选购页；打开后改走 /shop，也就是这里启用的商店模板 -->
      <div v-if="scope === 'shop'" class="shop-entry">
        <el-switch
          v-model="shopEntry"
          :loading="shopEntrySaving"
          @change="onShopEntryChange"
        />
        <div>
          <div style="font-weight: 600">{{
            $t('官网选购入口使用商店模板')
          }}</div>
          <div class="shop-entry__help">
            {{
              $t(
                '打开后，官网上的「全部产品」、商品卡片和解决方案里的「立即购买」都进入「您的域名/shop」，也就是这里启用的商店模板（商品详情进模板的 product.html）。没有启用自己上传的模板时，/shop 仍然进入控制台的标准选购页。'
              )
            }}
          </div>
        </div>
      </div>

      <!-- 没有模板、下面要显示「去上传」的提示时，不再摆一张只有「暂无数据」的空表 -->
      <el-table
        v-show="loading || list.length || !currentScope.open"
        :data="list"
        v-loading="loading"
        stripe
      >
        <el-table-column :label="$t('模板')" min-width="200">
          <template #default="{ row }">
            <div style="display: flex; align-items: center; gap: 10px">
              <el-image
                v-if="row.preview_url"
                :src="row.preview_url"
                style="width: 56px; height: 36px; border-radius: 4px"
                fit="cover"
              />
              <div>
                <div style="font-weight: 600">
                  {{ row.name }}
                  <el-tag v-if="row.is_active" type="success" size="small">
                    {{ $t('使用中') }}
                  </el-tag>
                  <el-tag v-if="row.source === 'builtin'" size="small">
                    {{ $t('内置') }}
                  </el-tag>
                </div>
                <div style="font-size: 12px; color: #999">
                  {{ row.template_key }} · v{{ row.version }}
                  <span v-if="row.author"> · {{ row.author }}</span>
                </div>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column
          prop="description"
          :label="$t('描述')"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column :label="$t('操作')" width="240" align="right">
          <template #default="{ row }">
            <el-button
              v-if="!row.is_active"
              type="primary"
              link
              @click="onActivate(row)"
            >
              {{ $t('按钮:启用') }}
            </el-button>
            <el-button
              v-if="row.config?.fields?.length"
              link
              @click="onConfig(row)"
            >
              {{ $t('配置') }}
            </el-button>
            <el-button link @click="onPreview(row)">{{ $t('预览') }}</el-button>
            <el-button
              v-if="!row.is_active && row.source !== 'builtin'"
              type="danger"
              link
              @click="onDelete(row)"
            >
              {{ $t('删除') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <!-- 暂未开放的域上面已经说了不收新模板，这里再提示「去上传」就自相矛盾了 -->
      <el-empty
        v-if="!loading && !list.length && currentScope.open"
        :description="t('「{v1}」还没有上传过模板，当前使用内置样式。点右上角上传一个 zip 模板包', { v1: currentScope.label })"
      />
    </kit-card>

    <!-- 模板参数配置：字段声明来自模板包 template.json，不可改，只填值 -->
    <el-dialog v-model="configVisible" :title="$t('模板配置')" width="520px">
      <el-form label-width="110px">
        <el-form-item
          v-for="f in configFields"
          :key="f.key"
          :label="f.label || f.key"
        >
          <el-color-picker
            v-if="f.type === 'color'"
            v-model="configValues[f.key]"
          />
          <el-switch
            v-else-if="f.type === 'bool'"
            v-model="configValues[f.key]"
          />
          <el-input-number
            v-else-if="f.type === 'number'"
            v-model="configValues[f.key]"
          />
          <el-input v-else v-model="configValues[f.key]" />
          <div v-if="f.help" style="font-size: 12px; color: #999">
            {{ f.help }}
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="configVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="onSaveConfig">
          {{ $t('保存') }}
        </el-button>
      </template>
    </el-dialog>
  </kit-page>
</template>

<script lang="ts" setup>
  import { ref, reactive, computed, onMounted } from 'vue';

  const { t } = useI18n();
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import {
    listTemplates,
    uploadTemplate,
    activateTemplate,
    saveTemplateConfig,
    deleteTemplate,
    listSiteConfigs,
    saveSiteConfigs,
    TEMPLATE_SCOPES,
    type SiteConfigItem,
    type SiteTemplate
  } from '@/api/smart/site-cms';

  // 默认停在「独立商店」：当前版本只有它的模板生效
  const scope = ref('shop');
  const list = ref<SiteTemplate[]>([]);
  const loading = ref(false);
  const uploading = ref(false);
  const saving = ref(false);

  /** 各页面域当前启用的模板名，用于顶部总览卡片 */
  const overview = reactive<Record<string, string>>({});

  const currentScope = computed(
    () =>
      TEMPLATE_SCOPES.find((s) => s.value === scope.value) ?? TEMPLATE_SCOPES[0]
  );

  function switchScope(value: string) {
    if (scope.value === value) return;
    scope.value = value;
    reload();
  }

  /**
   * 总览一次性拉全部页面域。
   * 不带 scope 调 listTemplates 后端返回所有域，比按域发四个请求省三次往返。
   */
  async function loadOverview() {
    try {
      const res = await listTemplates();
      TEMPLATE_SCOPES.forEach((s) => (overview[s.value] = ''));
      (res.list || []).forEach((t: SiteTemplate) => {
        if (t.is_active) overview[t.scope] = `${t.name} · v${t.version}`;
      });
    } catch {
      // 总览失败不该挡住主列表，静默即可
    }
  }

  const configVisible = ref(false);
  const configFields = ref<any[]>([]);
  const configValues = reactive<Record<string, any>>({});
  const configTarget = ref<SiteTemplate | null>(null);

  async function reload() {
    loading.value = true;
    try {
      const res = await listTemplates(scope.value);
      list.value = res.list || [];
    } catch (e: any) {
      KitMessage.error(e.message || t('加载模板列表失败'));
    } finally {
      loading.value = false;
    }
    // 启用/删除后各域的"使用中"会变，总览要跟着刷
    loadOverview();
  }

  /** before-upload 返回 false 阻止组件自动上传，改用我们自己的接口 */
  function onUpload(file: File) {
    if (!file.name.toLowerCase().endsWith('.zip')) {
      KitMessage.error(t('模板包必须是 .zip 文件'));
      return false;
    }
    uploading.value = true;
    uploadTemplate(file)
      .then((r: any) => {
        KitMessage.success(t('上传成功：{v1}', { v1: r?.name || file.name }));
        // 上传后不自动启用：避免误传的包立刻对全站生效
        reload();
      })
      .catch((e) => KitMessage.error(e.message || t('上传失败')))
      .finally(() => (uploading.value = false));
    return false;
  }

  function onActivate(row: SiteTemplate) {
    ElMessageBox.confirm(
      t('确定启用「{v1}」？该页面域当前的模板将被替换，立即对所有访客生效。', { v1: row.name }),
      '启用模板',
      { type: 'warning' }
    )
      .then(async () => {
        try {
          await activateTemplate(row.id);
          KitMessage.success(t('已启用'));
          reload();
        } catch (e: any) {
          KitMessage.error(e.message || t('启用失败'));
        }
      })
      .catch(() => {});
  }

  function onConfig(row: SiteTemplate) {
    configTarget.value = row;
    configFields.value = row.config?.fields || [];
    Object.keys(configValues).forEach((k) => delete configValues[k]);
    const vals = row.config?.values || {};
    configFields.value.forEach((f: any) => {
      configValues[f.key] = vals[f.key] ?? f.default ?? '';
    });
    configVisible.value = true;
  }

  async function onSaveConfig() {
    if (!configTarget.value) return;
    saving.value = true;
    try {
      await saveTemplateConfig(configTarget.value.id, { ...configValues });
      KitMessage.success(t('已保存'));
      configVisible.value = false;
      reload();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }

  function onPreview(row: SiteTemplate) {
    // 模板资源由后端 /templates 静态目录提供
    window.open(`/templates/${row.asset_path}/${row.entry_file}`, '_blank');
  }

  function onDelete(row: SiteTemplate) {
    ElMessageBox.confirm(t('确定删除模板「{v1}」？磁盘资源会一并清除。', { v1: row.name }), '删除模板', {
      type: 'warning'
    })
      .then(async () => {
        try {
          await deleteTemplate(row.id);
          KitMessage.success(t('已删除'));
          reload();
        } catch (e: any) {
          KitMessage.error(e.message || t('删除失败'));
        }
      })
      .catch(() => {});
  }

  /* ---------- 官网选购入口使用商店模板（站点配置 shop.entry_template） ---------- */
  const SHOP_ENTRY_KEY = 'shop.entry_template';
  const shopEntry = ref(false);
  const shopEntrySaving = ref(false);
  /** 原来那一行：保存要带回它的分组 / 类型 / 排序，后端是整行 upsert，缺了会被写成默认值 */
  let shopEntryItem: SiteConfigItem | null = null;

  async function loadShopEntry() {
    try {
      const list = (await listSiteConfigs()).list || [];
      shopEntryItem = list.find((c) => c.config_key === SHOP_ENTRY_KEY) || null;
      shopEntry.value = shopEntryItem?.config_value === 'true';
    } catch {
      // 读不到配置不挡模板列表；开关保持关
    }
  }

  async function onShopEntryChange(v: string | number | boolean) {
    shopEntrySaving.value = true;
    const item: SiteConfigItem = {
      value_type: 'bool',
      config_group: 'features',
      label: '官网选购入口使用商店模板',
      sort: 90,
      ...(shopEntryItem || {}),
      config_key: SHOP_ENTRY_KEY,
      config_value: v ? 'true' : 'false'
    };
    try {
      await saveSiteConfigs([item]);
      shopEntryItem = item;
      KitMessage.success(t('已保存'));
    } catch (e: any) {
      shopEntry.value = !v;
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      shopEntrySaving.value = false;
    }
  }

  onMounted(() => {
    reload();
    loadShopEntry();
  });
</script>

<style lang="scss" scoped>
  .shop-entry {
    display: flex;
    gap: 12px;
    align-items: flex-start;
    padding: 12px 14px;
    margin-bottom: 16px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    background: var(--el-fill-color-lighter);
  }
  .shop-entry__help {
    margin-top: 4px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
</style>
