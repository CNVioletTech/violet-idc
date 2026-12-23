<!--
  角色权限分配。

  后端把权限点存在 menus 表里（menu_type=1），全是 parent_id=0 的平铺行，
  111 条一次铺开没法看，所以这里按 authority 的资源段（admin:<资源>:<动作>）
  聚成两级树。组名从组内标题里推中文，推不出来就回落到英文资源段——
  宁可显示 real-name 也不要瞎编一个中文名。

  保存提交的是勾中的 menuId 列表，后端据此重写 roles.menu 快照
  （快照语义 = 已授权集合），并立刻失效该角色的权限缓存。
-->
<template>
  <kit-drawer
    :model-value="modelValue"
    :title="'分配权限 — ' + (role?.roleName || '')"
    :size="520"
    :destroy-on-close="true"
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <el-alert
      v-if="isSuperAdmin"
      type="warning"
      :closable="false"
      show-icon
      title="超级管理员不受权限点约束"
      description="后端对 super_admin 角色整体放行，这里的勾选不会生效。"
      style="margin-bottom: 12px"
    />
    <div style="display: flex; gap: 8px; margin-bottom: 10px">
      <el-input
        v-model="keyword"
        placeholder="搜索权限名称或标识"
        clearable
        :prefix-icon="Search"
      />
      <el-button @click="toggleAll(true)">全选</el-button>
      <el-button @click="toggleAll(false)">清空</el-button>
    </div>
    <kit-text type="placeholder" size="sm" style="margin-bottom: 6px">
      已选 {{ checkedCount }} / {{ total }} 项
      <template v-if="hasOff">{{ t('（灰色的你自己没有，不能分配给别人）') }}</template>
    </kit-text>
    <el-scrollbar :style="{ height: 'calc(100vh - 260px)' }">
      <el-tree
        ref="treeRef"
        :data="tree"
        node-key="key"
        show-checkbox
        :props="{ label: 'label', children: 'children' }"
        :filter-node-method="filterNode"
        :default-expanded-keys="expandedKeys"
        :expand-on-click-node="false"
        v-loading="loading"
        @check="syncCount"
      >
        <template #default="{ data }">
          <span
            :class="{ 'is-off': data.disabled }"
            :title="data.disabled ? t('你自己没有这个权限，不能分配给别人') : undefined"
            >{{ data.label }}</span
          >
          <kit-text v-if="data.authority" type="placeholder" size="xs" style="margin-left: 8px">
            {{ data.authority }}
          </kit-text>
          <kit-text v-else type="placeholder" size="xs" style="margin-left: 8px">
            {{ data.children?.length }} 项
          </kit-text>
        </template>
      </el-tree>
    </el-scrollbar>
    <template #footer>
      <el-button @click="emit('update:modelValue', false)">取消</el-button>
      <el-button type="primary" :loading="saving" @click="submit">保存</el-button>
    </template>
  </kit-drawer>
</template>

