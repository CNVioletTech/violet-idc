<script lang="ts" setup>
import type { Backup, Capabilities, Snapshot } from '#/api/instance';

import { computed, onDeactivated, onMounted, reactive, ref } from 'vue';

import { ElDialog, ElMessage, ElMessageBox } from 'element-plus';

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
import { t } from '#/console/i18n';

import { CUSTOMER_NOTE_MAX, fmtBytes, fmtUnix, noteLength } from './shared';

/**
 * 快照与备份。驱动只支持其中一种时，只显示那一块。
 *
 * #110 B1：上游给了磁盘名才多一列「磁盘」；后端说现在不能新建（老魔方财务拿不到磁盘 id）时，
 * 「创建」按钮置灰、写上原因，列表、回滚、删除照常。创建快照带「说明」，渠道支持时创建备份带「备注」。
 */
const props = defineProps<{ caps: Capabilities; id: number; name: string }>();
const emit = defineEmits<{ changed: [] }>();

const snaps = ref<Snapshot[]>([]);
const backups = ref<Backup[]>([]);
/** 现在能不能新建、不能的原因 */
const snapNew = reactive({ hint: '', ok: true });
const backupNew = reactive({ hint: '', ok: true });
const loading = ref(true);
const busy = ref(false);
const snapDisk = computed(() => snaps.value.some((s) => s.disk));
const backupDisk = computed(() => backups.value.some((b) => b.disk));

const NONE = { can_create: true, create_hint: '', list: [] };

async function load() {
  loading.value = true;
  const [s, b] = await Promise.allSettled([
    props.caps.snapshot ? listSnapshots(props.id) : Promise.resolve(NONE),
    props.caps.backup ? listBackups(props.id) : Promise.resolve(NONE),
  ]);
  const sv = s.status === 'fulfilled' ? s.value : NONE;
  const bv = b.status === 'fulfilled' ? b.value : NONE;
  snaps.value = sv.list as Snapshot[];
  backups.value = bv.list as Backup[];
  // 老后端没有 can_create：当能建
  Object.assign(snapNew, {
    hint: sv.create_hint ?? '',
    ok: sv.can_create !== false,
  });
  Object.assign(backupNew, {
    hint: bv.create_hint ?? '',
    ok: bv.can_create !== false,
  });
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
      cancelButtonText: t('取消'),
      confirmButtonText: ok,
      type: 'warning',
    });
    return true;
  } catch {
    return false;
  }
}

/**
 * 快照名（#110 S5，和后端 vmops.snapNameRe、接口约定一致）：字母或数字开头，
 * 只能用字母、数字、下划线、点和连字符，最长 64 个字符
 */
const SNAP_NAME = /^[A-Z0-9][\w.-]{0,63}$/i;

/* 创建快照：名称（必填）+ 说明（选填） */
const snapDialog = ref(false);
const snapForm = reactive({ description: '', name: '' });
const snapError = ref('');

function addSnapshot() {
  if (!snapNew.ok) return;
  Object.assign(snapForm, { description: '', name: '' });
  snapError.value = '';
  snapDialog.value = true;
}

async function submitSnapshot() {
  const name = snapForm.name.trim();
  const description = snapForm.description.trim();
  if (!SNAP_NAME.test(name)) {
    snapError.value = t('名字不符合要求');
    return;
  }
  if (noteLength(description) > CUSTOMER_NOTE_MAX) {
    snapError.value = t('说明最多 {n} 个字', { n: CUSTOMER_NOTE_MAX });
    return;
  }
  snapError.value = '';
  snapDialog.value = false;
  await run(
    () => createSnapshot(props.id, name, description),
    t('已开始创建快照'),
  );
}

async function rollback(s: Snapshot) {
  const ok = await confirm(
    t('回滚到快照「{name}」后，这之后写入磁盘的数据都会丢失，实例会重启。', {
      name: s.name,
    }),
    t('回滚快照'),
    t('回滚'),
  );
  if (ok) await run(() => rollbackSnapshot(props.id, s.name), t('已开始回滚'));
}

async function removeSnapshot(s: Snapshot) {
  if (
    await confirm(
      t('删除快照「{name}」？删除后不能恢复。', { name: s.name }),
      t('删除快照'),
      t('删除'),
    )
  )
    await run(() => deleteSnapshot(props.id, s.name), t('快照已删除'));
}

const BACKUP_TIP = '备份整台实例需要几分钟到几十分钟，期间实例可以正常使用。';

