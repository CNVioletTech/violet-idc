<!-- 系统监控 + 在线用户（smart 计费后端） -->
<template>
  <kit-page>
    <template #actions>
      <el-button :loading="loading" @click="load">{{ $t('刷新') }}</el-button>
    </template>
    <kit-card>
      <el-row :gutter="16">
        <el-col
          v-for="card in statCards"
          :key="card.label"
          :xs="12"
          :sm="8"
          :lg="4"
          style="margin-bottom: 12px"
        >
          <div class="mon-stat">
            <div class="mon-stat-label">{{ card.label }}</div>
            <div class="mon-stat-value">{{ card.value }}</div>
            <div class="mon-stat-sub">{{ card.sub }}</div>
          </div>
        </el-col>
      </el-row>
      <el-row :gutter="16" style="margin-top: 4px">
        <el-col
          v-for="g in gauges"
          :key="g.label"
          :xs="24"
          :sm="8"
          style="margin-bottom: 8px"
        >
          <div class="mon-gauge">
            <div class="mon-gauge-head">
              <span>{{ g.label }}</span>
              <span>{{ g.percent.toFixed(1) }}%</span>
            </div>
            <el-progress
              :percentage="Math.min(100, Math.round(g.percent))"
              :status="
                g.percent > 90
                  ? 'exception'
                  : g.percent > 75
                    ? 'warning'
                    : undefined
              "
              :show-text="false"
            />
            <div class="mon-gauge-sub">{{ g.sub }}</div>
          </div>
        </el-col>
      </el-row>
    </kit-card>

    <kit-card style="margin-top: 16px">
      <template #header>
        <div
          style="
            display: flex;
            align-items: center;
            justify-content: space-between;
          "
        >
          <span>{{ $t('在线用户（{v1}）', { v1: online.count }) }}</span>
          <el-button size="small" :loading="onlineLoading" @click="loadOnline"
            >{{ $t('刷新') }}</el-button
          >
        </div>
      </template>
      <kit-pro-table
        ref="onlineTableRef"
        row-key="__key"
        :columns="onlineColumns"
        :datasource="onlineDatasource"
        :need-page="false"
        :tools="[]"
        cache-key="PlatformOnlineUsers"
      >
        <template #action="{ row }">
          <el-popconfirm
            :width="220"
            :title="t('强制下线用户 #{v1}？', { v1: row.user_id ?? row.userId })"
            @confirm="kick(row)"
          >
            <template #reference>
              <el-link
                v-permission="'admin:online:force-logout:post'"
                type="danger"
                :underline="false"
                >{{ $t('强制下线') }}</el-link
              >
            </template>
          </el-popconfirm>
        </template>
      </kit-pro-table>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    getSystemMonitor,
    listOnlineUsers,
    forceLogout
  } from '@/api/smart/admin-ops';
  import type { SystemMonitor } from '@/api/smart/admin-ops';
  import { fmtTime } from '@/api/smart/finance';

  defineOptions({ name: 'PlatformMonitor' });

  const { t } = useI18n();

  const loading = ref(false);
  const info = ref<SystemMonitor | null>(null);
  const online = ref<{ list: any[]; count: number }>({ list: [], count: 0 });
  const onlineLoading = ref(false);
  const onlineTableRef = ref<any>(null);

  const fmtBytes = (n?: number) => {
    if (!n && n !== 0) return '-';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let v = n;
    let i = 0;
    while (v >= 1024 && i < units.length - 1) {
      v /= 1024;
      i++;
    }
    return `${v.toFixed(1)} ${units[i]}`;
  };
  const fmtUptime = (s?: number) => {
    if (!s) return '-';
    const d = Math.floor(s / 86400);
    const h = Math.floor((s % 86400) / 3600);
    return d > 0
      ? t('{v1}天{v2}小时', { v1: d, v2: h })
      : t('{v1}小时{v2}分', { v1: h, v2: Math.floor((s % 3600) / 60) });
  };

  const statCards = computed(() => {
    const i = info.value;
    if (!i) return [];
    return [
      {
        label: t('主机'),
        value: i.host?.hostname || '-',
        sub: t('{v1} · 运行 {v2}', { v1: i.host?.platform || i.host?.os || '', v2: fmtUptime(i.host?.uptime) })
      },
      {
        label: 'CPU',
        value: t('{v1} 核', { v1: i.cpu?.cores ?? '-' }),
        sub: t('使用率 {v1}%', { v1: (i.cpu?.percent?.[0] ?? 0).toFixed(1) })
      },
      {
        label: t('内存'),
        value: fmtBytes(i.memory?.used),
        sub: t('共 {v1}', { v1: fmtBytes(i.memory?.total) })
      },
      {
        label: t('磁盘'),
        value: fmtBytes(i.disk?.used),
        sub: t('共 {v1}', { v1: fmtBytes(i.disk?.total) })
      },
      {
        label: t('服务进程'),
        value: t('{v1} 协程', { v1: i.go?.goroutines ?? '-' }),
        sub: t('{v1} · 堆 {v2} · GC {v3} 次', { v1: i.go?.version || '', v2: fmtBytes(i.go?.alloc), v3: i.go?.gc_count ?? '-' })
      }
    ];
  });

  const gauges = computed(() => {
    const i = info.value;
    if (!i) return [];
    return [
      {
        label: t('CPU 使用率'),
        percent: i.cpu?.percent?.[0] ?? 0,
        sub: t('{v1} 核', { v1: i.cpu?.cores ?? '-' })
      },
      {
        label: t('内存使用率'),
        percent: i.memory?.percent ?? 0,
        sub: `${fmtBytes(i.memory?.used)} / ${fmtBytes(i.memory?.total)}`
      },
      {
        label: t('磁盘使用率'),
        percent: i.disk?.percent ?? 0,
        sub: `${fmtBytes(i.disk?.used)} / ${fmtBytes(i.disk?.total)}`
      }
    ];
  });

  const load = () => {
    loading.value = true;
    getSystemMonitor()
      .then((d) => (info.value = d))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (loading.value = false));
  };

  const onlineColumns = computed<Columns>(() => [
    {
      prop: 'user_id',
      label: t('用户ID'),
      width: 100,
      align: 'center',
      formatter: (r: any) => r.user_id ?? r.userId ?? '-'
    },
    {
      prop: 'username',
      label: t('用户名'),
      minWidth: 130,
      formatter: (r: any) => r.username || r.nickname || '-'
    },
    {
      prop: 'ip',
      label: 'IP',
      minWidth: 130,
      formatter: (r: any) => r.ip || r.client_ip || '-'
    },
    {
      prop: 'login_time',
      label: t('登录时间'),
      width: 165,
      formatter: (r: any) => {
        const t = r.login_time ?? r.loginTime ?? r.last_active ?? r.lastActive;
        return t ? fmtTime(t) : '-';
      }
    },
    {
      columnKey: 'action',
      label: t('操作'),
      width: 110,
      align: 'center',
      slot: 'action'
    }
  ]);

  const onlineDatasource: DatasourceFunction = async () => {
    try {
      const d = await listOnlineUsers();
      online.value = d;
      const list = (d.list ?? []).map((row: any, idx: number) => ({
        ...row,
        __key: `${row.user_id ?? row.userId ?? idx}`
      }));
      return { list, count: list.length };
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
      return { list: [], count: 0 };
    }
  };

  const loadOnline = () => onlineTableRef.value?.reload?.();

  const kick = (row: any) => {
    const uid = Number(row.user_id ?? row.userId);
    if (!uid) return;
    forceLogout(uid)
      .then(() => {
        KitMessage.success(t('已强制下线'));
        loadOnline();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')));
  };

  onMounted(load);
</script>

<style scoped>
  .mon-stat {
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 8px;
    padding: 12px 14px;
    height: 100%;
  }
  .mon-stat-label {
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
  .mon-stat-value {
    font-size: 18px;
    font-weight: 600;
    margin: 4px 0 2px;
    /* 主机名这种长串没有空格：在卡片里折行，不顶出去压到旁边那张卡 */
    overflow-wrap: anywhere;
  }
  .mon-stat-sub {
    font-size: 12px;
    color: var(--el-text-color-placeholder);
  }
  .mon-gauge {
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 8px;
    padding: 12px 14px;
  }
  .mon-gauge-head {
    display: flex;
    justify-content: space-between;
    font-size: 13px;
    margin-bottom: 8px;
  }
  .mon-gauge-sub {
    font-size: 12px;
    color: var(--el-text-color-placeholder);
    margin-top: 6px;
  }
</style>
