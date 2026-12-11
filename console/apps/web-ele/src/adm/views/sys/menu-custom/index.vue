<!-- 菜单定制：改名 / 角标 / 按角色可见 / 隐藏 / 排序 / 加自己的链接（跳转或内嵌）。
     后台与用户端各一份。菜单树本身写在代码里（menu-util.ts），这里只存差异
     （site_configs.menu.custom），登录时套上去。 -->
<template>
  <kit-page>
    <kit-card>
      <el-tabs v-model="scope" @tab-change="onScopeChange">
        <el-tab-pane :label="$t('后台菜单')" name="admin" />
        <el-tab-pane :label="$t('用户端菜单')" name="user" />
      </el-tabs>
      <!-- 2.6.0.1 菜单改回经典版排法：2.6.0.0 里保存的定制是换算过来的，说一声 -->
      <el-alert
        v-if="scope === 'admin' && adminSource === 'nav260'"
        type="info"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
      >
        {{
          $t(
            '后台菜单已改回经典版的排法（左侧一列）。你之前做的菜单定制已经自动换算到现在的菜单上，下面就是换算后的样子：不点保存也照这样显示；核对、调整后点「保存」，以后就以这里为准。'
          )
        }}
      </el-alert>
      <!-- 读已有定制失败时不能当成「没有定制」：这时保存会把库里几份定制（经典版、新后台、用户端）整份盖掉 -->
      <el-alert
        v-if="loadError"
        type="error"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
      >
        {{
          $t(
            '读取已有的菜单定制失败（{v1}）。为免覆盖已有定制，现在不能保存，请刷新页面重试。',
            { v1: loadError }
          )
        }}
      </el-alert>
      <el-space wrap style="margin-bottom: 12px">
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!!loadError"
          @click="save"
          >{{ $t('保存') }}</el-button
        >
        <el-button @click="openLink()">{{ $t('添加链接') }}</el-button>
        <el-popconfirm
          :title="
            $t('清掉这一端（{v1}）的全部定制，恢复默认菜单？确定后立即保存。', {
              v1: scope === 'admin' ? $t('后台菜单') : $t('用户端菜单')
            })
          "
          width="260"
          @confirm="resetAll"
        >
          <template #reference>
            <el-button :disabled="!!loadError">{{ $t('恢复默认') }}</el-button>
          </template>
        </el-popconfirm>
        <kit-text type="placeholder" size="xs">
          {{
            $t(
              '拖动调整同级顺序；改名留空即用默认名；隐藏只是不显示入口。保存后菜单立即刷新。'
            )
          }}
        </kit-text>
      </el-space>
      <el-tree
        ref="treeRef"
        :data="tree"
        node-key="key"
        default-expand-all
        draggable
        :allow-drop="allowDrop"
        :expand-on-click-node="false"
      >
        <template #default="{ data }">
          <div class="mc-node" :class="{ 'is-hidden': data.hidden }">
            <span class="mc-title">
              <b>{{ data.title || data.defaultTitle }}</b>
              <kit-text
                v-if="data.title && data.title !== data.defaultTitle"
                type="placeholder"
                size="xs"
              >
                （{{ $t('原名') }}：{{ data.defaultTitle }}）
              </kit-text>
              <el-tag v-if="data.badge" size="small" type="warning">{{
                data.badge
              }}</el-tag>
              <el-tag v-if="data.roles?.length" size="small"
                >{{ $t('仅') }} {{ data.roles.join('/') }}</el-tag
              >
              <el-tag v-if="data.link" size="small" type="info">{{
                data.link.mode === 'iframe' ? $t('内嵌') : $t('链接')
              }}</el-tag>
              <kit-text v-if="data.link" type="placeholder" size="xs">{{
                data.url
              }}</kit-text>
            </span>
            <span class="mc-ops">
              <el-link
                type="primary"
                :underline="false"
                @click.stop="data.link ? openLink(data) : editNode(data)"
                >{{ $t('编辑') }}</el-link
              >
              <el-link
                v-if="data.link"
                type="danger"
                :underline="false"
                @click.stop="removeLink(data)"
                >{{ $t('删除') }}</el-link
              >
              <!-- 开着 = 显示。早先绑的是「隐藏」，显示着的菜单开关是关着的灰色，看着像都被关了 -->
              <el-switch
                v-else
                class="mc-switch"
                :model-value="!data.hidden"
                size="small"
                inline-prompt
                :active-text="$t('显示')"
                :inactive-text="$t('隐藏')"
                :aria-label="
                  t('在菜单里显示「{v1}」', {
                    v1: data.title || data.defaultTitle
                  })
                "
                @update:model-value="(v: any) => (data.hidden = !v)"
                @click.stop
              />
            </span>
          </div>
        </template>
      </el-tree>
    </kit-card>

    <!-- 菜单项：名称 / 角标 / 可见角色 -->
    <kit-modal v-model="editVisible" :title="$t('编辑菜单项')" width="520px">
      <el-form label-width="90px">
        <el-form-item :label="$t('名称')">
          <el-input
            v-model="editForm.title"
            :placeholder="editing?.defaultTitle"
          />
          <kit-text type="placeholder" size="xs">{{
            $t('留空用默认名')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('角标')">
          <el-input
            v-model="editForm.badge"
            :placeholder="$t('如：新、限时；留空不显示')"
            style="width: 200px"
          />
        </el-form-item>
        <el-form-item v-if="scope === 'admin'" :label="$t('可见角色')">
          <el-select
            v-model="editForm.roles"
            multiple
            clearable
            style="width: 100%"
            :placeholder="$t('所有人可见')"
          >
            <el-option
              v-for="r in roleOptions"
              :key="r.code"
              :value="r.code"
              :label="r.name + '（' + r.code + '）'"
            />
          </el-select>
          <kit-text type="placeholder" size="xs">{{
            $t('超级管理员不受此限制')
          }}</kit-text>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" @click="submitEdit">{{
          $t('确定')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 自定义链接 -->
    <kit-modal
      v-model="linkVisible"
      :title="linkForm.key ? $t('编辑链接') : $t('添加链接')"
      width="520px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('名称')" required>
          <el-input
            v-model="linkForm.title"
            :placeholder="$t('如：帮助中心')"
          />
        </el-form-item>
        <el-form-item :label="$t('地址')" required>
          <el-input v-model="linkForm.url" placeholder="https://" />
        </el-form-item>
        <el-form-item :label="$t('放在')">
          <el-select v-model="linkForm.parent" style="width: 100%">
            <el-option value="" :label="$t('顶级菜单')" />
            <el-option
              v-for="g in groups"
              :key="g.path"
              :value="g.path"
              :label="g.title"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('图标')">
          <el-input v-model="linkForm.icon" placeholder="IconProLinkOutlined" />
        </el-form-item>
        <el-form-item :label="$t('打开方式')">
          <el-radio-group v-model="linkOpen">
            <el-radio value="blank">{{ $t('新标签页') }}</el-radio>
            <el-radio value="self">{{ $t('当前页') }}</el-radio>
            <el-radio value="iframe">{{ $t('控制台内嵌') }}</el-radio>
          </el-radio-group>
          <kit-text type="placeholder" size="xs" style="display: block">
            {{
              $t(
                '内嵌是把页面装在控制台里打开；对方网站禁止被嵌入时会空白，那就用跳转'
              )
            }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('角标')">
          <el-input
            v-model="linkForm.badge"
            :placeholder="$t('如：新、限时；留空不显示')"
            style="width: 200px"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="linkVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" @click="submitLink">{{
          $t('确定')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    rawMenusOf,
    adminCustomSource,
    loadClientMenuSource,
    migrateMenuCustom,
    scopeKey,
    type MenuCustom,
    type MenuCustomScope,
    type MenuLink
  } from '@/utils/menu-util';
  import { listSiteConfigs, saveSiteConfigs } from '@/api/smart/site-cms';
  import { listRoles } from '@/api/smart/admin-system';
  import { loadSiteBrand } from '@/utils/site-brand';
  import { useUserStore } from '@/store/modules/user';
  import { registerMenuRoutes } from '@/router';

  defineOptions({ name: 'SysMenuCustom' });
  const { t } = useI18n();
  const userStore = useUserStore();

  interface Node {
    key: string;
    path: string;
    defaultTitle: string;
    title: string;
    hidden: boolean;
    badge: string;
    roles: string[];
    link?: MenuLink;
    url?: string;
    parent: string;
    children?: Node[];
  }

  const scope = ref<'admin' | 'user'>('admin');
  const saving = ref(false);
  const tree = ref<Node[]>([]);
  const treeRef = ref<any>(null);
  /** 两端的定制都在一份 JSON 里；切页签只重画当前端 */
  const custom = reactive<MenuCustom>({});
  const roleOptions = ref<{ code: string; name: string }[]>([]);
  /** 后台菜单这一份是从哪来的：从 2.6.0.0 存的那份换算来的要提示一句（保存、恢复默认以后就是自己的了） */
  const adminSource = ref<ReturnType<typeof adminCustomSource>>('none');
  /** 打开时读已有定制失败的原因；有值时不让保存、恢复默认（不然会拿默认菜单盖掉库里的定制） */
  const loadError = ref('');
  /** 当前端的分组（可挂链接的父级）：后台是菜单组，用户端是各产品线 / 各中心 */
  const groups = computed(() =>
    tree.value
      .filter((n) => n.children?.length && !n.link)
      .map((n) => ({ path: n.path, title: n.title || n.defaultTitle }))
  );

  /** 两端各存在哪一份：后台菜单存 adminMenu（经典版控制台用的 admin、2.6.0.0 存的 adminNav 都不动），用户端存 user */
  const curOf = (s: 'admin' | 'user'): MenuCustomScope => {
    const k = scopeKey(s);
    if (!custom[k]) custom[k] = { overrides: {}, links: [] };
    // 老数据可能只存了一半（没有 links 或 overrides），补齐免得后面 push 报错
    const cfg = custom[k]!;
    if (!cfg.links) cfg.links = [];
    if (!cfg.overrides) cfg.overrides = {};
    return cfg;
  };
  const cur = (): MenuCustomScope => curOf(scope.value);
  /** 当前树是按哪一端画的：切页签时先把这一端的改动写回去，再画另一端 */
  let builtScope: 'admin' | 'user' = 'admin';
  const onScopeChange = () => {
    syncOverridesFromTree(builtScope);
    build();
  };

  /** 底稿 = 代码里的菜单 + 已有定制 */
  const build = () => {
    const cfg = cur();
    const walk = (list: any[], parent: string): Node[] => {
      const nodes: { n: Node; sort: number }[] = [];
      list.forEach((m, i) => {
        const ov = cfg.overrides[m.path] || {};
        const n: Node = {
          key: m.path,
          path: m.path,
          defaultTitle: m.title,
          title: ov.title || '',
          hidden: !!ov.hidden,
          badge: ov.badge || '',
          roles: ov.roles || [],
          parent,
          children: m.children?.length ? walk(m.children, m.path) : void 0
        };
        nodes.push({ n, sort: ov.sort ?? i * 10 });
      });
      (cfg.links || [])
        .filter((l) => (l.parent || '') === parent)
        .forEach((l, i) =>
          nodes.push({
            n: {
              key: 'link:' + l.key,
              path: '',
              defaultTitle: l.title,
              title: l.title,
              hidden: false,
              badge: l.badge || '',
              roles: [],
              link: l,
              url: l.url,
              parent
            },
            sort: l.sort ?? 1000 + i
          })
        );
      return nodes.sort((a, b) => a.sort - b.sort).map((x) => x.n);
    };
    tree.value = walk(rawMenusOf(scope.value), '');
    builtScope = scope.value;
  };

  /** 只允许同级拖动：菜单挂哪个分组是代码决定的，换父级会连路由一起错位 */
  const allowDrop = (dragging: any, drop: any, type: string) =>
    type !== 'inner' && dragging.data.parent === drop.data.parent;

  // ---- 编辑菜单项 ----
  const editVisible = ref(false);
  const editing = ref<Node | null>(null);
  const editForm = reactive<{ title: string; badge: string; roles: string[] }>({
    title: '',
    badge: '',
    roles: []
  });
  const editNode = (n: Node) => {
    editing.value = n;
    Object.assign(editForm, {
      title: n.title,
      badge: n.badge || '',
      roles: [...(n.roles || [])]
    });
    editVisible.value = true;
  };
  const submitEdit = () => {
    const n = editing.value;
    if (!n) return;
    const v = editForm.title.trim();
    n.title = v === n.defaultTitle ? '' : v;
    n.badge = editForm.badge.trim();
    n.roles = [...editForm.roles];
    editVisible.value = false;
  };

  // ---- 自定义链接 ----
  const linkVisible = ref(false);
  const linkForm = reactive<MenuLink>({
    key: '',
    title: '',
    url: '',
    icon: '',
    parent: '',
    blank: true,
    badge: ''
  });
  const linkOpen = ref<'blank' | 'self' | 'iframe'>('blank');
  const openLink = (n?: Node) => {
    Object.assign(
      linkForm,
      n?.link
        ? { ...n.link, badge: n.link.badge || '' }
        : {
            key: '',
            title: '',
            url: '',
            icon: '',
            parent: '',
            blank: true,
            badge: ''
          }
    );
    linkOpen.value =
      n?.link?.mode === 'iframe'
        ? 'iframe'
        : n?.link?.blank === false
          ? 'self'
          : 'blank';
    linkVisible.value = true;
  };
  const submitLink = () => {
    if (!linkForm.title.trim() || !/^https?:\/\//i.test(linkForm.url.trim())) {
      KitMessage.error(t('名称必填，地址须以 http:// 或 https:// 开头'));
      return;
    }
    const cfg = cur();
    const item: MenuLink = {
      ...linkForm,
      title: linkForm.title.trim(),
      url: linkForm.url.trim(),
      mode: linkOpen.value === 'iframe' ? 'iframe' : 'link',
      blank: linkOpen.value !== 'self',
      badge: (linkForm.badge || '').trim() || undefined
    };
    if (linkForm.key) {
      const i = cfg.links.findIndex((l) => l.key === linkForm.key);
      if (i >= 0) cfg.links[i] = item;
    } else {
      cfg.links.push({ ...item, key: 'l' + Date.now().toString(36) });
    }
    linkVisible.value = false;
    syncOverridesFromTree();
    build();
  };
  const removeLink = (n: Node) => {
    const cfg = cur();
    cfg.links = cfg.links.filter((l) => l.key !== n.link?.key);
    syncOverridesFromTree();
    build();
  };

  /** 把树上的改名/角标/角色/隐藏/顺序写回定制对象 */
  const syncOverridesFromTree = (s: 'admin' | 'user' = scope.value) => {
    const cfg = curOf(s);
    cfg.overrides = {};
    const walk = (list: Node[]) => {
      list.forEach((n, i) => {
        if (n.link) {
          n.link.sort = i * 10;
          return;
        }
        const ov: any = {};
        if (n.title) ov.title = n.title;
        if (n.hidden) ov.hidden = true;
        if (n.badge) ov.badge = n.badge;
        if (n.roles?.length) ov.roles = [...n.roles];
        ov.sort = i * 10;
        cfg.overrides[n.path] = ov;
        if (n.children) walk(n.children);
      });
    };
    walk(tree.value);
    // 位置与代码默认一致的，不必存 sort（少存点，diff 好看）
    const defaultSort = new Map<string, number>();
    const mark = (list: any[]) =>
      list.forEach((m, i) => {
        defaultSort.set(m.path, i * 10);
        if (m.children) mark(m.children);
      });
    mark(rawMenusOf(s));
    Object.entries(cfg.overrides).forEach(([path, ov]) => {
      if (ov.sort === defaultSort.get(path)) delete ov.sort;
      if (!Object.keys(ov).length) delete cfg.overrides[path];
    });
  };

  /** 写进站点配置，再刷新菜单 */
  const persist = async (value: MenuCustom) => {
    await saveSiteConfigs([
      {
        config_key: 'menu.custom',
        config_value: JSON.stringify(value),
        value_type: 'json',
        config_group: 'menu',
        label: '菜单定制（JSON）'
      }
    ]);
    await loadSiteBrand(true);
    const { menus, homePath } = await userStore.fetchUserInfo();
    // 新加的内嵌链接要有路由才打得开，不然得重新登录
    registerMenuRoutes(menus, homePath);
  };

  /** 库里现在存的那份定制 */
  const loadStored = async (): Promise<MenuCustom> => {
    const { list } = await listSiteConfigs();
    const raw = (
      list.find((c) => c.config_key === 'menu.custom')?.config_value || ''
    ).trim();
    // migrateMenuCustom：老配置里指着已撤销菜单（如 2026-09-14 合并掉的「云市场」
    // /market）的改名与自定义链接，先迁到现在的分组上再画树，否则编辑器里看不到
    const stored: MenuCustom = raw ? JSON.parse(raw) : {};
    adminSource.value = adminCustomSource(stored);
    return raw ? migrateMenuCustom(stored) : {};
  };

  const save = async () => {
    if (loadError.value) return;
    syncOverridesFromTree();
    saving.value = true;
    try {
      await persist(custom);
      if (custom.adminMenu) adminSource.value = 'own';
      KitMessage.success(t('已保存，菜单已刷新'));
    } catch (e: any) {
      KitMessage.error(e?.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  };

  /**
   * 恢复默认：确认以后立即保存，不用再点「保存」。
   * 早先只清了编辑器里的树，不点保存库里的旧定制还在，刷新一下又回来了，看起来像没恢复。
   * 只清这一端：以库里存的那份为底、换掉这一端再存，另一端没保存的改动不会被顺手存进去。
   */
  const resetAll = async () => {
    const s = scope.value;
    saving.value = true;
    try {
      const stored = await loadStored();
      stored[scopeKey(s)] = { overrides: {}, links: [] };
      await persist(stored);
      custom[scopeKey(s)] = { overrides: {}, links: [] };
      if (s === 'admin') adminSource.value = 'own';
      build();
      KitMessage.success(t('已恢复默认菜单'));
    } catch (e: any) {
      KitMessage.error(e?.message || t('恢复失败'));
    } finally {
      saving.value = false;
    }
  };

  onMounted(async () => {
    listRoles({ page: 1, limit: 200 })
      .then((d: any) => {
        roleOptions.value = (d?.list || []).map((r: any) => ({
          code: r.roleCode || r.role_code,
          name: r.roleName || r.role_name
        }));
      })
      .catch(() => undefined);
    try {
      // 客户端菜单里的产品线来自后端，先取到再换算旧配置、画树
      await loadClientMenuSource();
      Object.assign(custom, await loadStored());
    } catch (e: any) {
      // 没有定制时 loadStored 返回空对象，走不到这里；到这里是读失败（网络、没有「站点配置-查看」权限）
      loadError.value = e?.message || t('加载失败');
      KitMessage.error(
        t(
          '读取已有的菜单定制失败（{v1}）。为免覆盖已有定制，现在不能保存，请刷新页面重试。',
          { v1: loadError.value }
        )
      );
    }
    build();
  });
</script>

<style lang="scss" scoped>
  .mc-node {
    flex: 1;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    padding-right: 12px;
    &.is-hidden .mc-title b {
      color: var(--el-text-color-placeholder);
      text-decoration: line-through;
    }
  }
  .mc-title {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .mc-ops {
    display: flex;
    align-items: center;
    gap: 10px;
  }
  /* 开关里的字是白的：关着（隐藏）时的底色要够深，默认的浅灰底上白字看不清 */
  .mc-switch {
    --el-switch-off-color: #6b7280;
  }
</style>
