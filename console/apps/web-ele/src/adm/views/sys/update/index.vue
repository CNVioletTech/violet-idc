<!-- 在线更新 -->
<template>
  <kit-page>
    <kit-card v-if="data && !data.enabled">
      <el-result icon="info" :title="$t('未配置更新服务器')">
        <template #sub-title>
          <div style="line-height: 1.9">
            {{ data.message }}<br />
            {{ $t('当前程序版本') }}{{ $t('：') }}<b>{{ versionLabel }}</b>
          </div>
        </template>
      </el-result>
    </kit-card>

    <template v-else-if="data">
      <kit-card :header="$t('版本信息')">
        <template #extra>
          <el-button size="small" :loading="checking" @click="load">
            {{ $t('检查更新') }}
          </el-button>
        </template>
        <el-descriptions :column="2" border>
          <el-descriptions-item :label="$t('当前版本')">
            <b>{{ versionLabel }}</b>
            <kit-text
              v-if="data.package"
              type="placeholder"
              size="xs"
              style="display: block"
            >
              {{ data.package }}
            </kit-text>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('更新通道')">
            <!-- 通道可在这里直接切，存库即生效；beta 会拿到还没进稳定版的功能，也更容易碰到问题 -->
            <el-select
              :model-value="data.channel"
              size="small"
              style="width: 120px"
              :loading="switching"
              @change="onChannelChange"
            >
              <el-option
                v-for="(label, key) in CHANNEL_LABELS"
                :key="key"
                :value="key"
                :label="$t(label)"
              />
            </el-select>
          </el-descriptions-item>
        </el-descriptions>

        <!-- 开发版不参与升级：dev 跟任何语义化版本比较都没有意义，
             而且开发机上的二进制不该被自动替换掉 -->
        <el-alert
          v-if="data.version === 'dev'"
          type="info"
          :closable="false"
          show-icon
          style="margin-top: 14px"
          :title="$t('开发版本不参与在线更新')"
        />

        <!-- 检查更新直接报错（连不上更新 / 授权服务器）：说出原因；
             下面的上次升级（回滚）、数据库备份照常能用，右上角「检查更新」能重试 -->
        <el-alert
          v-else-if="checkFailed"
          type="error"
          :closable="false"
          show-icon
          style="margin-top: 14px"
          :title="$t('检查更新失败')"
        >
          <div style="line-height: 1.8">
            {{ checkFailed }}<br />
            {{
              $t(
                '数据库备份、回滚照常可用；稍后点右上角「检查更新」重试。'
              )
            }}
          </div>
        </el-alert>

        <!-- 被更新服务器拒绝：说清楚是什么情况、该去哪儿办。
             没激活不是故障；领取 / 换绑 / 续费的地址由服务端给，不写死 -->
        <div v-else-if="checkError" class="up-reject">
          <img alt="" :src="art('icons-product-6')" />
          <div class="up-reject__main">
            <div class="up-reject__title">
              {{ rejectTitle }}
              <el-tag
                v-if="rejectKind === 'license_required'"
                type="info"
                size="small"
                effect="plain"
                >{{ $t('不是故障') }}</el-tag
              >
            </div>
            <div class="up-reject__text">{{ rejectText }}</div>
            <div
              v-if="checkError.message && rejectKind === 'other'"
              class="up-reject__text up-reject__muted"
            >
              {{ $t('更新服务器的说明') }}{{ $t('：') }}{{ checkError.message }}
            </div>
            <div class="up-reject__ops">
              <el-button
                v-if="rejectKind === 'service_expired' && renewUrl"
                type="primary"
                tag="a"
                :href="renewUrl"
                target="_blank"
                rel="noopener"
              >
                {{ $t('去续费') }}
              </el-button>
              <el-button
                v-else-if="
                  rejectKind !== 'service_expired' && checkError.claim_url
                "
                type="primary"
                tag="a"
                :href="checkError.claim_url"
                target="_blank"
                rel="noopener"
              >
                {{
                  rejectKind === 'domain_mismatch'
                    ? $t('去换绑授权')
                    : $t('去领免费授权码')
                }}
              </el-button>
              <el-button @click="goLicense">{{ $t('去系统授权') }}</el-button>
            </div>
          </div>
        </div>

        <template v-else-if="info?.has_update">
          <el-alert
            :type="
              info.security ? 'error' : info.blocked ? 'warning' : 'success'
            "
            :closable="false"
            show-icon
            style="margin-top: 14px"
          >
            <template #title>
              <el-tag
                v-if="info.security"
                type="danger"
                effect="dark"
                size="small"
                style="margin-right: 6px"
                >{{ $t('安全补发') }}</el-tag
              >
              {{ $t('发现新版本') }} <b>{{ info.version }}</b>
              <span v-if="info.package" style="margin-left: 6px; opacity: 0.75"
                >{{ $t('（') }}{{ info.package }}{{ $t('）') }}</span
              >
            </template>
            <div style="line-height: 1.8">
              <div v-if="info.security" style="font-weight: 600">
                {{ $t('这是一次安全补发，修复了安全问题，建议立即升级。') }}
              </div>
              <div v-if="info.blocked" style="margin-top: 6px">
                {{
                  $t('当前版本过低，需先升级到 {v} 或更高版本', {
                    v: info.min_version
                  })
                }}
                <kit-text type="placeholder" size="xs" style="display: block">
                  {{ $t('中间版本可能包含必须依次执行的数据迁移') }}
                </kit-text>
              </div>
            </div>
          </el-alert>

          <div style="margin-top: 14px">
            <el-button
              :type="info.security ? 'danger' : 'primary'"
              :disabled="info.blocked || running || restarting"
              :loading="running"
              @click="upgradeVisible = true"
            >
              {{ running ? $t('升级中…') : $t('立即升级') }}
            </el-button>
          </div>
        </template>

        <el-alert
          v-else
          type="success"
          :closable="false"
          show-icon
          style="margin-top: 14px"
          :title="$t('已是最新版本')"
        />
      </kit-card>

      <!-- 更新说明：和「新版本发布」弹窗同一个四块样式（admin/update/release-notes.vue）。
           有新版本时是要升的那一版的；已是最新时是通道里最新一版的——升级完最常问的就是
           "这版改了什么"。分隔线之后的历史收在「更早版本的更新说明」里，
           从弹窗点「查看完整更新日志」进来时直接展开。 -->
      <kit-card
        v-if="notesOf"
        id="update-log"
        :header="$t('更新日志') + ' ' + notesOf.version"
      >
        <template v-if="notesOf.published_at" #extra>
          <kit-text type="placeholder" size="sm">
            {{ $t('发布时间') }}{{ $t('：') }}{{ notesOf.published_at }}
          </kit-text>
        </template>
        <release-notes
          :notes="notesOf.notes"
          history
          :history-open="logOpen"
        />
      </kit-card>

      <!-- 升级完成后服务会自动重启：这里盯着版本号变化，变了就刷新页面数据，
           不需要管理员自己 F5 -->
      <kit-card v-if="restarting" :header="$t('服务重启中')">
        <div style="display: flex; align-items: center; gap: 10px">
          <el-icon class="is-loading"><Loading /></el-icon>
          <span>{{
            $t('新版本已就位，服务正在重启，通常 30 秒内完成，页面会自动刷新…')
          }}</span>
        </div>
      </kit-card>

      <!-- 进度。下载几百 MB 可能要几分钟，没有进度条的话
           管理员会以为卡死了然后去刷新页面 -->
      <kit-card v-if="running || progress.stage" :header="$t('升级进度')">
        <div style="margin-bottom: 8px">
          {{ phase === 'backup' ? $t('正在备份数据库…') : stageText }}
          <span
            v-if="progress.total > 0"
            style="margin-left: 8px; opacity: 0.75"
          >
            {{ humanSize(progress.downloaded) }} /
            {{ humanSize(progress.total) }}
          </span>
        </div>
        <el-progress
          :percentage="percent"
          :status="progress.stage === 'failed' ? 'exception' : undefined"
          :indeterminate="
            (progress.total <= 0 || phase === 'backup') && running
          "
        />
      </kit-card>

      <kit-card v-if="last?.at" :header="$t('上次升级')">
        <el-descriptions :column="2" border>
          <el-descriptions-item :label="$t('时间')">{{
            last.at
          }}</el-descriptions-item>
          <el-descriptions-item :label="$t('目标版本')">{{
            last.version || '-'
          }}</el-descriptions-item>
          <el-descriptions-item :label="$t('结果')">
            <el-tag :type="last.ok ? 'success' : 'danger'" size="small">
              {{ last.ok ? $t('成功') : $t('失败') }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('说明')">{{
            last.message
          }}</el-descriptions-item>
        </el-descriptions>

        <!-- 升级完成但还没重启：必须说清楚，否则管理员会以为升级没生效 -->
        <el-alert
          v-if="
            last.ok &&
            last.backup &&
            data.version !== last.version &&
            !restarting
          "
          type="warning"
          :closable="false"
          show-icon
          style="margin-top: 14px"
        >
          <template #title>{{ $t('需要重启服务才能生效') }}</template>
          <div style="line-height: 1.8">
            {{
              $t(
                '新版本已就位，但当前进程仍是旧版本。请通过 systemd / docker 等方式重启服务。'
              )
            }}
            <br />
            {{ $t('若新版本启动失败，可点击下方按钮回滚。') }}
          </div>
        </el-alert>
        <div v-if="last.backup" style="margin-top: 12px">
          <!-- 跨版本（2.6 回到 2.5.x）不能只换程序：旧版一起来就会执行新版留下的任务，
               要先停服务、照升级说明跑回滚 SQL 再换程序（后端会拒绝，报错原样显示） -->
          <el-popconfirm
            :title="
              $t('确认回滚到升级前的版本？') +
              ' ' +
              $t(
                '跨版本回滚（如从 2.6 回到 2.5）要先照升级说明跑回滚 SQL，再手工换程序，不能在这里一键回滚。'
              )
            "
            width="320"
            @confirm="doRollback"
          >
            <template #reference>
              <el-button type="danger" plain :disabled="running">
                {{ $t('回滚') }}
              </el-button>
            </template>
          </el-popconfirm>
        </div>
      </kit-card>
      <!-- 数据库备份：手动一键备份，也是升级前自动备份的落脚点 -->
      <kit-card :header="$t('数据库备份')">
        <template #extra>
          <div style="display: flex; gap: 10px; align-items: center">
            <el-checkbox
              v-if="backups?.oss_available"
              v-model="backupToOss"
              size="small"
            >
              {{ $t('同时上传到对象存储') }}
            </el-checkbox>
            <el-button
              size="small"
              type="primary"
              :loading="backingUp"
              :disabled="running || !backups?.pg_dump_available"
              @click="doBackup"
            >
              {{ backingUp ? $t('备份中…') : $t('立即备份') }}
            </el-button>
          </div>
        </template>
        <kit-text
          type="placeholder"
          size="sm"
          style="display: block; margin-bottom: 10px"
        >
          {{
            $t(
              'pg_dump 导出为 .sql.gz，用任意 psql 即可恢复；文件存放在服务器数据目录'
            )
          }}
          <code v-if="backups?.dir">{{ backups.dir }}</code>
        </kit-text>
        <!-- 勾了「同时上传到对象存储」会把整站数据传出去：传到哪、谁能下，要写在勾选框旁边 -->
        <kit-text
          v-if="backups?.oss_available"
          type="placeholder"
          size="sm"
          style="display: block; margin-bottom: 10px"
        >
          {{ $t('同时上传到对象存储') }}{{ $t('：') }}{{ $t(OSS_BACKUP_NOTE) }}
        </kit-text>
        <el-table
          :data="backups?.list ?? []"
          size="small"
          border
          v-loading="backupsLoading"
        >
          <el-table-column
            prop="name"
            :label="$t('文件')"
            min-width="300"
            show-overflow-tooltip
          />
          <el-table-column :label="$t('大小')" width="100">
            <template #default="{ row }">{{ humanSize(row.size) }}</template>
          </el-table-column>
          <el-table-column prop="created_at" :label="$t('时间')" width="160" />
          <el-table-column prop="version" :label="$t('版本')" width="90" />
          <el-table-column :label="$t('来源')" width="110">
            <template #default="{ row }">
              <el-tag
                size="small"
                :type="row.reason === 'pre-upgrade' ? 'warning' : 'info'"
              >
                {{
                  row.reason === 'pre-upgrade' ? $t('升级前自动') : $t('手动')
                }}
              </el-tag>
            </template>
          </el-table-column>
          <el-table-column :label="$t('对象存储')" width="150">
            <template #default="{ row }">
              <!-- 旧版本传的那些没设成私有：标出来，提醒到对象存储控制台处理 -->
              <el-tooltip
                v-if="backupOssState(row) === 'public'"
                placement="top"
                :content="
                  $t(
                    '这份备份是旧版本上传的，没有设成私有。请到对象存储控制台，把它删掉或改成「私有」。已经处理过的可以忽略。'
                  )
                "
              >
                <el-link
                  type="warning"
                  :href="backupOssDownloadUrl(row.name)"
                  target="_blank"
                  :underline="false"
                >
                  {{ $t('已上传 · 未设私有') }}
                </el-link>
              </el-tooltip>
              <el-link
                v-else-if="backupOssState(row) === 'private'"
                type="primary"
                :href="backupOssDownloadUrl(row.name)"
                target="_blank"
                :underline="false"
              >
                {{ $t('已上传') }}
              </el-link>
              <span v-else>-</span>
            </template>
          </el-table-column>
          <el-table-column :label="$t('操作')" width="130" fixed="right">
            <template #default="{ row }">
              <el-link
                type="primary"
                :href="backupDownloadUrl(row.name)"
                :underline="false"
              >
                {{ $t('下载') }}
              </el-link>
              <el-divider direction="vertical" />
              <el-popconfirm
                :title="
                  row.oss_url
                    ? $t(
                        '确认删除该备份？对象存储上的那份不会一起删，要到对象存储控制台删。'
                      )
                    : $t('确认删除该备份？')
                "
                :width="row.oss_url ? 280 : 200"
                @confirm="doDeleteBackup(row)"
              >
                <template #reference>
                  <el-link type="danger" :underline="false">{{
                    $t('删除')
                  }}</el-link>
                </template>
              </el-popconfirm>
            </template>
          </el-table-column>
        </el-table>
      </kit-card>
    </template>

    <kit-card v-else v-loading="checking" style="min-height: 200px" />

    <!-- 升级确认：备份默认勾上。升级本身不动数据库，但新版本启动时的迁移会 -->
    <el-dialog v-model="upgradeVisible" :title="$t('确认升级')" width="480px">
      <div style="line-height: 1.9">
        {{ $t('将下载新版本并替换程序文件，完成后服务自动重启（约 30 秒）。') }}
      </div>
      <div style="margin-top: 12px">
        <el-checkbox
          v-model="backupBeforeUpgrade"
          :disabled="!backups?.pg_dump_available"
        >
          {{ $t('升级前自动备份数据库（推荐）') }}
        </el-checkbox>
        <kit-text
          v-if="backups && !backups.pg_dump_available"
          type="placeholder"
          size="xs"
          style="display: block"
        >
          {{ $t('当前环境缺少 pg_dump，本次无法自动备份') }}
        </kit-text>
      </div>
      <div v-if="backups?.oss_available" style="margin-top: 4px">
        <el-checkbox v-model="backupToOss" :disabled="!backupBeforeUpgrade">
          {{ $t('备份同时上传到对象存储') }}
        </el-checkbox>
        <kit-text type="placeholder" size="xs" style="display: block">
          {{ $t(OSS_BACKUP_NOTE) }}
        </kit-text>
      </div>
      <template #footer>
        <el-button @click="upgradeVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" @click="confirmStart">{{
          $t('开始升级')
        }}</el-button>
      </template>
    </el-dialog>
  </kit-page>