<script setup lang="ts">
  import { ref, computed, watch, nextTick } from 'vue';
  import { KitMessage } from '#/admin/kit';
  import { t } from '#/admin/kit/i18n';
  import { Search } from '@element-plus/icons-vue';
  import {
    getRoleMenus,
    updateRoleMenus,
    type RoleMenuItem
  } from '@/api/smart/admin-system';
  import { mayGrant } from '@/utils/role-scope';

  const props = defineProps<{
    modelValue: boolean;
    role?: { roleId: number; roleCode: string; roleName: string } | null;
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'done'): void;
  }>();

  interface TreeNode {
    key: string;
    label: string;
    authority?: string;
    menuId?: number;
    /** 自己没有的权限点：不能勾给别人（后端回 30074） */
    disabled?: boolean;
    children?: TreeNode[];
  }

  const treeRef = ref<any>(null);
  const loading = ref(false);
  const saving = ref(false);
  const keyword = ref('');
  const tree = ref<TreeNode[]>([]);
  const expandedKeys = ref<string[]>([]);
  const total = ref(0);
  const checkedCount = ref(0);

  const isSuperAdmin = computed(() => props.role?.roleCode === 'super_admin');

  const trim = (s: string) => s.replace(/^[-—\s]+|[-—\s]+$/g, '');

  /**
   * 从组内标题里推一个中文组名。
   * 先取公共前缀（"订单-取消"/"订单-查看" → 订单），前缀不够长再退回最长公共子串
   * （"创建消息"/"查询消息列表" → 消息）。都推不出来就用英文资源段——
   * 宁可显示 real-name，也别编一个对不上的中文名。
   */
  function commonLabel(titles: string[], fallback: string): string {
    if (!titles.length) return fallback;
    if (titles.length === 1) return trim(titles[0].split('-')[0]) || fallback;

    const base = titles.reduce((a, b) => (a.length <= b.length ? a : b));

    let n = 0;
    while (n < base.length && titles.every((t) => t[n] === base[n])) n++;
    const prefix = trim(base.slice(0, n));
    if (prefix.length >= 2) return prefix;

    for (let len = base.length; len >= 2; len--) {
      for (let i = 0; i + len <= base.length; i++) {
        const sub = base.slice(i, i + len);
        if (!titles.every((t) => t.includes(sub))) continue;
        const trimmed = trim(sub);
        if (trimmed.length >= 2) return trimmed;
      }
    }
    return fallback;
  }

  /** 平铺权限点 → 按 authority 资源段分组的两级树 */
  function buildTree(items: RoleMenuItem[]): TreeNode[] {
    const groups = new Map<string, RoleMenuItem[]>();
    for (const m of items) {
      if (!m.authority) continue; // 目录行没有权限标识，不参与分配
      const seg = m.authority.split(':')[1] || 'other';
      const list = groups.get(seg);
      if (list) list.push(m);
      else groups.set(seg, [m]);
    }
    return [...groups.entries()]
      .map(([seg, list]) => ({
        key: 'g:' + seg,
        label: commonLabel(
          list.map((m) => m.title).filter(Boolean),
          seg
        ),
        disabled: list.every((m) => !mayGrant(m.authority)),
        children: list.map((m) => ({
          key: 'm:' + m.menuId,
          label: m.title || m.authority || String(m.menuId),
          authority: m.authority,
          menuId: m.menuId,
          disabled: !mayGrant(m.authority)
        }))
      }))
      .sort((a, b) => a.label.localeCompare(b.label, 'zh'));
  }

  const syncCount = () => {
    const keys: string[] = treeRef.value?.getCheckedKeys?.(true) ?? [];
    checkedCount.value = keys.filter((k) => k.startsWith('m:')).length;
  };

  const leaves = computed(() => tree.value.flatMap((g) => g.children ?? []));
  const hasOff = computed(() => leaves.value.some((c) => c.disabled));

  /** 全选 / 清空：灰的（自己没有的权限）不动，原来勾没勾照旧 */
  const toggleAll = (checked: boolean) => {
    const now = new Set<string>(treeRef.value?.getCheckedKeys?.(true) ?? []);
    treeRef.value?.setCheckedKeys?.(
      leaves.value
        .filter((c) => (c.disabled ? now.has(c.key) : checked))
        .map((c) => c.key)
    );
    syncCount();
  };

  const filterNode = (value: string, data: TreeNode) => {
    if (!value) return true;
    const kw = value.toLowerCase();
    return (
      data.label.toLowerCase().includes(kw) ||
      !!data.authority?.toLowerCase().includes(kw)
    );
  };
  watch(keyword, (v) => treeRef.value?.filter?.(v));

  const load = async () => {
    if (!props.role?.roleId) return;
    loading.value = true;
    try {
      const items = await getRoleMenus(props.role.roleId);
      const grantable = items.filter((m) => !!m.authority);
      total.value = grantable.length;
      tree.value = buildTree(items);
      expandedKeys.value = [];
      await nextTick();
      treeRef.value?.setCheckedKeys?.(
        grantable.filter((m) => m.checked).map((m) => 'm:' + m.menuId)
      );
      syncCount();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };

  watch(
    () => props.modelValue,
    (v) => {
      keyword.value = '';
      if (v) load();
    }
  );

  const submit = () => {
    if (!props.role?.roleId) return;
    // 半选的分组节点不能提交：它不是权限点，menuId 也对不上任何一行
    const keys: string[] = treeRef.value?.getCheckedKeys?.(true) ?? [];
    const menuIds = keys
      .filter((k) => k.startsWith('m:'))
      .map((k) => Number(k.slice(2)));
    saving.value = true;
    updateRoleMenus(props.role.roleId, menuIds)
      .then(() => {
        KitMessage.success('权限已保存，该角色下次请求即刻生效');
        emit('update:modelValue', false);
        emit('done');
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (saving.value = false));
  };
</script>

<style scoped>
  .is-off {
    color: var(--el-text-color-disabled);
  }
</style>
