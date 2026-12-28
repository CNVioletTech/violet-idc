<!--
  首页装修 → 顶部导航（block_key = nav）

  官网所有页面共用的顶栏：一级导航（名称 / 链接 / 角标 / 显示 / 新窗口 / 顺序 / 下拉类型）、
  「自定义链接分组」下拉的内容（解决方案、开发者那种）、右侧「文档」「控制台」、搜索热词。
  出厂数据就是官网模板原来写死的那一套，不改就什么都不变。

  payload 结构见 api/smart/site-cms.ts 的 NavConfig；后端保存时会校验并规整。
-->
<template>
  <div>
    <LoadGateNotice
      :failed="!!failed"
      :reason="error"
      @retry="emit('retry')"
    />
    <el-alert type="info" :closable="false" show-icon class="design-tip">
      {{
        $t(
          '官网所有页面顶栏共用这一份（桌面与手机端同源）。下拉菜单四选一：无（点了直接跳转链接）/ 产品（内容在「官网商品」页签）/ 最新活动（内容在「最新活动」页签）/ 自定义链接分组（点行首箭头展开编辑，适合解决方案、开发者这类入口）。名称后填了角标（如 HOT）的项会高亮。'
        )
      }}
    </el-alert>

    <el-table :data="items" row-key="key" border size="small">
      <el-table-column type="expand" width="40">
        <template #default="{ row }">
          <div v-if="row.menu === 'groups'" class="nav-groups">
            <el-form inline size="small" class="nav-side">
              <el-form-item :label="$t('「全部」入口')">
                <el-input
                  v-model="row.all_text"
                  :placeholder="$t('如 全部解决方案')"
                  style="width: 150px"
                />
                <el-input
                  v-model="row.all_link"
                  :placeholder="$t('/站内路径 或 http(s)://')"
                  style="width: 200px; margin-left: 6px"
                />
              </el-form-item>
              <el-form-item :label="$t('侧栏总结')">
                <el-input
                  v-model="row.summary_title"
                  :placeholder="$t('标题')"
                  style="width: 160px"
                />
                <el-input
                  v-model="row.summary_desc"
                  :placeholder="$t('一句话说明')"
                  style="width: 260px; margin-left: 6px"
                />
              </el-form-item>
            </el-form>

            <div v-for="(g, gi) in row.groups" :key="gi" class="nav-group">
              <el-form inline size="small">
                <el-form-item :label="$t('分组名')">
                  <el-input v-model="g.title" style="width: 130px" />
                </el-form-item>
                <el-form-item :label="$t('说明')">
                  <el-input v-model="g.desc" style="width: 220px" />
                </el-form-item>
                <el-form-item :label="$t('「查看全部」')">
                  <el-input
                    v-model="g.more_text"
                    :placeholder="$t('文字')"
                    style="width: 110px"
                  />
                  <el-input
                    v-model="g.more_link"
                    :placeholder="$t('链接，留空不显示')"
                    style="width: 180px; margin-left: 6px"
                  />
                </el-form-item>
                <el-form-item :label="$t('卡片样式')">
                  <el-select v-model="g.style" style="width: 120px">
                    <el-option value="list" :label="$t('图文列表')" />
                    <el-option value="icon" :label="$t('图标卡片')" />
                  </el-select>
                </el-form-item>
                <el-form-item>
                  <el-button-group>
                    <el-button
                      :icon="Top"
                      :disabled="gi === 0"
                      @click="move(row.groups!, gi, -1)"
                    />
                    <el-button
                      :icon="Bottom"
                      :disabled="gi === row.groups!.length - 1"
                      @click="move(row.groups!, gi, 1)"
                    />
                  </el-button-group>
                  <el-button
                    link
                    type="danger"
                    style="margin-left: 8px"
                    @click="row.groups!.splice(gi, 1)"
                    >{{ $t('删除分组') }}</el-button
                  >
                </el-form-item>
              </el-form>
              <el-table :data="g.links" border size="small">
                <el-table-column :label="$t('标题')" width="160">
                  <template #default="{ row: l }">
                    <el-input v-model="l.title" size="small" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('说明')" min-width="220">
                  <template #default="{ row: l }">
                    <el-input v-model="l.desc" size="small" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('链接')" width="210">
                  <template #default="{ row: l }">
                    <el-input
                      v-model="l.link"
                      size="small"
                      :placeholder="$t('/站内路径 或 http(s)://')"
                    />
                  </template>
                </el-table-column>
                <el-table-column
                  :label="g.style === 'icon' ? $t('图标字') : $t('标签行')"
                  width="150"
                >
                  <template #default="{ row: l }">
                    <el-input
                      v-model="l.badge"
                      size="small"
                      :placeholder="
                        g.style === 'icon' ? $t('如 API，留空显示为横幅') : ''
                      "
                    />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('操作')" width="130" align="center">
                  <template #default="{ $index }">
                    <el-button-group size="small">
                      <el-button
                        :icon="Top"
                        :disabled="$index === 0"
                        @click="move(g.links, $index, -1)"
                      />
                      <el-button
                        :icon="Bottom"
                        :disabled="$index === g.links.length - 1"
                        @click="move(g.links, $index, 1)"
                      />
                    </el-button-group>
                    <el-button
                      link
                      type="danger"
                      style="margin-left: 6px"
                      @click="g.links.splice($index, 1)"
                      >{{ $t('删除') }}</el-button
                    >
                  </template>
                </el-table-column>
              </el-table>
              <el-button
                :icon="Plus"
                size="small"
                style="margin-top: 8px"
                :disabled="g.links.length >= 12"
                @click="g.links.push(emptyLink())"
                >{{ $t('添加链接') }}</el-button
              >
            </div>
            <el-button
              :icon="Plus"
              size="small"
              :disabled="(row.groups?.length ?? 0) >= 6"
              @click="row.groups!.push(emptyGroup())"
              >{{ $t('添加分组') }}</el-button
            >
          </div>
          <div v-else class="nav-expand-hint">
            {{
              row.menu === 'products'
                ? $t(
                    '下拉内容在「官网商品」页签里配：选哪些分类、热门推荐放哪些商品。'
                  )
                : row.menu === 'activities'
                  ? $t('下拉内容在「最新活动」页签里配。')
                  : $t('没有下拉菜单，点击直接跳转到右侧填的链接。')
            }}
          </div>
        </template>
      </el-table-column>
      <el-table-column :label="$t('顺序')" width="90" align="center">
        <template #default="{ $index }">
          <el-button-group size="small">
            <el-button
              :icon="Top"
              :disabled="$index === 0"
              @click="move(items, $index, -1)"
            />
            <el-button
              :icon="Bottom"
              :disabled="$index === items.length - 1"
              @click="move(items, $index, 1)"
            />
          </el-button-group>
        </template>
      </el-table-column>
      <el-table-column :label="$t('显示')" width="70" align="center">
        <template #default="{ row }">
          <el-switch v-model="row.visible" size="small" />
        </template>
      </el-table-column>
      <el-table-column :label="$t('名称')" width="140">
        <template #default="{ row }">
          <el-input v-model="row.label" size="small" />
        </template>
      </el-table-column>
      <el-table-column :label="$t('角标')" width="90">
        <template #default="{ row }">
          <el-input v-model="row.badge" size="small" placeholder="HOT" />
        </template>
      </el-table-column>
      <el-table-column :label="$t('下拉菜单')" width="170">
        <template #default="{ row }">
          <el-select
            v-model="row.menu"
            size="small"
            @change="(v: any) => onMenuChange(row, v)"
          >
            <el-option
              v-for="o in NAV_MENU_TYPES"
              :key="o.value"
              :value="o.value"
              :label="$t(o.label)"
            />
          </el-select>
        </template>
      </el-table-column>
      <el-table-column :label="$t('链接')" min-width="200">
        <template #default="{ row }">
          <el-input
            v-model="row.link"
            size="small"
            :disabled="row.menu !== 'none'"
            :placeholder="
              row.menu === 'none'
                ? $t('/站内路径、#锚点 或 http(s)://')
                : $t('有下拉菜单时不用填')
            "
          />
        </template>
      </el-table-column>
      <el-table-column :label="$t('新窗口')" width="76" align="center">
        <template #default="{ row }">
          <el-switch
            v-model="row.new_window"
            size="small"
            :disabled="row.menu !== 'none'"
          />
        </template>
      </el-table-column>
      <el-table-column :label="$t('操作')" width="70" align="center">
        <template #default="{ $index }">
          <el-button link type="danger" @click="items.splice($index, 1)">{{
            $t('删除')
          }}</el-button>
        </template>
      </el-table-column>
    </el-table>
    <div class="design-bar design-bar-foot">
      <el-button :icon="Plus" :disabled="items.length >= 12" @click="addItem">
        {{ $t('添加导航项') }}
      </el-button>
    </div>

    <el-form label-width="120px" class="nav-extra">
      <el-form-item :label="$t('右侧「文档」')">
        <el-input v-model="docs.label" style="width: 160px" />
        <el-input
          v-model="docs.link"
          :placeholder="$t('/站内路径 或 http(s)://')"
          style="width: 280px; margin-left: 8px"
        />
      </el-form-item>
      <el-form-item :label="$t('右侧「控制台」')">
        <el-input v-model="consoleLink.label" style="width: 160px" />
        <el-input
          v-model="consoleLink.link"
          :placeholder="$t('/站内路径 或 http(s)://')"
          style="width: 280px; margin-left: 8px"
        />
      </el-form-item>
      <el-form-item :label="$t('搜索热词')">
        <el-select
          v-model="keywords"
          multiple
          filterable
          allow-create
          default-first-option
          :reserve-keyword="false"
          :multiple-limit="10"
          :placeholder="$t('输入后回车添加，最多 10 个')"
          style="width: 448px"
        />
        <div class="form-hint">
          {{ $t('点顶栏放大镜弹出的搜索框里「热门搜索」那一排。') }}
        </div>
      </el-form-item>
      <el-form-item>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="ready === false"
          @click="save"
          >{{ $t('保存') }}</el-button
        >
      </el-form-item>
    </el-form>
  </div>
