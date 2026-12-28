<!--
  数据迁移：把魔方财务 3.x / 魔方业务管理系统 v10 的数据库备份导进本系统。

  一次导入是一条任务，四步走：探测（认来源、数表）→ 预演（不写库出报告）→ 执行 → 需要时撤回。
  撤回不是什么时候都能撤：迁移之后只要有了新的充值、订单、续费、工单，后端就整批拒绝。
  能不能撤、为什么不能撤只有详情接口给（rollback），所以列表上点「撤回」先拉详情再决定弹什么。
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
              :disabled="!rowActions(row).edit"
              @click="openEdit(row)"
              >{{ $t('导入口径') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              :disabled="!rowActions(row).probe"
              @click="act(row, 'probe')"
              >{{ $t('探测') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              :disabled="!rowActions(row).dry"
              @click="act(row, 'dry')"
              >{{ $t('预演') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              :underline="false"
              type="primary"
              :disabled="!rowActions(row).run"
              @click="confirmRun(row)"
              >{{ $t('执行') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              v-if="rowActions(row).showCancel"
              :underline="false"
              type="warning"
              @click="confirmCancel(row)"
              >{{ $t('取消') }}</el-link
            >
            <!-- 列表不知道能不能撤：点了先拉详情，能撤才弹确认，不能撤就打开详情看原因 -->
            <el-link
              v-else
              :underline="false"
              type="danger"
              :disabled="!rowActions(row).rollback"
              @click="askRollback(row)"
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

        <!-- 撤回：能不能撤、为什么不能撤，都以后端在详情里给的 rollback 为准 -->
        <template v-if="rbView.kind !== 'hidden'">
          <div class="sec-title">{{ $t('撤回导入') }}</div>
          <div class="rb-row">
            <el-button
              v-if="rbView.kind === 'cancel'"
              type="warning"
              plain
              size="small"
              @click="detail && confirmCancel(detail)"
              >{{ $t('取消') }}</el-button
            >
            <el-button
              v-else
              type="danger"
              plain
              size="small"
              :disabled="!!rbBlocked"
              :loading="rollingBack"
              @click="detail && confirmRollback(detail)"
              >{{ $t('撤回') }}</el-button
            >
            <el-button
              v-if="rbBlocked"
              link
              type="primary"
              :loading="detailLoading"
              @click="refreshDetail"
              >{{ $t('再查一次') }}</el-button
            >
            <kit-text
              v-if="rbView.kind === 'cancel'"
              type="secondary"
              size="xs"
              >{{
                $t('任务正在执行，不能撤回；要停下来请点「取消」')
              }}</kit-text
            >
            <kit-text
              v-else-if="rbView.kind === 'allowed'"
              type="secondary"
              size="xs"
              >{{
                $t(
                  '现在可以整批撤回。迁移之后只要有了新的充值、订单、续费、工单，就不能撤了'
                )
              }}</kit-text
            >
          </div>
          <template v-if="rbBlocked">
            <el-alert
              type="warning"
              :closable="false"
              show-icon
              :title="
                rbBlocked.refreshable
                  ? $t('暂时查不出能不能撤回')
                  : $t('现在不能撤回')
              "
              :description="rbBlocked.reason"
              style="margin-top: 8px"
            />
            <el-table
              v-if="rbBlocked.blockers.length"
              :data="rbBlocked.blockers"
              border
              size="small"
              style="margin-top: 8px"
            >
              <el-table-column
                :label="$t('挡住撤回的数据')"
                prop="title"
                width="170"
              />
              <el-table-column :label="$t('条数')" width="70" align="right">
                <template #default="{ row }">{{
                  row.count > 0 ? row.count : '-'
                }}</template>
              </el-table-column>
              <el-table-column :label="$t('例子')" min-width="240">
                <template #default="{ row }">
                  <div v-for="x in row.samples || []" :key="x">{{ x }}</div>
                </template>
              </el-table-column>
            </el-table>
          </template>
        </template>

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
          <el-alert
            v-if="driftText(detail.report)"
            type="error"
            :closable="false"
            show-icon
            :title="driftText(detail.report)"
            style="margin-bottom: 8px"
          />
          <el-alert
            v-if="detail.report.errors_total"
            type="error"
            :closable="false"
            show-icon
            :title="
              detail.report.dry_run
                ? $t(
                    '预演发现 {v1} 条错误（下面清单里标成 error 的）。这些数据正式执行时不会导入，建议处理完再点执行。',
                    { v1: detail.report.errors_total }
                  )
                : $t(
                    '有 {v1} 条错误（下面清单里标成 error 的），这些数据没有导入或没有更新。',
                    { v1: detail.report.errors_total }
                  )
            "
            style="margin-bottom: 8px"
          />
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
              >{{ $t('需要关注') }}（{{
                $t('共 {v1} 条，其中错误 {v2} 条', {
                  v1: detail.report.issues_total ?? detail.report.issues.length,
                  v2: detail.report.errors_total ?? 0
                })
              }}）</div
            >
            <!-- 清单最多 500 条：总数以后端给的为准，不数清单 -->
            <kit-text
              v-if="
                (detail.report.issues_total ?? 0) > detail.report.issues.length
              "
              type="placeholder"
              size="xs"
            >
              {{
                $t('清单最多列 500 条，下面是其中 {v1} 条', {
                  v1: detail.report.issues.length
                })
              }}
            </kit-text>
            <div class="issue-bar">
              <!-- 「全部」的值是空串：告诉下拉框空串也是一个正常的选项，不然会显示成「请选择」 -->
              <el-select
                v-model="issueFilter"
                size="small"
                style="width: 260px"
                :empty-values="[null, undefined]"
              >
                <el-option :label="$t('全部')" value="" />
                <el-option :label="$t('只看错误')" value="level:error" />
                <el-option
                  v-for="g in issueGroups(detail.report.issues)"
                  :key="g.code"
                  :label="`${$t(g.label)}（${g.count}）`"
                  :value="g.code"
                />
              </el-select>
              <el-button size="small" @click="exportIssues">{{
                $t('导出这一类')
              }}</el-button>
              <kit-text
                v-if="renamedCount(detail.report.issues)"
                type="warning"
                size="xs"
              >
                {{
                  $t(
                    '有 {v1} 位客户的用户名和别人重了，换了名字新建，要通知到本人（筛出来可以导出）',
                    { v1: renamedCount(detail.report.issues) }
                  )
                }}
              </kit-text>
            </div>
            <el-table
              :data="filterIssues(detail.report.issues, issueFilter)"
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
              <el-table-column :label="$t('分类')" width="150">
                <template #default="{ row }">{{
                  row.code ? $t(issueLabel(row.code)) : ''
                }}</template>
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
          <div
            v-if="Object.keys(detail.report.kept || {}).length"
            class="sec-sub"
          >
            {{ $t('后来被别的数据用上、留着没删的公共配置') }}：{{
              kv(detail.report.kept)
            }}
          </div>
        </template>
      </template>
    </el-drawer>
  </kit-page>
</template>

<script lang="ts" setup>
  import { ref, reactive, computed, onMounted, onBeforeUnmount } from 'vue';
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
    rollbackRefusal,
    type MigrationJob,
    type MigrationIssue,
    type MigrationReport,
    type MigrationOptions,
    type BackupFile,
    type MigrationCounter
  } from '@/api/smart/migration';
  import { download } from '@/utils/common';
  import {
    filterIssues,
    isBusy,
    issueGroups,
    issueLabel,
    issuesToCsv,
    mergeListItem,
    rollbackView,
    rowActions,
    runConfirmKind,
    statusTag,
    statusText as statusTextOf
  } from './job-view';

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

  /**
   * 列表刷新后，把打开着的详情也跟上：列表项并进详情（列表不带 rollback，原来的要留着）；
   * 状态变了（开始跑、跑完、被取消、被撤回）就重拉一次详情，rollback 是按现状算的。
   */
  const syncDetail = () => {
    const cur = detail.value;
    if (!cur) return;
    const fresh = jobs.value.find((j) => j.id === cur.id);
    if (!fresh) return;
    const changed = fresh.status !== cur.status;
    detail.value = mergeListItem(cur, fresh);
    if (changed) refreshDetail();
  };

  const load = async () => {
    loading.value = true;
    try {
      jobs.value = (await listMigrationJobs(50)).list;
      syncDetail();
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
      syncDetail();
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
  const act = async (job: MigrationJob, what: 'probe' | 'dry' | 'run') => {
    try {
      if (what === 'probe') await probeMigrationJob(job.id);
      else if (what === 'dry') await dryRunMigrationJob(job.id);
      else await runMigrationJob(job.id);
      await load();
    } catch (e: any) {
      // 被拒的原因照后端原文弹出来（比如「同一来源的迁移任务 #3 正在导入，等它结束再执行」），任务状态没变，过会儿能再点
      KitMessage.error(e.message);
    }
  };

  /** 导入之后什么时候还能撤，执行前说清楚 */
  const CAN_ROLLBACK_NOTE =
    '导入后只要还没有新的充值、订单、续费、工单，就能整批撤回；有了就不能撤了。';
  const confirmRun = async (job: MigrationJob) => {
    // 这条任务以前写没写进过数据，列表项看不全（导入后又预演过一遍的，报告已经换成预演的了），先拉一次详情
    let cur = job;
    try {
      cur = await getMigrationJob(job.id);
    } catch {
      /* 拉不到就按列表项判断 */
    }
    const kind = runConfirmKind(cur);
    let text: string;
    if (kind === 'rerun') {
      text = t(
        '这个任务已经导入过。再执行一次只补还没导入的，已经导入的余额、到期日、状态不会更新。要用最新数据正式割接，请先撤回这次导入，再用最新的备份新建任务重新执行。确定再执行一次？'
      );
    } else if (kind === 'no_dry_run') {
      // 没预演过也允许执行，但要说清楚
      text =
        t('还没有预演过。建议先「预演」看报告再执行。确定直接写入正式数据？') +
        t(CAN_ROLLBACK_NOTE);
    } else {
      const errors = Number(cur.report?.errors_total || 0);
      text =
        (errors > 0
          ? t(
              '预演报告里有 {v1} 条错误，这些数据不会导入，建议处理完再执行。',
              { v1: errors }
            )
          : '') +
        t(
          '将按预演报告写入正式数据（客户 / 商品 / 实例 / 订单 / 工单，并为客户入期初余额）。'
        ) +
        t(CAN_ROLLBACK_NOTE);
    }
    try {
      await ElMessageBox.confirm(text, t('执行导入'), { type: 'warning' });
    } catch {
      return;
    }
    await act(job, 'run');
  };

  /** 取消：以前点一下就停，没有确认。正式导入跑到一半停下，已经写进去的不会自动撤掉，要先说清楚 */
  const confirmCancel = async (job: MigrationJob) => {
    try {
      await ElMessageBox.confirm(
        job.status === 'running'
          ? t(
              '导入停下以后，已经写入的数据会保留，可以再次执行补齐，也可以撤回。确定取消？'
            )
          : t('探测和预演不写正式数据，取消没有影响。确定取消？'),
        t('取消任务'),
        {
          type: 'warning',
          confirmButtonText: t('取消任务'),
          cancelButtonText: t('先不取消')
        }
      );
    } catch {
      return;
    }
    try {
      const r = await cancelMigrationJob(job.id);
      if (r?.cancelled) {
        // 只表示取消已经发出：手上那一条写完才停，页面接着轮询，等状态变成「已取消」
        KitMessage.success(t('取消已发出，手上这一条写完就停'));
      } else {
        KitMessage.info(t('没有正在执行的任务可以取消，已刷新列表'));
      }
      await load();
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };

  /**
   * 列表上点「撤回」：列表不带 rollback，先拉详情再决定——
   * 能撤才弹确认；不能撤就打开详情，原因和挡住撤回的数据都列在里面；不用撤的提示一句。
   */
  const askRollback = async (job: MigrationJob) => {
    let cur: MigrationJob;
    try {
      cur = await getMigrationJob(job.id);
    } catch (e: any) {
      KitMessage.error(e.message);
      return;
    }
    const view = rollbackView(cur.rollback);
    // 后端没给 rollback（不该发生）：照旧弹确认，能不能撤由后端把关
    if (!cur.rollback || view.kind === 'allowed') {
      await confirmRollback(cur);
      return;
    }
    if (view.kind === 'hidden') {
      KitMessage.info(cur.rollback.reason || t('这个任务现在不用撤回'));
      return;
    }
    detail.value = cur;
    issueFilter.value = '';
    detailVisible.value = true;
    if (view.kind === 'blocked') {
      KitMessage.warning(t('现在不能撤回，原因和挡住撤回的数据见详情'));
    }
  };

  const rollingBack = ref(false);
  const confirmRollback = async (job: MigrationJob) => {
    try {
      await ElMessageBox.confirm(
        t(
          '撤回会删掉这次导入新建的客户、余额、机器、订单、工单等，期初余额反向调回；复用已有数据的部分不动。迁移之后有了新的充值、订单、续费、工单时系统会拒绝，不会只删一半。确定撤回？'
        ),
        t('撤回导入'),
        { type: 'error', confirmButtonText: t('撤回') }
      );
    } catch {
      return;
    }
    rollingBack.value = true;
    try {
      await rollbackMigrationJob(job.id);
      KitMessage.success(t('已撤回'));
      await load();
      if (detail.value?.id === job.id) await refreshDetail();
    } catch (e: any) {
      // 被拒 = 什么都没动。取详情之后又来了新数据时会这样：把最新的原因和明细换进详情给人看
      const refused = rollbackRefusal(e);
      if (refused) {
        detail.value = {
          ...(detail.value?.id === job.id ? detail.value : job),
          rollback: refused
        };
        detailVisible.value = true;
      }
      KitMessage.error(e.message);
    } finally {
      rollingBack.value = false;
    }
  };

  // ---- 详情 ----
  const detailVisible = ref(false);
  const detailLoading = ref(false);
  const detail = ref<MigrationJob | null>(null);
  /** 「需要关注」清单的筛选：'' 全部，'level:error' 只看错误，其余是分类编码 */
  const issueFilter = ref('');
  const openDetail = async (job: MigrationJob) => {
    try {
      detail.value = await getMigrationJob(job.id);
      issueFilter.value = '';
      detailVisible.value = true;
    } catch (e: any) {
      KitMessage.error(e.message);
    }
  };
  /** 重拉打开着的那条详情（状态变了、点了「再查一次」）。中途换了别的任务就不要了 */
  const refreshDetail = async () => {
    const id = detail.value?.id;
    if (!id) return;
    detailLoading.value = true;
    try {
      const fresh = await getMigrationJob(id);
      if (detail.value?.id === id) detail.value = fresh;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      detailLoading.value = false;
    }
  };
  const rbView = computed(() => rollbackView(detail.value?.rollback));
  /** 不能撤回时的原因和明细；能撤、不显示时是 null */
  const rbBlocked = computed(() =>
    rbView.value.kind === 'blocked' ? rbView.value : null
  );

  /** 重跑时发现已经导入的余额、到期日和这份备份对不上（没有更新）：报告顶上的醒目提示 */
  const driftText = (report?: Partial<MigrationReport>) => {
    const balances = Number(report?.drift?.balances || 0);
    const dues = Number(report?.drift?.dues || 0);
    if (!balances && !dues) return '';
    return t(
      '有 {v1} 位客户的余额、{v2} 台机器的到期日和这份备份不一样，没有更新。正式割接请先撤回，再用最新备份重新执行。',
      { v1: balances, v2: dues }
    );
  };
  const renamedCount = (issues: MigrationIssue[]) =>
    issues.filter((i) => i.code === 'username_renamed').length;
  /** 把筛出来的这一类导出成表格（用户名改了的要逐个通知客户） */
  const exportIssues = () => {
    const d = detail.value;
    const list = filterIssues(d?.report?.issues || [], issueFilter.value);
    if (!d || !list.length) {
      KitMessage.info(t('这一类没有可导出的'));
      return;
    }
    // 开头加 BOM，Excel 才认得出是 UTF-8
    download(
      `\uFEFF${issuesToCsv(list)}`,
      `migration-${d.id}-${issueFilter.value.replace(':', '-') || 'all'}.csv`,
      'text/csv;charset=utf-8'
    );
  };
  defineExpose({ openEdit });

  // ---- 展示 ----
  const statusText = (s: string) => t(statusTextOf(s));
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
  .rb-row,
  .issue-bar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
  }
  .issue-bar {
    margin: 6px 0 8px;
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
