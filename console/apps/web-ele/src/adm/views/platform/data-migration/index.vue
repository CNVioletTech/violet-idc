<!--
  数据迁移：把魔方财务 3.x / 魔方业务管理系统 v10 的数据库备份导进本系统。

  一次导入是一条任务，四步走：探测（认来源、数表）→ 预演（不写库出报告）→ 执行 → 需要时撤回。
  备份文件两种来路：页面分片上传（切成 3 MiB 顺序传，绕过 4 MiB 请求体上限，几 GB 也行），
  或放到服务器本地存储的 migrations/ 目录后从下拉框选。所有写入都登记在 migration_links，
  重跑只补缺，撤回按任务删本批新建的行。
-->
<template>
  <kit-page>
    <template #actions>
      <el-button @click="load">{{ $t('刷新') }}</el-button>
      <el-button type="primary" @click="openCreate">{{
        $t('新建迁移任务')
      }}</el-button>
    </template>
    <kit-card>
      <div class="toolbar">
        <kit-text type="secondary" size="xs">
          {{ $t('备份目录') }}：<code>{{ backupDir || '…' }}</code>
          {{ $t('（把 .sql / .sql.gz / .zip / .tar.gz 放进去后点「新建」）') }}
        </kit-text>
      </div>

      <el-table :data="jobs" v-loading="loading" border row-key="id">
        <el-table-column label="#" prop="id" width="70" />
        <el-table-column :label="$t('来源')" min-width="200">
          <template #default="{ row }">
            <div>{{
              row.source_label || systemLabel(row.source_system) || $t('未探测')
            }}</div>
            <kit-text type="placeholder" size="xs">{{
              fileName(row.source_path)
            }}</kit-text>
          </template>
        </el-table-column>
        <el-table-column :label="$t('状态')" width="150">
          <template #default="{ row }">
            <el-tag :type="statusTag(row.status)" size="small">{{
              statusText(row.status)
            }}</el-tag>
            <kit-text
              v-if="isBusy(row.status) && row.progress?.stage"
              type="placeholder"
              size="xs"
            >
              {{ row.progress.stage }} {{ row.progress.done }}/{{
                row.progress.total
              }}
            </kit-text>
          </template>
        </el-table-column>
        <el-table-column :label="$t('结果')" min-width="260">
          <template #default="{ row }">
            <template v-if="row.report?.counts">
              <span
                v-for="(c, k) in mainCounts(row.report.counts)"
                :key="k"
                class="count-chip"
              >
                {{ countLabel(String(k)) }} {{ c.created
                }}<template v-if="c.matched"
                  >/{{ $t('复用') }}{{ c.matched }}</template
                >
              </span>
              <kit-text
                v-if="row.report.balance_count"
                type="placeholder"
                size="xs"
              >
                {{ $t('余额入账') }} {{ row.report.balance_count }}
                {{ $t('户') }} · {{ row.report.balance_booked }}
              </kit-text>
            </template>
            <kit-text
              v-else-if="row.probe?.counts"
              type="placeholder"
              size="xs"
            >
              {{ $t('探测') }}：{{ $t('客户') }}
              {{ row.probe.counts.clients }} · {{ $t('实例') }}
              {{ row.probe.counts.hosts }} · {{ $t('订单') }}
              {{ row.probe.counts.orders }}
            </kit-text>
            <kit-text v-if="row.error" type="danger" size="xs">{{
              row.error
            }}</kit-text>
          </template>
        </el-table-column>
        <el-table-column :label="$t('时间')" width="160">
          <template #default="{ row }">
            <div>{{ row.finished_at || row.started_at || row.created_at }}</div>
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="370" align="center">
          <template #default="{ row }">
            <el-link :underline="false" @click="openDetail(row)">{{
              $t('详情')
            }}</el-link>
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              :disabled="isBusy(row.status)"
              @click="openEdit(row)"
              >{{ $t('导入口径') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              :disabled="isBusy(row.status)"
              @click="act(row, 'probe')"
              >{{ $t('探测') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              :disabled="isBusy(row.status) || !row.source_system"
              @click="act(row, 'dry')"
              >{{ $t('预演') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              type="primary"
              :disabled="
                isBusy(row.status) ||
                !row.source_system ||
                row.status === 'rolled_back'
              "
              @click="confirmRun(row)"
              >{{ $t('执行') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              v-if="isBusy(row.status)"
              :underline="false"
              type="warning"
              @click="act(row, 'cancel')"
              >{{ $t('取消') }}</el-link
            >
            <el-link
              v-else
              :underline="false"
              type="danger"
              :disabled="row.status !== 'succeeded' && row.status !== 'failed'"
              @click="confirmRollback(row)"
              >{{ $t('撤回') }}</el-link
            >
          </template>
        </el-table-column>
      </el-table>
    </kit-card>

    <!-- 新建 / 口径 -->
    <el-dialog
      v-model="createVisible"
      :title="editing ? $t('导入口径') : $t('新建迁移任务')"
      width="720px"
      destroy-on-close
    >
      <el-form label-width="130px">
        <el-form-item v-if="!editing" :label="$t('备份文件')">
          <el-select
            v-model="form.source_path"
            filterable
            allow-create
            default-first-option
            style="width: 100%"
            :placeholder="$t('从备份目录选择，或直接输入服务器上的绝对路径')"
          >
            <el-option
              v-for="f in files"
              :key="f.path"
              :label="`${f.name}（${fmtSize(f.size)} · ${f.modified_at}）`"
              :value="f.path"
            />
          </el-select>
          <div class="upload-row">
            <input
              ref="fileInput"
              type="file"
              accept=".sql,.gz,.zip,.tgz"
              style="display: none"
              @change="onPickFile"
            />
            <el-button
              size="small"
              :loading="uploading"
              @click="fileInput?.click()"
            >
              {{
                uploading
                  ? `${$t('上传中')} ${uploadPercent}%`
                  : $t('上传备份文件')
              }}
            </el-button>
            <el-progress
              v-if="uploading"
              :percentage="uploadPercent"
              :stroke-width="6"
              style="flex: 1"
            />
            <kit-text v-else type="placeholder" size="xs">
              {{
                $t(
                  '支持 .sql / .sql.gz / .zip / .tar.gz，分片上传，几 GB 也可以；或直接放到服务器备份目录'
                )
              }}
            </kit-text>
          </div>
        </el-form-item>
        <el-form-item v-if="!editing" :label="$t('来源系统')">
          <el-select
            v-model="form.source_system"
            clearable
            style="width: 100%"
            :placeholder="$t('留空自动识别')"
          >
            <el-option
              v-for="s in systems"
              :key="s.value"
              :label="s.label"
              :value="s.value"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('来源名称')">
          <el-input
            v-model="form.source_label"
            :placeholder="$t('如：魔方财务 3.7.6；留空按探测结果生成')"
          />
        </el-form-item>
        <el-divider content-position="left">{{ $t('导入范围') }}</el-divider>
        <el-form-item :label="$t('商品/价目')">
          <el-switch v-model="form.options.ImportProducts" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t(
              '商品、分组、各周期价格；关闭后实例和订单挂到占位商品，需自行重建商品'
            )
          }}</kit-text>
        </el-form-item>
        <el-form-item
          v-if="form.options.ImportProducts"
          :label="$t('重建商品规格')"
        >
          <el-switch v-model="form.options.RebuildProductSpecs" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t(
              '重跑任务时，按备份重建已导入商品的规格和规格加价（魔方云商品补区域/节点），并同步翻译这些商品下实例的规格；会覆盖这些商品现有的规格，基础价、上下架和手加的计价项不动'
            )
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('已删除的实例')">
          <el-switch v-model="form.options.IncludeDeletedHosts" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('打开后已删除/取消的实例也导为「已终止」')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('历史订单')"
          ><el-switch v-model="form.options.ImportOrders"
        /></el-form-item>
        <el-form-item :label="$t('工单')"
          ><el-switch v-model="form.options.ImportTickets"
        /></el-form-item>
        <el-form-item :label="$t('账单/流水历史')">
          <el-switch v-model="form.options.ImportHistory" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('进只读历史表，不进资金账')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('管理员')"
          ><el-switch v-model="form.options.ImportAdmins"
        /></el-form-item>
        <el-form-item :label="$t('知识库/公告')"
          ><el-switch v-model="form.options.ImportArticles"
        /></el-form-item>
        <el-form-item :label="$t('优惠码')"
          ><el-switch v-model="form.options.ImportPromos"
        /></el-form-item>
        <el-form-item :label="$t('代理等级映射')">
          <el-switch v-model="form.options.MapAgentTiers" />
          <el-input
            v-if="form.options.MapAgentTiers"
            v-model="form.options.AgentTierKeyword"
            style="width: 120px; margin-left: 8px"
            :placeholder="$t('关键字')"
          />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t(
              '老财务把代理等级当商品卖（如「银牌代理 - 用云8折」）：映射成代理商等级，持有者成为代理商，不再导为实例'
            )
          }}</kit-text>
        </el-form-item>
        <el-divider content-position="left">{{ $t('资金与密码') }}</el-divider>
        <el-form-item :label="$t('期初余额入账')">
          <el-switch v-model="form.options.BookBalances" />
          <kit-text type="placeholder" size="xs" style="margin-left: 8px">{{
            $t('每个客户一笔调账，走管理端调账同一路径')
          }}</kit-text>
        </el-form-item>
        <el-form-item :label="$t('币种')"
          ><el-input v-model="form.options.Currency" style="width: 120px"
        /></el-form-item>
        <el-form-item :label="$t('旧密码')">
          <el-radio-group v-model="form.options.PasswordPolicy">
            <el-radio value="bridge">{{
              $t('免重设（登录时校验旧哈希后换 bcrypt）')
            }}</el-radio>
            <el-radio value="reset">{{ $t('强制重置') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item
          v-if="form.options.PasswordPolicy === 'bridge'"
          :label="$t('来源站 AUTHCODE')"
        >
          <el-input
            v-model="form.options.AuthCode"
            type="password"
            show-password
            :placeholder="
              $t('对方站点配置文件里的 authcode；不填则免重设不生效')
            "
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submit">{{
          editing ? $t('保存') : $t('创建并探测')
        }}</el-button>
      </template>
    </el-dialog>

    <!-- 详情 -->
    <el-drawer
      v-model="detailVisible"
      size="720px"
      :title="detail ? `#${detail.id} ${detail.source_label || ''}` : ''"
    >
      <template v-if="detail">
        <el-descriptions :column="2" border size="small">
          <el-descriptions-item :label="$t('状态')">
            <el-tag :type="statusTag(detail.status)" size="small">{{
              statusText(detail.status)
            }}</el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('来源系统')"
            >{{ systemLabel(detail.source_system) || '-' }}
            {{ detail.probe?.version || '' }}</el-descriptions-item
          >
          <el-descriptions-item :label="$t('文件')" :span="2"
            ><code>{{ detail.source_path }}</code></el-descriptions-item
          >
          <el-descriptions-item :label="$t('开始')">{{
            detail.started_at || '-'
          }}</el-descriptions-item>
          <el-descriptions-item :label="$t('结束')">{{
            detail.finished_at || '-'
          }}</el-descriptions-item>
        </el-descriptions>
        <el-alert
          v-if="detail.error"
          type="error"
          :closable="false"
          show-icon
          :title="detail.error"
          style="margin-top: 12px"
        />

        <template v-if="detail.probe?.counts">
          <div class="sec-title">{{ $t('探测结果') }}</div>
          <el-descriptions :column="3" border size="small">
            <el-descriptions-item
              v-for="(v, k) in detail.probe.counts"
              :key="k"
              :label="countLabel(String(k))"
              >{{ v }}</el-descriptions-item
            >
          </el-descriptions>
          <div v-if="detail.probe.summary" class="sec-sub">
            <div
              >{{ $t('实例状态') }}：{{
                kv(detail.probe.summary.host_status)
              }}</div
            >
            <div
              >{{ $t('密码方案') }}：{{
                kv(detail.probe.summary.password_schemes)
              }}</div
            >
            <div
              >{{ $t('余额合计') }}：{{
                detail.probe.summary.balance_total
              }}（{{ $t('负余额客户') }}
              {{ detail.probe.summary.balance_negative_clients }}）</div
            >
            <div
              >{{ $t('商品开通渠道') }}：{{
                kv(detail.probe.summary.product_routes)
              }}</div
            >
            <div v-if="detail.probe.summary.upstreams?.length">
              {{ $t('上游') }}：
              <el-tag
                v-for="u in detail.probe.summary.upstreams"
                :key="u.src_id"
                size="small"
                style="margin: 2px"
                >{{ u.name }} · {{ u.kind }}</el-tag
              >
            </div>
            <div v-if="detail.probe.summary.servers?.length">
              {{ $t('服务器') }}：
              <el-tag
                v-for="s in detail.probe.summary.servers"
                :key="s.src_id"
                size="small"
                type="info"
                style="margin: 2px"
                >{{ s.name }} · {{ s.module || '-' }}</el-tag
              >
            </div>
          </div>
        </template>

        <template v-if="detail.report?.counts">
          <div class="sec-title">{{
            detail.report.dry_run ? $t('预演报告（未写库）') : $t('导入报告')
          }}</div>
          <el-table :data="countRows(detail.report.counts)" border size="small">
            <el-table-column :label="$t('对象')" prop="label" width="140" />
            <el-table-column
              :label="$t('新建')"
              prop="created"
              width="90"
              align="right"
            />
            <el-table-column
              :label="$t('复用已有')"
              prop="matched"
              width="90"
              align="right"
            />
            <el-table-column
              :label="$t('跳过')"
              prop="skipped"
              width="90"
              align="right"
            />
            <el-table-column :label="$t('失败')" width="90" align="right">
              <template #default="{ row }"
                ><kit-text :type="row.failed ? 'danger' : undefined">{{
                  row.failed
                }}</kit-text></template
              >
            </el-table-column>
          </el-table>
          <div class="sec-sub">
            <div
              >{{ $t('期初余额入账') }}：{{ detail.report.balance_count }}
              {{ $t('户') }}，{{ $t('合计') }}
              {{ detail.report.balance_booked }}</div
            >
            <div v-for="e in detail.report.endpoints || []" :key="e"
              >{{ $t('新建接入点') }}：{{ e }}（{{
                $t('请到接入点管理核对凭据')
              }}）</div
            >
          </div>
          <template v-if="detail.report.issues?.length">
            <div class="sec-title"
              >{{ $t('需要关注') }}（{{ detail.report.issues_total }}）</div
            >
            <el-table
              :data="detail.report.issues"
              border
              size="small"
              max-height="320"
            >
              <el-table-column width="70">
                <template #default="{ row }"
                  ><el-tag
                    :type="row.level === 'error' ? 'danger' : 'warning'"
                    size="small"
                    >{{ row.level }}</el-tag
                  ></template
                >
              </el-table-column>
              <el-table-column :label="$t('对象')" width="140">
                <template #default="{ row }"
                  >{{ countLabel(row.entity)
                  }}<span v-if="row.src_id"> #{{ row.src_id }}</span></template
                >
              </el-table-column>
              <el-table-column
                :label="$t('说明')"
                prop="message"
                min-width="300"
                show-overflow-tooltip
              />
            </el-table>
          </template>
        </template>
        <template v-if="detail.report?.rolled_back">
          <div class="sec-title">{{ $t('已撤回') }}</div>
          <div class="sec-sub">{{ kv(detail.report.rolled_back) }}</div>
        </template>
      </template>
    </el-drawer>
  </kit-page>
</template>

<script lang="ts" setup>
  import { ref, reactive, onMounted, onBeforeUnmount } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import {
    getMigrationSources,
    listBackupFiles,
    uploadBackupFile,
    listMigrationJobs,
    getMigrationJob,
    createMigrationJob,
    updateMigrationJob,
    probeMigrationJob,
    dryRunMigrationJob,
    runMigrationJob,
    cancelMigrationJob,
    rollbackMigrationJob,
    type MigrationJob,
    type MigrationOptions,
    type BackupFile,
    type MigrationCounter
  } from '@/api/smart/migration';

  defineOptions({ name: 'PlatformDataMigration' });
  const { t } = useI18n();

  const loading = ref(false);
  const jobs = ref<MigrationJob[]>([]);
  const systems = ref<{ value: string; label: string }[]>([]);
  const backupDir = ref('');
  const files = ref<BackupFile[]>([]);

  // 分片上传备份：切成 3 MiB 顺序 PUT，完成后自动选中
  const fileInput = ref<HTMLInputElement | null>(null);
  const uploading = ref(false);
  const uploadPercent = ref(0);
  const onPickFile = async (e: Event) => {
    const input = e.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    uploading.value = true;
    uploadPercent.value = 0;
    try {
      const done = await uploadBackupFile(file, (p) => {
        uploadPercent.value = p;
      });
      files.value = (await listBackupFiles()).list;
      form.source_path = done.path;
      KitMessage.success(`${t('上传完成')}：${done.name}`);
    } catch (err: any) {
      KitMessage.error(err.message);
    } finally {
      uploading.value = false;
    }
  };
  let defaults: MigrationOptions | null = null;

  const load = async () => {
    loading.value = true;
    try {
      jobs.value = (await listMigrationJobs(50)).list;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      loading.value = false;
    }
  };

  // 有任务在跑时每 3 秒刷一次进度
  let timer: ReturnType<typeof setInterval> | null = null;
  const tick = async () => {
    if (!jobs.value.some((j) => isBusy(j.status))) return;
    try {
      jobs.value = (await listMigrationJobs(50)).list;
      if (detail.value) {
        const fresh = jobs.value.find((j) => j.id === detail.value!.id);
        if (fresh) detail.value = fresh;
      }
    } catch {
      /* 轮询失败不打扰 */
    }
  };

  onMounted(async () => {
    try {
      const src = await getMigrationSources();
      systems.value = src.systems;
      backupDir.value = src.backup_dir;
      defaults = src.default_options;
    } catch (e: any) {
      KitMessage.error(e.message);
    }
    await load();
    timer = setInterval(tick, 3000);
  });
  onBeforeUnmount(() => {
    if (timer) clearInterval(timer);
  });

  // ---- 新建 / 口径 ----
  const createVisible = ref(false);
  const editing = ref<MigrationJob | null>(null);
  const saving = ref(false);
  const emptyOptions = (): MigrationOptions =>
    defaults
      ? { ...defaults }
      : {
          ImportProducts: true,
          IncludeDeletedHosts: false,
          ImportOrders: true,
          ImportTickets: true,
          ImportArticles: true,
          ImportAdmins: true,
          ImportPromos: true,
          ImportHistory: true,
          BookBalances: true,
          PasswordPolicy: 'bridge',
          AuthCode: '',
          Currency: 'CNY',
          MapAgentTiers: true,
          AgentTierKeyword: '代理',
          RebuildProductSpecs: false
        };
  const form = reactive<{
    source_path: string;
    source_system: string;
    source_label: string;
    options: MigrationOptions;
  }>({
    source_path: '',
    source_system: '',
    source_label: '',
    options: emptyOptions()
  });

  const openCreate = async () => {
    editing.value = null;
    form.source_path = '';
    form.source_system = '';
    form.source_label = '';
    form.options = emptyOptions();
    try {
      files.value = (await listBackupFiles()).list;
    } catch (e: any) {
      KitMessage.error(e.message);
    }
    createVisible.value = true;
  };
  const openEdit = (job: MigrationJob) => {
    editing.value = job;
    form.source_label = job.source_label;
    form.options = { ...emptyOptions(), ...(job.options as MigrationOptions) };
    createVisible.value = true;
  };
  const submit = async () => {
    saving.value = true;
    try {
      if (editing.value) {
        await updateMigrationJob(editing.value.id, {
          options: form.options,
          source_label: form.source_label
        });
        KitMessage.success(t('已保存'));
      } else {
        if (!form.source_path) {
          KitMessage.error(t('请选择备份文件'));
          return;
        }
        const job = await createMigrationJob({
          source_path: form.source_path,
          source_system: form.source_system || undefined,
          source_label: form.source_label || undefined,
          options: form.options
        });
        await probeMigrationJob(job.id);
        KitMessage.success(t('任务已创建，正在探测'));
      }
      createVisible.value = false;
      await load();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };

  // ---- 动作 ----
  const act = async (
    job: MigrationJob,
    what: 'probe' | 'dry' | 'run' | 'cancel'
  ) => {
    try {
      if (what === 'probe') await probeMigrationJob(job.id);
      else if (what === 'dry') await dryRunMigrationJob(job.id);
      else if (what === 'run') await runMigrationJob(job.id);
      else await cancelMigrationJob(job.id);
      await load();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };
  const confirmRun = async (job: MigrationJob) => {
    if (!job.report?.counts || !job.report.dry_run) {
      // 没预演过也允许执行，但要说清楚
      try {
        await ElMessageBox.confirm(
          t('还没有预演过。建议先「预演」看报告再执行。确定直接写入正式数据？'),
          t('执行导入'),
          { type: 'warning' }
        );
      } catch {
        return;
      }
    } else {
      try {
        await ElMessageBox.confirm(
          t(
            '将按预演报告写入正式数据（客户 / 商品 / 实例 / 订单 / 工单，并为客户入期初余额）。可撤回。'
          ),
          t('执行导入'),
          { type: 'warning' }
        );
      } catch {
        return;
      }
    }
    await act(job, 'run');
  };
  const confirmRollback = async (job: MigrationJob) => {
    try {
      await ElMessageBox.confirm(
        t(
          '撤回会删除该任务本批新建的客户、商品、实例、订单、工单等，并反向调账。复用已有数据的部分不动。确定？'
        ),
        t('撤回导入'),
        { type: 'error', confirmButtonText: t('撤回') }
      );
    } catch {
      return;
    }
    try {
      await rollbackMigrationJob(job.id);
      KitMessage.success(t('已撤回'));
      await load();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };

  // ---- 详情 ----
  const detailVisible = ref(false);
  const detail = ref<MigrationJob | null>(null);
  const openDetail = async (job: MigrationJob) => {
    try {
      detail.value = await getMigrationJob(job.id);
      detailVisible.value = true;
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };
  defineExpose({ openEdit });

  // ---- 展示 ----
  const isBusy = (s: string) =>
    s === 'probing' || s === 'dry_running' || s === 'running';
  const statusText = (s: string) =>
    ({
      created: t('待探测'),
      probing: t('探测中'),
      probed: t('已探测'),
      dry_running: t('预演中'),
      dry_run_done: t('预演完成'),
      running: t('导入中'),
      succeeded: t('已导入'),
      failed: t('失败'),
      rolled_back: t('已撤回')
    })[s] || s;
  const statusTag = (s: string) =>
    s === 'succeeded'
      ? 'success'
      : s === 'failed'
        ? 'danger'
        : isBusy(s)
          ? 'warning'
          : s === 'rolled_back'
            ? 'info'
            : undefined;
  const systemLabel = (s: string) =>
    systems.value.find((x) => x.value === s)?.label || s;
  const fileName = (p: string) => (p || '').split('/').pop() || '';
  const fmtSize = (n: number) =>
    n > 1 << 30
      ? `${(n / (1 << 30)).toFixed(2)} GB`
      : `${(n / (1 << 20)).toFixed(1)} MB`;
  const labels: Record<string, string> = {
    groups: '客户分组',
    admins: '管理员',
    categories: '商品分类',
    endpoints: '接入点',
    products: '商品',
    spec_rebuild: '重建商品规格',
    clients: '客户',
    balances: '期初余额',
    hosts: '实例',
    orders: '订单',
    tickets: '工单',
    ticket_categories: '工单类型',
    history: '历史记录',
    articles: '文章',
    promos: '优惠码',
    upstreams: '上游',
    servers: '服务器',
    invoices: '账单',
    credit_logs: '余额流水',
    transactions: '支付流水',
    dataset: '数据集'
  };
  const countLabel = (k: string) => t(labels[k] || k);
  const mainCounts = (counts: Record<string, MigrationCounter>) => {
    const out: Record<string, MigrationCounter> = {};
    for (const k of ['clients', 'products', 'hosts', 'orders', 'tickets'])
      if (counts[k]) out[k] = counts[k];
    return out;
  };
  const countRows = (counts: Record<string, MigrationCounter>) =>
    Object.entries(counts).map(([k, c]) => ({ label: countLabel(k), ...c }));
  const kv = (m?: Record<string, any>) =>
    m
      ? Object.entries(m)
          .map(([k, v]) => `${k} ${v}`)
          .join(' · ')
      : '-';
</script>

<style scoped>
  .toolbar {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-bottom: 12px;
    flex-wrap: wrap;
  }
  .count-chip {
    display: inline-block;
    margin-right: 10px;
    font-size: 12px;
  }
  .upload-row {
    display: flex;
    align-items: center;
    gap: 10px;
    width: 100%;
    margin-top: 8px;
  }
  .sec-title {
    font-weight: 600;
    margin: 16px 0 8px;
  }
  .sec-sub {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    line-height: 1.9;
    margin-top: 8px;
  }
  code {
    font-size: 12px;
  }
</style>
