<!-- 系统配置（管理端）：站点级键值配置，保存后对全站生效 -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-button type="success" :icon="Plus" @click="openEdit()"
        >{{ $t('新建配置') }}</el-button
      >
    </template>
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="t"
        row-key="key"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="SysConfigs"
        :empty-text="$t('暂无系统配置，点击上方「新建配置」添加')"
      >
        <template #toolbar>
          <kit-text type="secondary" size="sm" style="line-height: 32px"
            >{{ $t('配置保存后立即对全站生效') }}</kit-text
          >
        </template>
        <template #typeTag="{ row }">
          <el-tag size="small" effect="plain" type="info">{{
            row.type || '-'
          }}</el-tag>
        </template>
        <template #visibleTag="{ row }">
          <el-tag
            size="small"
            :type="row.user_visible ? 'success' : 'info'"
            effect="plain"
          >
            {{ row.user_visible ? tr('可见') : tr('仅后台') }}
          </el-tag>
        </template>
        <template #action="{ row }">
          <!-- 有专门设置页的键（记账本位币等）：不在这里改，给那一页的链接（新增-4；后端也拒改，回 10023） -->
          <PageLink
            v-if="ownPageOf(row.key)"
            class="sc-own"
            :to="ownPageOf(row.key)!.path"
            >{{
              tr('去「{v1}」修改', { v1: tr(ownPageOf(row.key)!.title) })
            }}</PageLink
          >
          <template v-else>
          <el-link type="primary" :underline="false" @click="openEdit(row)"
            >{{ $t('编辑') }}</el-link
          >
          <el-divider direction="vertical" />
          <el-popconfirm
            :width="240"
            :title="tr('确认删除配置「{v1}」？删除后依赖它的功能可能异常。', { v1: row.title || row.key })"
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
        </template>
      </kit-pro-table>
    </kit-card>

    <kit-modal
      v-model="vis"
      :title="isNew ? tr('新建配置') : tr('编辑配置')"
      width="500px"
    >
      <el-form ref="fr" :model="f" :rules="rules" label-width="90px">
        <el-form-item :label="$t('配置键')" prop="key">
          <el-input
            v-model="f.key"
            :disabled="!isNew"
            :placeholder="$t('如 site_name')"
          />
          <div class="sc-tip">{{ $t('程序按此键读取配置，创建后不可修改') }}</div>
        </el-form-item>
        <el-form-item :label="$t('名称')" prop="title">
          <el-input v-model="f.title" :placeholder="$t('给人看的名字，如 站点名称')" />
        </el-form-item>
        <el-form-item :label="$t('配置值')" prop="value">
          <el-input
            v-model="f.value"
            type="textarea"
            :autosize="{ minRows: 2, maxRows: 8 }"
          />
          <!-- 改已有的配置时值可以清空：很多配置是「留空 = 用默认值」 -->
          <div v-if="!isNew" class="sc-tip">{{
            $t('可以留空：说明里写着「留空」的配置，留空就是用默认值')
          }}</div>
        </el-form-item>
        <el-form-item :label="$t('值类型')" prop="type">
          <el-input v-model="f.type" :placeholder="$t('如 string/number/bool')" />
        </el-form-item>
        <el-form-item :label="$t('说明')" prop="description">
          <el-input
            v-model="f.description"
            :placeholder="$t('这个配置控制什么，改动会影响哪里')"
          />
        </el-form-item>
        <el-form-item :label="$t('用户可见')">
          <el-switch v-model="f.user_visible" />
          <div class="sc-tip">{{ $t('开启后，该配置会随用户端接口下发给前台') }}</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="vis = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="sv" @click="submit">{{ $t('保存') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted, watch } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { findConfigRow, sysConfigRequired } from '#/admin/sys-config-form';
  import { dedicatedConfigPage } from '#/admin/config-dedicated';
  import { adminGroups } from '#/admin/menu';
  import { PageLink } from '#/admin/page-link';
  import { Plus } from '@element-plus/icons-vue';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    listConfigs,
    createConfig,
    updateConfig,
    deleteConfig
  } from '@/api/smart/admin-system';

  defineOptions({ name: 'SysConfigs' });

  const { t: tr } = useI18n();

  const t = ref<any>(null);
  const fr = ref<FormInstance>();
  const vis = ref(false);
  const sv = ref(false);
  const isNew = computed(() => !f._exist);
  const f = reactive<any>({
    _exist: false,
    key: '',
    title: '',
    value: '',
    type: 'string',
    description: '',
    user_visible: true
  });
  // 新建时都必填；改已有的一行时值、说明可以留空（admin/sys-config-form.ts）
  const rules = computed<FormRules>(() => {
    const must = sysConfigRequired(isNew.value);
    const rule = (required: boolean, message: string) =>
      required ? [{ required: true, message, trigger: 'blur' }] : [];
    return {
      key: rule(must.key, tr('请输入配置键')),
      title: rule(must.title, tr('请输入名称')),
      value: rule(must.value, tr('请输入配置值')),
      type: rule(must.type, tr('请输入值类型')),
      description: rule(must.description, tr('请输入说明'))
    };
  });
  const columns = computed<Columns>(() => [
    { prop: 'key', label: tr('配置键'), minWidth: 180, className: 'sc-code' },
    { prop: 'title', label: tr('名称'), minWidth: 140 },
    { prop: 'value', label: tr('配置值'), minWidth: 160, className: 'sc-code' },
    {
      prop: 'type',
      label: tr('值类型'),
      width: 100,
      align: 'center',
      slot: 'typeTag'
    },
    {
      prop: 'description',
      label: tr('说明'),
      minWidth: 160,
      formatter: (r: any) => r.description || '-'
    },
    {
      prop: 'user_visible',
      label: tr('用户可见'),
      width: 100,
      align: 'center',
      slot: 'visibleTag'
    },
    {
      columnKey: 'action',
      label: tr('操作'),
      width: 160,
      align: 'center',
      slot: 'action'
    }
  ]);
  const ds: DatasourceFunction = async ({ page, limit }) => {
    try {
      return await listConfigs({ page, limit });
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => t.value?.reload?.({ page: 1 });
  /** 有专门设置页的键：那一页的地址和菜单上的名字（admin/config-dedicated.ts） */
  const ownPageOf = (key: unknown) => {
    const path = dedicatedConfigPage(key);
    if (!path) return undefined;
    const page = adminGroups
      .flatMap((g) => g.pages)
      .find((p) => p.path === path);
    return { path, title: page?.title ?? path };
  };
  const openEdit = (row?: any) => {
    if (row) {
      Object.assign(f, {
        _exist: true,
        key: row.key,
        title: row.title,
        value: row.value,
        type: row.type,
        description: row.description || '',
        user_visible: !!row.user_visible
      });
    } else {
      Object.assign(f, {
        _exist: false,
        key: '',
        title: '',
        value: '',
        type: 'string',
        description: '',
        user_visible: true
      });
    }
    vis.value = true;
  };
  const submit = () =>
    fr.value?.validate?.((v) => {
      if (!v) return;
      sv.value = true;
      const b = {
        key: f.key,
        title: f.title,
        value: f.value,
        type: f.type,
        description: f.description,
        user_visible: f.user_visible
      };
      (f._exist ? updateConfig(b) : createConfig(b))
        .then(() => {
          KitMessage.success(tr('已保存'));
          vis.value = false;
          reload();
        })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (sv.value = false));
    });
  /**
   * 从「设置总览」点「去修改」带着 ?key=配置键 过来：直接打开那一行的编辑框。
   * 打开以后把 key 从地址上抹掉，免得刷新、切回这个页签时又弹一次
   * （这一页在菜单表里标了 fullPathKey: false，改地址上的参数不会重新挂载页面）。
   * 页面已经开着（开了「页面切换缓存」）时再带一个键过来也认，所以是盯着地址上的 key。
   */
  const route = useRoute();
  const router = useRouter();
  const openByKey = async (key: unknown) => {
    if (!key || route.path !== '/sys/configs') return;
    try {
      const { list } = await listConfigs({ page: 1, limit: 500 });
      const row = findConfigRow(list as { key: string }[], key);
      const own = row && ownPageOf(row.key);
      // 有专门设置页的键（老的收藏、链接带过来的）：不打开原始值编辑框，说去哪一页改
      if (own)
        KitMessage.warning(
          tr('「{v1}」有专门的设置页，请到「{v2}」修改', {
            v1: row.key,
            v2: tr(own.title)
          })
        );
      else if (row) openEdit(row);
      else KitMessage.warning(tr('没有找到配置「{v1}」', { v1: String(key) }));
    } catch (e: any) {
      KitMessage.error(e.message);
    }
    router.replace({ query: { ...route.query, key: undefined } });
  };
  onMounted(() => openByKey(route.query.key));
  watch(
    () => route.query.key,
    (key) => openByKey(key)
  );
  const rm = (row: any) =>
    deleteConfig(row.key)
      .then(() => {
        KitMessage.success(tr('已删除'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
</script>

<style lang="scss" scoped>
  // 配置键与配置值是给程序读的字面量，等宽字体便于逐字符核对
  :deep(.sc-code) {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 13px;
  }

  // 「去 XX 修改」：和「编辑」一样的链接色（进不去那一页时是普通文字）
  :deep(a.sc-own) {
    font-size: 13px;
    color: var(--el-color-primary);
    text-decoration: none;
  }

  // 表单项下方的解释文案：form-item content 是 flex 容器，占满一行才不会挤在控件右边
  .sc-tip {
    flex: 0 0 100%;
    margin-top: 2px;
    font-size: 12px;
    line-height: 18px;
    color: var(--el-text-color-placeholder);
  }
</style>
