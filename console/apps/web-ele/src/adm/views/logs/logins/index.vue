<!-- 登录日志（管理端）：排查"谁在什么时候、从哪台设备登进来的"，以及"谁在外面试密码" -->
<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="t"
        row-key="id"
        :columns="columns"
        :datasource="ds"
        :show-overflow-tooltip="true"
        :tools="['reload', 'size']"
        :row-class-name="rowClass"
        :empty-text="emptyText"
        cache-key="LoginLogs"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.result"
            :options="RESULTS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <el-input
              v-model="where.username"
              :placeholder="$t('用户名')"
              clearable
              style="width: 180px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-select
              v-model="where.loginType"
              :placeholder="$t('登录类型')"
              clearable
              style="width: 150px"
              @change="reload"
            >
              <el-option
                v-for="(v, k) in LOGIN_TYPES"
                :key="k"
                :label="tr(v.text)"
                :value="Number(k)"
              />
            </el-select>
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
            <el-button @click="resetWhere">{{ $t('重置') }}</el-button>
            <el-tag v-if="failedCount" size="small" type="danger">{{
              tr('本页 {v1} 条失败', { v1: failedCount })
            }}</el-tag>
          </el-space>
        </template>
        <template #user="{ row }">
          <span v-if="row.username">{{ row.nickname || row.username }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
          <!-- 这张表现在同时收管理员和客户的登录，不标一下无从分辨 -->
          <el-tag
            v-if="row.subjectType"
            size="small"
            type="info"
            class="ll-subject"
            >{{ tr(SUBJECTS[row.subjectType]) || row.subjectType }}</el-tag
          >
        </template>
        <template #result="{ row }">
          <el-tag size="small" :type="rs(row.result).type as any">{{
            tr(rs(row.result).text)
          }}</el-tag>
        </template>
        <template #failReason="{ row }">
          <span v-if="row.failReason" class="ll-reason-err">{{
            tr(FAIL_REASONS[row.failReason]) || row.failReason
          }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #loginType="{ row }">
          <el-tag size="small" :type="lt(row.loginType).type as any">{{
            tr(lt(row.loginType).text)
          }}</el-tag>
        </template>
        <template #ip="{ row }">
          <span v-if="row.ip" class="num-cell">{{ row.ip }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #browser="{ row }">
          <span v-if="row.browser">{{ row.browser }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
        <template #client="{ row }">
          <span v-if="row.os || row.device">{{
            [row.os, row.device].filter(Boolean).join(' · ')
          }}</span>
          <kit-text v-else type="placeholder">-</kit-text>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import { listLoginRecords } from '@/api/smart/admin-system';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'LoginLogs' });

  const { t: tr } = useI18n();

  const t = ref<any>(null);
  // 后端 ListLoginRecordReq 开放 username / userId / loginType / tenantId / result，
  // 这里只接界面上用得到的三个，不做后端不支持的时间范围筛选
  const where = reactive<{
    username?: string;
    loginType?: number;
    result?: number;
  }>({});

  // 接口返回的 loginType 是数字，界面一律显示中文；双因子登录更安全，用绿色区分
  const LOGIN_TYPES: Record<number, { text: string; type: string }> = {
    0: { text: '账号密码', type: 'info' },
    1: { text: '密码+双因子', type: 'success' },
    2: { text: '第三方登录', type: 'warning' },
    3: { text: '管理员模拟登录', type: 'danger' },
    4: { text: '验证码登录', type: 'primary' },
    5: { text: '注册即登录', type: 'primary' }
  };
  const lt = (v: any) =>
    LOGIN_TYPES[v as number] ?? {
      text: tr('类型 {v1}', { v1: v ?? '-' }),
      type: 'info'
    };

  // 后端 result：1 成功 / 2 失败
  const RESULTS: Record<number, { text: string; type: string }> = {
    1: { text: '成功', type: 'success' },
    2: { text: '失败', type: 'danger' }
  };
  // 补失败审计之前入库的老记录没有 result，那时只记成功，按成功显示
  const rs = (v: any) =>
    RESULTS[(v as number) || 1] ?? {
      text: tr('结果 {v1}', { v1: v }),
      type: 'info'
    };

  // 后端 failReason 只写枚举值（绝不含凭据），中文在前端翻译
  const FAIL_REASONS: Record<string, string> = {
    account_not_found: '用户名不存在',
    password_incorrect: '密码错误',
    // 失败计数触发的临时锁，30 分钟后自动解开
    account_locked: '账号已锁定',
    // 管理员把账号状态置为已锁定，不会自动解开，必须后台改回来
    account_status_locked: '账号状态已锁定',
    account_disabled: '账号被禁用',
    totp_invalid: '双因子动态码错误'
  };
  const SUBJECTS: Record<string, string> = {
    admin: '管理员',
    user: '客户'
  };

  const rows = ref<any[]>([]);
  // 接口不返回失败总数，只按当前页统计，文案里写明"本页"避免误读为全量
  const failedCount = computed(
    () => rows.value.filter((r: any) => r.result === 2).length
  );
  const rowClass = ({ row }: any) => (row?.result === 2 ? 'll-failed' : '');

  // 记录"本次请求实际带了筛选条件"，而不是直接读 where —— 否则光在输入框打字
  // 就会让空态文案先变，误导用户以为已经搜过了
  const filtered = ref(false);
  // 有筛选条件时空态是"没搜到"而不是"没数据"，两种情况的下一步操作不同
  const emptyText = computed(() =>
    filtered.value
      ? tr('没有匹配的登录记录，试试放宽筛选条件')
      : tr('还没有登录记录，登录成功或失败都会记录在这里')
  );

  const columns = computed<Columns>(() => [
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    { columnKey: 'user', label: tr('用户'), slot: 'user', minWidth: 170 },
    {
      columnKey: 'result',
      label: tr('结果'),
      slot: 'result',
      width: 80,
      align: 'center'
    },
    {
      columnKey: 'failReason',
      label: tr('失败原因'),
      slot: 'failReason',
      minWidth: 130
    },
    {
      columnKey: 'loginType',
      label: tr('类型'),
      slot: 'loginType',
      width: 120,
      align: 'center'
    },
    { columnKey: 'ip', label: 'IP', slot: 'ip', minWidth: 150 },
    {
      columnKey: 'browser',
      label: tr('浏览器'),
      slot: 'browser',
      minWidth: 130
    },
    {
      columnKey: 'client',
      label: tr('系统 / 设备'),
      slot: 'client',
      minWidth: 180
    },
    {
      prop: 'createTime',
      label: tr('登录时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.createTime)
    }
  ]);

  const ds: DatasourceFunction = async ({ page, limit }) => {
    // el-select 清空后 v-model 变成空串而不是 undefined，这里按空值统一剔除，
    // 否则清空筛选后空态还会显示"没有匹配"
    const query: Record<string, unknown> = {};
    if (where.username) {
      query.username = where.username;
    }
    if (where.loginType != null && String(where.loginType) !== '') {
      query.loginType = where.loginType;
    }
    if (where.result != null && String(where.result) !== '') {
      query.result = where.result;
    }
    filtered.value = Object.keys(query).length > 0;
    try {
      const d = await listLoginRecords({ page, limit, ...query });
      rows.value = d.list ?? [];
      return d;
    } catch (e: any) {
      KitMessage.error(e.message || tr('加载失败'));
      rows.value = [];
      return { list: [], count: 0 };
    }
  };

  const reload = () => t.value?.reload?.({ page: 1 });
  const resetWhere = () => {
    where.username = undefined;
    where.loginType = undefined;
    where.result = undefined;
    reload();
  };
</script>
<style lang="scss" scoped>
  // 失败原因是这个页面新增的主角，给它警示色
  .ll-reason-err {
    color: var(--el-color-danger);
  }

  .ll-subject {
    margin-left: 6px;
  }

  // 整行浅红：撞库时满屏都是失败，滚动中不用逐行看"结果"列也能定位
  // 选择器要比 Element 表格的悬停底色长，否则权重低于组件库的单元格底色而失效
  :deep(.el-table__body tr.el-table__row.ll-failed > td.el-table__cell) {
    background: var(--el-color-danger-light-9);
  }

  // 补一档 hover 底色，否则上面的规则会把行悬停反馈一起盖掉
  :deep(.el-table__body tr.el-table__row.ll-failed:hover > td.el-table__cell) {
    background: var(--el-color-danger-light-8);
  }
</style>
