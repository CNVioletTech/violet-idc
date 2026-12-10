<!--
  列表里「租户」那一格（需求 #11）：名字点了去这个用户的详情页，名字下面一行小字「ID n」。
  后台实例列表、订单列表共用。
  两个 ID 不是一回事（接口约定 v26-instances 第 3 节）：小字显示的是用户 ID（user_id，列表上方「用户 ID」搜索框按它查）；
  用户详情页是按租户开的（/customer/tenants/:id），所以点名字用租户 ID（tenant_id）跳。
  没有租户 ID 的行只显示名字、不出链接；没有用户 ID 的行不出小字。
-->
<template>
  <div class="tenant-cell">
    <el-link
      v-if="linkId"
      class="tenant-cell__name"
      type="primary"
      :underline="false"
      :title="label"
      @click="router.push(`/customer/tenants/${linkId}`)"
      >{{ label }}</el-link
    >
    <span v-else class="tenant-cell__name" :title="label">{{ label }}</span>
    <div v-if="shownId" class="tenant-cell__id" :title="$t('用户 ID')">
      ID {{ shownId }}
    </div>
  </div>
</template>

<script setup lang="ts">
  import { computed } from 'vue';
  import { useRouter } from 'vue-router';

  import { positiveId } from '#/admin/instance-list';

  const props = defineProps<{
    name?: null | string;
    /** 租户 ID：点名字跳用户详情用 */
    tenantId?: null | number | string;
    /** 用户 ID：名字下面的小字「ID n」 */
    userId?: null | number | string;
  }>();

  const router = useRouter();
  const linkId = computed(() => positiveId(props.tenantId));
  const shownId = computed(() => positiveId(props.userId));
  /** 没有名字的显示成 #租户ID（和原来列表的写法一样） */
  const label = computed(
    () => props.name || (linkId.value ? `#${linkId.value}` : '-')
  );
</script>

<style scoped>
  .tenant-cell {
    min-width: 0;
    line-height: 1.4;
  }
  /* 名字太长时自己截断：表格的溢出提示只管单行文字，管不到这里的两行 */
  .tenant-cell__name {
    display: block;
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  a.tenant-cell__name {
    display: inline-flex;
    vertical-align: top;
  }
  .tenant-cell__name :deep(.el-link__inner) {
    display: block;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .tenant-cell__id {
    font-size: 12px;
    font-variant-numeric: tabular-nums;
    color: var(--el-text-color-secondary);
  }
</style>