</template>

<script lang="ts" setup>
  import { ref, reactive, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { Plus, Top, Bottom } from '@element-plus/icons-vue';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import {
    saveBlock,
    NAV_MENU_TYPES,
    type SiteBlock,
    type NavConfig,
    type NavGroup,
    type NavGroupLink,
    type NavItem,
    type NavMenuType
  } from '@/api/smart/site-cms';

  const props = withDefaults(
    defineProps<{
      /** 库里的 nav 块；出厂就有（后端启动时种入），理论上不会为空 */
      block?: SiteBlock;
      ready?: boolean;
      failed?: boolean;
      error?: string;
    }>(),
    { ready: true }
  );

  const emit = defineEmits<{
    (e: 'saved'): void;
    (e: 'retry'): void;
  }>();

  const { t } = useI18n();

  /** 表格里编辑用的形状：用「显示」开关比「隐藏」直观，保存时再翻回去 */
  type Row = NavItem & { visible: boolean; groups: NavGroup[] };

  const items = ref<Row[]>([]);
  const keywords = ref<string[]>([]);
  const docs = reactive({ label: '', link: '' });
  const consoleLink = reactive({ label: '', link: '' });
  const saving = ref(false);

  /** 后端只认 [a-z][a-z0-9_-]*；products / activities 是内置面板专用的名字 */
  const RESERVED = ['products', 'activities', 'root'];
  const newKey = () =>
    'n' +
    Date.now().toString(36) +
    Math.random()
      .toString(36)
      .slice(2, 5)
      .replace(/[^a-z0-9]/g, '');

  const emptyLink = (): NavGroupLink => ({
    title: '',
    desc: '',
    link: '',
    badge: ''
  });
  const emptyGroup = (): NavGroup => ({
    title: '',
    desc: '',
    more_text: '',
    more_link: '',
    style: 'list',
    links: [emptyLink()]
  });

  function toRow(x: any): Row {
    const menu: NavMenuType = [
      'none',
      'products',
      'activities',
      'groups'
    ].includes(x?.menu)
      ? x.menu
      : 'none';
    return {
      key: String(x?.key || newKey()),
      label: x?.label || '',
      link: x?.link || '',
      badge: x?.badge || '',
      hidden: !!x?.hidden,
      visible: !x?.hidden,
      new_window: !!x?.new_window,
      menu,
      all_text: x?.all_text || '',
      all_link: x?.all_link || '',
      summary_title: x?.summary_title || '',
      summary_desc: x?.summary_desc || '',
      groups: (Array.isArray(x?.groups) ? x.groups : []).map((g: any) => ({
        title: g?.title || '',
        desc: g?.desc || '',
        more_text: g?.more_text || '',
        more_link: g?.more_link || '',
        style: g?.style === 'icon' ? 'icon' : 'list',
        links: (Array.isArray(g?.links) ? g.links : []).map((l: any) => ({
          title: l?.title || '',
          desc: l?.desc || '',
          link: l?.link || '',
          badge: l?.badge || ''
        }))
      }))
    };
  }

  function load() {
    if (props.ready === false) {
      items.value = [];
      keywords.value = [];
      docs.label = '';
      docs.link = '';
      consoleLink.label = '';
      consoleLink.link = '';
      return;
    }
    const p: Partial<NavConfig> =
      props.block?.payload && typeof props.block.payload === 'object'
        ? props.block.payload
        : {};
    items.value = (Array.isArray(p.items) ? p.items : []).map(toRow);
    keywords.value = Array.isArray(p.search_keywords)
      ? p.search_keywords.filter(Boolean)
      : [];
    docs.label = p.docs?.label || '';
    docs.link = p.docs?.link || '';
    consoleLink.label = p.console?.label || '';
    consoleLink.link = p.console?.link || '';
  }
  watch(() => [props.block, props.ready], load, { immediate: true });

  function move<T>(list: T[], i: number, delta: number) {
    const j = i + delta;
    if (j < 0 || j >= list.length) return;
    [list[i], list[j]] = [list[j], list[i]];
  }

  function addItem() {
    items.value.push(
      toRow({ key: newKey(), label: '', menu: 'none', link: '' })
    );
  }

  /** 换成自定义分组：key 不能占内置面板的名字；没有分组先给一个空的 */
  function onMenuChange(row: Row, v: NavMenuType) {
    if (v !== 'groups') return;
    if (RESERVED.includes(row.key)) row.key = newKey();
    if (!row.groups.length) row.groups.push(emptyGroup());
  }

  async function save() {
    if (props.ready === false) {
      KitMessage.error(props.error || t('数据没取到，不能保存'));
      return;
    }
    const payload: NavConfig = {
      items: items.value.map((r) => {
        const it: NavItem = {
          key: r.key,
          label: r.label.trim(),
          link: r.menu === 'none' ? r.link.trim() : '',
          badge: r.badge.trim(),
          hidden: !r.visible,
          new_window: r.menu === 'none' && r.new_window,
          menu: r.menu
        };
        if (r.menu === 'groups') {
          Object.assign(it, {
            all_text: r.all_text?.trim() || '',
            all_link: r.all_link?.trim() || '',
            summary_title: r.summary_title?.trim() || '',
            summary_desc: r.summary_desc?.trim() || '',
            groups: r.groups
          });
        }
        return it;
      }),
      search_keywords: keywords.value.map((k) => k.trim()).filter(Boolean),
      docs: { label: docs.label.trim(), link: docs.link.trim() },
      console: {
        label: consoleLink.label.trim(),
        link: consoleLink.link.trim()
      }
    };
    if (!payload.items.some((x) => !x.hidden && x.label)) {
      KitMessage.error(t('至少显示一个导航项'));
      return;
    }
    saving.value = true;
    try {
      // 校验以后端为准（链接 scheme、标识写法、条数上限），出错原样提示
      await saveBlock({
        id: props.block?.id,
        block_key: 'nav',
        name: '顶部导航',
        payload,
        scope: 'home',
        sort: props.block?.sort ?? 4,
        status: 1
      });
      KitMessage.success(t('已保存，官网刷新即生效'));
      emit('saved');
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }
</script>

<style lang="scss" scoped>
  .design-tip {
    margin-bottom: 14px;
  }

  .design-bar-foot {
    display: flex;
    align-items: center;
    gap: 12px;
    margin: 14px 0 0;
  }

  .nav-groups {
    padding: 8px 16px 14px;
  }

  .nav-group {
    margin-bottom: 12px;
    padding: 10px 12px 12px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
  }

  .nav-expand-hint {
    padding: 8px 16px;
    color: var(--el-text-color-secondary);
    font-size: 12px;
  }

  .nav-extra {
    max-width: 760px;
    margin-top: 18px;
  }

  .form-hint {
    width: 100%;
    color: var(--el-text-color-secondary);
    font-size: 12px;
    line-height: 1.6;
  }
</style>
