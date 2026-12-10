<script lang="ts" setup>
import type { DeletedProduct } from '#/api/admin-products';

import { h, ref, watch } from 'vue';

import {
  ElButton,
  ElInput,
  ElMessageBox,
  ElPagination,
  ElSpace,
  ElTable,
  ElTableColumn,
  ElTag,
} from 'element-plus';

import { KitMessage, KitModal, t } from '#/admin/kit';
import { instancesOfProduct, inUseOf } from '#/admin/product-ops';
import { listDeletedProducts, restoreProduct } from '#/api/admin-products';

/**
 * 「已删除商品」（需求表 #13）：列出后台删掉的商品——叫什么、什么时候删的、还有几台在用，能一键恢复。
 * 2.6 以前删除时不看有没有人在用，老数据里会有删了但还有客户在用的商品，「在用」大于 0 的标出来。
 * 恢复后规格、价格、开通参数原样回来；原来上架的恢复成下架，免得一恢复就直接对外卖。
 * 两个版本都有，不引商业版的源码。
 */
defineOptions({ name: 'ProductDeleted' });
defineProps<{
  /** 管理员能不能恢复（「商品-恢复」权限点）；不能的只能看 */
  canRestore?: boolean;
  /** 管理员能不能看实例列表：能的话「在用」的数字点了过去看是哪些实例 */
  canSeeInstances?: boolean;
}>();
const emit = defineEmits<{ restored: [id: number] }>();
const open = defineModel<boolean>({ default: false });

const PAGE_SIZE = 10;
const rows = ref<DeletedProduct[]>([]);
const total = ref(0);
const page = ref(1);
const name = ref('');
const loading = ref(false);
const restoring = ref(0);
/** 连着查两次时只认后一次的结果 */
let ticket = 0;

async function load() {
  const mine = ++ticket;
  loading.value = true;
  try {
    const d = await listDeletedProducts({
      limit: PAGE_SIZE,
      name: name.value.trim() || undefined,
      page: page.value,
    });
    if (mine !== ticket) return;
    // 恢复掉这一页的最后一个：退回上一页
    if (d.list.length === 0 && d.count > 0 && page.value > 1) {
      page.value = Math.max(1, Math.ceil(d.count / PAGE_SIZE));
      await load();
      return;
    }
    rows.value = d.list;
    total.value = d.count;
  } catch (error: any) {
    if (mine !== ticket) return;
    rows.value = [];
    total.value = 0;
    KitMessage.error(error?.message);
  } finally {
    if (mine === ticket) loading.value = false;
  }
}

const search = () => {
  page.value = 1;
  load();
};
const onPage = (p: number) => {
  page.value = p;
  load();
};

// 每次打开都重新取：别处刚删掉的要能看到
watch(open, (v) => {
  if (!v) return;
  name.value = '';
  search();
});

async function restore(row: DeletedProduct) {
  if (restoring.value) return;
  restoring.value = row.id;
  try {
    const r = await restoreProduct(row.id);
    const done =
      r.status === 2
        ? t('已恢复「{v1}」，现在是下架，确认无误后再上架', { v1: row.name })
        : t('已恢复「{v1}」', { v1: row.name });
    emit('restored', row.id);
    await load();
    if (r.warnings.length > 0) {
      // 分类 / 资源类型已经被删了：恢复成功，但要管理员接着处理（后端的提醒一句一行）
      ElMessageBox.alert(
        h('div', [h('p', done), ...r.warnings.map((w) => h('p', w))]),
        t('已恢复'),
        { confirmButtonText: t('知道了'), type: 'warning' },
      ).catch(() => {});
    } else {
      KitMessage.success(done);
    }
  } catch (error: any) {
    KitMessage.error(error?.message);
    // 多半是别人已经恢复过了：重新取一遍
    load();
  } finally {
    restoring.value = 0;
  }
}
</script>

<template>
  <KitModal v-model="open" :title="t('已删除商品')" width="min(860px, 96vw)">
    <p class="pd-tip">
      {{
        t(
          '删除的商品客户看不到、不能新购；还在用它的客户照常续费、升级降级。恢复后规格、价格、开通参数原样回来，原来上架的会先恢复成下架。',
        )
      }}
    </p>
    <ElSpace class="pd-bar" wrap>
      <ElInput
        v-model="name"
        class="pd-kw"
        clearable
        :placeholder="t('商品名称')"
        @clear="search"
        @keyup.enter="search"
      />
      <ElButton type="primary" @click="search">{{ t('查询') }}</ElButton>
    </ElSpace>
    <ElTable
      v-loading="loading"
      border
      :data="rows"
      :empty-text="loading ? ' ' : t('没有已删除的商品')"
      max-height="420"
      row-key="id"
      size="small"
    >
      <ElTableColumn align="center" label="ID" prop="id" width="70" />
      <ElTableColumn :label="t('名称')" min-width="180" show-overflow-tooltip>
        <template #default="{ row }">{{ row.name }}</template>
      </ElTableColumn>
      <ElTableColumn :label="t('分类')" min-width="140" show-overflow-tooltip>
        <template #default="{ row }">
          <template v-if="row.category_name">{{ row.category_name }}</template>
          <ElTag v-else disable-transitions size="small" type="warning">
            {{ t('分类已删除') }}
          </ElTag>
        </template>
      </ElTableColumn>
      <ElTableColumn :label="t('删除时间')" prop="deleted_at" width="165" />
      <ElTableColumn align="center" :label="t('在用')" width="90">
        <template #default="{ row }">
          <template v-if="inUseOf(row) > 0">
            <RouterLink
              v-if="canSeeInstances"
              class="pd-inuse"
              :title="t('查看这个商品在用的实例')"
              :to="instancesOfProduct(row.id)"
              @click="open = false"
            >
              {{ t('{v1} 台', { v1: inUseOf(row) }) }}
            </RouterLink>
            <b v-else class="pd-inuse">
              {{ t('{v1} 台', { v1: inUseOf(row) }) }}
            </b>
          </template>
          <span v-else class="pd-none">0</span>
        </template>
      </ElTableColumn>
      <ElTableColumn
        v-if="canRestore"
        align="center"
        :label="t('操作')"
        width="90"
      >
        <template #default="{ row }">
          <ElButton
            class="pd-restore"
            link
            :loading="restoring === row.id"
            type="primary"
            @click="restore(row)"
          >
            {{ t('恢复') }}
          </ElButton>
        </template>
      </ElTableColumn>
    </ElTable>
    <div v-if="total > PAGE_SIZE" class="pd-pager">
      <ElPagination
        :current-page="page"
        layout="total, prev, pager, next"
        :page-size="PAGE_SIZE"
        size="small"
        :total="total"
        @current-change="onPage"
      />
    </div>
    <template #footer>
      <ElButton @click="open = false">{{ t('关闭') }}</ElButton>
    </template>
  </KitModal>
</template>

<style scoped>
.pd-tip {
  margin: 0 0 10px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--el-text-color-secondary);
}

.pd-bar {
  margin-bottom: 10px;
}

.pd-kw {
  width: 200px;
}

.pd-inuse {
  font-weight: 600;
  color: var(--el-color-warning-dark-2);
}

a.pd-inuse:hover {
  text-decoration: underline;
}

.pd-none {
  color: var(--el-text-color-placeholder);
}

/* 「恢复」和同一行别的字一样高、一样大（小号表格里链接按钮默认矮一截、字大一号，看着往下掉） */
.pd-restore.el-button {
  height: 24px;
  font-size: 13px;
}

.pd-pager {
  display: flex;
  justify-content: center;
  margin-top: 10px;
}
</style>
