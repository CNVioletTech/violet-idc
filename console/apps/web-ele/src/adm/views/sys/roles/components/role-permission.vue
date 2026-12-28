<!--
  角色权限分配。

  后端把权限点存在 menus 表里（menu_type=1），全是 parent_id=0 的平铺行，
  111 条一次铺开没法看，所以这里按 authority 的资源段（admin:<资源>:<动作>）
  聚成两级树。组名从组内标题里推中文，推不出来就回落到英文资源段——
  宁可显示 real-name 也不要瞎编一个中文名。

  保存提交的是勾中的 menuId 列表，后端据此重写 roles.menu 快照
  （快照语义 = 已授权集合），并立刻失效该角色的权限缓存。
  2.6.3.4：
    - 接上 load-gate：取数失败清空树、不能保存；连开两个角色只认最后一次；
    - 有搜索词时「全选 / 清空」和勾分组框都只动看得见的叶子，不带出没显示的权限；
    - 从有到空清空权限前弹确认框，确认后带 confirm_empty: true；
    - 保存前写明这次新增几项、去掉几项。
-->
<template>
  <kit-drawer
    :model-value="modelValue"
    :title="t('分配权限') + ' — ' + (role?.roleName || '')"
    :size="520"
    :destroy-on-close="true"
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <el-alert
      v-if="isSuperAdmin"
      type="warning"
      :closable="false"
      show-icon
      :title="t('超级管理员不受权限点约束')"
      :description="t('后端对 super_admin 角色整体放行，这里的勾选不会生效。')"
      style="margin-bottom: 12px"
    />
    <LoadGateNotice
      :failed="gate.failed.value"
      :reason="gate.error.value"
      :title="t('权限没取到，不能保存')"
      @retry="load"
    />
    <div style="display: flex; gap: 8px; margin-bottom: 10px">
      <el-input
        v-model="keyword"
        :placeholder="t('搜索权限名称或标识')"
        clearable
        :disabled="!gate.canSave.value"
        :prefix-icon="Search"
      />
      <el-button
        :disabled="!gate.canSave.value"
        :title="hasFilter ? t('只全选搜出来的权限') : undefined"
        @click="toggleAll(true)"
        >{{ t('全选') }}</el-button
      >
      <el-button
        :disabled="!gate.canSave.value"
        :title="hasFilter ? t('只清空搜出来的权限') : undefined"
        @click="toggleAll(false)"
        >{{ t('清空') }}</el-button
      >
    </div>
    <kit-text type="placeholder" size="sm" style="margin-bottom: 6px">
      <template v-if="hasFilter">
        {{
          t('看得见的已选 {v1} / {v2} 项，另有 {v3} 项没显示', {
            v1: visibleCheckedCount,
            v2: visibleTotal,
            v3: hiddenCheckedCount
          })
        }}
      </template>
      <template v-else>
        {{ t('已选 {v1} / {v2} 项', { v1: checkedCount, v2: total }) }}
      </template>
      <template v-if="hasOff">{{
        t('（灰色的你自己没有，不能分配给别人）')
      }}</template>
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
        v-loading="gate.loading.value"
        @check="onTreeCheck"
      >
        <template #default="{ data }">
          <span
            :class="{ 'is-off': data.disabled }"
            :title="
              data.disabled
                ? t('你自己没有这个权限，不能分配给别人')
                : undefined
            "
            >{{ data.label }}</span
          >
          <kit-text
            v-if="data.authority"
            type="placeholder"
            size="xs"
            style="margin-left: 8px"
          >
            {{ data.authority }}
          </kit-text>
          <kit-text
            v-else
            type="placeholder"
            size="xs"
            style="margin-left: 8px"
          >
            {{ data.children?.length }} {{ t('项') }}
          </kit-text>
        </template>
      </el-tree>
    </el-scrollbar>
    <template #footer>
      <div class="rp-footer">
        <span v-if="gate.canSave.value" class="rp-diff">
          <template v-if="addedIds.length || removedIds.length">
            {{
              t('本次改动：新增 {v1} 项，去掉 {v2} 项', {
                v1: addedIds.length,
                v2: removedIds.length
              })
            }}
          </template>
          <template v-else>{{ t('本次未改动') }}</template>
        </span>
        <span class="rp-footer-btns">
          <el-button @click="emit('update:modelValue', false)">{{
            t('取消')
          }}</el-button>
          <el-button
            type="primary"
            :loading="saving"
            :disabled="!gate.canSave.value"
            @click="submit"
            >{{ t('保存') }}</el-button
          >
        </span>
      </div>
    </template>
  </kit-drawer>
