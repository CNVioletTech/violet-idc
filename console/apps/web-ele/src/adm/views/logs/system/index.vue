<!-- 系统日志：应用日志文件（app.log）的尾部，不用登服务器 tail -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <el-checkbox v-model="auto" @change="toggleAuto">{{
        $t('每 10 秒自动刷新')
      }}</el-checkbox>
      <el-button :loading="loading" @click="load">{{ $t('刷新') }}</el-button>
    </template>
    <kit-card
      :flex-table="true"
      :body-style="{
        display: 'flex',
        flexDirection: 'column',
        paddingTop: '10px'
      }"
    >
      <div class="sl-toolbar">
        <el-space wrap>
          <el-select
            v-model="level"
            :placeholder="$t('全部级别')"
            clearable
            style="width: 120px"
            @change="load"
          >
            <el-option v-for="l in LEVELS" :key="l" :label="l" :value="l" />
          </el-select>
          <el-input
            v-model="keyword"
            clearable
            :placeholder="$t('关键字')"
            style="width: 220px"
            @keyup.enter="load"
            @clear="load"
          />
          <el-select v-model="lines" style="width: 110px" @change="load">
            <el-option
              v-for="n in [100, 200, 500, 1000, 2000]"
              :key="n"
              :label="tr('{v1} 行', { v1: n })"
              :value="n"
            />
          </el-select>
          <el-checkbox v-model="wrap">{{ $t('自动换行') }}</el-checkbox>
        </el-space>
        <div class="sl-meta">
          <template v-if="info.enabled">
            <kit-text type="secondary" size="xs"
              >{{ info.file }} · {{ fmtSize(info.size) }}</kit-text
            >
            <el-tag
              v-if="info.truncated"
              size="small"
              type="info"
              effect="plain"
              style="margin-left: 8px"
            >
              {{ $t('仅读取文件末尾 4MB') }}
            </el-tag>
            <el-tag
              size="small"
              type="danger"
              effect="plain"
              v-if="errCount"
              style="margin-left: 8px"
            >
              {{ tr('{v1} 条错误', { v1: errCount }) }}
            </el-tag>
            <el-tag
              size="small"
              type="warning"
              effect="plain"
              v-if="warnCount"
              style="margin-left: 8px"
            >
              {{ tr('{v1} 条警告', { v1: warnCount }) }}
            </el-tag>
          </template>
        </div>
      </div>

      <el-alert
        v-if="loaded && !info.enabled"
        type="warning"
        :closable="false"
        show-icon
        :title="
          $t(
            '当前环境未开启文件日志（APP_OBSERVABILITY_LOGGING_ENABLE_FILE=false），只能在服务器控制台查看输出'
          )
        "
      />
      <div
        v-else
        ref="boxRef"
        v-loading="loading"
        class="sl-box"
        :class="{ 'sl-wrap': wrap }"
      >
        <div v-if="loaded && !list.length" class="sl-empty">{{
          $t('没有匹配的日志')
        }}</div>
        <div
          v-for="(l, i) in list"
          :key="i"
          class="sl-line"
          :class="'sl-' + (l.level || 'raw').toLowerCase()"
        >
          <span v-if="l.time" class="sl-time">{{ l.time }}</span>
          <span v-if="l.level" class="sl-level">{{
            l.level.toUpperCase().padEnd(5)
          }}</span>
          <span v-if="l.source" class="sl-src">{{ l.source }}</span>
          <span class="sl-msg">{{ l.msg }}</span>
        </div>
      </div>
    </kit-card>
  </kit-page>
</template>

<script setup lang="ts">
  import {
    ref,
    computed,
    nextTick,
    onMounted,
    onActivated,
    onDeactivated,
    onBeforeUnmount
  } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { getSystemLog, type SystemLogLine } from '@/api/smart/admin-system';

  defineOptions({ name: 'LogSystem' });

  const { t: tr } = useI18n();
  const LEVELS = ['Error', 'Warn', 'Info', 'Debug'];
  const level = ref('');
  const keyword = ref('');
  const lines = ref(200);
  const auto = ref(false);
  const wrap = ref(true);
  const loading = ref(false);
  const loaded = ref(false);
  const list = ref<SystemLogLine[]>([]);
  const info = ref({ enabled: true, file: '', size: 0, truncated: false });
  const boxRef = ref<HTMLElement | null>(null);
  let timer: any = null;

  const errCount = computed(
    () => list.value.filter((l) => /^(error|fatal)$/i.test(l.level)).length
  );
  const warnCount = computed(
    () => list.value.filter((l) => /^warn/i.test(l.level)).length
  );
  const fmtSize = (n: number) =>
    n > 1 << 20
      ? (n / (1 << 20)).toFixed(1) + ' MB'
      : (n / 1024).toFixed(0) + ' KB';

  const load = async () => {
    loading.value = true;
    try {
      const d = await getSystemLog({
        lines: lines.value,
        level: level.value || undefined,
        keyword: keyword.value || undefined
      });
      list.value = d.list || [];
      info.value = {
        enabled: d.enabled,
        file: d.file,
        size: d.size,
        truncated: d.truncated
      };
      loaded.value = true;
      await nextTick();
      if (boxRef.value) boxRef.value.scrollTop = boxRef.value.scrollHeight;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };
  const stopAuto = () => {
    if (timer) clearInterval(timer);
    timer = null;
  };
  const toggleAuto = () => {
    stopAuto();
    if (auto.value) timer = setInterval(load, 10000);
  };

  onMounted(load);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) {
      load();
      toggleAuto();
    }
    activatedOnce = true;
  });
  onDeactivated(stopAuto);
  onBeforeUnmount(stopAuto);
</script>

<style lang="scss" scoped>
  .sl-toolbar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    flex-wrap: wrap;
    gap: 8px;
    margin-bottom: 10px;
  }
  .sl-meta {
    display: flex;
    align-items: center;
  }
  .sl-box {
    flex: 1;
    min-height: 420px;
    overflow: auto;
    background: #1e1e1e;
    color: #d4d4d4;
    border-radius: 6px;
    padding: 10px 12px;
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
    font-size: 12px;
    line-height: 1.6;
  }
  .sl-line {
    white-space: pre;
  }
  .sl-wrap .sl-line {
    white-space: pre-wrap;
    word-break: break-all;
  }
  .sl-time {
    color: #8a8a8a;
    margin-right: 8px;
  }
  .sl-level {
    margin-right: 8px;
    font-weight: 600;
  }
  .sl-src {
    color: #9cdcfe;
    margin-right: 8px;
  }
  .sl-error .sl-level,
  .sl-fatal .sl-level {
    color: #f14c4c;
  }
  .sl-error .sl-msg {
    color: #f48771;
  }
  .sl-warn .sl-level {
    color: #cca700;
  }
  .sl-warn .sl-msg {
    color: #e5c07b;
  }
  .sl-info .sl-level {
    color: #4fc1ff;
  }
  .sl-debug .sl-level,
  .sl-trace .sl-level {
    color: #808080;
  }
  .sl-raw .sl-msg {
    color: #a0a0a0;
  }
  .sl-empty {
    color: #8a8a8a;
    padding: 20px;
    text-align: center;
  }
</style>