/** 创建备份：渠道支持备注时（caps.backup_note）顺带填个备注，不支持的照旧只确认 */
async function addBackup() {
  if (!backupNew.ok) return;
  if (!props.caps.backup_note) {
    const ok = await confirm(t(BACKUP_TIP), t('创建备份'), t('创建'));
    if (ok) await run(() => createBackup(props.id), t('已开始创建备份'));
    return;
  }
  let note: string;
  try {
    const r = await ElMessageBox.prompt(
      t(
        '备份整台实例需要几分钟到几十分钟，期间实例可以正常使用。可以写个备注，方便以后认出这份备份（选填，最多 {n} 个字）。',
        { n: CUSTOMER_NOTE_MAX },
      ),
      t('创建备份'),
      {
        cancelButtonText: t('取消'),
        confirmButtonText: t('创建'),
        inputPlaceholder: t('例如：升级前'),
        inputValidator: (v) =>
          noteLength(v ?? '') <= CUSTOMER_NOTE_MAX ||
          t('备注最多 {n} 个字', { n: CUSTOMER_NOTE_MAX }),
      },
    );
    note = String(r.value ?? '').trim();
  } catch {
    return;
  }
  await run(() => createBackup(props.id, note), t('已开始创建备份'));
}

async function restore(b: Backup) {
  const ok = await confirm(
    t('恢复到 {time} 的备份后，当前磁盘上的数据会被覆盖，实例会重启。', {
      time: fmtUnix(b.created_at),
    }),
    t('恢复备份'),
    t('恢复'),
  );
  if (ok) await run(() => restoreBackup(props.id, b.id), t('已开始恢复'));
}

async function removeBackup(b: Backup) {
  const ok = await confirm(
    t('删除 {time} 的备份？删除后不能恢复。', { time: fmtUnix(b.created_at) }),
    t('删除备份'),
    t('删除'),
  );
  if (ok) await run(() => deleteBackup(props.id, b.id), t('备份已删除'));
}

onMounted(load);
// 详情页开着页签缓存：弹窗挂在 body 上，页面被切到后台时收起来，不然会盖在别的页面上
onDeactivated(() => {
  snapDialog.value = false;
});
</script>