</template>

<script setup lang="ts">
  import { ref, computed, watch, nextTick } from 'vue';
  import { ElMessageBox } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import { t } from '#/admin/kit/i18n';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { confirmEmptyReplace } from '#/utils/confirm-empty';
  import { createLoadGate } from '#/utils/load-gate';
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
  const saving = ref(false);
  const keyword = ref('');
  const tree = ref<TreeNode[]>([]);
  const expandedKeys = ref<string[]>([]);
  const total = ref(0);
  const checkedCount = ref(0);
  /** 打开抽屉时该角色原本已勾选的权限 menuId */
  const initialChecked = ref<Set<number>>(new Set());
  /** 当前已勾选的叶子节点 key（m:<menuId>），作为搜索过滤时保护隐藏项的唯一真相 */
  const checkedSet = ref<Set<string>>(new Set());

  const gate = createLoadGate<RoleMenuItem[]>({
    onBlocked: (why) => KitMessage.error(why || t('权限没取到，不能保存'))
  });

  const isSuperAdmin = computed(() => props.role?.roleCode === 'super_admin');
  const hasFilter = computed(() => keyword.value.trim().length > 0);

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

  const leaves = computed(() => tree.value.flatMap((g) => g.children ?? []));
  const hasOff = computed(() => leaves.value.some((c) => c.disabled));
  const leafById = computed(() => {
    const m = new Map<number, TreeNode>();
    for (const c of leaves.value) {
      if (c.menuId !== undefined) m.set(c.menuId, c);
    }
    return m;
  });

  /**
   * 当前在树上可见的叶子节点 key：直接读 Element Plus 树节点自身的响应式 node.visible，
   * 不另写一遍匹配逻辑，免得与 filterNode 走偏，也不受 el-tree.filter 异步遍历的时机影响。
   */
  const visibleLeafSet = computed(() => {
    void keyword.value;
    const next = new Set<string>();
    const inst = treeRef.value;
    for (const c of leaves.value) {
      const node = inst?.getNode?.(c.key);
      if (!node || node.visible) next.add(c.key);
    }
    return next;
  });

  const applyChecked = (next: Set<string>) => {
    checkedSet.value = next;
    checkedCount.value = next.size;
    treeRef.value?.setCheckedKeys?.([...next]);
  };

  const syncCheckedFromTree = () => {
    const keys: string[] = treeRef.value?.getCheckedKeys?.(true) ?? [];
    const next = new Set(keys.filter((k) => k.startsWith('m:')));
    checkedSet.value = next;
    checkedCount.value = next.size;
  };

  const checkedIds = computed(() =>
    [...checkedSet.value].map((k) => Number(k.slice(2)))
  );
  const addedIds = computed(() =>
    checkedIds.value.filter((id) => !initialChecked.value.has(id))
  );
  const removedIds = computed(() =>
    [...initialChecked.value].filter((id) => !checkedSet.value.has('m:' + id))
  );
  const visibleTotal = computed(() => visibleLeafSet.value.size);
  const visibleCheckedCount = computed(
    () => [...checkedSet.value].filter((k) => visibleLeafSet.value.has(k)).length
  );
  const hiddenCheckedCount = computed(
    () => checkedSet.value.size - visibleCheckedCount.value
  );

  /**
   * 勾选回调：
   * Element Plus 的树在勾父节点（分组）时会把所有非禁用子节点一起勾上，不管有没有被搜索藏起来。
   * 有搜索词时接管分组勾选：只切换该分组下看得见、且可分配的子项，隐藏子项保持勾选前状态不变。
   */
  const onTreeCheck = (data: TreeNode, info?: { checkedKeys?: string[] }) => {
    if (!hasFilter.value) {
      syncCheckedFromTree();
      return;
    }
    if (!data.menuId && data.children) {
      const visGrantable = data.children.filter(
        (c) => !c.disabled && visibleLeafSet.value.has(c.key)
      );
      const allOn =
        visGrantable.length > 0 &&
        visGrantable.every((c) => checkedSet.value.has(c.key));
      const want = !allOn;
      const next = new Set(checkedSet.value);
      for (const c of visGrantable) {
        if (want) next.add(c.key);
        else next.delete(c.key);
      }
      applyChecked(next);
      return;
    }
    // 单个可见叶子被切换：只更新它自己，不动隐藏项
    if (data.menuId) {
      const next = new Set(checkedSet.value);
      const nowChecked = (info?.checkedKeys ?? []).includes(data.key);
      if (nowChecked) next.add(data.key);
      else next.delete(data.key);
      checkedSet.value = next;
      checkedCount.value = next.size;
    }
  };

  /** 全选 / 清空：灰的（自己没有的权限）不动；有搜索词时只动搜出来的，没显示的照旧 */
  const toggleAll = (checked: boolean) => {
    if (!gate.canSave.value) return;
    const prev = checkedSet.value;
    const scope = hasFilter.value ? visibleLeafSet.value : null;
    const next = new Set<string>();
    for (const c of leaves.value) {
      if (c.disabled || (scope && !scope.has(c.key))) {
        if (prev.has(c.key)) next.add(c.key);
      } else if (checked) {
        next.add(c.key);
      }
    }
    applyChecked(next);
  };

  const filterNode = (value: string, data: TreeNode) => {
    const kw = String(value ?? '').trim().toLowerCase();
    if (!kw) return true;
    return (
      data.label.toLowerCase().includes(kw) ||
      !!data.authority?.toLowerCase().includes(kw)
    );
  };
  watch(keyword, (v) => {
    treeRef.value?.filter?.(v.trim());
  });

  const clearTreeState = () => {
    tree.value = [];
    expandedKeys.value = [];
    total.value = 0;
    checkedCount.value = 0;
    initialChecked.value = new Set();
    checkedSet.value = new Set();
  };

  const load = async () => {
    const roleId = props.role?.roleId;
    if (!roleId) return;
    // 一开头就把上一次打开的树清掉：取数失败时不会留着上一个角色的权限树
    clearTreeState();
    const r = await gate.load(() => getRoleMenus(roleId));
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      KitMessage.error(r.message);
      return;
    }
    const items = r.data;
    const grantable = items.filter((m) => !!m.authority);
    total.value = grantable.length;
    tree.value = buildTree(items);
    expandedKeys.value = [];
    const init = new Set<number>(
      grantable.filter((m) => m.checked).map((m) => m.menuId)
    );
    initialChecked.value = init;
    const initKeys = new Set<string>([...init].map((id) => 'm:' + id));
    await nextTick();
    applyChecked(initKeys);
    const trimmed = keyword.value.trim();
    if (trimmed) treeRef.value?.filter?.(trimmed);
  };

  watch(
    () => [props.modelValue, props.role?.roleId] as const,
    ([open]) => {
      keyword.value = '';
      if (open) {
        void load();
      } else {
        gate.reset();
        clearTreeState();
      }
    }
  );

  const submit = async () => {
    const roleId = props.role?.roleId;
    if (!roleId || !gate.assertReady()) return;
    const menuIds = checkedIds.value;

    // 兜底：有搜索词时如果不知通过哪条路多勾了没显示的权限，先列出来请管理员确认
    if (hasFilter.value) {
      const hiddenAdded = addedIds.value.filter(
        (id) => !visibleLeafSet.value.has('m:' + id)
      );
      if (hiddenAdded.length > 0) {
        const names = hiddenAdded
          .map((id) => leafById.value.get(id)?.label || `#${id}`)
          .join('、');
        try {
          await ElMessageBox.confirm(
            t(
              '当前有搜索词，但以下未显示的权限也被新勾上了：{v1}。确认一并保存？',
              { v1: names }
            ),
            t('确认保存'),
            {
              cancelButtonText: t('取消'),
              confirmButtonText: t('确认保存'),
              type: 'warning'
            }
          );
        } catch {
          return;
        }
      }
    }

    // 整份替换从有到空：后端要求显式 confirm_empty: true，这里先弹确认框
    const sure = await confirmEmptyReplace(
      initialChecked.value.size,
      menuIds.length,
      t(
        '这次保存会把角色「{v2}」现有的 {v1} 项权限全部清空，底下的管理员下次请求起会没有权限。确定要清空吗？',
        { v1: initialChecked.value.size, v2: props.role?.roleName || '' }
      )
    );
    if (sure === null) return;

    saving.value = true;
    try {
      await updateRoleMenus(roleId, menuIds, sure);
      KitMessage.success(t('权限已保存，该角色下次请求即刻生效'));
      emit('update:modelValue', false);
      emit('done');
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };
</script>

<style scoped>
  .is-off {
    color: var(--el-text-color-disabled);
  }
  .rp-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    width: 100%;
    flex-wrap: wrap;
  }
  .rp-diff {
    font-size: 13px;
    color: var(--el-text-color-secondary);
  }
  .rp-footer-btns {
    display: inline-flex;
    gap: 8px;
    margin-left: auto;
  }
</style>
