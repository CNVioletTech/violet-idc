<!--
  租户详情页（管理端）——一个客户的一切都收拢到这一页。

  页签：客户摘要 / 资料 / 资产账户 / 实例 / 订单 / 账单 / 交易记录 / 工单 / 日志 /
        通知日志 / 实名核验 / 跟进记录 / 推广关系
  按客户过滤一律走 tenant_id（业务表大多没有 user_id）。摘要与 CRM 数据来自
  /admin/tenants/:id/summary 等聚合接口（src/api/smart/crm.ts）。
-->
<template>
  <kit-page bare>
    <nav class="kit-crumb">
      <RouterLink to="/customer/tenants">{{ $t('租户管理') }}</RouterLink>
      <span>/</span>
      <b>{{ tenant?.name || $t('租户详情') }}</b>
    </nav>

    <div v-loading="loading">
      <template v-if="tenant">
        <!-- 头图：名称、状态、账号信息，右边是对这个客户的操作 -->
        <section class="kit-hero">
          <img :src="art('icons-feature-6')" alt="" />
          <div class="kit-hero__main">
            <h1>
              {{ tenant.name }}
              <el-tag
                size="small"
                :type="(TENANT_STATUS[tenant.status]?.type as any) || 'info'"
              >
                {{ TENANT_STATUS[tenant.status]?.text || tenant.status }}
              </el-tag>
              <el-tag size="small" effect="plain">
                {{ tenantTypeText(tenant.tenant_type) }}
              </el-tag>
              <!-- 实名状态：后台能手工设（需求表 #12） -->
              <el-tag
                size="small"
                effect="plain"
                :type="realNameStatusTag(tenant.real_name_status) as any"
              >
                {{ realNameStatusText(tenant.real_name_status) }}
              </el-tag>
              <el-tag
                v-if="summary?.crm?.group_id"
                size="small"
                effect="plain"
                :type="(summary.crm.group_color as any) || 'primary'"
              >
                {{ summary.crm.group_name }}
              </el-tag>
            </h1>
            <div class="kit-hero__meta">
              <span>#{{ tenant.id }}</span>
              <span>{{ $t('注册于') }} {{ fmtTime(tenant.created_at) }}</span>
              <template v-if="summary?.account">
                <span
                  >{{ $t('注册时长') }} {{ summary.account.registered_days }}
                  {{ $t('天') }}</span
                >
                <span>{{ $t('账号') }} {{ summary.account.username }}</span>
                <!-- 用户 ID（需求 #11）：实例列表、订单列表「租户」列名字下面的「ID n」就是它，
                     从那边点名字过来能对上号；前面的 #n 是租户 ID，两个不一定一样 -->
                <span v-if="summary.account.user_id" class="tenant-user-id"
                  >{{ $t('用户 ID') }} {{ summary.account.user_id }}</span
                >
                <span v-if="summary.account.last_login_at">
                  {{ $t('最后登录') }} {{ summary.account.last_login_at }}
                  <template v-if="summary.account.last_login_ip"
                    >({{ summary.account.last_login_ip }})</template
                  >
                </span>
              </template>
            </div>
          </div>
          <div class="kit-hero__ops">
            <el-button
              type="primary"
              v-permission="'admin:tenants::impersonate:post'"
              :loading="impersonating"
              @click="doImpersonate"
            >
              {{ $t('以该客户登录') }}
            </el-button>
            <el-button plain @click="tab = 'profile'">{{ $t('编辑资料') }}</el-button>
            <!-- 手工设实名状态（需求表 #12）：必须填原因，记操作日志 -->
            <el-button
              v-permission="PERM_SET_REALNAME_STATUS"
              plain
              @click="rnStatusVisible = true"
            >
              {{ $t('设置实名状态') }}
            </el-button>
            <el-popconfirm
              v-if="tenant.status !== 2"
              :title="
                $t(
                  '冻结后，这个客户不能再下单、续费、付款，但还能登录、充值，机器也不会停。如果他还有下游客户，下游的机器同样不会停，但续不了费。确定要冻结吗？'
                )
              "
              :width="280"
              @confirm="doFreeze(true)"
            >
              <template #reference
                ><el-button type="danger" plain>{{
                  $t('按钮:冻结')
                }}</el-button></template
              >
            </el-popconfirm>
            <el-button v-else type="success" plain @click="doFreeze(false)">{{
              $t('解冻')
            }}</el-button>
          </div>
        </section>

        <kit-card class="is-tabs">
          <el-tabs v-model="tab">
            <!-- ==================== 客户摘要 ==================== -->
            <el-tab-pane :label="$t('客户摘要')" name="overview">
              <div v-loading="summaryLoading">
                <smart-stat-grid
                  v-if="summary"
                  :items="financeCards"
                  min-width="280px"
                />

                <el-row :gutter="14" class="ov-row">
                  <el-col :xs="24" :md="10">
                    <div class="ov-block">
                      <div class="ov-title">
                        {{ $t('工单') }}
                        <el-link
                          type="primary"
                          :underline="false"
                          class="ov-more"
                          @click="tab = 'tickets'"
                          >{{ $t('查看') }}</el-link
                        >
                      </div>
                      <div class="tk-grid" v-if="summary">
                        <div
                          v-for="tk in ticketCells"
                          :key="tk.key"
                          class="tk-cell"
                          :class="`is-${tk.tone}`"
                        >
                          <div class="tk-num">{{ tk.value }}</div>
                          <div class="tk-label">{{ tk.label }}</div>
                        </div>
                      </div>
                    </div>
                  </el-col>
                  <el-col :xs="24" :md="14">
                    <div class="ov-block">
                      <div class="ov-title">
                        {{ $t('产品/服务') }}
                        <el-link
                          type="primary"
                          :underline="false"
                          class="ov-more"
                          @click="tab = 'instances'"
                          >{{ $t('查看') }}</el-link
                        >
                      </div>
                      <div class="pd-grid" v-if="summary?.products?.length">
                        <div
                          v-for="p in summary.products"
                          :key="p.category_id"
                          class="pd-cell"
                        >
                          <div class="pd-ring"
                            >{{ p.active }}/{{ p.total }}</div
                          >
                          <div>
                            <div class="pd-name">{{ p.category_name }}</div>
                            <div class="pd-sub">
                              {{ $t('运行中') }} {{ p.active }} · {{ $t('共') }}
                              {{ p.total }}
                            </div>
                          </div>
                        </div>
                      </div>
                      <el-empty
                        v-else
                        :description="$t('暂无产品')"
                        :image-size="48"
                      />
                    </div>
                  </el-col>
                </el-row>

                <div class="ov-title">{{ $t('资产账户') }}</div>
                <smart-stat-grid
                  v-if="accounts.length"
                  :items="acctCards"
                  :loading="acctLoading"
                  min-width="210px"
                />
                <el-empty
                  v-else-if="!acctLoading"
                  :description="$t('该租户暂无资产账户')"
                  :image-size="60"
                />

                <el-descriptions
                  :column="3"
                  border
                  size="small"
                  class="ov-desc"
                >
                  <el-descriptions-item :label="$t('联系人')">{{
                    tenant.contact_name || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('联系电话')">{{
                    tenant.contact_phone || summary?.account?.phone || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('联系邮箱')">{{
                    tenant.contact_email || summary?.account?.email || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('销售归属')">{{
                    summary?.crm?.sales_admin_name || $t('未分配')
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('客户分组')">
                    <el-tag
                      v-if="summary?.crm?.group_id"
                      size="small"
                      effect="plain"
                      :type="(summary.crm.group_color as any) || 'primary'"
                      >{{ summary.crm.group_name }}</el-tag
                    >
                    <span v-else>{{ $t('未分组') }}</span>
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('了解途径')">{{
                    summary?.crm?.source || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('渠道来源')">
                    <template v-if="summary?.crm?.channel_code">
                      {{ summary.crm.channel_name }}
                      <kit-text type="placeholder" size="xs"
                        >{{ summary.crm.channel_code }} ·
                        {{ summary.crm.channel_bound_at }}</kit-text
                      >
                    </template>
                    <template v-else>-</template>
                    <el-tag
                      v-if="summary?.crm?.is_internal"
                      size="small"
                      type="warning"
                      effect="plain"
                      style="margin-left: 6px"
                      >{{ $t('内部/测试账号') }}</el-tag
                    >
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('会员等级')"
                    >{{
                    summary?.account?.level
                      ? `L${summary.account.level}`
                      : $t('普通')
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('累计消费')">
                    <span class="num-cell"
                      >{{ curSymbol
                      }}{{ summary?.account?.total_spent || '0.00' }}</span
                    >
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('信用等级')">{{
                    tenant.credit_level ?? 0
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('接收营销')">
                    <el-tag
                      size="small"
                      :type="
                        summary?.crm?.marketing_opt_in ? 'success' : 'info'
                      "
                      effect="plain"
                      >{{
                        summary?.crm?.marketing_opt_in ? $t('接收') : $t('拒绝')
                      }}</el-tag
                    >
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('邮件/短信')">
                    <el-tag
                      size="small"
                      :type="summary?.crm?.notify_muted ? 'danger' : 'success'"
                      effect="plain"
                      >{{
                        summary?.crm?.notify_muted ? $t('已关闭') : $t('正常')
                      }}</el-tag
                    >
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('语言')">{{
                    summary?.account?.locale || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('地址')" :span="2">{{
                    tenant.address || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('备注')">{{
                    tenant.remark || '-'
                  }}</el-descriptions-item>
                </el-descriptions>

                <div class="ov-title">
                  {{ $t('最近跟进') }}
                  <el-link
                    type="primary"
                    :underline="false"
                    class="ov-more"
                    @click="tab = 'notes'"
                    >{{ $t('全部') }}</el-link
                  >
                </div>
                <div class="quick-note">
                  <el-input
                    v-model="quickNote"
                    :placeholder="$t('记一条管理员备注（回车保存）')"
                    maxlength="4000"
                    @keyup.enter="submitQuickNote"
                  >
                    <template #append>
                      <el-button
                        :loading="noteSaving"
                        v-permission="'admin:tenants::notes:post'"
                        @click="submitQuickNote"
                        >{{ $t('保存') }}</el-button
                      >
                    </template>
                  </el-input>
                </div>
                <el-timeline v-if="summary?.notes?.length" class="note-tl">
                  <el-timeline-item
                    v-for="n in summary.notes"
                    :key="n.id"
                    :timestamp="`${n.created_at} · ${n.admin_name || '#' + n.admin_id}`"
                    :type="n.pinned ? 'warning' : 'primary'"
                    placement="top"
                  >
                    <el-tag
                      size="small"
                      effect="plain"
                      style="margin-right: 6px"
                      >{{ t(NOTE_KINDS[n.kind] || n.kind) }}</el-tag
                    >
                    <span class="note-content">{{ n.content }}</span>
                  </el-timeline-item>
                </el-timeline>
                <kit-text v-else type="placeholder" size="sm">{{
                  $t('暂无跟进记录')
                }}</kit-text>
              </div>
            </el-tab-pane>

            <!-- ==================== 资料 ==================== -->
            <el-tab-pane :label="$t('资料')" name="profile">
              <el-form label-width="100px" class="profile-form">
                <div class="pf-section">{{ $t('基础信息') }}</div>
                <el-row :gutter="16">
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('租户名称')"
                      ><el-input v-model="editForm.name"
                    /></el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('联系人')"
                      ><el-input v-model="editForm.contact_name"
                    /></el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('联系电话')"
                      ><el-input v-model="editForm.contact_phone" />
                      <!-- 客户自己在资料里填、还没收验证码核过的（没有这个标记就是核过的） -->
                      <kit-text
                        v-if="contactUnverified.phone"
                        type="warning"
                        size="xs"
                        class="pf-unverified"
                        >{{
                          $t('客户自己填的，还没验证；验证前通知不会发到这里')
                        }}</kit-text
                      ></el-form-item
                    >
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('联系邮箱')"
                      ><el-input v-model="editForm.contact_email" />
                      <kit-text
                        v-if="contactUnverified.email"
                        type="warning"
                        size="xs"
                        class="pf-unverified"
                        >{{
                          $t('客户自己填的，还没验证；验证前通知不会发到这里')
                        }}</kit-text
                      ></el-form-item
                    >
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('信用等级')"
                      ><el-input-number
                        v-model="editForm.credit_level"
                        :min="0"
                        :max="10"
                    /></el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('地址')"
                      ><el-input v-model="editForm.address"
                    /></el-form-item>
                  </el-col>
                  <el-col :span="24">
                    <el-form-item :label="$t('备注')"
                      ><el-input
                        v-model="editForm.remark"
                        type="textarea"
                        :rows="2"
                    /></el-form-item>
                  </el-col>
                </el-row>

                <div class="pf-section">{{ $t('CRM 设置') }}</div>
                <!-- CRM 这几项是另一次请求取的：没取到就锁住这几项，保存时也不交它们；上面的基础信息照常能存 -->
                <load-gate-notice
                  :failed="summaryGate.failed.value"
                  :reason="summaryGate.error.value"
                  :title="$t('CRM 设置没取到，这几项先不能改')"
                  @retry="loadSummary"
                />
                <el-row :gutter="16">
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('销售归属')">
                      <el-select
                        v-model="crmForm.sales_admin_id"
                        :disabled="!summaryGate.canSave.value"
                        filterable
                        clearable
                        :placeholder="$t('未分配')"
                        style="width: 100%"
                      >
                        <el-option :value="0" :label="$t('未分配')" />
                        <el-option
                          v-for="a in admins"
                          :key="a.id"
                          :value="a.id"
                          :label="a.nickname || a.username"
                        />
                      </el-select>
                    </el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('客户分组')">
                      <el-select
                        v-model="crmForm.group_id"
                        :disabled="!summaryGate.canSave.value"
                        clearable
                        :placeholder="$t('未分组')"
                        style="width: 100%"
                      >
                        <el-option :value="0" :label="$t('未分组')" />
                        <el-option
                          v-for="g in groups"
                          :key="g.id"
                          :value="g.id"
                          :label="g.name"
                        />
                      </el-select>
                    </el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('了解途径')"
                      ><el-input
                        v-model="crmForm.source"
                        :disabled="!summaryGate.canSave.value"
                        maxlength="64"
                        :placeholder="$t('搜索引擎 / 朋友推荐 / 广告 …')"
                    /></el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('接收营销信息')">
                      <el-switch
                        v-model="crmForm.marketing_opt_in"
                        :disabled="!summaryGate.canSave.value"
                      />
                    </el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('关闭邮件短信')">
                      <el-switch
                        v-model="crmForm.notify_muted"
                        :disabled="!summaryGate.canSave.value"
                      />
                      <kit-text
                        type="placeholder"
                        size="xs"
                        style="margin-left: 8px"
                        >{{ $t('关闭后只保留站内信') }}</kit-text
                      >
                    </el-form-item>
                  </el-col>
                  <el-col :xs="24" :md="8">
                    <el-form-item :label="$t('内部/测试账号')">
                      <el-switch
                        v-model="crmForm.is_internal"
                        :disabled="!summaryGate.canSave.value"
                      />
                      <kit-text
                        type="placeholder"
                        size="xs"
                        style="margin-left: 8px"
                        >{{ $t('打开后不计入渠道统计') }}</kit-text
                      >
                    </el-form-item>
                  </el-col>
                </el-row>

                <div class="pf-section">{{ $t('登录账号') }}</div>
                <el-descriptions
                  :column="3"
                  border
                  size="small"
                  v-if="summary?.account"
                >
                  <el-descriptions-item :label="$t('用户名')">{{
                    summary.account.username
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('昵称')">{{
                    summary.account.nickname || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('账号状态')">
                    <el-tag
                      size="small"
                      :type="
                        summary.account.status === 1 ? 'success' : 'danger'
                      "
                      >{{
                        t(ACCOUNT_STATUS_TEXT[summary.account.status] || '') ||
                        summary.account.status
                      }}</el-tag
                    >
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('手机')">{{
                    summary.account.phone || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('邮箱')">{{
                    summary.account.email || '-'
                  }}</el-descriptions-item>
                  <el-descriptions-item :label="$t('最后登录')">
                    {{ summary.account.last_login_at || '-' }}
                    <span v-if="summary.account.last_login_ip"
                      >({{ summary.account.last_login_ip }})</span
                    >
                  </el-descriptions-item>
                </el-descriptions>
                <kit-text
                  type="placeholder"
                  size="xs"
                  style="display: block; margin-top: 6px"
                >
                  {{
                    $t(
                      '用户名 / 密码 / 账号状态在「客户管理 → 用户管理」里修改'
                    )
                  }}
                </kit-text>
              </el-form>
              <div class="pf-actions">
                <el-button
                  type="primary"
                  :loading="saving"
                  :disabled="!tenantGate.canSave.value"
                  @click="submitProfile"
                  >{{ $t('保存更改') }}</el-button
                >
                <el-button @click="resetProfile">{{
                  $t('取消更改')
                }}</el-button>
              </div>
            </el-tab-pane>

            <!-- ==================== 资产账户 ==================== -->
            <el-tab-pane :label="$t('资产账户')" name="assets">
              <el-table
                :data="accounts"
                size="small"
                v-loading="acctLoading"
                :empty-text="$t('暂无资产账户')"
              >
                <el-table-column
                  prop="id"
                  label="ID"
                  width="70"
                  align="center"
                />
                <el-table-column :label="$t('类型')" min-width="130">
                  <template #default="{ row }">{{
                    t(ACCT_TYPE[row.account_type]) || row.account_type
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('余额')" width="120" align="right">
                  <template #default="{ row }"
                    ><span class="num-cell"
                      >{{ curSymbol }}{{ Number(row.balance).toFixed(2) }}</span
                    ></template
                  >
                </el-table-column>
                <el-table-column :label="$t('冻结')" width="110" align="right">
                  <template #default="{ row }"
                    ><span class="num-cell"
                      >{{ curSymbol
                      }}{{ Number(row.frozen_amount || 0).toFixed(2) }}</span
                    ></template
                  >
                </el-table-column>
                <el-table-column :label="$t('状态')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="row.status === 1 ? 'success' : 'danger'"
                    >
                      {{ row.status === 1 ? t('正常') : t('冻结') }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('操作')" width="220" align="center">
                  <template #default="{ row }">
                    <el-button size="small" @click="openAdjust(row)">{{
                      $t('调账')
                    }}</el-button>
                    <el-button size="small" @click="openAcctTx(row)">{{
                      $t('流水')
                    }}</el-button>
                    <el-popconfirm
                      v-if="row.status === 1"
                      :title="$t('确认冻结该账户？')"
                      @confirm="doFreezeAcct(row, true)"
                    >
                      <template #reference
                        ><el-button size="small" type="danger" plain>{{
                          $t('按钮:冻结')
                        }}</el-button></template
                      >
                    </el-popconfirm>
                    <el-button
                      v-else
                      size="small"
                      type="success"
                      plain
                      @click="doFreezeAcct(row, false)"
                      >{{ $t('解冻') }}</el-button
                    >
                  </template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- ==================== 实例 ==================== -->
            <el-tab-pane :label="$t('产品/实例')" name="instances">
              <el-table
                :data="instances"
                size="small"
                v-loading="tabLoading"
                :empty-text="$t('无服务实例')"
              >
                <el-table-column
                  prop="id"
                  label="ID"
                  width="70"
                  align="center"
                />
                <el-table-column
                  prop="name"
                  :label="$t('名称')"
                  min-width="200"
                >
                  <template #default="{ row }">
                    <el-link
                      type="primary"
                      :underline="false"
                      @click="router.push(`/res/instances/${row.id}`)"
                    >
                      {{ row.name }}
                    </el-link>
                    <div class="sub-id" v-if="row.instance_no">{{
                      row.instance_no
                    }}</div>
                  </template>
                </el-table-column>
                <el-table-column
                  prop="product_name"
                  :label="$t('商品')"
                  width="130"
                />
                <el-table-column :label="$t('IP')" width="140">
                  <template #default="{ row }">{{
                    row._host?.main_ip || '-'
                  }}</template>
                </el-table-column>
                <el-table-column
                  :label="$t('付款周期')"
                  width="100"
                  align="center"
                >
                  <template #default="{ row }">
                    {{
                      row.billing_type === 2
                        ? $t('按量')
                        : CYCLE_TEXT[row.billing_cycle] || '-'
                    }}
                  </template>
                </el-table-column>
                <el-table-column :label="$t('开通')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      v-if="row._host && row._host.provision_status !== 'none'"
                      size="small"
                      :type="
                        PROVISION_STATUS[row._host.provision_status]?.type ||
                        'info'
                      "
                      >{{
                        PROVISION_STATUS[row._host.provision_status]?.text ||
                        row._host.provision_status
                      }}</el-tag
                    >
                    <span v-else>-</span>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('状态')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="(SI_STATUS[row.status]?.type as any) || 'info'"
                    >
                      {{ SI_STATUS[row.status]?.text || row.status }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('订购时间')" width="160">
                  <template #default="{ row }">{{
                    fmtTime(row.start_at || row.created_at)
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('到期时间')" width="160">
                  <template #default="{ row }">
                    <span
                      :class="{ 'num-out': isExpiringSoon(row.expire_at) }"
                      >{{ fmtTime(row.expire_at) }}</span
                    >
                  </template>
                </el-table-column>
                <el-table-column
                  :label="$t('自动续费')"
                  width="80"
                  align="center"
                >
                  <template #default="{ row }">{{
                    row.auto_renew ? $t('是') : $t('否')
                  }}</template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- ==================== 订单 ==================== -->
            <el-tab-pane :label="$t('订单')" name="orders">
              <div class="orders-tab-toolbar">
                <el-button
                  v-permission="'admin:orders:post'"
                  type="primary"
                  size="small"
                  plain
                  @click="createOrderVisible = true"
                  >{{ $t('新建订单') }}</el-button
                >
              </div>
              <el-table
                :data="orders"
                size="small"
                v-loading="tabLoading"
                :empty-text="$t('无订单')"
              >
                <el-table-column
                  prop="order_no"
                  :label="$t('订单号')"
                  min-width="190"
                >
                  <template #default="{ row }">
                    <el-link
                      type="primary"
                      :underline="false"
                      @click="openOrder(row)"
                      >{{ row.order_no }}</el-link
                    >
                  </template>
                </el-table-column>
                <el-table-column
                  prop="product_name"
                  :label="$t('商品')"
                  min-width="160"
                >
                  <template #default="{ row }">{{
                    row.product_name || '-'
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('应付')" width="110" align="right">
                  <template #default="{ row }"
                    ><span class="num-cell"
                      >{{ curSymbol }}{{ fmtMoney(row.payable_amount) }}</span
                    ></template
                  >
                </el-table-column>
                <el-table-column :label="$t('状态')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="(ORDER_STATUS[row.status]?.type as any) || 'info'"
                    >
                      {{ ORDER_STATUS[row.status]?.text || row.status }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('创建时间')" width="165">
                  <template #default="{ row }">{{
                    fmtTime(row.created_at)
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('操作')" width="200" align="center">
                  <template #default="{ row }">
                    <template v-if="row.status === 0">
                      <span v-permission="'admin:orders::adjust:post'">
                        <el-link
                          type="primary"
                          :underline="false"
                          @click="openAdjustOrder(row)"
                          >{{ $t('改价') }}</el-link
                        >
                        <el-divider direction="vertical" />
                      </span>
                      <span v-permission="'admin:orders::pay-balance:post'">
                        <el-link
                          type="warning"
                          :underline="false"
                          @click="payOrderByBalance(row)"
                          >{{ $t('余额扣款') }}</el-link
                        >
                        <el-divider direction="vertical" />
                      </span>
                      <el-popconfirm
                        :title="
                          voucherHold(row)
                            ? $t(
                                '客户已提交付款凭证，请先核对钱到没到。取消后订单不可恢复，支付单会一起关闭，确认取消？'
                              )
                            : $t('取消后该订单不可恢复，确认取消？')
                        "
                        :width="voucherHold(row) ? 280 : 150"
                        @confirm="cancelOrder(row)"
                      >
                        <template #reference>
                          <el-link type="danger" :underline="false">{{
                            $t('取消')
                          }}</el-link>
                        </template>
                      </el-popconfirm>
                    </template>
                    <span v-else style="color: var(--el-text-color-placeholder)"
                      >-</span
                    >
                  </template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- ==================== 账单 ==================== -->
            <el-tab-pane :label="$t('账单')" name="invoices">
              <el-table
                :data="invoices"
                size="small"
                v-loading="tabLoading"
                :empty-text="$t('无账单')"
              >
                <el-table-column
                  prop="invoice_no"
                  :label="$t('账单号')"
                  min-width="190"
                >
                  <template #default="{ row }">
                    <el-link
                      type="primary"
                      :underline="false"
                      @click="openInvoice(row)"
                      >{{ row.invoice_no }}</el-link
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('总额')" width="110" align="right">
                  <template #default="{ row }"
                    ><span class="num-cell"
                      >{{ curSymbol }}{{ fmtMoney(row.total_amount) }}</span
                    ></template
                  >
                </el-table-column>
                <el-table-column :label="$t('应付')" width="110" align="right">
                  <template #default="{ row }"
                    ><span class="num-cell"
                      >{{ curSymbol }}{{ fmtMoney(row.payable_amount) }}</span
                    ></template
                  >
                </el-table-column>
                <el-table-column :label="$t('状态')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="
                        (INVOICE_STATUS[row.status]?.type as any) || 'info'
                      "
                    >
                      {{ INVOICE_STATUS[row.status]?.text || row.status }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('生成时间')" width="165">
                  <template #default="{ row }">{{
                    fmtTime(row.created_at)
                  }}</template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- ==================== 交易记录 ==================== -->
            <el-tab-pane :label="$t('交易记录')" name="transactions">
              <smart-stat-grid
                v-if="txSummary"
                :items="txCards"
                min-width="180px"
              />
              <el-table
                :data="transactions"
                size="small"
                v-loading="tabLoading"
                :empty-text="$t('暂无交易记录')"
              >
                <el-table-column :label="$t('流水号')" min-width="180">
                  <template #default="{ row }">{{
                    row.transaction_no || `#${row.id}`
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('类型')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      effect="plain"
                      :type="(TX_TAG[row.transaction_type] as any) || 'info'"
                      >{{ t(TX_TYPE[row.transaction_type] || '-') }}</el-tag
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('金额')" width="120" align="right">
                  <template #default="{ row }">
                    <span
                      class="num-cell"
                      :class="{
                        'num-in': Number(row.amount) > 0,
                        'num-out': Number(row.amount) < 0
                      }"
                      >{{ Number(row.amount) > 0 ? '+' : ''
                      }}{{ fmtMoney(row.amount) }}</span
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('支付方式')" width="110">
                  <template #default="{ row }">{{
                    row.pay_method || '-'
                  }}</template>
                </el-table-column>
                <el-table-column
                  :label="$t('描述')"
                  min-width="200"
                  show-overflow-tooltip
                >
                  <template #default="{ row }">{{
                    txDescText(row.description)
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('时间')" width="160">
                  <template #default="{ row }">{{
                    fmtTime(row.created_at)
                  }}</template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- ==================== 工单 ==================== -->
            <el-tab-pane :label="$t('工单')" name="tickets">
              <el-table
                :data="tickets"
                size="small"
                v-loading="tabLoading"
                :empty-text="$t('暂无工单')"
              >
                <el-table-column
                  prop="ticket_no"
                  :label="$t('工单号')"
                  width="150"
                >
                  <template #default="{ row }">
                    <el-link
                      type="primary"
                      :underline="false"
                      @click="router.push(`/support/tickets/${row.id}`)"
                      >{{ row.ticket_no }}</el-link
                    >
                  </template>
                </el-table-column>
                <el-table-column
                  prop="title"
                  :label="$t('主题')"
                  min-width="220"
                  show-overflow-tooltip
                />
                <el-table-column :label="$t('分类')" width="110">
                  <template #default="{ row }">{{
                    row.category_name || '-'
                  }}</template>
                </el-table-column>
                <el-table-column
                  :label="$t('优先级')"
                  width="80"
                  align="center"
                >
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      effect="plain"
                      :type="
                        (TICKET_PRIORITY[row.priority]?.type as any) || 'info'
                      "
                      >{{
                        TICKET_PRIORITY[row.priority]?.text || row.priority
                      }}</el-tag
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('状态')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="(TICKET_STATUS[row.status]?.type as any) || 'info'"
                      >{{
                        TICKET_STATUS[row.status]?.text || row.status
                      }}</el-tag
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('受理人')" width="110">
                  <template #default="{ row }">{{
                    row.assigned_admin_name || '-'
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('提交时间')" width="160">
                  <template #default="{ row }">{{
                    fmtTime(row.created_at)
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('上次回复')" width="160">
                  <template #default="{ row }">{{
                    fmtTime(row.last_reply_at)
                  }}</template>
                </el-table-column>
              </el-table>
            </el-tab-pane>

            <!-- ==================== 日志 ==================== -->
            <el-tab-pane :label="$t('日志')" name="logs">
              <el-space wrap class="filter-bar">
                <el-select
                  v-model="logWhere.source"
                  :placeholder="$t('来源')"
                  clearable
                  style="width: 120px"
                  @change="loadLogs(1)"
                >
                  <el-option
                    v-for="(v, k) in ACTIVITY_SOURCE"
                    :key="k"
                    :value="k"
                    :label="t(v)"
                  />
                </el-select>
                <el-date-picker
                  v-model="logRange"
                  type="datetimerange"
                  value-format="YYYY-MM-DD HH:mm:ss"
                  :start-placeholder="$t('开始')"
                  :end-placeholder="$t('结束')"
                  style="width: 340px"
                  @change="loadLogs(1)"
                />
                <el-input
                  v-model="logWhere.keyword"
                  :placeholder="$t('描述 / 动作 / IP / 失败原因')"
                  clearable
                  style="width: 240px"
                  @keyup.enter="loadLogs(1)"
                />
                <el-button type="primary" @click="loadLogs(1)">{{
                  $t('搜索')
                }}</el-button>
                <el-button @click="resetLogs">{{ $t('重置') }}</el-button>
              </el-space>
              <el-table
                :data="logs"
                size="small"
                v-loading="logLoading"
                :empty-text="$t('暂无日志')"
              >
                <el-table-column :label="$t('时间')" width="160" prop="time" />
                <el-table-column :label="$t('来源')" width="80" align="center">
                  <template #default="{ row }">
                    <el-tag size="small" effect="plain">{{
                      t(ACTIVITY_SOURCE[row.source] || row.source)
                    }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('描述')" min-width="260">
                  <template #default="{ row }">
                    <el-link
                      v-if="row.ref_type === 'instance' && row.ref_id"
                      type="primary"
                      :underline="false"
                      @click="router.push(`/res/instances/${row.ref_id}`)"
                      >{{ row.desc }}</el-link
                    >
                    <span v-else>{{ row.desc }}</span>
                    <div class="sub-id">{{ row.action }}</div>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('结果')" width="80" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="row.result === 'ok' ? 'success' : 'danger'"
                      >{{
                        row.result === 'ok' ? $t('成功') : $t('失败')
                      }}</el-tag
                    >
                  </template>
                </el-table-column>
                <el-table-column
                  :label="$t('失败原因')"
                  min-width="200"
                  show-overflow-tooltip
                >
                  <template #default="{ row }">
                    <span class="num-out">{{ row.error || '' }}</span>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('操作人')" width="120">
                  <template #default="{ row }">
                    {{ row.actor || '-' }}
                    <div class="sub-id">{{ row.actor_type }}</div>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('IP')" width="140" prop="ip" />
              </el-table>
              <div class="pager">
                <el-pagination
                  v-model:current-page="logPage"
                  :page-size="logLimit"
                  :total="logTotal"
                  layout="total, prev, pager, next"
                  small
                  @current-change="loadLogs"
                />
              </div>
            </el-tab-pane>

            <!-- ==================== 通知日志 ==================== -->
            <el-tab-pane :label="$t('通知日志')" name="notify">
              <el-space wrap class="filter-bar">
                <el-radio-group
                  v-model="notifyWhere.channel"
                  size="small"
                  @change="loadNotify(1)"
                >
                  <el-radio-button value="">{{ $t('全部') }}</el-radio-button>
                  <el-radio-button
                    v-for="ch in notifyChannels"
                    :key="ch"
                    :value="ch"
                    >{{ t(NOTIFY_CHANNEL_TEXT[ch] || ch) }}</el-radio-button
                  >
                </el-radio-group>
                <el-select
                  v-model="notifyWhere.status"
                  :placeholder="$t('是否成功')"
                  clearable
                  style="width: 110px"
                  @change="loadNotify(1)"
                >
                  <el-option :value="1" :label="$t('成功')" />
                  <el-option :value="-1" :label="$t('失败')" />
                </el-select>
                <el-input
                  v-model="notifyWhere.keyword"
                  :placeholder="$t('内容 / 收件方 / 事件')"
                  clearable
                  style="width: 220px"
                  @keyup.enter="loadNotify(1)"
                />
                <el-button type="primary" @click="loadNotify(1)">{{
                  $t('搜索')
                }}</el-button>
              </el-space>
              <el-table
                :data="notifyLogs"
                size="small"
                v-loading="notifyLoading"
                :empty-text="$t('暂无通知记录')"
              >
                <el-table-column prop="id" label="ID" width="80" />
                <el-table-column
                  :label="$t('时间')"
                  width="160"
                  prop="created_at"
                />
                <el-table-column :label="$t('渠道')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag size="small" effect="plain">{{
                      t(NOTIFY_CHANNEL_TEXT[row.channel] || row.channel)
                    }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column
                  :label="$t('事件')"
                  width="150"
                  prop="event"
                  show-overflow-tooltip
                />
                <el-table-column :label="$t('内容')" min-width="300">
                  <template #default="{ row }">
                    <div v-if="row.subject" class="nt-subject">{{
                      row.subject
                    }}</div>
                    <div class="nt-content">{{ row.content }}</div>
                  </template>
                </el-table-column>
                <el-table-column
                  :label="$t('收件方')"
                  width="170"
                  prop="recipient"
                  show-overflow-tooltip
                />
                <el-table-column
                  :label="$t('是否成功')"
                  width="80"
                  align="center"
                >
                  <template #default="{ row }">
                    <el-icon
                      v-if="row.status === 1"
                      color="var(--el-color-success)"
                      :size="18"
                      ><SuccessFilled
                    /></el-icon>
                    <el-icon v-else color="var(--el-color-danger)" :size="18"
                      ><CircleCloseFilled
                    /></el-icon>
                  </template>
                </el-table-column>
                <el-table-column
                  :label="$t('失败原因')"
                  min-width="180"
                  show-overflow-tooltip
                >
                  <template #default="{ row }"
                    ><span class="num-out">{{
                      row.error || ''
                    }}</span></template
                  >
                </el-table-column>
              </el-table>
              <div class="pager">
                <el-pagination
                  v-model:current-page="notifyPage"
                  :page-size="notifyLimit"
                  :total="notifyTotal"
                  layout="total, prev, pager, next"
                  small
                  @current-change="loadNotify"
                />
              </div>
            </el-tab-pane>

            <!-- ==================== 实名核验 / 调证 ==================== -->
            <!-- 实名状态、手工设置的变更记录（需求表 #12），核验记录和调证 -->
            <!-- lazy：点开这个页签才取变更记录，不是每打开一次租户详情就取一次 -->
            <el-tab-pane
              :label="$t('实名核验')"
              name="realname"
              lazy
            >
              <div class="rn-status">
                <span>{{ $t('实名状态') }}</span>
                <el-tag
                  size="small"
                  effect="plain"
                  :type="realNameStatusTag(tenant.real_name_status) as any"
                >
                  {{ realNameStatusText(tenant.real_name_status) }}
                </el-tag>
                <el-button
                  v-permission="PERM_SET_REALNAME_STATUS"
                  size="small"
                  @click="rnStatusVisible = true"
                >
                  {{ $t('设置实名状态') }}
                </el-button>
              </div>
              <el-alert
                type="info"
                :closable="false"
                show-icon
                class="rn-tip"
                :title="$t('查看完整证件信息会被记录')"
                :description="
                  $t(
                    '「查看完整证件号」需要单独授权，且每次查看都会写一条操作日志（谁、何时、查了哪条核验单），可在「系统管理 → 操作日志」中按模块 realname 查询。该能力用于依法配合公安调证，请勿用于其它用途。'
                  )
                "
              />
              <el-table
                :data="rnRows"
                v-loading="rnLoading"
                size="small"
                :empty-text="$t('该租户暂无核验记录')"
              >
                <el-table-column prop="id" label="ID" width="70" />
                <el-table-column :label="$t('来源')" width="100">
                  <template #default="{ row }">{{
                    realNameVerifySourceText(row.source)
                  }}</template>
                </el-table-column>
                <el-table-column
                  prop="provider"
                  :label="$t('渠道')"
                  width="140"
                >
                  <template #default="{ row }">{{
                    row.provider || '-'
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('结果')" width="90" align="center">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      effect="plain"
                      :type="realNameVerifyStatusTag(row.status) as any"
                    >
                      {{ realNameVerifyStatusText(row.status) }}
                    </el-tag>
                  </template>
                </el-table-column>
                <el-table-column
                  prop="cert_name"
                  :label="$t('姓名')"
                  width="110"
                >
                  <template #default="{ row }">{{
                    row.cert_name || '-'
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('证件号')" min-width="180">
                  <template #default="{ row }"
                    ><span class="rn-mask">{{
                      row.cert_no_mask || '-'
                    }}</span></template
                  >
                </el-table-column>
                <el-table-column :label="$t('时间')" width="160">
                  <template #default="{ row }">{{
                    row.created_at || '-'
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('操作')" width="150" align="center">
                  <template #default="{ row }">
                    <el-link
                      v-if="row.has_full_cert"
                      type="danger"
                      :underline="false"
                      @click="openFullCert(row)"
                    >
                      {{ $t('查看完整证件号') }}
                    </el-link>
                    <span v-else class="rn-none">{{ $t('未留存') }}</span>
                  </template>
                </el-table-column>
              </el-table>
              <!-- 手工设置的变更记录：谁、什么时候、从什么改成什么、原因 -->
              <div class="rn-logs-title">{{ $t('实名状态变更记录') }}</div>
              <RealnameStatusLogs :tenant-id="tenantId" :seq="rnStatusSeq" />
            </el-tab-pane>

            <!-- ==================== 跟进记录 ==================== -->
            <el-tab-pane :label="$t('跟进记录')" name="notes">
              <div class="note-form" v-permission="'admin:tenants::notes:post'">
                <el-select v-model="noteForm.kind" style="width: 110px">
                  <el-option
                    v-for="(v, k) in NOTE_KINDS"
                    :key="k"
                    :value="k"
                    :label="t(v)"
                  />
                </el-select>
                <el-input
                  v-model="noteForm.content"
                  type="textarea"
                  :rows="2"
                  maxlength="4000"
                  :placeholder="
                    $t('记录本次跟进：沟通内容、客户诉求、下一步安排…')
                  "
                  class="note-input"
                />
                <div class="note-form-actions">
                  <el-checkbox v-model="noteForm.pinned">{{
                    $t('置顶')
                  }}</el-checkbox>
                  <el-button
                    type="primary"
                    :loading="noteSaving"
                    @click="submitNote"
                    >{{ $t('添加记录') }}</el-button
                  >
                </div>
              </div>
              <el-table
                :data="notes"
                size="small"
                v-loading="notesLoading"
                :empty-text="$t('暂无跟进记录')"
              >
                <el-table-column
                  :label="$t('时间')"
                  width="160"
                  prop="created_at"
                />
                <el-table-column :label="$t('类型')" width="80" align="center">
                  <template #default="{ row }">
                    <el-tag size="small" effect="plain">{{
                      t(NOTE_KINDS[row.kind] || row.kind)
                    }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('内容')" min-width="360">
                  <template #default="{ row }">
                    <el-tag
                      v-if="row.pinned"
                      size="small"
                      type="warning"
                      style="margin-right: 6px"
                      >{{ $t('置顶') }}</el-tag
                    >
                    <span class="note-content">{{ row.content }}</span>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('记录人')" width="120">
                  <template #default="{ row }">{{
                    row.admin_name || `#${row.admin_id}`
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('操作')" width="130" align="center">
                  <template #default="{ row }">
                    <el-link
                      type="primary"
                      :underline="false"
                      v-permission="'admin:tenants::notes::put'"
                      @click="togglePin(row)"
                      >{{ row.pinned ? $t('取消置顶') : $t('置顶') }}</el-link
                    >
                    <el-divider direction="vertical" />
                    <el-popconfirm
                      :title="$t('确认删除这条记录？')"
                      @confirm="removeNote(row)"
                    >
                      <template #reference>
                        <el-link
                          type="danger"
                          :underline="false"
                          v-permission="'admin:tenants::notes::delete'"
                          >{{ $t('删除') }}</el-link
                        >
                      </template>
                    </el-popconfirm>
                  </template>
                </el-table-column>
              </el-table>
              <div class="pager">
                <el-pagination
                  v-model:current-page="notesPage"
                  :page-size="notesLimit"
                  :total="notesTotal"
                  layout="total, prev, pager, next"
                  small
                  @current-change="loadNotes"
                />
              </div>
            </el-tab-pane>

            <!-- ==================== 推广关系 ==================== -->
            <el-tab-pane :label="$t('推广关系')"
              name="referral"
            >
              <div v-loading="tabLoading" v-if="referral">
                <smart-stat-grid :items="referralCards" min-width="180px" />
                <el-descriptions
                  :column="2"
                  border
                  size="small"
                  style="margin: 12px 0"
                >
                  <el-descriptions-item :label="$t('推荐人')">
                    <template v-if="referral.referrer">
                      <el-link
                        v-if="referral.referrer.tenant_id"
                        type="primary"
                        :underline="false"
                        @click="
                          router.push(
                            `/customer/tenants/${referral.referrer.tenant_id}`
                          )
                        "
                        >{{
                          referral.referrer.tenant_name ||
                          referral.referrer.username
                        }}</el-link
                      >
                      <span v-else>{{ referral.referrer.username }}</span>
                      <kit-text
                        type="placeholder"
                        size="xs"
                        style="margin-left: 8px"
                        >{{ $t('绑定于') }}
                        {{ referral.referrer.bound_at }}</kit-text
                      >
                    </template>
                    <span v-else>{{ $t('无（自然注册）') }}</span>
                  </el-descriptions-item>
                  <el-descriptions-item :label="$t('佣金笔数')">{{
                    referral.commission_count
                  }}</el-descriptions-item>
                </el-descriptions>
                <div class="ov-title">{{ $t('他推荐的客户') }}</div>
                <el-table
                  :data="referral.referees"
                  size="small"
                  :empty-text="$t('尚未推荐任何客户')"
                >
                  <el-table-column
                    :label="$t('用户')"
                    min-width="160"
                    prop="username"
                  />
                  <el-table-column :label="$t('租户')" min-width="200">
                    <template #default="{ row }">
                      <el-link
                        v-if="row.tenant_id"
                        type="primary"
                        :underline="false"
                        @click="
                          router.push(`/customer/tenants/${row.tenant_id}`)
                        "
                        >{{ row.tenant_name || `#${row.tenant_id}` }}</el-link
                      >
                      <span v-else>-</span>
                    </template>
                  </el-table-column>
                  <el-table-column
                    :label="$t('绑定时间')"
                    width="160"
                    prop="bound_at"
                  />
                </el-table>
              </div>
            </el-tab-pane>
            <!-- 迁移来的旧系统历史（账单 / 余额流水 / 支付流水），只读；只有迁移客户才有内容 -->
            <el-tab-pane
              v-if="moduleOn('migration')"
              :label="$t('历史记录')"
              name="history"
            >
              <div v-loading="tabLoading">
                <div class="tab-toolbar">
                  <el-radio-group
                    v-model="legacyKind"
                    size="small"
                    @change="loadLegacy(1)"
                  >
                    <el-radio-button value="">{{ $t('全部') }}</el-radio-button>
                    <el-radio-button value="invoice">{{
                      $t('账单')
                    }}</el-radio-button>
                    <el-radio-button value="credit">{{
                      $t('余额变动')
                    }}</el-radio-button>
                    <el-radio-button value="transaction">{{
                      $t('支付流水')
                    }}</el-radio-button>
                  </el-radio-group>
                  <kit-text type="placeholder" size="xs">
                    {{
                      $t(
                        '来自旧系统（魔方财务 / 魔方业务系统）的历史，只读，不进本系统资金账'
                      )
                    }}
                  </kit-text>
                </div>
                <el-table :data="legacy" border size="small">
                  <el-table-column
                    :label="$t('时间')"
                    prop="occurred_at"
                    width="160"
                  />
                  <el-table-column :label="$t('类型')" width="100">
                    <template #default="{ row }">
                      {{ legacyKindText(row.kind) }}
                    </template>
                  </el-table-column>
                  <el-table-column
                    :label="$t('摘要')"
                    prop="title"
                    min-width="220"
                    show-overflow-tooltip
                  />
                  <el-table-column
                    :label="$t('金额')"
                    prop="amount"
                    width="120"
                    align="right"
                  />
                  <el-table-column
                    :label="$t('状态')"
                    prop="status"
                    width="110"
                  />
                  <el-table-column :label="$t('来源')" width="140">
                    <template #default="{ row }">
                      {{ row.source_system }} #{{ row.source_id }}
                    </template>
                  </el-table-column>
                </el-table>
                <el-pagination
                  v-if="legacyTotal > 20"
                  layout="prev, pager, next, total"
                  :total="legacyTotal"
                  :page-size="20"
                  :current-page="legacyPage"
                  style="margin-top: 12px; justify-content: flex-end"
                  @current-change="loadLegacy"
                />
              </div>
            </el-tab-pane>
          </el-tabs>
        </kit-card>

        <!-- 完整证件信息（调证） -->
        <!-- 设置实名状态（需求表 #12）：设完重新取租户、变更记录，日志页签下次打开重新取 -->
        <RealnameStatusDialog
          v-model="rnStatusVisible"
          :tenant="tenant"
          @done="onRealnameStatusSet"
        />
        <kit-modal
          v-model="fullCertVisible"
          :title="$t('完整证件信息（本次查看已记入操作日志）')"
          width="520px"
        >
          <el-descriptions v-if="fullCert" :column="1" border size="small">
            <el-descriptions-item :label="$t('租户')">{{
              fullCert.tenant_name || fullCert.tenant_id
            }}</el-descriptions-item>
            <el-descriptions-item :label="$t('核验单')"
              >#{{ fullCert.verification_id }} ·
              {{ fullCert.provider }}</el-descriptions-item
            >
            <el-descriptions-item :label="$t('姓名')">{{
              fullCert.cert_name || '-'
            }}</el-descriptions-item>
            <el-descriptions-item :label="$t('证件号')"
              ><b class="rn-full">{{
                fullCert.cert_no
              }}</b></el-descriptions-item
            >
            <el-descriptions-item :label="$t('核验时间')">{{
              fullCert.created_at || '-'
            }}</el-descriptions-item>
            <el-descriptions-item :label="$t('审计日志')"
              >#{{ fullCert.audit_log_id }}（系统管理 →
              操作日志可查）</el-descriptions-item
            >
          </el-descriptions>
          <template #footer>
            <el-button @click="fullCertVisible = false">{{
              $t('关闭')
            }}</el-button>
          </template>
        </kit-modal>

        <OrderDetailModal
          v-model="orderVisible"
          :order="orderData"
          :loading="orderLoading"
          admin
        />
        <AdminCreateOrderModal
          v-model="createOrderVisible"
          :tenant-id="tenantId"
          @done="reloadOrders"
        />
        <AdminAdjustOrderModal
          v-model="adjustOrderVisible"
          :order="adjustOrderRow"
          @done="reloadOrders"
        />
        <InvoiceDetailModal
          v-model="invoiceVisible"
          :invoice="invoiceData"
          :loading="invoiceLoading"
        />

        <!-- 调账 -->
        <kit-modal
          v-model="adjustVisible"
          :title="t('资产调账 — 账户 #{v1}', { v1: adjustAcct?.id })"
          width="420px"
        >
          <el-form label-width="90px">
            <el-form-item :label="$t('调整金额')">
              <el-input-number
                v-model="adjustAmount"
                :precision="2"
                style="width: 180px"
              />
              <kit-text type="placeholder" size="xs" style="margin-left: 6px">{{
                $t('正充值负扣款')
              }}</kit-text>
            </el-form-item>
            <el-form-item :label="$t('原因')"
              ><el-input v-model="adjustReason" :placeholder="$t('必填')"
            /></el-form-item>
            <el-form-item :label="$t('备注')"
              ><el-input v-model="adjustRemark"
            /></el-form-item>
          </el-form>
          <template #footer>
            <el-button @click="adjustVisible = false">{{
              $t('取消')
            }}</el-button>
            <el-button
              type="primary"
              :loading="adjusting"
              @click="submitAdjust"
              >{{ $t('确认调账') }}</el-button
            >
          </template>
        </kit-modal>

        <!-- 账户流水 -->
        <kit-modal
          v-model="txVisible"
          :title="t('账户流水 #{v1}', { v1: txAcctId })"
          width="760px"
        >
          <el-table
            :data="txRows"
            v-loading="txLoading"
            size="small"
            :empty-text="$t('暂无流水')"
          >
            <el-table-column
              prop="transaction_no"
              :label="$t('流水号')"
              min-width="150"
            >
              <template #default="{ row }">{{
                row.transaction_no || `#${row.id}`
              }}</template>
            </el-table-column>
            <el-table-column
              prop="amount"
              :label="$t('金额')"
              width="110"
              align="right"
            >
              <template #default="{ row }">
                <span
                  class="num-cell"
                  :class="{
                    'num-in': Number(row.amount) > 0,
                    'num-out': Number(row.amount) < 0
                  }"
                >
                  {{ Number(row.amount) > 0 ? '+' : ''
                  }}{{ fmtMoney(row.amount) }}
                </span>
              </template>
            </el-table-column>
            <el-table-column
              prop="balance_after"
              :label="$t('变动后')"
              width="110"
              align="right"
            >
              <template #default="{ row }"
                ><span class="num-cell">{{
                  fmtMoney(row.balance_after)
                }}</span></template
              >
            </el-table-column>
            <el-table-column
              prop="description"
              :label="$t('说明')"
              min-width="160"
            >
              <template #default="{ row }">{{
                txDescText(row.description)
              }}</template>
            </el-table-column>
            <el-table-column :label="$t('时间')" width="160">
              <template #default="{ row }">{{
                fmtTime(row.created_at)
              }}</template>
            </el-table-column>
          </el-table>
        </kit-modal>
      </template>

      <el-result v-else-if="!loading" icon="error" :title="$t('租户不存在')">
        <template #extra>
          <el-button type="primary" @click="router.push('/customer/tenants')">{{
            $t('返回列表')
          }}</el-button>
        </template>
      </el-result>
    </div>
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, loadCurrencies } from '@/utils/currency';
  loadCurrencies();
  import { ref, reactive, computed, watch, onMounted } from 'vue';
  import { art, useI18n } from '#/admin/kit';
  import { moduleOn } from '#/console/edition';
  import { PERM_SET_REALNAME_STATUS } from '#/api/admin-realname';
  import RealnameStatusDialog from '#/views/admin/customer/parts/realname-status-dialog.vue';
  import RealnameStatusLogs from '#/views/admin/customer/parts/realname-status-logs.vue';
  import type { Component } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { createLoadGate, pickChanged } from '#/utils/load-gate';
  import { orderPayCheckFailed } from '#/admin/order-pay-check';
  import { ElMessageBox } from 'element-plus';
  import {
    Wallet,
    CreditCard,
    Present,
    Money,
    Coin,
    Document,
    Timer,
    WarningFilled,
    SuccessFilled,
    CircleCloseFilled,
    Share,
    User
  } from '@element-plus/icons-vue';
  import { voucherHold } from '#/console/voucher-hold';
  import {
    adminGetTenant,
    adminUpdateTenant,
    adminFreezeTenant,
    adminUnfreezeTenant,
    adminListTenantAccounts,
    adminAdjustAccount,
    adminFreezeAccount,
    adminUnfreezeAccount,
    adminListAccountTransactions,
    adminListInstances,
    listAdminOrders,
    listAdminInvoices,
    listAdminTransactions,
    adminGetOrder,
    cancelAdminOrder,
    adminPayOrderByBalance,
    adminGetInvoice,
    fmtMoney,
    fmtTime,
    TENANT_STATUS,
    SI_STATUS,
    ORDER_STATUS,
    INVOICE_STATUS,
    CYCLE_TEXT,
    tenantTypeText,
    realNameStatusText,
    realNameStatusTag,
    realNameVerifyStatusText,
    realNameVerifyStatusTag,
    realNameVerifySourceText,
    adminListTenantVerifications,
    adminGetFullCert,
    txDescText,
    type OrderInfo
  } from '@/api/smart/finance';
  import {
    adminListInstanceHosts,
    PROVISION_STATUS
  } from '@/api/smart/admin-instance';
  import {
    adminListTickets,
    TICKET_STATUS,
    TICKET_PRIORITY
  } from '@/api/smart/ticket';
  import { listAdmins } from '@/api/smart/admin-system';
  import { listLegacyRecords, type LegacyRecord } from '@/api/smart/migration';
  import {
    getTenantSummary,
    updateTenantProfile,
    listTenantNotes,
    createTenantNote,
    pinTenantNote,
    deleteTenantNote,
    listTenantActivityLogs,
    listTenantNotificationLogs,
    getTenantTransactionSummary,
    getTenantReferral,
    impersonateTenant,
    listCustomerGroups,
    NOTE_KINDS,
    ACTIVITY_SOURCE,
    NOTIFY_CHANNEL_TEXT,
    type TenantSummary,
    type TenantNote,
    type ActivityLog,
    type NotificationLog,
    type TransactionSummary,
    type TenantReferral,
    type CustomerGroup
  } from '@/api/smart/crm';
  import OrderDetailModal from '@/components/smart/OrderDetailModal.vue';
  import InvoiceDetailModal from '@/components/smart/InvoiceDetailModal.vue';
  import AdminCreateOrderModal from '@/components/smart/AdminCreateOrderModal.vue';
  import AdminAdjustOrderModal from '@/components/smart/AdminAdjustOrderModal.vue';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';

  defineOptions({ name: 'TenantDetail' });

  const { t } = useI18n();

  const route = useRoute();
  const router = useRouter();
  const tenantId = Number(route.params.id || 0);

  const ACCT_TYPE: Record<number, string> = {
    1: '现金账户',
    2: '信用账户',
    3: '赠送账户'
  };
  const ACCT_ICON: Record<number, Component> = {
    1: Wallet,
    2: CreditCard,
    3: Present
  };
  const ACCOUNT_STATUS_TEXT: Record<number, string> = {
    1: '正常',
    2: '未激活',
    3: '已禁用',
    4: '已锁定',
    5: '待验证'
  };
  const TX_TYPE: Record<number, string> = {
    1: '支付',
    2: '退款',
    3: '充值',
    4: '扣款',
    5: '调整',
    6: '提现',
    7: '佣金'
  };
  const TX_TAG: Record<number, string> = {
    1: 'success',
    3: 'success',
    2: 'danger',
    6: 'danger',
    7: 'danger',
    4: 'info',
    5: 'warning'
  };

  const loading = ref(false);
  const tenant = ref<any>(null);
  /**
   * 跟着模块开关的页签 → 模块名（站点在配置文件里关掉数据迁移时没有「历史记录」）。
   * 地址里带的页签没有时回到客户摘要
   */
  const MODULE_TABS: Record<string, string> = { history: 'migration' };
  const tabOf = (name?: string) =>
    name && moduleOn(MODULE_TABS[name]) ? name : 'overview';
  const tab = ref(tabOf(route.query.tab as string));

  /*
   * 「资料」页签的两块各有一个门（utils/load-gate.ts）：基础信息跟着客户资料取，CRM 设置跟着客户摘要取。
   * 以前摘要没取到时 CRM 这几项是默认值（未分配、免打扰关、内部账号关），点保存就把原来的冲掉。
   * 现在哪块没取到就不交哪块；保存只交改过的字段（两个接口都是「没带的不改」）。
   */
  const tenantGate = createLoadGate<any>({
    onBlocked: () => KitMessage.error(t('数据没取到，不能保存'))
  });
  const summaryGate = createLoadGate<TenantSummary>();
  const load = async () => {
    loading.value = true;
    const r = await tenantGate.load(() => adminGetTenant(tenantId));
    if (r.status === 'stale') return;
    if (r.status === 'ok') {
      tenant.value = r.data;
      resetProfile();
    } else {
      tenant.value = null;
    }
    loading.value = false;
  };

  // ==================== 客户摘要 ====================
  const summaryLoading = ref(false);
  const summary = ref<TenantSummary | null>(null);
  const loadSummary = async () => {
    summaryLoading.value = true;
    const r = await summaryGate.load(() => getTenantSummary(tenantId));
    if (r.status === 'stale') return;
    if (r.status === 'ok') {
      summary.value = r.data;
      resetCrmForm();
    } else {
      KitMessage.error(r.message || t('加载客户摘要失败'));
    }
    summaryLoading.value = false;
  };

  const financeCards = computed<StatItem[]>(() => {
    const f = summary.value?.finance;
    if (!f) return [];
    return [
      {
        label: t('总收入'),
        value: `${curSymbol.value}${f.total_income}`,
        sub: t('{v1} 笔实际收款', { v1: f.income_count }),
        tone: 'success',
        icon: Money,
        emphasis: true
      },
      {
        label: t('总支出'),
        value: `${curSymbol.value}${f.total_expense}`,
        sub: t('{v1} 笔退款/提现', { v1: f.expense_count }),
        tone: 'info',
        icon: Coin
      },
      {
        label: t('未支付'),
        value: `${curSymbol.value}${f.unpaid_amount}`,
        sub: t('{v1} 张待付账单', { v1: f.unpaid_count }),
        tone: f.unpaid_count > 0 ? 'danger' : 'info',
        icon: Document,
        emphasis: f.unpaid_count > 0
      },
      {
        label: t('即将到期产品'),
        value: `${curSymbol.value}${f.expiring_amount}`,
        sub: t('{v1} 个 7 天内到期', { v1: f.expiring_count }),
        tone: f.expiring_count > 0 ? 'warning' : 'info',
        icon: Timer
      },
      {
        label: t('已到期产品'),
        value: `${curSymbol.value}${f.expired_amount}`,
        sub: t('{v1} 个已过期', { v1: f.expired_count }),
        tone: f.expired_count > 0 ? 'danger' : 'info',
        icon: WarningFilled
      },
      {
        label: t('余额'),
        value: `${curSymbol.value}${f.balance}`,
        sub: t('冻结 {cur}{v1} · 本月消费 {cur}{v2}', {
          cur: curSymbol.value,
          v1: f.frozen,
          v2: f.month_consumption
        }),
        tone: 'primary',
        icon: Wallet,
        emphasis: true
      }
    ];
  });

  const ticketCells = computed(() => {
    const tk = summary.value?.tickets;
    if (!tk) return [];
    return [
      { key: 'total', label: t('工单数'), value: tk.total, tone: 'primary' },
      {
        key: 'pending',
        label: t('待处理'),
        value: tk.pending,
        tone: 'warning'
      },
      {
        key: 'processing',
        label: t('处理中'),
        value: tk.processing,
        tone: 'primary'
      },
      {
        key: 'replied',
        label: t('已回复'),
        value: tk.replied,
        tone: 'success'
      },
      { key: 'closed', label: t('已关闭'), value: tk.closed, tone: 'info' }
    ];
  });

  // 概览页快速备注
  const quickNote = ref('');
  const submitQuickNote = async () => {
    const content = quickNote.value.trim();
    if (!content) return;
    noteSaving.value = true;
    try {
      await createTenantNote(tenantId, { kind: 'note', content });
      quickNote.value = '';
      KitMessage.success(t('已记录'));
      loadSummary();
      loadedTabs.delete('notes');
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      noteSaving.value = false;
    }
  };

  // ==================== 以该客户登录 ====================
  const impersonating = ref(false);
  const doImpersonate = async () => {
    try {
      await ElMessageBox.confirm(
        t(
          '将以该客户身份在新标签页进入用户端。本次操作会记入操作日志与该客户的登录记录。确认继续？'
        ),
        t('以该客户登录'),
        {
          confirmButtonText: t('确认登录'),
          cancelButtonText: t('取消'),
          type: 'warning'
        }
      );
    } catch {
      return;
    }
    impersonating.value = true;
    try {
      const r = await impersonateTenant(tenantId);
      const href = router.resolve({
        path: '/impersonate',
        query: { u: r.username }
      }).href;
      const win = window.open(href, '_blank');
      if (!win) {
        KitMessage.warning(t('浏览器拦截了新窗口，请允许弹出后重试'));
      }
    } catch (e: any) {
      KitMessage.error(e.message || t('登录失败'));
    } finally {
      impersonating.value = false;
    }
  };

  // ==================== 资料（基础 + CRM） ====================
  const admins = ref<any[]>([]);
  const groups = ref<CustomerGroup[]>([]);
  const saving = ref(false);
  const editForm = reactive<any>({
    name: '',
    contact_name: '',
    contact_phone: '',
    contact_email: '',
    address: '',
    credit_level: 0,
    remark: ''
  });
  const crmForm = reactive<{
    sales_admin_id: number;
    group_id: number;
    source: string;
    marketing_opt_in: boolean;
    notify_muted: boolean;
    is_internal: boolean;
  }>({
    sales_admin_id: 0,
    group_id: 0,
    source: '',
    marketing_opt_in: true,
    notify_muted: false,
    is_internal: false
  });

  /** 基础信息整理成交给后端的样子：取回来的原值和表单现在的值都过这一遍，才比得出哪几项改过 */
  const profileBody = (x: any) => ({
    name: x?.name || '',
    contact_name: x?.contact_name || '',
    contact_phone: x?.contact_phone || '',
    contact_email: x?.contact_email || '',
    address: x?.address || '',
    credit_level: String(Number(x?.credit_level || 0)),
    remark: x?.remark || ''
  });
  /** CRM 设置整理成交给后端的样子 */
  const crmBody = (c: {
    sales_admin_id?: number;
    group_id?: number;
    source?: string;
    marketing_opt_in?: boolean | number;
    notify_muted?: boolean | number;
    is_internal?: boolean | number;
  }) => ({
    sales_admin_id: c.sales_admin_id || 0,
    group_id: c.group_id || 0,
    source: c.source || '',
    marketing_opt_in: c.marketing_opt_in ? 1 : 0,
    notify_muted: c.notify_muted ? 1 : 0,
    is_internal: c.is_internal ? 1 : 0
  });
  /** 两块表单各是照哪一份数据填的：保存时拿它们比 */
  let profileBase = profileBody(null);
  let crmBase = crmBody({});

  /**
   * 客户自己在资料里填、还没收验证码核过的联系方式（后端放在 extra.contact_unverified 里，只列没核过的那几项；
   * 没有这个键就是都核过：老客户、管理员填的都没有）。只在和现在存着的值对得上时才提示
   */
  const contactUnverified = computed(() => {
    const u = tenant.value?.extra?.contact_unverified || {};
    return {
      email: !!u.email && u.email === (tenant.value?.contact_email || ''),
      phone: !!u.phone && u.phone === (tenant.value?.contact_phone || '')
    };
  });

  const resetProfile = () => {
    profileBase = profileBody(tenant.value);
    Object.assign(editForm, {
      ...profileBase,
      credit_level: Number(profileBase.credit_level)
    });
    resetCrmForm();
  };
  const resetCrmForm = () => {
    const c = summary.value?.crm;
    if (!c) return;
    crmBase = crmBody(c);
    Object.assign(crmForm, {
      sales_admin_id: crmBase.sales_admin_id,
      group_id: crmBase.group_id,
      source: crmBase.source,
      marketing_opt_in: !!crmBase.marketing_opt_in,
      notify_muted: !!crmBase.notify_muted,
      is_internal: !!crmBase.is_internal
    });
  };
  const submitProfile = async () => {
    // 客户资料没取到就不发请求：按钮禁用是给人看的，这一行才是保险
    if (!tenantGate.assertReady()) return;
    const basic = pickChanged(profileBase, profileBody(editForm));
    // CRM 设置没取到时，表单里的是默认值，不能交
    const crm = summaryGate.canSave.value
      ? pickChanged(crmBase, crmBody(crmForm))
      : {};
    if (!Object.keys(basic).length && !Object.keys(crm).length) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    saving.value = true;
    try {
      if (Object.keys(basic).length) await adminUpdateTenant(tenantId, basic);
      if (Object.keys(crm).length) await updateTenantProfile(tenantId, crm);
      KitMessage.success(t('已保存'));
      await load();
      await loadSummary();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      saving.value = false;
    }
  };

  // ==================== 资产账户 ====================
  const acctLoading = ref(false);
  const accounts = ref<any[]>([]);
  const loadAccounts = async () => {
    acctLoading.value = true;
    try {
      accounts.value = (await adminListTenantAccounts(tenantId)).list;
    } catch {
      accounts.value = [];
    } finally {
      acctLoading.value = false;
    }
  };
  const acctCards = computed<StatItem[]>(() =>
    accounts.value.map((a) => ({
      label: t('{v1} #{v2}', {
        v1: t(ACCT_TYPE[a.account_type] || '账户'),
        v2: a.id
      }),
      value: `${curSymbol.value}${Number(a.balance).toFixed(2)}`,
      sub: t('冻结 {cur}{v1}{v2}', {
        cur: curSymbol.value,
        v1: Number(a.frozen_amount || 0).toFixed(2),
        v2: a.status === 1 ? '' : ' · 账户已冻结'
      }),
      tone: a.status === 1 ? 'primary' : 'danger',
      icon: ACCT_ICON[a.account_type] || Wallet,
      emphasis: true
    }))
  );
  const doFreezeAcct = (row: any, freeze: boolean) =>
    (freeze
      ? adminFreezeAccount(row.id, '管理员操作')
      : adminUnfreezeAccount(row.id)
    )
      .then(() => {
        KitMessage.success(freeze ? t('账户已冻结') : t('账户已解冻'));
        loadAccounts();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  const adjustVisible = ref(false);
  const adjusting = ref(false);
  const adjustAmount = ref(0);
  const adjustReason = ref('');
  const adjustRemark = ref('');
  const adjustAcct = ref<any>(null);
  const openAdjust = (row: any) => {
    adjustAcct.value = row;
    adjustAmount.value = 0;
    adjustReason.value = '';
    adjustRemark.value = '';
    adjustVisible.value = true;
  };
  const submitAdjust = () => {
    if (!adjustReason.value) {
      KitMessage.error(t('请填写原因'));
      return;
    }
    adjusting.value = true;
    adminAdjustAccount(
      adjustAcct.value.id,
      adjustAmount.value.toFixed(2),
      adjustReason.value,
      adjustRemark.value || undefined
    )
      .then(() => {
        KitMessage.success(t('调账成功'));
        adjustVisible.value = false;
        loadAccounts();
        loadSummary();
        loadedTabs.delete('transactions');
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (adjusting.value = false));
  };

  const txVisible = ref(false);
  const txLoading = ref(false);
  const txAcctId = ref(0);
  const txRows = ref<any[]>([]);
  const openAcctTx = async (row: any) => {
    txAcctId.value = row.id;
    txRows.value = [];
    txVisible.value = true;
    txLoading.value = true;
    try {
      txRows.value = (
        await adminListAccountTransactions(row.id, { page: 1, limit: 50 })
      ).list;
    } catch (e: any) {
      KitMessage.error(e.message || t('加载流水失败'));
    } finally {
      txLoading.value = false;
    }
  };

  // ==================== 按页签懒加载 ====================
  const tabLoading = ref(false);
  const instances = ref<any[]>([]);
  const orders = ref<any[]>([]);
  const invoices = ref<any[]>([]);
  const transactions = ref<any[]>([]);
  const txSummary = ref<TransactionSummary | null>(null);
  const tickets = ref<any[]>([]);
  const referral = ref<TenantReferral | null>(null);

  // 历史记录（迁移来的旧系统数据）
  const legacy = ref<LegacyRecord[]>([]);
  const legacyKind = ref('');
  const legacyPage = ref(1);
  const legacyTotal = ref(0);
  const legacyKindText = (k: string) =>
    ({ invoice: t('账单'), credit: t('余额变动'), transaction: t('支付流水') })[
      k
    ] || k;
  const loadLegacy = async (page = 1) => {
    tabLoading.value = true;
    try {
      const res = await listLegacyRecords(tenantId, {
        kind: legacyKind.value,
        page,
        limit: 20
      });
      legacy.value = res.list;
      legacyTotal.value = res.count;
      legacyPage.value = page;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      tabLoading.value = false;
    }
  };
  const loadedTabs = new Set<string>();

  const isExpiringSoon = (v?: string) => {
    if (!v) return false;
    const d = new Date(v).getTime();
    return d > 0 && d - Date.now() < 7 * 86400 * 1000;
  };

  const loadTab = async (name: string) => {
    if (loadedTabs.has(name)) return;
    tabLoading.value = true;
    try {
      if (name === 'instances') {
        const list = (
          await adminListInstances({ page: 1, limit: 100, tenant_id: tenantId })
        ).list as any[];
        try {
          const ids = list.map((r) => r.id).filter(Boolean);
          const hosts = ids.length ? await adminListInstanceHosts(ids) : {};
          for (const r of list) r._host = hosts?.[String(r.id)] || null;
        } catch {
          /* ignore */
        }
        instances.value = list;
      } else if (name === 'orders') {
        orders.value = (
          await listAdminOrders({ page: 1, limit: 100, tenant_id: tenantId })
        ).list;
      } else if (name === 'invoices') {
        invoices.value = (
          await listAdminInvoices({ page: 1, limit: 100, tenant_id: tenantId })
        ).list;
      } else if (name === 'transactions') {
        const [sum, list] = await Promise.all([
          getTenantTransactionSummary(tenantId),
          listAdminTransactions({ page: 1, limit: 100, tenant_id: tenantId })
        ]);
        txSummary.value = sum;
        transactions.value = list.list;
      } else if (name === 'tickets') {
        tickets.value = (
          await adminListTickets({ page: 1, limit: 100, tenant_id: tenantId })
        ).list;
      } else if (name === 'logs') {
        await loadLogs(1);
      } else if (name === 'notify') {
        await loadNotify(1);
      } else if (name === 'realname') {
        // 变更记录由 RealnameStatusLogs 自己取
        await loadVerifications();
      } else if (name === 'notes') {
        await loadNotes(1);
      } else if (name === 'referral') {
        referral.value = await getTenantReferral(tenantId);
      } else if (name === 'history') {
        await loadLegacy(1);
      } else if (name === 'profile') {
        if (!admins.value.length) {
          try {
            admins.value = (await listAdmins({ page: 1, limit: 200 })).list;
          } catch {
            /* 无权限看管理员列表时下拉留空 */
          }
        }
        if (!groups.value.length) {
          try {
            groups.value = await listCustomerGroups();
          } catch {
            /* ignore */
          }
        }
        resetProfile();
      }
      loadedTabs.add(name);
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      tabLoading.value = false;
    }
  };
  watch(tab, (v) => loadTab(v));

  const txCards = computed<StatItem[]>(() => {
    const s = txSummary.value;
    if (!s) return [];
    return [
      {
        label: t('总收入'),
        value: `${curSymbol.value}${s.total_income}`,
        sub: t('{v1} 笔', { v1: s.income_count }),
        tone: 'success',
        icon: Money,
        emphasis: true
      },
      {
        label: t('总支出'),
        value: `${curSymbol.value}${s.total_expense}`,
        sub: t('{v1} 笔', { v1: s.expense_count }),
        tone: 'danger',
        icon: Coin,
        emphasis: true
      },
      {
        label: t('结余'),
        value: `${curSymbol.value}${s.net}`,
        sub: t('收入 − 支出'),
        tone: 'primary',
        icon: Wallet
      },
      { label: t('交易笔数'), value: s.count, tone: 'info', icon: Document }
    ];
  });

  const referralCards = computed<StatItem[]>(() => {
    const r = referral.value;
    if (!r) return [];
    return [
      {
        label: t('推荐客户数'),
        value: r.invited_count,
        tone: 'primary',
        icon: User
      },
      {
        label: t('佣金合计'),
        value: `${curSymbol.value}${r.total_amount}`,
        tone: 'success',
        icon: Money,
        emphasis: true
      },
      {
        label: t('待结算'),
        value: `${curSymbol.value}${r.pending_amount}`,
        tone: 'warning',
        icon: Timer
      },
      {
        label: t('已结算'),
        value: `${curSymbol.value}${r.settled_amount}`,
        sub: t('已冲回 {cur}{v1}', {
          cur: curSymbol.value,
          v1: r.revoked_amount
        }),
        tone: 'info',
        icon: Share
      }
    ];
  });

  // ==================== 日志 ====================
  const logs = ref<ActivityLog[]>([]);
  const logLoading = ref(false);
  const logPage = ref(1);
  const logLimit = 30;
  const logTotal = ref(0);
  const logWhere = reactive<{ source?: string; keyword?: string }>({});
  const logRange = ref<[string, string] | null>(null);
  const loadLogs = async (page = logPage.value) => {
    logPage.value = page;
    logLoading.value = true;
    try {
      const d = await listTenantActivityLogs(tenantId, {
        page,
        limit: logLimit,
        source: logWhere.source,
        keyword: logWhere.keyword,
        start: logRange.value?.[0],
        end: logRange.value?.[1]
      });
      logs.value = d.list;
      logTotal.value = d.count;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      logLoading.value = false;
    }
  };
  const resetLogs = () => {
    logWhere.source = undefined;
    logWhere.keyword = '';
    logRange.value = null;
    loadLogs(1);
  };

  // ==================== 通知日志 ====================
  const notifyLogs = ref<NotificationLog[]>([]);
  const notifyChannels = ref<string[]>([]);
  const notifyLoading = ref(false);
  const notifyPage = ref(1);
  const notifyLimit = 30;
  const notifyTotal = ref(0);
  const notifyWhere = reactive<{
    channel: string;
    status?: number;
    keyword?: string;
  }>({ channel: '' });
  const loadNotify = async (page = notifyPage.value) => {
    notifyPage.value = page;
    notifyLoading.value = true;
    try {
      const d = await listTenantNotificationLogs(tenantId, {
        page,
        limit: notifyLimit,
        channel: notifyWhere.channel,
        status: notifyWhere.status,
        keyword: notifyWhere.keyword
      });
      notifyLogs.value = d.list;
      notifyTotal.value = d.count;
      notifyChannels.value = d.channels || [];
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      notifyLoading.value = false;
    }
  };

  // ==================== 跟进记录 ====================
  const notes = ref<TenantNote[]>([]);
  const notesLoading = ref(false);
  const noteSaving = ref(false);
  const notesPage = ref(1);
  const notesLimit = 20;
  const notesTotal = ref(0);
  const noteForm = reactive({ kind: 'note', content: '', pinned: false });
  const loadNotes = async (page = notesPage.value) => {
    notesPage.value = page;
    notesLoading.value = true;
    try {
      const d = await listTenantNotes(tenantId, { page, limit: notesLimit });
      notes.value = d.list;
      notesTotal.value = d.count;
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      notesLoading.value = false;
    }
  };
  const submitNote = async () => {
    const content = noteForm.content.trim();
    if (!content) {
      KitMessage.error(t('请填写跟进内容'));
      return;
    }
    noteSaving.value = true;
    try {
      await createTenantNote(tenantId, {
        kind: noteForm.kind,
        content,
        pinned: noteForm.pinned
      });
      noteForm.content = '';
      noteForm.pinned = false;
      KitMessage.success(t('已记录'));
      loadNotes(1);
      loadSummary();
    } catch (e: any) {
      KitMessage.error(e.message);
    } finally {
      noteSaving.value = false;
    }
  };
  const togglePin = (row: TenantNote) =>
    pinTenantNote(tenantId, row.id, !row.pinned)
      .then(() => {
        loadNotes();
        loadSummary();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  const removeNote = (row: TenantNote) =>
    deleteTenantNote(tenantId, row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        loadNotes();
        loadSummary();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  // ==================== 实名核验 / 调证 ====================
  // 列表只含掩码；完整证件号**只在管理员显式点击时**单独取一次（每次调用写审计日志）
  const rnLoading = ref(false);
  const rnRows = ref<any[]>([]);
  const loadVerifications = async () => {
    rnLoading.value = true;
    try {
      rnRows.value = await adminListTenantVerifications(tenantId);
    } catch (e: any) {
      KitMessage.error(e.message || t('加载核验记录失败'));
      rnRows.value = [];
    } finally {
      rnLoading.value = false;
    }
  };
  // 手工设置实名状态（需求表 #12）
  const rnStatusVisible = ref(false);
  /** 每设一次加一：变更记录跟着重新取 */
  const rnStatusSeq = ref(0);
  const onRealnameStatusSet = async (result: { to_status: number } | null) => {
    rnStatusSeq.value++;
    // 这次设置后端也记进了操作日志：正开着「日志」页签就马上重新取，没开着的下次打开重新取
    if (tab.value === 'logs') loadLogs(1);
    else loadedTabs.delete('logs');
    // 只更新实名状态，不整页重取：资料页签里可能有没保存的修改
    if (result) {
      if (tenant.value) tenant.value.real_name_status = result.to_status;
      return;
    }
    // 没有结果 = 别人刚改过（后端说状态没有变化）：重新问一次现在是什么
    try {
      const fresh: any = await adminGetTenant(tenantId);
      if (tenant.value && fresh)
        tenant.value.real_name_status = fresh.real_name_status;
    } catch {
      /* 取不到就留着页面上原来的，刷新页面即可 */
    }
  };
  const fullCertVisible = ref(false);
  const fullCert = ref<any>(null);
  const openFullCert = async (row: any) => {
    try {
      await ElMessageBox.confirm(
        '查看完整证件号会被记入操作日志（记录您的账号、时间与所查核验单），仅可用于依法配合调证。确认继续？',
        '需要确认',
        {
          confirmButtonText: t('确认查看'),
          cancelButtonText: t('取消'),
          type: 'warning'
        }
      );
    } catch {
      return;
    }
    try {
      fullCert.value = await adminGetFullCert(row.id);
      fullCertVisible.value = true;
    } catch (e: any) {
      KitMessage.error(e.message || t('查看失败'));
    }
  };

  // ==================== 订单/账单详情弹窗 ====================
  const orderVisible = ref(false);
  const orderLoading = ref(false);
  const orderData = ref<any>(null);
  const openOrder = async (row: any) => {
    orderData.value = null;
    orderVisible.value = true;
    orderLoading.value = true;
    try {
      orderData.value = await adminGetOrder(row.id);
    } finally {
      orderLoading.value = false;
    }
  };

  // ==================== 代客下单 / 改价 / 余额扣款 / 取消 ====================
  const createOrderVisible = ref(false);
  const adjustOrderVisible = ref(false);
  const adjustOrderRow = ref<OrderInfo | null>(null);
  /** 订单页签是懒加载+缓存的，动过订单后要把缓存标记摘掉再拉一次；余额也可能变了 */
  const reloadOrders = () => {
    loadedTabs.delete('orders');
    loadTab('orders');
    loadSummary();
  };
  const openAdjustOrder = (row: any) => {
    adjustOrderRow.value = row;
    adjustOrderVisible.value = true;
  };
  const cancelOrder = (row: any) => {
    cancelAdminOrder(row.id)
      .then(() => {
        KitMessage.success(t('已取消'));
        reloadOrders();
      })
      .catch((e: Error) => {
        // 2.6.3.1：其实已经付了（110007）/ 付款还在确认中（60712），见 admin/order-pay-check.ts
        if (orderPayCheckFailed(e, reloadOrders)) return;
        KitMessage.error(e.message || t('取消失败'));
      });
  };
  const payOrderByBalance = (row: any) => {
    ElMessageBox.confirm(
      t(
        '将从客户「{v1}」余额中扣除 {v2}{v3} 支付订单 {v4}，余额不足会失败。确认扣款？',
        {
          v1:
            row.tenant_name ||
            summary.value?.account?.nickname ||
            `#${tenantId}`,
          v2: curSymbol.value,
          v3: fmtMoney(row.payable_amount),
          v4: row.order_no
        }
      ),
      t('余额扣款'),
      { type: 'warning', draggable: true }
    )
      .then(() => adminPayOrderByBalance(row.id))
      .then(() => {
        KitMessage.success(t('扣款成功'));
        reloadOrders();
      })
      .catch((e: any) => {
        if (e === 'cancel' || e === 'close') return;
        // 2.6.3.1：已经付了（110007）/ 别的渠道还在确认中（60712）/ 待付金额刚变了（60710），见 admin/order-pay-check.ts
        if (orderPayCheckFailed(e, reloadOrders)) return;
        KitMessage.error(e?.message || t('扣款失败'));
      });
  };
  const invoiceVisible = ref(false);
  const invoiceLoading = ref(false);
  const invoiceData = ref<any>(null);
  const openInvoice = async (row: any) => {
    invoiceData.value = null;
    invoiceVisible.value = true;
    invoiceLoading.value = true;
    try {
      invoiceData.value = await adminGetInvoice(row.id);
    } finally {
      invoiceLoading.value = false;
    }
  };

  // ==================== 冻结 ====================
  const doFreeze = (freeze: boolean) =>
    (freeze ? adminFreezeTenant(tenantId) : adminUnfreezeTenant(tenantId))
      .then(() => {
        KitMessage.success(freeze ? t('已冻结') : t('已解冻'));
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  onMounted(() => {
    if (!tenantId) return;
    load();
    loadSummary();
    loadAccounts();
    if (tab.value !== 'overview') loadTab(tab.value);
  });
</script>

<style lang="scss" scoped>
  // 订单页签右上的「新建订单」
  .orders-tab-toolbar {
    display: flex;
    justify-content: flex-end;
    margin-bottom: 8px;
  }
  .num-in {
    color: var(--el-color-success);
  }
  .num-out {
    color: var(--el-color-danger);
  }
  .sub-id {
    font-size: 12px;
    color: var(--el-text-color-placeholder);
    font-family: var(--el-font-family-mono, monospace);
  }
  // 概览里的小块：和客户端详情页的区块一个样（1px 边线、8px 圆角、标题 14px/600）
  .ov-row {
    margin-top: 0;
    margin-bottom: 12px;
  }
  .ov-block {
    height: 100%;
    min-height: 150px;
    padding: 12px 16px 14px;
    border: 1px solid hsl(var(--border));
    border-radius: 8px;
  }
  .ov-title {
    display: flex;
    gap: 10px;
    align-items: center;
    justify-content: space-between;
    margin: 16px 0 10px;
    font-size: 14px;
    font-weight: 600;
    .ov-more {
      font-size: 12px;
      font-weight: 400;
    }
  }
  .ov-block .ov-title {
    margin-top: 0;
  }
  .ov-desc {
    margin-top: 12px;
  }
  .tk-grid {
    display: grid;
    grid-template-columns: repeat(5, minmax(0, 1fr));
    gap: 8px;
  }
  // 工单各状态的数：只有「待处理」不为 0 时上色，别的都是正文色
  .tk-cell {
    padding: 10px 4px;
    text-align: center;
    background: var(--k-head, #fafbfc);
    border-radius: 6px;
    .tk-num {
      font-size: 22px;
      font-weight: 600;
      font-variant-numeric: tabular-nums;
      line-height: 1.2;
    }
    .tk-label {
      margin-top: 4px;
      font-size: 12px;
      color: #6a7181;
    }
    &.is-warning .tk-num {
      color: var(--el-color-warning);
    }
    &.is-info .tk-num {
      color: #6a7181;
    }
  }
  .pd-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
    gap: 10px;
  }
  .pd-cell {
    display: flex;
    align-items: center;
    gap: 10px;
    .pd-ring {
      display: flex;
      flex-shrink: 0;
      align-items: center;
      justify-content: center;
      width: 48px;
      height: 48px;
      font-size: 12px;
      font-weight: 600;
      font-variant-numeric: tabular-nums;
      color: hsl(var(--primary));
      background: hsl(var(--primary) / 9%);
      border-radius: 10px;
    }
    .pd-name {
      font-weight: 600;
    }
    .pd-sub {
      font-size: 12px;
      color: #6a7181;
    }
  }
  .quick-note {
    margin-bottom: 10px;
  }
  .note-tl {
    padding-left: 4px;
    margin-top: 6px;
  }
  .note-content {
    white-space: pre-wrap;
    word-break: break-word;
  }
  .profile-form {
    max-width: 1100px;
  }
  // 资料表单里的分段标题：一行字加一条底线，不铺底色
  .pf-section {
    padding-bottom: 8px;
    margin: 6px 0 14px;
    font-size: 14px;
    font-weight: 600;
    border-bottom: 1px solid #eef0f4;
  }
  // 联系电话 / 邮箱下面的「还没验证」小字：单独占一行
  .pf-unverified {
    display: block;
    width: 100%;
    line-height: 1.4;
    margin-top: 4px;
  }
  .pf-actions {
    padding-top: 12px;
    margin-top: 10px;
    border-top: 1px solid #eef0f4;
  }
  .filter-bar {
    margin-bottom: 10px;
  }
  .pager {
    display: flex;
    justify-content: flex-end;
    padding-top: 10px;
    margin-top: 0;
    border-top: 1px solid hsl(var(--border));
  }
  .nt-subject {
    font-weight: 500;
  }
  .nt-content {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    white-space: pre-wrap;
    word-break: break-word;
    max-height: 60px;
    overflow: hidden;
  }
  .note-form {
    display: flex;
    gap: 8px;
    align-items: flex-start;
    margin-bottom: 12px;
    flex-wrap: wrap;
    .note-input {
      flex: 1;
      min-width: 260px;
    }
    .note-form-actions {
      display: flex;
      flex-direction: column;
      gap: 6px;
      align-items: flex-start;
    }
  }
  .rn-status {
    display: flex;
    gap: 10px;
    align-items: center;
    margin-bottom: 12px;
    color: var(--el-text-color-regular);
  }
  .rn-logs-title {
    margin: 18px 0 8px;
    font-weight: 600;
    color: var(--el-text-color-primary);
  }
  .rn-tip {
    margin-bottom: 10px;
  }
  .rn-mask {
    font-family: var(--el-font-family-mono, monospace);
    letter-spacing: 0.5px;
  }
  .rn-none {
    color: var(--el-text-color-placeholder);
    font-size: 12px;
  }
  .rn-full {
    font-family: var(--el-font-family-mono, monospace);
    letter-spacing: 1px;
    color: var(--el-color-danger);
  }
</style>