</template>

<script setup lang="ts">
  import { ElLoading, ElMessageBox } from 'element-plus';
  import {
    ref,
    computed,
    nextTick,
    onMounted,
    onBeforeUnmount,
    watch
  } from 'vue';
  import { useRouter } from 'vue-router';
  import { art, useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { takeUpdateIntent, updateIntent } from '#/admin/update/notice';
  import ReleaseNotes from '#/admin/update/release-notes.vue';
  import { edition, loadEdition } from '#/console/edition';
  import { LICENSE_PATH } from '@/utils/license-state';
  import { Loading } from '@element-plus/icons-vue';
  import {
    listBackups,
    createBackup,
    deleteBackup,
    backupDownloadUrl,
    backupOssDownloadUrl,
    backupOssState,
    type BackupList,
    type BackupItem
  } from '@/api/smart/backup';
  import { useUpdateStore } from '@/store/modules/update';
  import { getServerBuild } from '@/api/smart/update';
  import { serviceExpiredText } from '@/api/smart/service';
  import {
    updateRejectKind,
    updateRenewUrl
  } from '@/api/smart/update-reject';
  import {
    checkUpdate,
    setUpdateChannel,
    CHANNEL_LABELS,
    getUpdateProgress,
    startUpdate,
    rollbackUpdate,
    humanSize,
    type UpdateCheck,
    type UpdateProgress,
    type UpdateResult
  } from '@/api/smart/update';

  defineOptions({ name: 'SysUpdate' });

  const { t } = useI18n();
  const updateStore = useUpdateStore();

  const data = ref<UpdateCheck | null>(null);
  const checking = ref(true);
  /**
   * 检查更新失败的原因（连不上更新 / 授权服务器时后端直接报错）。
   * 一次都没检查成功过时，页面照样画出来（版本号从 /site/version 取），不然只剩一张空卡片，
   * 连「检查更新」重试、上次升级的回滚、数据库备份都没有了
   */
  const checkFailed = ref('');
  const switching = ref(false);

  /** 切通道：存库即生效，然后按新通道重新检查一次 */
  const onChannelChange = async (ch: 'stable' | 'beta') => {
    switching.value = true;
    try {
      const r = await setUpdateChannel(ch);
      KitMessage.success(t('已切换到{v1}', { v1: t(r.label) }));
      await load();
    } catch (e: any) {
      KitMessage.error(e?.message || t('切换失败'));
    } finally {
      switching.value = false;
    }
  };
  const running = ref(false);
  const progress = ref<UpdateProgress>({
    total: 0,
    downloaded: 0,
    stage: '',
    message: ''
  });
  const last = ref<UpdateResult | null>(null);
  const phase = ref<string>('');
  const restarting = ref(false);
  const upgradeVisible = ref(false);
  const backupBeforeUpgrade = ref(true);
  const backupToOss = ref(false);
  /** 两处「上传到对象存储」勾选框旁边的说明（手动备份、升级前备份） */
  const OSS_BACKUP_NOTE =
    '备份里是整站数据，包括客户资料和各种密钥。上传的这份会设成私有，只有登录后台才能下载；请确认这个对象存储账号只有自己人能用。';
  const backups = ref<BackupList | null>(null);
  const backupsLoading = ref(false);
  const backingUp = ref(false);

  const router = useRouter();
  const info = computed(() => data.value?.info);
  /** 「更新日志」卡片显示哪一版的说明：有新版本时是要升的那一版，否则是通道里最新的一版 */
  const notesOf = computed(() =>
    info.value?.has_update ? info.value : (data.value?.latest ?? null)
  );
  /** 更新日志里的历史是不是展开的（从弹窗点「查看完整更新日志」进来时展开） */
  const logOpen = ref(false);
  /** 界面上的版本号一律用后端给的 version_label */
  const versionLabel = computed(
    () =>
      data.value?.version_label ||
      edition.versionLabel ||
      data.value?.version ||
      ''
  );
  /** 被更新服务器拒绝（info 为 null 时才有）：没激活、授权不对、售后服务到期…… */
  const checkError = computed(() =>
    data.value?.info ? null : (data.value?.error ?? null)
  );
  const rejectKind = computed(() => updateRejectKind(checkError.value));
  const renewUrl = computed(() => updateRenewUrl(checkError.value));
  const rejectTitle = computed(() => {
    const e = checkError.value;
    if (!e) return '';
    if (rejectKind.value === 'license_required')
      return t('在线更新需要授权码，免费的社区授权码就行');
    if (rejectKind.value === 'service_expired') return t('售后服务已到期');
    if (rejectKind.value === 'domain_mismatch')
      return t('授权绑定的是 {d}', { d: e.licensed_domain || '-' });
    return t('授权不可用，在线更新已关闭');
  });
  const rejectText = computed(() => {
    const e = checkError.value;
    if (!e) return '';
    if (rejectKind.value === 'license_required')
      return t(
        '未激活不是故障：不领授权也能使用全部功能。领一份免费的社区授权码，在「系统授权」里激活后，就能在这里在线更新。'
      );
    // 更新服务器既然回了 service_expired，就是不能在线更新——不管 service 里怎么写都按「不能」说
    if (rejectKind.value === 'service_expired')
      return (
        serviceExpiredText(
          e.service ? { ...e.service, can_update: false } : null
        ) + t('续费后自动恢复，不用重新激活。')
      );
    if (rejectKind.value === 'domain_mismatch')
      return t(
        '本站的域名和授权绑定的不一致。到授权领取页换绑成本站域名，或者把配置文件里的 APP_LICENSE_DOMAIN 改成授权绑定的域名。'
      );
    return t(
      '网站功能照常使用，只是暂时不能在线更新。到「系统授权」里看授权状态，或者换一个授权码。'
    );
  });
  const goLicense = () => router.push(LICENSE_PATH);
  /** 当前程序：版本号加包名。升级后靠它变没变判断新程序上线了没有 */
  const currentBuild = () =>
    `${data.value?.version ?? ''}|${data.value?.package || ''}`;
  const percent = computed(() => {
    const p = progress.value;
    if (p.stage === 'done') return 100;
    if (p.total <= 0) return 0;
    return Math.min(100, Math.round((p.downloaded / p.total) * 100));
  });
  const stageText = computed(
    () =>
      ({
        downloading: t('正在下载升级包'),
        verifying: t('正在校验完整性'),
        done: t('已完成'),
        failed:
          t('失败') +
          (progress.value.message ? t('：') + progress.value.message : '')
      })[progress.value.stage] ?? ''
  );

  let timer: number | undefined;

  const load = () => {
    checking.value = true;
    return checkUpdate()
      .then((d) => {
        checkFailed.value = '';
        data.value = d;
        running.value = !!d.running;
        if (d.last?.at) last.value = d.last;
        if (running.value) startPolling();
        // 后端的角标缓存已随这次检查更新，让菜单角标同步
        updateStore.refresh();
      })
      .catch(async (e: Error) => {
        KitMessage.error(e.message);
        // 以前检查成功过的：照旧留着上次的结果
        if (data.value && !checkFailed.value) return;
        checkFailed.value = e.message || t('检查更新失败');
        // 上次升级（回滚要用）、是不是正在升级：问本机的进度接口，不经过更新服务器
        const [, p] = await Promise.all([
          loadEdition(),
          getUpdateProgress().catch(() => null)
        ]);
        data.value = {
          enabled: true,
          info: null,
          package: edition.packageName,
          running: !!p?.running,
          version: edition.version,
          version_label: edition.versionLabel
        };
        running.value = !!p?.running;
        if (p?.last?.at) last.value = p.last;
        if (running.value) startPolling();
      })
      .finally(() => (checking.value = false));
  };

  const poll = () =>
    getUpdateProgress()
      .then((d) => {
        progress.value = d.progress;
        phase.value = d.phase ?? '';
        if (d.last?.at) last.value = d.last;
        if (!d.running) {
          running.value = false;
          stopPolling();
          loadBackups();
          // 升级成功 → 服务会自己重启，盯着版本号变化；失败 → 直接刷新看结果
          if (d.last?.ok && d.last.version) {
            waitForRestart(currentBuild());
          } else {
            load();
          }
        }
      })
      .catch(() => {
        // 轮询失败不弹错。升级过程中服务可能短暂不可用，
        // 每秒弹一个红叉只会淹没真正的信息。
      });

  const startPolling = () => {
    stopPolling();
    // 1 秒一次：下载几百 MB 时进度变化足够快，再密就是白耗请求
    timer = window.setInterval(poll, 1000);
  };
  const stopPolling = () => {
    if (timer) {
      window.clearInterval(timer);
      timer = void 0;
    }
  };

  /**
   * 等新进程上线，然后**整页刷新**。
   *
   * 升级后二进制里的前端分块文件名全变了，这个页面自己还是旧构建：
   * 只刷新数据不刷新页面，接下来点任何菜单都会按旧文件名取分块、404、
   * 跳转静默失败。所以版本号一变就 location.reload()，并且在等待期间
   * 用全屏遮罩把页面锁住，免得用户在这几十秒里点菜单撞上这个坑。
   *
   * 问的是公开的 /site/version（极轻、无缓存），不是 update/check：
   * 后者要去问更新服务器，重启后头几次可能失败或很慢。
   * 5 分钟还没变说明重启卡住了，解锁并提示看服务日志。
   */
  let restartTimer: number | undefined;
  const waitForRestart = (fromBuild: string) => {
    restarting.value = true;
    // 标记本页已过期：万一遮罩没挡住（比如浏览器前进后退），
    // 路由守卫也会改走整页跳转（见 router/index.ts）
    updateStore.stale = true;
    const mask = ElLoading.service({
      lock: true,
      fullscreen: true,
      text: t('新版本已就位，服务正在重启，完成后页面会自动刷新…')
    });
    const startedAt = Date.now();
    const stop = () => {
      restarting.value = false;
      mask.close();
      if (restartTimer) window.clearInterval(restartTimer);
      restartTimer = void 0;
    };
    restartTimer = window.setInterval(() => {
      getServerBuild()
        .then(({ build, version: v }) => {
          // 版本号或包名变了就是新程序上线了
          if (v && build !== fromBuild) {
            if (restartTimer) window.clearInterval(restartTimer);
            restartTimer = void 0;
            mask.setText(t('已升级到 {v}，正在刷新页面…', { v }));
            // 带上当前地址整页刷新，回到这一页看更新记录
            window.location.reload();
          } else if (Date.now() - startedAt > 5 * 60 * 1000) {
            stop();
            updateStore.stale = false;
            KitMessage.warning(t('服务重启超时，请检查服务日志'));
            load();
          }
        })
        .catch(() => {
          /* 重启期间接口不可用是正常的 */
        });
    }, 2000);
  };

  const confirmStart = () => {
    upgradeVisible.value = false;
    running.value = true;
    phase.value = backupBeforeUpgrade.value ? 'backup' : 'download';
    progress.value = { total: 0, downloaded: 0, stage: '', message: '' };
    startUpdate({
      backup: backupBeforeUpgrade.value,
      upload_oss: backupBeforeUpgrade.value && backupToOss.value
    })
      .then(() => startPolling())
      .catch((e: Error) => {
        running.value = false;
        if (e?.message) KitMessage.error(e.message);
      });
  };

  // ---- 备份 ----
  const loadBackups = () => {
    backupsLoading.value = true;
    return listBackups()
      .then((d) => {
        backups.value = d;
        if (!d.pg_dump_available) backupBeforeUpgrade.value = false;
      })
      .catch(() => {
        /* 备份列表拉不到不影响升级功能 */
      })
      .finally(() => (backupsLoading.value = false));
  };
  const doBackup = () => {
    backingUp.value = true;
    createBackup(backupToOss.value)
      .then((d) => {
        if (d.warning) KitMessage.warning(d.warning);
        else KitMessage.success(t('备份完成：{n}', { n: d.item.name }));
        loadBackups();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (backingUp.value = false));
  };
  const doDeleteBackup = (row: BackupItem) =>
    deleteBackup(row.name)
      .then(() => {
        KitMessage.success(t('已删除'));
        loadBackups();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  const doRollback = () =>
    rollbackUpdate()
      .then(() => {
        KitMessage.success(t('已回滚，服务正在重启'));
        waitForRestart(currentBuild());
      })
      .catch((e: Error) => {
        // 后端拒绝（跨版本回滚要先跑回滚 SQL、正在升级、没有备份）：原话放进弹框，看完点了才关，
        // 不用一闪而过的提示——跨版本那句是要照着做的步骤
        ElMessageBox.alert(e?.message || t('回滚失败'), t('没有回滚'), {
          confirmButtonText: t('知道了'),
          type: 'error'
        }).catch(() => undefined);
      });

  /** 现在能不能点「立即升级」：和上面那个按钮的判断一样 */
  const canUpgradeNow = computed(
    () =>
      !!info.value?.has_update &&
      !info.value.blocked &&
      !checkError.value &&
      !running.value &&
      !restarting.value
  );

  /**
   * 从「新版本发布」弹窗点进来（admin/update/notice-host.vue，交代的事在 updateIntent 里，取一次就清掉）：
   *  - upgrade：检查完直接弹出下面原来的「确认升级」。升级会重启服务，确认这一步不能省；
   *    版本过低、正在升级这些情况照页面自己的判断，不弹；更新日志里的历史也展开——
   *    跨版本升级（2.5.x 直接升 2.6.0.1）时中间版本的升级注意事项在历史里，收着就看不到；
   *  - log：把更新日志里的历史展开，滚到那里。
   */
  const takeIntent = async () => {
    const intent = takeUpdateIntent();
    if (intent === 'upgrade') logOpen.value = true;
    if (intent === 'upgrade' && canUpgradeNow.value) upgradeVisible.value = true;
    if (intent === 'log') {
      logOpen.value = true;
      await nextTick();
      document
        .querySelector('#update-log')
        ?.scrollIntoView?.({ behavior: 'smooth', block: 'start' });
    }
  };
  // 这一页的页签开着（页面不会重新挂载）时从弹窗点进来：重新检查一次再处理
  watch(updateIntent, (v) => {
    if (v) load().then(takeIntent);
  });

  onMounted(async () => {
    loadEdition();
    // 备份列表也等一下：确认框里「升级前自动备份」能不能勾要看它
    await Promise.all([load(), loadBackups()]);
    takeIntent();
  });
  onBeforeUnmount(() => {
    stopPolling();
    if (restartTimer) window.clearInterval(restartTimer);
  });
</script>

<style scoped>
  /* 被更新服务器拒绝时的说明卡：左边配图，右边原因和去处 */
  .up-reject {
    display: flex;
    gap: 16px;
    align-items: flex-start;
    padding: 16px 18px;
    margin-top: 14px;
    background: linear-gradient(
      100deg,
      var(--el-fill-color-lighter) 0 60%,
      var(--el-color-primary-light-9) 100%
    );
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 8px;
  }
  .up-reject > img {
    flex: none;
    width: 56px;
    height: 56px;
    object-fit: contain;
  }
  .up-reject__main {
    flex: 1;
    min-width: 0;
  }
  .up-reject__title {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    font-size: 15px;
    font-weight: 600;
    line-height: 1.6;
  }
  .up-reject__text {
    margin-top: 4px;
    font-size: 13px;
    line-height: 1.8;
    color: var(--el-text-color-regular);
  }
  .up-reject__muted {
    color: var(--el-text-color-secondary);
  }
  .up-reject__ops {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 12px;
  }
  .up-reject__ops .el-button + .el-button {
    margin-left: 0;
  }
</style>