<template>
  <div v-loading="loading">
    <div v-if="caps.snapshot" class="tb-blk">
      <h3>
        {{ t('快照') }}
        <span>
          {{ t('{n} 个', { n: snaps.length }) }}
          <em v-if="!snapNew.ok && snapNew.hint" class="sb-hint">{{
            snapNew.hint
          }}</em>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="busy || !snapNew.ok"
            :title="snapNew.ok ? undefined : snapNew.hint || undefined"
            type="button"
            @click="addSnapshot"
          >
            {{ t('创建快照') }}
          </button>
        </span>
      </h3>
      <div v-if="snaps.length > 0" class="tb-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('名称') }}</th>
              <th>{{ t('说明') }}</th>
              <th v-if="snapDisk">{{ t('磁盘') }}</th>
              <th>{{ t('创建时间') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="s in snaps" :key="s.name">
              <td class="sc-mono c-main">{{ s.name }}</td>
              <td :data-label="t('说明')">
                <span>{{ s.description || '—' }}</span>
              </td>
              <td v-if="snapDisk" :data-label="t('磁盘')">
                <span>{{ s.disk || '—' }}</span>
              </td>
              <td :data-label="t('创建时间')">
                <span>{{ fmtUnix(s.created_at) }}</span>
              </td>
              <td class="c-ops">
                <div class="tb-acts">
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="rollback(s)"
                  >
                    {{ t('回滚') }}
                  </button>
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="removeSnapshot(s)"
                  >
                    {{ t('删除') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{
          t(
            '还没有快照。改配置、升级软件之前打一个，出问题可以一键回到那一刻。',
          )
        }}
      </p>
    </div>

    <div v-if="caps.backup" class="tb-blk">
      <h3>
        {{ t('备份') }}
        <span>
          {{ t('{n} 个', { n: backups.length }) }}
          <em v-if="!backupNew.ok && backupNew.hint" class="sb-hint">{{
            backupNew.hint
          }}</em>
          <button
            class="sc-btn sc-btn--sm"
            :disabled="busy || !backupNew.ok"
            :title="backupNew.ok ? undefined : backupNew.hint || undefined"
            type="button"
            @click="addBackup"
          >
            {{ t('创建备份') }}
          </button>
        </span>
      </h3>
      <div v-if="backups.length > 0" class="tb-scroll">
        <table class="sc-table sc-cards">
          <thead>
            <tr>
              <th>{{ t('创建时间') }}</th>
              <th>{{ t('大小') }}</th>
              <th v-if="backupDisk">{{ t('磁盘') }}</th>
              <th>{{ t('备注') }}</th>
              <th class="is-right">{{ t('操作') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in backups" :key="b.id">
              <td class="c-main">{{ fmtUnix(b.created_at) }}</td>
              <td :data-label="t('大小')">
                <span>{{ fmtBytes(b.size_bytes) || '—' }}</span>
              </td>
              <td v-if="backupDisk" :data-label="t('磁盘')">
                <span>{{ b.disk || '—' }}</span>
              </td>
              <td :data-label="t('备注')">
                <span>{{ b.note || '—' }}</span>
              </td>
              <td class="c-ops">
                <div class="tb-acts">
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="restore(b)"
                  >
                    {{ t('恢复') }}
                  </button>
                  <button
                    class="sc-link"
                    :disabled="busy"
                    type="button"
                    @click="removeBackup(b)"
                  >
                    {{ t('删除') }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <p v-else-if="!loading" class="tb-none">
        {{ t('还没有备份。备份保存在另一套存储上，整机损坏时也能恢复。') }}
      </p>
    </div>

    <ElDialog
      v-model="snapDialog"
      append-to-body
      :title="t('创建快照')"
      width="460px"
    >
      <form class="sb" @submit.prevent="submitSnapshot">
        <p class="sc-muted sc-small">
          {{
            t(
              '给快照起个名字：字母或数字开头，只能用字母、数字、下划线、点和连字符，最长 64 个字符。',
            )
          }}
        </p>
        <label class="sb-row">
          <span>{{ t('名称') }}</span>
          <input
            v-model="snapForm.name"
            class="fm-input"
            maxlength="64"
            :placeholder="t('例如 before-upgrade')"
          />
        </label>
        <label class="sb-row">
          <span>{{ t('说明') }}</span>
          <input
            v-model="snapForm.description"
            class="fm-input"
            :placeholder="t('例如：升级 nginx 之前')"
          />
          <!-- 选填、字数上限写在输入框下面：原来整句放在输入框的灰字里，手机上一行放不下被截断 -->
          <small class="sc-muted sb-tip">{{
            t('选填，最多 {n} 个字', { n: CUSTOMER_NOTE_MAX })
          }}</small>
        </label>
        <p v-if="snapError" class="sb-err">{{ snapError }}</p>
        <div class="sb-foot">
          <button class="sc-btn" type="button" @click="snapDialog = false">
            {{ t('取消') }}
          </button>
          <button class="sc-btn sc-btn--pri" :disabled="busy" type="submit">
            {{ t('创建') }}
          </button>
        </div>
      </form>
    </ElDialog>
  </div>
</template>

<style scoped>
/* 不能新建时的原因（#110 B1） */
.sb-hint {
  font-style: normal;
  color: var(--sc-warn);
}

.sb {
  font-size: 14px;
}

.sb-row {
  display: grid;
  grid-template-columns: 56px minmax(0, 1fr);
  gap: 12px;
  align-items: center;
  margin-top: 14px;
}

/* 英文标签比中文长（Description） */
:global(html[lang^='en'] .sb-row) {
  grid-template-columns: 96px minmax(0, 1fr);
}

.sb-row > span {
  color: var(--sc-text);
}

/* 输入框下面的小字说明：和输入框左边对齐 */
.sb-tip {
  grid-column: 2;
  margin-top: -8px;
  font-size: 12px;
}

.sb-err {
  margin-top: 10px;
  font-size: 13px;
  color: #ff4d4f;
}

.sb-foot {
  display: flex;
  gap: 8px;
  justify-content: flex-end;
  margin-top: 20px;
}

@media (width <= 640px) {
  /* 标题一行放不下「N 个 + 原因 + 按钮」：折行 */
  .tb-blk > h3 {
    flex-wrap: wrap;
  }

  .tb-blk > h3 > span {
    flex-wrap: wrap;
  }

  .sb-row,
  :global(html[lang^='en'] .sb-row) {
    grid-template-columns: 1fr;
    gap: 4px;
  }

  .sb-tip {
    grid-column: 1;
    margin-top: 0;
  }
}
</style>
