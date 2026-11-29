<script lang="ts" setup>
import type { Backup, Capabilities, Snapshot } from '#/api/instance';

import { onMounted, ref } from 'vue';

import { ElMessage, ElMessageBox } from 'element-plus';

import {
  createBackup,
  createSnapshot,
  deleteBackup,
  deleteSnapshot,
  listBackups,
  listSnapshots,
  restoreBackup,
  rollbackSnapshot,
} from '#/api/instance';

import { fmtBytes, fmtUnix } from './shared';

/** 快照与备份。驱动只支持其中一种时，只显示那一块 */
const props = defineProps<{ caps: Capabilities; id: number; name: string }>();
const emit = defineEmits<{ changed: [] }>();

const snaps = ref<Snapshot[]>([]);
const backups = ref<Backup[]>([]);
const loading = ref(true);
const busy = ref(false);

async function load() {
  loading.value = true;
  const [s, b] = await Promise.allSettled([
    props.caps.snapshot ? listSnapshots(props.id) : Promise.resolve([]),
    props.caps.backup ? listBackups(props.id) : Promise.resolve([]),
  ]);
  snaps.value = s.status === 'fulfilled' ? s.value : [];
  backups.value = b.status === 'fulfilled' ? b.value : [];
  loading.value = false;
}

/** 执行一个操作：期间禁用按钮，成功后提示、刷新列表、通知外层刷新操作记录 */
async function run(fn: () => Promise<unknown>, done: string) {
  busy.value = true;
  try {
    await fn();
    ElMessage.success(done);
    emit('changed');
    await load();
  } catch {
    /* 失败原因已由请求层提示 */
  } finally {
    busy.value = false;
  }
}

async function confirm(message: string, title: string, ok: string) {
  try {
    await ElMessageBox.confirm(message, title, {
      cancelButtonText: '取消',
      confirmButtonText: ok,
      type: 'warning',
    });
    return true;
  } catch {
    return false;
  }
}

const SNAP_NAME = /^[A-Z][\w-]{0,39}$/i;

async function addSnapshot() {
  let name = '';
  try {
    const r = await ElMessageBox.prompt(
      '给快照起个名字：字母开头，只能用字母、数字、下划线和连字符，最长 40 个字符。',
      '创建快照',
      {
        cancelButtonText: '取消',
        confirmButtonText: '创建',
        inputErrorMessage: '名字不符合要求',
        inputPattern: SNAP_NAME,
        inputPlaceholder: '例如 before-upgrade',
      },
    );
    name = r.value;
  } catch {
    return;
  }
  await run(() => createSnapshot(props.id, name, ''), '已开始创建快照');
}

async function rollback(s: Snapshot) {
  const ok = await confirm(
    `回滚到快照「${s.name}」后，这之后写入磁盘的数据都会丢失，实例会重启。`,
    '回滚快照',
    '回滚',
  );
  if (ok) await run(() => rollbackSnapshot(props.id, s.name), '已开始回滚');
}

async function removeSnapshot(s: Snapshot) {
  if (
    await confirm(`删除快照「${s.name}」？删除后不能恢复。`, '删除快照', '删除')
  )
    await run(() => deleteSnapshot(props.id, s.name), '快照已删除');
}

async function addBackup() {
  const ok = await confirm(
    '备份整台实例需要几分钟到几十分钟，期间实例可以正常使用。',
    '创建备份',
    '创建',
  );
  if (ok) await run(() => createBackup(props.id), '已开始创建备份');
}

async function restore(b: Backup) {
  const ok = await confirm(
    `恢复到 ${fmtUnix(b.created_at)} 的备份后，当前磁盘上的数据会被覆盖，实例会重启。`,
    '恢复备份',
    '恢复',
  );
  if (ok) await run(() => restoreBackup(props.id, b.id), '已开始恢复');
}

async function removeBackup(b: Backup) {
  const ok = await confirm(
    `删除 ${fmtUnix(b.created_at)} 的备份？删除后不能恢复。`,
    '删除备份',
    '删除',
  );
  if (ok) await run(() => deleteBackup(props.id, b.id), '备份已删除');
}

onMounted(load);
</script>

<template>
  <div v-loading="loading">
    <div v-if="caps.snapshot" class="tb-blk">
      <h3>
        快照
        <span>
          {{ snaps.length }} 个
          <button
            class="sc-btn sc-btn--sm"
            :disabled="busy"
            type="button"
            @click="addSnapshot"
          >
            创建快照
          </button>
        </span>
      </h3>
      <div v-if="snaps.length > 0" class="tb-scroll">
        <table class="sc-table">
          <thead>
            <tr>
              <th>名称</th>
              <th>说明</th>
              <th>创建时间</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in snaps" :key="s.name">
              <td class="sc-mono">{{ s.name }}</td>
              <td>{{ s.description || '无' }}</td>
              <td>{{ fmtUnix(s.created_at) }}</td>
              <td>
                <div class="tb-acts">
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="rollback(s)"
                  >
                    回滚
                  </button>
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="removeSnapshot(s)"
                  >
                    删除
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        还没有快照。改配置、升级软件之前打一个，出问题可以一键回到那一刻。
      </p>
    </div>

    <div v-if="caps.backup" class="tb-blk">
      <h3>
        备份
        <span>
          {{ backups.length }} 个
          <button
            class="sc-btn sc-btn--sm"
            :disabled="busy"
            type="button"
            @click="addBackup"
          >
            创建备份
          </button>
        </span>
      </h3>
      <div v-if="backups.length > 0" class="tb-scroll">
        <table class="sc-table">
          <thead>
            <tr>
              <th>创建时间</th>
              <th>大小</th>
              <th>备注</th>
              <th class="is-right">操作</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in backups" :key="b.id">
              <td>{{ fmtUnix(b.created_at) }}</td>
              <td>{{ fmtBytes(b.size_bytes) || '未知' }}</td>
              <td>{{ b.note || '无' }}</td>
              <td>
                <div class="tb-acts">
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="restore(b)"
                  >
                    恢复
                  </button>
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="removeBackup(b)"
                  >
                    删除
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        还没有备份。备份保存在另一套存储上，整机损坏时也能恢复。
      </p>
    </div>
  </div>
</template>
