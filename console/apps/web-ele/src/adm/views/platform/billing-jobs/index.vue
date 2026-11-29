<!--
  定时任务总览。

  这一页要回答三个问题，缺一个运维就只能去翻服务器日志（而日志按天滚动，
  跨天就很难查了）：

    1. 任务开没开 —— 总开关关掉时一个都不会跑，但列表照样列得出全部任务
    2. 下次什么时候跑 —— cron 表达式与下次执行时间
    3. 上次跑得怎么样 —— 成功 / 失败 / 跳过、耗时、失败原因

  任务的标题、说明、cron 表达式全部来自后端：写在前端的话，改了调度周期
  这里不会跟着改，运维照着一个不符的时间排查会走错方向。
-->
<template>
  <kit-page>
    <!-- 总开关关掉时，页面上其它一切都是「摆着好看」，必须最先说清楚 -->
    <el-alert
      v-if="loaded && !jobsEnabled"
      type="error"
      :closable="false"
      show-icon
      :title="$t('定时任务总开关已关闭')"
      style="margin-bottom: 12px"
    >
      {{ $t('下列任务全部不会自动执行：出账、扣款、欠费停机、到期提醒都不会发生。设置 APP_BILLING_JOBS_ENABLED=true 并重启服务后恢复。手动补跑不受影响。') }}
    </el-alert>

    <kit-card :header="$t('定时任务')">
      <div style="margin-bottom: 12px; display: flex; align-items: center; gap: 10px">
        <el-button @click="load">{{ $t('刷新') }}</el-button>
        <el-tag v-if="loaded" :type="jobsEnabled ? 'success' : 'danger'" size="small">
          {{ jobsEnabled ? $t('调度运行中') : $t('调度已停止') }}
        </el-tag>
        <kit-text type="placeholder" size="xs">
          {{ $t('补跑与定时调度共用同一把锁：同名任务正在执行时本次会明确失败，不会并发重复出账。') }}
        </kit-text>
      </div>

      <el-table :data="jobs" v-loading="loading" border row-key="name">
        <el-table-column :label="$t('任务')" min-width="210">
          <template #default="{ row }">
            <div>{{ row.title || row.name }}</div>
            <kit-text type="placeholder" size="xs">{{ row.desc }}</kit-text>
          </template>
        </el-table-column>

        <el-table-column :label="$t('调度')" min-width="180">
          <template #default="{ row }">
            <div class="job-spec">{{ row.spec }}</div>
            <kit-text v-if="row.scheduled && row.next_run_at" type="placeholder" size="xs">
              {{ $t('下次') }} {{ row.next_run_at }}
            </kit-text>
            <kit-text v-else type="danger" size="xs">{{ $t('未调度') }}</kit-text>
          </template>
        </el-table-column>

        <el-table-column :label="$t('上次执行')" min-width="230">
          <template #default="{ row }">
            <template v-if="row.last_run">
              <el-tag :type="statusTag(row.last_run.status)" size="small">
                {{ statusText(row.last_run.status) }}
              </el-tag>
              <span class="job-when">{{ row.last_run.started_at }}</span>
              <kit-text type="placeholder" size="xs">
                {{ row.last_run.duration_ms }}ms ·
                {{ row.last_run.trigger === 'manual' ? $t('手动补跑') : $t('定时调度') }}
              </kit-text>
              <!-- 失败/跳过的原因要直接看得见，不该藏进详情里 -->
              <kit-text v-if="row.last_run.message" type="danger" size="xs">
                {{ row.last_run.message }}
              </kit-text>
            </template>
            <kit-text v-else type="placeholder">{{ $t('还没有执行记录') }}</kit-text>
          </template>
        </el-table-column>

        <el-table-column :label="$t('操作')" width="160" align="center">
          <template #default="{ row }">
            <el-link :underline="false" @click="openHistory(row)">{{ $t('历史') }}</el-link>
            <el-divider direction="vertical" />
            <el-popconfirm
              :width="280"
              :title="t('立即补跑「{v1}」？任务将同步执行。', { v1: row.title || row.name })"
              @confirm="run(row)"
            >
              <template #reference>
                <el-link
                  v-permission="'admin:billing-jobs::run:post'"
                  type="primary"
                  :underline="false"
                  :style="running === row.name ? 'pointer-events:none;opacity:.5' : ''"
                >
                  {{ running === row.name ? $t('执行中…') : $t('补跑') }}
                </el-link>
              </template>
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <kit-modal
      v-model="histVis"
      :title="$t('执行历史') + ' — ' + (current?.title || current?.name || '')"
      width="760px"
    >
      <el-table :data="history" v-loading="histLoading" border max-height="440">
        <el-table-column prop="started_at" :label="$t('开始时间')" width="170" />
        <el-table-column :label="$t('结果')" width="90" align="center">
          <template #default="{ row }">
            <el-tag :type="statusTag(row.status)" size="small">
              {{ statusText(row.status) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('触发')" width="100" align="center">
          <template #default="{ row }">
            {{ row.trigger === 'manual' ? $t('手动补跑') : $t('定时调度') }}
          </template>
        </el-table-column>
        <el-table-column :label="$t('耗时')" width="90" align="right">
          <template #default="{ row }">{{ row.duration_ms }}ms</template>
        </el-table-column>
        <el-table-column :label="$t('说明')" min-width="200">
          <template #default="{ row }">
            <span v-if="row.message">{{ row.message }}</span>
            <kit-text v-else type="placeholder">-</kit-text>
          </template>
        </el-table-column>
      </el-table>
      <kit-text type="placeholder" size="xs">
        {{ $t('执行记录保留 30 天。「跳过」表示同名任务当时正在执行，本次未运行。') }}
      </kit-text>
      <template #footer>
        <el-button @click="histVis = false">{{ $t('关闭') }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import {
    listBillingJobs,
    runBillingJob,
    listJobRuns,
    type BillingJob,
    type JobRun
  } from '@/api/smart/admin-ops';

  defineOptions({ name: 'PlatformBillingJobs' });

  const { t } = useI18n();

  const jobs = ref<BillingJob[]>([]);
  const jobsEnabled = ref(true);
  const loading = ref(false);
  const loaded = ref(false);
  const running = ref('');

  const statusText = (s: number) =>
    s === 1 ? t('成功') : s === 2 ? t('失败') : t('跳过');
  const statusTag = (s: number) =>
    s === 1 ? 'success' : s === 2 ? 'danger' : 'info';

  const load = async () => {
    loading.value = true;
    try {
      const d = await listBillingJobs();
      jobs.value = d.list;
      jobsEnabled.value = d.jobs_enabled;
      loaded.value = true;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };
  load();

  const run = (row: BillingJob) => {
    running.value = row.name;
    runBillingJob(row.name)
      .then(() => {
        KitMessage.success(t('「{v1}」执行完成', { v1: row.title || row.name }));
        // 补跑之后立刻刷新：这一次执行本身就是运维要看的结果
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (running.value = ''));
  };

  const histVis = ref(false);
  const histLoading = ref(false);
  const history = ref<JobRun[]>([]);
  const current = ref<BillingJob | null>(null);

  const openHistory = async (row: BillingJob) => {
    current.value = row;
    histVis.value = true;
    histLoading.value = true;
    try {
      history.value = await listJobRuns({ name: row.name, limit: 100 });
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      histLoading.value = false;
    }
  };
</script>

<style lang="scss" scoped>
  // cron 表达式等宽显示，六段才对得齐
  .job-spec {
    font-family: monospace;
    font-size: 13px;
  }

  .job-when {
    margin-left: 6px;
    font-variant-numeric: tabular-nums;
  }
</style>
