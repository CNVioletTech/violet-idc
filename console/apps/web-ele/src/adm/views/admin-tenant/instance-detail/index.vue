<!--
  服务实例详情页（管理端实例控制台）
  区块：头部 → 产品/主机 → 接口命令 → 财务 → 产品配置 → 页签（日志/快照/备份/防火墙/监控/系统/网络/SSL/用量/订单）
  命令栏与页签按 GET /capabilities 与插件自定义动作声明渲染：新渠道多实现一个接口按钮自动出现。
  运维动词复用 components/smart/instance/* 与 adminVmOps（同一组路径只换 /admin 前缀）。
-->
<template>
  <kit-page bare>
    <nav class="kit-crumb">
      <RouterLink to="/res/instances">{{ $t('服务实例') }}</RouterLink>
      <span>/</span>
      <b>{{ inst?.name || $t('实例详情') }}</b>
    </nav>

    <div v-loading="loading">
      <template v-if="inst">
        <!-- ===== 头图：名称、状态、归属，右边是对实例本身的操作 ===== -->
        <section class="kit-hero">
          <img :src="art('icons-product-1')" alt="" />
          <div class="kit-hero__main">
            <h1>
              {{ inst.name }}
              <el-tag
                size="small"
                :type="(SI_STATUS[inst.status]?.type as any) || 'info'"
              >
                {{ SI_STATUS[inst.status]?.text || inst.status }}
              </el-tag>
              <el-tag
                v-if="host && host.provision_status !== 'none'"
                size="small"
                effect="plain"
                :type="PROVISION_STATUS[host.provision_status]?.type || 'info'"
              >
                {{
                  PROVISION_STATUS[host.provision_status]?.text ||
                  host.provision_status
                }}
              </el-tag>
              <el-tag
                v-if="remote"
                size="small"
                effect="plain"
                :type="remote.status === 'running' ? 'success' : 'info'"
              >
                {{ $t('远端') }}:
                {{
                  remote.status === 'running'
                    ? $t('运行中')
                    : remote.status === 'stopped'
                      ? $t('已关机')
                      : remote.status
                }}
              </el-tag>
            </h1>
            <div class="kit-hero__meta">
              <span class="sc-mono">{{
                inst.instance_no || `#${inst.id}`
              }}</span>
              <el-link
                type="primary"
                :underline="false"
                @click="router.push(`/customer/tenants/${inst.tenant_id}`)"
              >
                {{ inst.tenant_name || t('租户#{v1}', { v1: inst.tenant_id }) }}
              </el-link>
              <span>{{ inst.product_name || '-' }}</span>
              <span v-if="host?.provisioner_title">
                {{ host.provisioner_title
                }}<template v-if="host.endpoint_title">
                  / {{ host.endpoint_title }}</template
                >
              </span>
            </div>
          </div>
          <div class="kit-hero__ops">
            <el-button plain :disabled="inst.status === 4" @click="openEdit">{{
              $t('备注 / 自动续费')
            }}</el-button>
            <el-button plain :disabled="inst.status === 4" @click="openTransfer">{{
              $t('转移租户')
            }}</el-button>
            <el-button @click="reloadAll">{{ $t('刷新') }}</el-button>
          </div>
        </section>

        <!-- 待开通的实例（多半是手工交付）：客户选的地域 / 可用区 / 线路放在最上面，照它去开机（第三步一期） -->
        <el-alert
          v-if="inst.status === 0 && (inst.route_name || inst.domain_name)"
          class="inst-place-alert"
          :closable="false"
          show-icon
          type="warning"
        >
          <template #title>
            {{
              t('待开通：客户选的是「{v1}」。手工交付的商品请按这个位置开机。', {
                v1: placeText(inst)
              })
            }}
          </template>
        </el-alert>

        <!-- 已暂停：客户在控制台看到的暂停原因（#100，实例返回里的 suspend_reason），方便核对口径。
             管理员备注是内部的，在下面「产品 / 主机」里；后端没给原因（还没升级）时不显示 -->
        <el-alert
          v-if="customerSuspendReason"
          class="inst-place-alert inst-suspend-alert"
          :closable="false"
          show-icon
          type="warning"
          :description="
            $t(
              '客户在控制台的实例列表和实例详情里看到的就是这句；管理员备注客户看不到。'
            )
          "
        >
          <template #title>
            {{ $t('客户看到的暂停原因：')
            }}<span class="inst-suspend-reason">{{
              customerSuspendReason
            }}</span>
            <!-- 只改给客户看的说明，不操作机器；权限点和「暂停」是同一个，没有就不显示 -->
            <el-button
              v-if="canSuspend"
              class="inst-suspend-edit"
              link
              type="primary"
              @click="openReason"
              >{{ $t('修改说明') }}</el-button
            >
          </template>
        </el-alert>

        <!-- 上游先到期（需求 #10，后端给的 upstream_first）：本地到期比上游晚，客户以为没到期、上游可能先停机 -->
        <el-alert
          v-if="upstream?.first"
          class="inst-place-alert inst-upstream-alert"
          :closable="false"
          show-icon
          type="error"
          :title="$t('上游先到期')"
        >
          {{ upstreamFirstTip(inst, fmtTime)
          }}<template v-if="upstream.readAt">{{
            t('（上游到期读取于 {v1}）', { v1: fmtTime(upstream.readAt) })
          }}</template>
        </el-alert>

        <!-- ===== 要点：到期、计费、地址、系统 ===== -->
        <div class="kit-facts" :class="{ 'has-upstream': !!upstream }">
          <div class="kit-fact">
            <div class="kit-fact__k">{{ $t('到期时间') }}</div>
            <div class="kit-fact__v">
              {{ inst.expire_at ? fmtTime(inst.expire_at).slice(0, 10) : '-' }}
              <el-tag
                v-if="expireHint(inst)"
                size="small"
                effect="plain"
                :type="expireHint(inst)!.type as any"
                >{{ expireHint(inst)!.text }}</el-tag
              >
            </div>
            <div class="kit-fact__s">
              {{ inst.auto_renew ? $t('已开自动续费') : $t('未开自动续费') }}
            </div>
          </div>
          <!-- 上游到期（需求 #10）：最近一次读到的上游到期时间和读取时间；没有上游、还没读到过的不出这一张 -->
          <div
            v-if="upstream"
            class="kit-fact inst-upstream-fact"
            :class="{ 'is-first': upstream.first }"
          >
            <div class="kit-fact__k">{{ $t('上游到期') }}</div>
            <div class="kit-fact__v">
              <template v-if="upstream.noExpiry">{{ $t('上游不限期') }}</template>
              <template v-else>{{ fmtTime(upstream.at) }}</template>
              <el-tag v-if="upstream.first" size="small" type="danger">{{
                $t('上游先到期')
              }}</el-tag>
            </div>
            <div class="kit-fact__s">
              <template v-if="upstream.readAt">
                {{ $t('读取于') }} {{ fmtTime(upstream.readAt)
                }}<template v-if="upstreamSourceText(upstream.source)">
                  · {{ upstreamSourceText(upstream.source) }}</template
                >
              </template>
              <template v-else>{{ $t('没记读取时间') }}</template>
            </div>
          </div>
          <div class="kit-fact">
            <div class="kit-fact__k">{{ $t('计费方式') }}</div>
            <div class="kit-fact__v">{{
              BILLING_TYPE[inst.billing_type] || '-'
            }}</div>
            <div class="kit-fact__s">
              {{ $t('订购时间') }} {{ fmtTime(inst.start_at) }}
            </div>
          </div>
          <div class="kit-fact">
            <div class="kit-fact__k">{{ $t('IP 地址') }}</div>
            <div class="kit-fact__v sc-mono">{{ host?.main_ip || '-' }}</div>
            <div class="kit-fact__s">{{
              host?.hostname || $t('主机名') + ' -'
            }}</div>
          </div>
          <div class="kit-fact">
            <div class="kit-fact__k">{{ $t('线路') }}</div>
            <div class="kit-fact__v">{{ inst.route_name || '-' }}</div>
            <div class="kit-fact__s">
              {{ zoneText(inst) || $t('没记可用区') }}
            </div>
          </div>
          <div class="kit-fact">
            <div class="kit-fact__k">{{ $t('操作系统') }}</div>
            <div class="kit-fact__v">{{ host?.os_name || '-' }}</div>
            <div class="kit-fact__s">
              <template v-if="host?.last_synced_at"
                >{{ $t('同步于') }} {{ host.last_synced_at }}</template
              >
              <template v-else>{{ $t('还没有同步过') }}</template>
            </div>
          </div>
        </div>

        <!-- ===== 产品 / 主机 ===== -->
        <kit-card :header="$t('产品 / 主机')" class="block-card">
          <template #extra>
            <el-space>
              <el-button
                v-if="host && host.provisioner && host.provisioner !== 'manual'"
                size="small"
                :loading="syncing"
                @click="doSync"
                >{{ $t('拉取信息') }}</el-button
              >
              <el-button
                size="small"
                type="primary"
                :loading="savingHost"
                :disabled="!hostGate.canSave.value"
                @click="saveHost"
                >{{ $t('保存更改') }}</el-button
              >
            </el-space>
          </template>
          <!-- 主机信息没取到：写明原因，保存点不了（表单是空的，存上去会把上游编号、IP 清掉） -->
          <load-gate-notice
            :failed="hostGate.failed.value"
            :reason="hostGate.error.value"
            :title="$t('主机信息没取到，不能保存')"
            @retry="loadHost"
          />
          <el-form label-position="top" size="default" class="host-form">
            <el-row :gutter="16">
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('订单#')">
                  <el-input :model-value="purchase?.order_no || '-'" readonly>
                    <template #append>
                      <el-button
                        :disabled="!purchase"
                        @click="tab = 'orders'"
                        >{{ $t('查看') }}</el-button
                      >
                    </template>
                  </el-input>
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('商品')">
                  <el-input :model-value="inst.product_name || '-'" readonly />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('接口（渠道 / 接入点）')">
                  <el-input
                    :model-value="
                      host
                        ? (host.provisioner_title || host.provisioner || '-') +
                          (host.endpoint_title
                            ? ' / ' + host.endpoint_title
                            : '')
                        : '-'
                    "
                    readonly
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('云主机 ID')">
                  <el-input
                    v-model="hostForm.external_id"
                    :placeholder="$t('渠道侧资源 ID')"
                  >
                    <template #append>
                      <el-button :loading="panelLoading" @click="openPanel">{{
                        $t('管理')
                      }}</el-button>
                    </template>
                  </el-input>
                </el-form-item>
              </el-col>

              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('IP 地址')">
                  <el-input v-model="hostForm.main_ip" placeholder="0.0.0.0">
                    <template #prefix>
                      <span
                        v-if="host?.os_icon"
                        class="os-dot"
                        :title="host.os_name"
                        >{{ osGlyph(host.os_icon) }}</span
                      >
                    </template>
                  </el-input>
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="3">
                <el-form-item :label="$t('端口')">
                  <el-input-number
                    v-model="hostForm.port"
                    :min="0"
                    :max="65535"
                    :controls="false"
                    style="width: 100%"
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="24" :sm="8" :md="9">
                <el-form-item :label="$t('其他 IP')">
                  <el-input
                    v-model="hostForm.extra_ips_text"
                    :placeholder="$t('多个用英文逗号分隔')"
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('主机名')">
                  <el-input v-model="hostForm.hostname" />
                </el-form-item>
              </el-col>

              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('用户名')">
                  <el-input v-model="hostForm.username" placeholder="root" />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('密码')">
                  <el-input
                    v-model="hostForm.password"
                    :type="pwdVisible ? 'text' : 'password'"
                    :placeholder="
                      host?.has_password ? '••••••••（已保存）' : $t('未保存')
                    "
                    autocomplete="new-password"
                  >
                    <template #append>
                      <el-button :loading="pwdLoading" @click="togglePwd">{{
                        pwdVisible ? $t('隐藏') : $t('查看')
                      }}</el-button>
                      <el-button
                        :disabled="!hostForm.password"
                        @click="copyText(hostForm.password)"
                        >{{ $t('复制') }}</el-button
                      >
                    </template>
                  </el-input>
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('操作系统')">
                  <el-input
                    v-model="hostForm.os_name"
                    :placeholder="$t('如 Debian 12')"
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="6">
                <el-form-item :label="$t('开通状态')">
                  <div class="prov-status">
                    <el-tag
                      size="small"
                      :type="
                        PROVISION_STATUS[host?.provision_status || 'none']
                          ?.type || 'info'
                      "
                    >
                      {{
                        PROVISION_STATUS[host?.provision_status || 'none']
                          ?.text || '-'
                      }}
                    </el-tag>
                    <el-tag
                      v-if="
                        host?.power_status && host.power_status !== 'unknown'
                      "
                      size="small"
                      effect="plain"
                      :type="POWER_STATUS[host.power_status]?.type || 'info'"
                    >
                      {{ POWER_STATUS[host.power_status]?.text }}
                    </el-tag>
                    <kit-text
                      v-if="host?.last_synced_at"
                      type="placeholder"
                      size="sm"
                    >
                      {{ $t('同步于') }} {{ host.last_synced_at }}
                    </kit-text>
                  </div>
                </el-form-item>
              </el-col>

              <el-col :xs="24">
                <el-form-item :label="$t('管理员备注')">
                  <el-input
                    v-model="hostForm.remark"
                    type="textarea"
                    :rows="1"
                    maxlength="200"
                    :placeholder="$t('仅管理员可见')"
                  />
                </el-form-item>
              </el-col>
              <!-- 客户在控制台自己写的备注（#110 A2）：只读，和上面的管理员备注是两回事 -->
              <el-col :xs="24">
                <el-form-item :label="$t('客户备注')">
                  <span v-if="inst?.customer_note" class="inst-customer-note">{{
                    inst.customer_note
                  }}</span>
                  <kit-text v-else type="placeholder" size="sm">
                    {{ $t('客户没写') }}
                  </kit-text>
                </el-form-item>
              </el-col>
              <el-col :xs="24">
                <el-form-item :label="$t('渠道专属信息')">
                  <!-- 上游返回的原始对象翻译成中文字段表；密码类字段打码，原始 JSON 折叠在最后 -->
                  <ChannelInfo
                    :raw="host?.raw"
                    :provisioner="host?.provisioner"
                  />
                </el-form-item>
              </el-col>
            </el-row>
          </el-form>
          <el-alert
            v-if="host?.provision_error"
            type="error"
            :closable="false"
            show-icon
            :title="$t('最近一次失败：') + host.provision_error"
            style="margin-top: 4px"
          />
        </kit-card>

        <!-- ===== 接口命令 ===== -->
        <kit-card :header="$t('接口命令')" class="block-card">
          <template #extra>
            <kit-text type="placeholder" size="sm">{{
              $t('按渠道能力显示；已暂停/已过期的实例管理员仍可操作')
            }}</kit-text>
          </template>
          <div class="cmd-bar">
            <!-- 暂停 / 解除暂停 / 终止各有自己的权限点（和实例列表一样）：没有权限的不显示；三个都不显示时不留空的按钮组 -->
            <el-button-group
              v-if="showSuspend || showUnsuspend || canTerminate"
              class="cmd-life"
            >
              <!-- 暂停走弹窗（#100）：内部备注和给客户看的说明分开填，都可以不填 -->
              <el-button
                v-if="showSuspend"
                type="warning"
                plain
                @click="openSuspend"
                >{{ $t('暂停') }}</el-button
              >
              <el-button
                v-if="showUnsuspend"
                type="success"
                plain
                @click="doUnsuspend"
                >{{ $t('解除暂停') }}</el-button
              >
              <el-popconfirm
                v-if="canTerminate"
                :title="$t('确认终止该实例？将释放远端资源，不可恢复')"
                @confirm="doTerminate"
              >
                <template #reference>
                  <el-button
                    type="danger"
                    plain
                    :disabled="inst.status === 4"
                    >{{ $t('终止') }}</el-button
                  >
                </template>
              </el-popconfirm>
            </el-button-group>

            <el-button-group v-if="caps.power">
              <el-button
                :loading="powering === 'start'"
                :disabled="remote?.status === 'running'"
                @click="doPower('start')"
                >{{ $t('开机') }}</el-button
              >
              <el-button
                :loading="powering === 'stop'"
                :disabled="remote?.status === 'stopped'"
                @click="doPower('stop')"
                >{{ $t('关机') }}</el-button
              >
              <el-button
                :loading="powering === 'reboot'"
                @click="doPower('reboot')"
                >{{ $t('重启') }}</el-button
              >
              <el-button
                v-if="caps.power_hard"
                :loading="powering === 'hard_stop'"
                @click="onMoreOps('hard_stop')"
                >{{ $t('硬关机') }}</el-button
              >
              <el-button
                v-if="caps.power_hard"
                :loading="powering === 'hard_reboot'"
                @click="onMoreOps('hard_reboot')"
                >{{ $t('硬重启') }}</el-button
              >
            </el-button-group>

            <el-button-group>
              <el-button v-if="caps.reinstall" @click="tab = 'system'">{{
                $t('重装系统')
              }}</el-button>
              <el-button
                v-if="caps.reset_password"
                @click="onMoreOps('reset_password')"
                >{{ $t('重置密码') }}</el-button
              >
              <el-button
                v-if="caps.rescue && host?.power_status !== 'rescue'"
                @click="onMoreOps('rescue_enter')"
                >{{ $t('救援系统') }}</el-button
              >
              <el-button
                v-if="caps.rescue && host?.power_status === 'rescue'"
                @click="onMoreOps('rescue_exit')"
                >{{ $t('退出救援系统') }}</el-button
              >
              <el-button
                v-if="caps.console"
                :loading="consoleLoading"
                @click="openConsole"
              >
                VNC
              </el-button>
            </el-button-group>

            <el-button-group>
              <el-button
                v-if="inst.status === 0 || host?.provision_status === 'failed'"
                type="primary"
                plain
                :loading="provisioning"
                @click="doProvision"
                >{{
                  host?.provision_status === 'failed'
                    ? $t('重试开通')
                    : $t('开始开通')
                }}</el-button
              >
              <el-button
                v-if="inst.status === 0"
                type="success"
                plain
                @click="openActivate"
                >{{ $t('手工激活') }}</el-button
              >
            </el-button-group>

            <PluginActionsBar
              :instance-id="instanceId"
              :api="adminVmOps"
              scope="admin"
              @changed="onOpsChanged"
            />
          </div>
        </kit-card>

        <!-- ===== 财务 ===== -->
        <kit-card :header="$t('财务')" class="block-card">
          <template #extra>
            <el-space>
              <el-button size="small" @click="tab = 'orders'">{{
                $t('关联订单')
              }}</el-button>
              <el-button
                size="small"
                type="primary"
                plain
                :disabled="inst.status === 4"
                @click="openRenew"
                >{{ $t('续费') }}</el-button
              >
              <el-button
                size="small"
                type="primary"
                :loading="savingBilling"
                @click="saveBilling"
                >{{ $t('保存更改') }}</el-button
              >
            </el-space>
          </template>
          <el-form label-position="top" class="host-form">
            <el-row :gutter="16">
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('订购时间')">
                  <el-input
                    :model-value="fmtTime(inst.start_at) || '-'"
                    readonly
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="4">
                <el-form-item :label="$t('首付金额')">
                  <el-input
                    :model-value="
                      purchase ? fmtMoney(purchase.paid_amount) : '-'
                    "
                    readonly
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('付款方式')">
                  <el-input
                    :model-value="purchase?.payment_method || '-'"
                    readonly
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('到期时间')">
                  <el-date-picker
                    v-model="billingForm.expire_at"
                    type="datetime"
                    value-format="YYYY-MM-DD HH:mm:ss"
                    style="width: 100%"
                  />
                  <!-- 按量（后付费）的机器：改到期时间只改到期时间，扣到哪了不跟着变 -->
                  <kit-text
                    v-if="inst.billing_type === 2"
                    type="placeholder"
                    size="xs"
                    class="expire-hint"
                    >{{ $t('按量计费的机器：改到期时间不影响按量扣费') }}</kit-text
                  >
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('续费金额')">
                  <el-input v-model="billingForm.current_price">
                    <template #prefix>{{ curSymbol }}</template>
                  </el-input>
                </el-form-item>
              </el-col>

              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('余额自动续费')">
                  <el-switch v-model="billingForm.auto_renew" />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="4">
                <el-form-item :label="$t('付款周期')">
                  <el-select
                    v-model="billingForm.billing_cycle"
                    style="width: 100%"
                  >
                    <el-option
                      v-for="(txt, code) in CYCLE_OPTIONS"
                      :key="code"
                      :value="code"
                      :label="$t(txt)"
                    />
                  </el-select>
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('状态')">
                  <el-input
                    :model-value="SI_STATUS[inst.status]?.text || inst.status"
                    readonly
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('优惠码')">
                  <el-input
                    :model-value="purchase?.coupon_code || '-'"
                    readonly
                  />
                </el-form-item>
              </el-col>
              <el-col :xs="12" :sm="8" :md="5">
                <el-form-item :label="$t('计费方式')">
                  <el-input
                    :model-value="BILLING_TYPE[inst.billing_type] || '-'"
                    readonly
                  />
                </el-form-item>
              </el-col>
            </el-row>
          </el-form>
        </kit-card>

        <!-- ===== 产品配置 ===== -->
        <kit-card :header="$t('产品配置')" class="block-card">
          <template #extra>
            <el-space>
              <el-button
                size="small"
                :loading="savingSpecs"
                @click="saveSpecs(false)"
                >{{ $t('仅保存') }}</el-button
              >
              <el-button
                size="small"
                type="primary"
                :loading="savingSpecs"
                :disabled="
                  !host || !host.provisioner || host.provisioner === 'manual'
                "
                @click="saveSpecs(true)"
                >{{ $t('保存并同步远端') }}</el-button
              >
            </el-space>
          </template>
          <el-form
            label-position="top"
            class="host-form"
            v-loading="specsLoading"
          >
            <el-row :gutter="16">
              <el-col
                v-for="tpl in specTemplates"
                :key="tpl.code"
                :xs="12"
                :sm="8"
                :md="4"
              >
                <el-form-item :label="tpl.name || specName(tpl.code)">
                  <el-select
                    v-if="tpl.options && tpl.options.length"
                    v-model="specForm[tpl.code]"
                    allow-create
                    filterable
                    default-first-option
                    style="width: 100%"
                  >
                    <el-option
                      v-for="opt in tpl.options"
                      :key="opt.value"
                      :value="opt.value"
                      :label="opt.label || opt.value"
                    />
                  </el-select>
                  <el-input v-else v-model="specForm[tpl.code]">
                    <template v-if="tpl.unit || specUnit(tpl.code)" #append>{{
                      tpl.unit || specUnit(tpl.code)
                    }}</template>
                  </el-input>
                </el-form-item>
              </el-col>
              <el-col
                v-for="e in extraSpecEntries"
                :key="e.key"
                :xs="12"
                :sm="8"
                :md="4"
              >
                <el-form-item :label="e.label">
                  <el-input v-model="specForm[e.key]">
                    <template v-if="specUnit(e.key)" #append>{{
                      specUnit(e.key)
                    }}</template>
                  </el-input>
                </el-form-item>
              </el-col>
              <el-col
                v-if="!specTemplates.length && !extraSpecEntries.length"
                :span="24"
              >
                <kit-text type="placeholder">{{
                  $t('该实例没有规格配置')
                }}</kit-text>
              </el-col>
            </el-row>
          </el-form>
          <kit-text type="placeholder" size="sm">
            {{
              $t(
                '管理端改配不产生订单、不扣费；「保存并同步远端」会落一条变配任务推给渠道。'
              )
            }}
          </kit-text>
        </kit-card>

        <!-- ===== 页签 ===== -->
        <kit-card class="is-tabs">
          <el-tabs v-model="tab">
            <el-tab-pane :label="$t('日志')" name="logs">
              <div class="sub-title">{{ $t('开通 / 生命周期任务') }}</div>
              <el-table
                :data="tasks"
                size="small"
                v-loading="tasksLoading"
                style="margin-bottom: 14px"
              >
                <el-table-column prop="id" label="ID" width="70" />
                <el-table-column :label="$t('动作')" width="110">
                  <template #default="{ row }">{{
                    TASK_VERB_TEXT[row.verb] || row.verb
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('状态')" width="130">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="TASK_STATUS[row.status]?.type || 'info'"
                      >{{ TASK_STATUS[row.status]?.text || row.status }}</el-tag
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('尝试')" width="80">
                  <template #default="{ row }"
                    >{{ row.attempts }}/{{ row.max_attempts }}</template
                  >
                </el-table-column>
                <el-table-column
                  prop="next_run_at"
                  :label="$t('下次运行')"
                  width="170"
                >
                  <template #default="{ row }">{{
                    fmtTime(row.next_run_at) || '-'
                  }}</template>
                </el-table-column>
                <el-table-column
                  prop="last_error"
                  :label="$t('最近错误')"
                  min-width="220"
                  show-overflow-tooltip
                />
                <el-table-column :label="$t('操作人')" width="110">
                  <template #default="{ row }"
                    >{{ row.actor_type
                    }}<span v-if="row.actor_id"
                      >#{{ row.actor_id }}</span
                    ></template
                  >
                </el-table-column>
                <el-table-column
                  prop="created_at"
                  :label="$t('创建时间')"
                  width="170"
                >
                  <template #default="{ row }">{{
                    fmtTime(row.created_at)
                  }}</template>
                </el-table-column>
              </el-table>
              <div class="sub-title">{{ $t('操作日志') }}</div>
              <ActionLogTab
                :instance-id="instanceId"
                :api="adminVmOps"
                :active="tab === 'logs'"
              />
            </el-tab-pane>
            <el-tab-pane
              v-if="caps.snapshot"
              :label="$t('快照')"
              name="snapshots"
            >
              <SnapshotsTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'snapshots'"
                @changed="onOpsChanged"
              />
            </el-tab-pane>
            <el-tab-pane v-if="caps.backup" :label="$t('备份')" name="backups">
              <BackupsTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'backups'"
                @changed="onOpsChanged"
              />
            </el-tab-pane>
            <el-tab-pane
              v-if="caps.firewall"
              :label="$t('防火墙')"
              name="firewall"
            >
              <FirewallTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'firewall'"
                @changed="onOpsChanged"
              />
            </el-tab-pane>
            <el-tab-pane
              v-if="caps.metrics_history"
              :label="$t('监控')"
              name="metrics"
            >
              <MetricsTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'metrics'"
              />
            </el-tab-pane>
            <el-tab-pane
              v-if="caps.reinstall || caps.iso"
              :label="$t('系统')"
              name="system"
            >
              <SystemTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'system'"
                @changed="onOpsChanged"
              />
            </el-tab-pane>
            <el-tab-pane
              v-if="caps.ip || caps.rdns"
              :label="$t('网络')"
              name="network"
            >
              <NetworkTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'network'"
                @changed="onOpsChanged"
              />
            </el-tab-pane>
            <el-tab-pane v-if="caps.ssl" :label="$t('SSL 证书')" name="ssl">
              <SslTab
                :instance-id="instanceId"
                :instance-name="inst.name"
                :caps="caps"
                :api="adminVmOps"
                :active="tab === 'ssl'"
              />
            </el-tab-pane>
            <el-tab-pane :label="$t('用量')" name="usage">
              <el-table :data="usageRows" size="small" v-loading="usageLoading">
                <el-table-column :label="$t('计量项')" min-width="140">
                  <template #default="{ row }">{{
                    row.metric_name || row.metric_code
                  }}</template>
                </el-table-column>
                <el-table-column
                  prop="usage_value"
                  :label="$t('用量')"
                  width="120"
                />
                <el-table-column prop="unit" :label="$t('单位')" width="90" />
                <el-table-column :label="$t('计量周期')" min-width="260">
                  <template #default="{ row }"
                    >{{ fmtTime(row.usage_start) }} ~
                    {{ fmtTime(row.usage_end) }}</template
                  >
                </el-table-column>
                <el-table-column :label="$t('计费状态')" width="100">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="row.billing_status === 2 ? 'success' : 'info'"
                      >{{
                        row.billing_status === 2 ? $t('已计费') : $t('待计费')
                      }}</el-tag
                    >
                  </template>
                </el-table-column>
              </el-table>
            </el-tab-pane>
            <el-tab-pane :label="$t('订单')" name="orders">
              <el-table :data="relatedOrders" size="small">
                <el-table-column
                  prop="order_no"
                  :label="$t('订单号')"
                  min-width="200"
                />
                <el-table-column :label="$t('类型')" width="100">
                  <template #default="{ row }">{{
                    ITEM_TYPE_TEXT[row.item_type] || row.item_type || row.type
                  }}</template>
                </el-table-column>
                <el-table-column :label="$t('状态')" width="100">
                  <template #default="{ row }">
                    <el-tag
                      size="small"
                      :type="(ORDER_STATUS[row.status]?.type as any) || 'info'"
                      >{{
                        ORDER_STATUS[row.status]?.text || row.status
                      }}</el-tag
                    >
                  </template>
                </el-table-column>
                <el-table-column :label="$t('应付 / 实付')" width="160">
                  <template #default="{ row }"
                    >{{ fmtMoney(row.payable_amount) }} /
                    {{ fmtMoney(row.paid_amount) }}</template
                  >
                </el-table-column>
                <el-table-column
                  prop="payment_method"
                  :label="$t('付款方式')"
                  width="120"
                />
                <el-table-column
                  prop="coupon_code"
                  :label="$t('优惠码')"
                  width="120"
                />
                <el-table-column
                  prop="paid_at"
                  :label="$t('支付时间')"
                  width="170"
                />
                <el-table-column
                  prop="created_at"
                  :label="$t('创建时间')"
                  width="170"
                />
              </el-table>
            </el-tab-pane>
          </el-tabs>
        </kit-card>

        <!-- 管理端续费（直接延长周期） -->
        <kit-modal
          v-model="renewVisible"
          :title="'续费 ' + (inst?.name || '')"
          width="420px"
        >
          <el-form label-width="90px">
            <el-form-item :label="$t('续费周期')">
              <el-select v-model="renewForm.billing_cycle" style="width: 140px">
                <el-option :value="1" :label="$t('按月')" />
                <el-option :value="2" :label="$t('按季')" />
                <el-option :value="3" :label="$t('按半年')" />
                <el-option :value="4" :label="$t('按年')" />
              </el-select>
            </el-form-item>
            <el-form-item :label="$t('期数')">
              <el-input-number v-model="renewForm.periods" :min="1" :max="36" />
            </el-form-item>
            <el-form-item :label="$t('原因')">
              <el-input
                v-model="renewForm.reason"
                :placeholder="$t('如 线下收款补偿')"
              />
            </el-form-item>
          </el-form>
          <!-- 管理员暂停的机器：续完仍停在「已暂停」（E6，后端给 renew_keeps_admin_suspend） -->
          <el-alert
            v-if="renewKeepsAdminSuspend(inst)"
            class="renew-keeps-suspend"
            type="warning"
            show-icon
            :closable="false"
            style="margin-bottom: 8px"
            :title="$t(RENEW_KEEPS_SUSPEND_TIP)"
          />
          <el-alert
            type="warning"
            :closable="false"
            :title="$t('管理端续费直接延长到期时间，不产生订单与扣费')"
          />
          <template #footer>
            <el-button @click="renewVisible = false">{{
              $t('取消')
            }}</el-button>
            <el-button type="primary" :loading="acting" @click="submitRenew">{{
              $t('确认续费')
            }}</el-button>
          </template>
        </kit-modal>

        <!-- 备注 / 自动续费 -->
        <kit-modal
          v-model="editVisible"
          :title="'编辑实例 ' + (inst?.name || '')"
          width="440px"
        >
          <el-form label-width="90px">
            <el-form-item :label="$t('自动续费')">
              <el-switch
                v-model="editForm.auto_renew"
                :active-value="1"
                :inactive-value="0"
              />
            </el-form-item>
            <el-form-item :label="$t('备注')">
              <el-input
                v-model="editForm.remark"
                type="textarea"
                :rows="2"
                maxlength="200"
              />
            </el-form-item>
          </el-form>
          <template #footer>
            <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
            <el-button type="primary" :loading="acting" @click="submitEdit">{{
              $t('保存')
            }}</el-button>
          </template>
        </kit-modal>

        <!-- 暂停：内部备注（客户看不到）和给客户看的说明分开；已暂停时用同一个弹窗只改给客户看的说明 -->
        <SuspendDialog
          v-model="suspendVisible"
          :mode="suspendMode"
          :instance="inst"
          @done="onSuspendDone"
        />

        <!-- 转移租户 -->
        <kit-modal
          v-model="transferVisible"
          :title="$t('转移租户')"
          width="420px"
        >
          <el-form label-width="90px">
            <el-form-item :label="$t('目标租户 ID')">
              <el-input-number
                v-model="transferForm.tenant_id"
                :min="1"
                :controls="false"
                style="width: 100%"
              />
            </el-form-item>
          </el-form>
          <el-alert
            type="warning"
            :closable="false"
            :title="$t('只转移实例归属，历史订单与账单仍留在原租户名下')"
          />
          <!-- 机器开在客户自己的上游用户名下的渠道：过户要到上游改归属 -->
          <el-alert
            v-if="transferMayRestart(host?.provisioner)"
            class="inst-transfer-restart"
            type="warning"
            show-icon
            :closable="false"
            :title="$t('这台机器可能会重启一次，内网 IP 可能会变。')"
          />
          <template #footer>
            <el-button @click="transferVisible = false">{{
              $t('取消')
            }}</el-button>
            <el-button
              type="primary"
              :loading="acting"
              @click="submitTransfer"
              >{{ $t('确认转移') }}</el-button
            >
          </template>
        </kit-modal>

        <!-- 手工激活 -->
        <kit-modal
          v-model="activateVisible"
          :title="$t('手工激活')"
          width="560px"
        >
          <!-- 主机信息没取到：表单里不是这台机器现在的值，不能提交 -->
          <load-gate-notice
            :failed="hostGate.failed.value"
            :reason="hostGate.error.value"
            :title="$t('主机信息没取到，不能激活')"
            @retry="retryActivateHost"
          />
          <el-alert
            type="info"
            :closable="false"
            show-icon
            :title="
              $t(
                '填写主机信息后实例立即变为运行中并通知客户；未完成的开通任务会被取消。'
              )
            "
            style="margin-bottom: 12px"
          />
          <el-form label-width="90px">
            <el-row :gutter="12">
              <el-col :span="12"
                ><el-form-item :label="$t('IP 地址')"
                  ><el-input v-model="activateForm.main_ip" /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('端口')"
                  ><el-input-number
                    v-model="activateForm.port"
                    :min="0"
                    :max="65535"
                    :controls="false"
                    style="width: 100%" /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('用户名')"
                  ><el-input
                    v-model="activateForm.username"
                    placeholder="root" /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('密码')"
                  ><el-input
                    v-model="activateForm.password"
                    type="password"
                    show-password /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('主机名')"
                  ><el-input v-model="activateForm.hostname" /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('操作系统')"
                  ><el-input v-model="activateForm.os_name" /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('渠道')"
                  ><el-input
                    v-model="activateForm.provisioner"
                    :placeholder="$t('留空 = manual 手工')" /></el-form-item
              ></el-col>
              <el-col :span="12"
                ><el-form-item :label="$t('云主机 ID')"
                  ><el-input v-model="activateForm.external_id" /></el-form-item
              ></el-col>
            </el-row>
          </el-form>
          <template #footer>
            <el-button @click="activateVisible = false">{{
              $t('取消')
            }}</el-button>
            <el-button
              type="primary"
              :loading="acting"
              :disabled="!hostGate.canSave.value"
              @click="submitActivate"
              >{{ $t('激活') }}</el-button
            >
          </template>
        </kit-modal>
      </template>

      <el-result v-else-if="!loading" icon="error" :title="$t('实例不存在')">
        <template #extra>
          <el-button type="primary" @click="router.push('/res/instances')">{{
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
  import { ref, reactive, computed, onMounted, watch } from 'vue';
  import { useLive } from '@/utils/live';
  import { art, hasPermission, useI18n } from '#/admin/kit';
  import { useRoute, useRouter } from 'vue-router';
  import { ElMessageBox } from 'element-plus';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { createLoadGate, pickChanged } from '#/utils/load-gate';
  import dayjs from 'dayjs';
  import { suspendedByDownstream } from '#/admin/suspend-form';
  import { showSyncResult } from '#/admin/sync-notice';
  import { showUnsuspendResult } from '#/admin/unsuspend-result';
  import {
    RENEW_KEEPS_SUSPEND_TIP,
    renewKeepsAdminSuspend,
    showRenewResult
  } from '#/admin/renew-result';
  import {
    specEntries as toSpecEntries,
    specName,
    specUnit
  } from '@/utils/spec-label';
  import {
    adminGetInstance,
    adminRenewInstance,
    adminUnsuspendInstance,
    adminTerminateInstance,
    adminUpdateInstance,
    adminListUsageRecords,
    fmtTime,
    fmtMoney,
    expireHint,
    SI_STATUS,
    BILLING_TYPE,
    ORDER_STATUS
  } from '@/api/smart/finance';
  import {
    adminGetInstanceHost,
    adminUpdateInstanceHost,
    adminGetInstanceCredentials,
    adminProvisionInstance,
    adminActivateInstance,
    adminSyncInstance,
    adminListInstanceTasks,
    adminInstancePanelUrl,
    adminUpdateInstanceBilling,
    adminChangeInstanceSpecs,
    adminTransferInstance,
    transferMayRestart,
    adminInstanceRelated,
    PROVISION_STATUS,
    POWER_STATUS,
    TASK_STATUS,
    TASK_VERB_TEXT,
    type HostView,
    type ProvisionTask,
    type RelatedOrderRow
  } from '@/api/smart/admin-instance';
  import {
    adminListSpecTemplates,
    adminListSpecOptions
  } from '@/api/smart/admin-catalog';
  import {
    adminVmOps,
    type PowerAction,
    type VMCapabilities
  } from '@/api/smart/vm-ops';
  import SnapshotsTab from '@/components/smart/instance/SnapshotsTab.vue';
  import ChannelInfo from '@/components/smart/instance/ChannelInfo.vue';
  import SuspendDialog from '@/components/smart/instance/SuspendDialog.vue';
  import BackupsTab from '@/components/smart/instance/BackupsTab.vue';
  import FirewallTab from '@/components/smart/instance/FirewallTab.vue';
  import { placeText as routePlaceText } from '#/console/route-text';
  import {
    upstreamExpiry,
    upstreamFirstTip,
    upstreamSourceText
  } from '#/admin/instance-list';
  import { suspendReason } from '#/views/instance/parts/shared';
  import MetricsTab from '@/components/smart/instance/MetricsTab.vue';
  import SystemTab from '@/components/smart/instance/SystemTab.vue';
  import NetworkTab from '@/components/smart/instance/NetworkTab.vue';
  import SslTab from '@/components/smart/instance/SslTab.vue';
  import ActionLogTab from '@/components/smart/instance/ActionLogTab.vue';
  import PluginActionsBar from '@/components/smart/instance/PluginActionsBar.vue';

  defineOptions({ name: 'AdminInstanceDetail' });

  const { t } = useI18n();
  const route = useRoute();
  const router = useRouter();
  const instanceId = Number(route.params.id || 0);

  const loading = ref(false);
  const inst = ref<any>(null);
  const tab = ref('logs');
  const acting = ref(false);

  const CYCLE_OPTIONS: Record<string, string> = {
    hourly: '小时',
    monthly: '月付',
    quarterly: '季付',
    semi_annually: '半年付',
    annually: '年付',
    biennially: '两年付',
    triennially: '三年付'
  };
  // 后端 billing_cycle 数值码 → 库字符串码（finance.CYCLE_TEXT 是数值码的中文名）
  const CYCLE_CODE_BY_INT: Record<number, string> = {
    1: 'monthly',
    2: 'quarterly',
    3: 'semi_annually',
    4: 'annually',
    5: 'hourly'
  };
  const ITEM_TYPE_TEXT: Record<string, string> = {
    new: '新购',
    renew: '续费',
    upgrade: '升配',
    downgrade: '降配'
  };

  /** 客户看到的暂停原因：只有已暂停且后端给了才有（和客户控制台同一个判断） */
  const customerSuspendReason = computed(() => suspendReason(inst.value));

  /** 上游到期（需求 #10）：没有上游、还没读到过的是 null，页面上不出这一块 */
  const upstream = computed(() => upstreamExpiry(inst.value));
  /**
   * 「拉取信息」、打开详情时查远端状态，后端都可能读到新的上游到期（接口约定 1.4），但这些接口的返回里不带：
   * 做完以后再取一次实例，只换上游到期这几个字段，不动页面上别的东西（表单里正在填的、到期时间……）。
   * 取不到就留着原来的。
   */
  const UPSTREAM_FIELDS = [
    'upstream_expire_at',
    'upstream_expire_read_at',
    'upstream_expire_source',
    'upstream_no_expiry',
    'upstream_first'
  ];
  const refreshUpstream = async () => {
    try {
      const fresh: any = await adminGetInstance(instanceId);
      if (!inst.value || !fresh) return;
      for (const k of UPSTREAM_FIELDS) inst.value[k] = fresh[k];
    } catch {
      /* 留着原来的 */
    }
  };

  // ==================== 加载 ====================
  const load = async () => {
    loading.value = true;
    try {
      inst.value = await adminGetInstance(instanceId);
      fillBillingForm();
    } catch {
      inst.value = null;
    } finally {
      loading.value = false;
    }
  };

  const host = ref<HostView | null>(null);
  const hostForm = reactive({
    external_id: '',
    main_ip: '',
    port: 0 as number | undefined,
    extra_ips_text: '',
    hostname: '',
    username: '',
    password: '',
    os_name: '',
    remark: ''
  });
  /*
   * 主机信息「先取到，才能存」（utils/load-gate.ts）。
   * 以前取失败不报错、表单是空的、「保存更改」照样能点，交上去的是空的上游编号、IP、主机名，
   * 后端「带了就改」，这台机器和上游的对应关系就被清掉，之后暂停、续费同步、释放都被悄悄跳过。
   * 现在没取到就不能保存；保存只交改过的字段（后端是「没带的不改」）。
   * 还没有主机记录的实例取回来是 null，算取到了：表单是空的，填了哪项交哪项。
   */
  const hostGate = createLoadGate<HostView | null>({
    onBlocked: () => KitMessage.error(t('主机信息没取到，不能保存'))
  });
  /** 主机信息整理成比较用的形状：取回来的原值和表单现在的值都过这一遍，才比得出哪几项改过 */
  const hostShape = (h: Partial<HostView> | null | undefined) => ({
    external_id: h?.external_id || '',
    main_ip: h?.main_ip || '',
    port: h?.port || 0,
    extra_ips: [...(h?.extra_ips || [])],
    hostname: h?.hostname || '',
    username: h?.username || '',
    os_name: h?.os_name || ''
  });
  /** 表单是照哪一份主机信息填的（取数、拉取信息、保存之后都会重填）：保存时拿它比 */
  let hostBase = hostShape(null);
  const fillHostForm = () => {
    const h = host.value;
    hostBase = hostShape(h);
    hostForm.external_id = hostBase.external_id;
    hostForm.main_ip = hostBase.main_ip;
    hostForm.port = hostBase.port;
    hostForm.extra_ips_text = hostBase.extra_ips.join(', ');
    hostForm.hostname = hostBase.hostname;
    hostForm.username = hostBase.username;
    hostForm.password = '';
    hostForm.os_name = hostBase.os_name;
    hostForm.remark = inst.value?.remark || '';
    pwdVisible.value = false;
  };
  const loadHost = async () => {
    const r = await hostGate.load(() => adminGetInstanceHost(instanceId));
    if (r.status === 'stale') return;
    host.value = r.status === 'ok' ? r.data : null;
    fillHostForm();
  };

  const savingHost = ref(false);
  const saveHost = async () => {
    // 没取到主机信息就不发请求：按钮禁用是给人看的，这一行才是保险
    if (!hostGate.assertReady()) return;
    const body: Record<string, any> = pickChanged(
      hostBase,
      hostShape({
        external_id: hostForm.external_id,
        main_ip: hostForm.main_ip,
        port: hostForm.port || 0,
        extra_ips: hostForm.extra_ips_text
          .split(/[,，\s]+/)
          .map((s) => s.trim())
          .filter(Boolean),
        hostname: hostForm.hostname,
        username: hostForm.username,
        os_name: hostForm.os_name
      })
    );
    if (hostForm.password) body.password = hostForm.password;
    const remarkChanged = (inst.value?.remark || '') !== hostForm.remark;
    if (!Object.keys(body).length && !remarkChanged) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    savingHost.value = true;
    try {
      if (Object.keys(body).length) {
        host.value = await adminUpdateInstanceHost(instanceId, body);
      }
      if (remarkChanged) {
        await adminUpdateInstance(instanceId, {
          remark: hostForm.remark || ' '
        });
        inst.value = await adminGetInstance(instanceId);
      }
      KitMessage.success(t('已保存'));
      fillHostForm();
    } catch (e: any) {
      KitMessage.error(e?.message || t('保存失败'));
    } finally {
      savingHost.value = false;
    }
  };

  const pwdVisible = ref(false);
  const pwdLoading = ref(false);
  const togglePwd = async () => {
    if (pwdVisible.value) {
      pwdVisible.value = false;
      if (!pwdDirty.value) hostForm.password = '';
      return;
    }
    if (hostForm.password) {
      pwdVisible.value = true;
      return;
    }
    pwdLoading.value = true;
    try {
      const c = await adminGetInstanceCredentials(instanceId);
      hostForm.password = c.password || '';
      pwdDirty.value = false;
      pwdVisible.value = true;
      if (!c.password) KitMessage.info(t('该实例没有保存密码'));
    } catch (e: any) {
      KitMessage.error(e?.message || t('无权查看密码'));
    } finally {
      pwdLoading.value = false;
    }
  };
  const pwdDirty = ref(false);
  watch(
    () => hostForm.password,
    () => {
      pwdDirty.value = true;
    }
  );

  const copyText = async (s: string) => {
    try {
      await navigator.clipboard.writeText(s);
      KitMessage.success(t('已复制'));
    } catch {
      window.prompt(t('复制'), s);
    }
  };

  const osGlyph = (icon: string) => {
    const map: Record<string, string> = {
      debian: '🌀',
      ubuntu: '🟠',
      centos: '🟣',
      rocky: '🟢',
      alma: '🔵',
      fedora: '🔷',
      arch: '🔹',
      alpine: '⛰',
      windows: '🪟',
      linux: '🐧'
    };
    return map[icon] || '💻';
  };

  const panelLoading = ref(false);
  const openPanel = async () => {
    panelLoading.value = true;
    try {
      const r = await adminInstancePanelUrl(instanceId);
      if (r?.url) window.open(r.url, '_blank');
    } catch (e: any) {
      KitMessage.warning(e?.message || t('该渠道没有可直达的面板'));
    } finally {
      panelLoading.value = false;
    }
  };

  const syncing = ref(false);
  const doSync = async () => {
    syncing.value = true;
    try {
      const synced = await adminSyncInstance(instanceId);
      // 首次取主机失败后点「拉取信息」成功时，把主机门禁同步置为就绪，免得保存按钮仍禁用
      const r = await hostGate.load(() => Promise.resolve(synced));
      if (r.status === 'ok') {
        host.value = r.data;
        fillHostForm();
      }
      KitMessage.success(t('已拉取远端信息'));
      loadRemote();
      // 拉取时后端顺带读了上游到期，返回的主机信息里不带，重新取一次实例
      refreshUpstream();
    } catch (e: any) {
      KitMessage.error(e?.message || t('拉取失败'));
    } finally {
      syncing.value = false;
    }
  };

  const provisioning = ref(false);
  const doProvision = async () => {
    provisioning.value = true;
    try {
      await adminProvisionInstance(instanceId);
      KitMessage.success(t('开通任务已排队'));
      setTimeout(reloadAll, 2500);
    } catch (e: any) {
      KitMessage.error(e?.message || t('操作失败'));
    } finally {
      provisioning.value = false;
    }
  };

  // ==================== 任务 / 订单 ====================
  const tasks = ref<ProvisionTask[]>([]);
  const tasksLoading = ref(false);
  const loadTasks = async () => {
    tasksLoading.value = true;
    try {
      tasks.value = (
        await adminListInstanceTasks(instanceId, { page: 1, limit: 20 })
      ).list;
    } catch {
      tasks.value = [];
    } finally {
      tasksLoading.value = false;
    }
  };

  const relatedOrders = ref<RelatedOrderRow[]>([]);
  const purchase = ref<RelatedOrderRow | null>(null);
  const loadRelated = async () => {
    try {
      const r = await adminInstanceRelated(instanceId);
      relatedOrders.value = r.orders || [];
      purchase.value = r.purchase || null;
    } catch {
      relatedOrders.value = [];
      purchase.value = null;
    }
  };

  // ==================== 财务 ====================
  const billingForm = reactive({
    expire_at: '',
    current_price: '',
    billing_cycle: 'monthly',
    auto_renew: false
  });
  /** 财务表单是照哪一份实例填的：保存时拿它比，只交改过的字段 */
  let billingBase = {
    expire_at: '',
    current_price: '',
    billing_cycle: 'monthly',
    auto_renew: false
  };
  const fillBillingForm = () => {
    const i = inst.value;
    if (!i) return;
    billingForm.expire_at = i.expire_at || '';
    billingForm.current_price = i.current_price ?? i.price ?? '';
    billingForm.billing_cycle =
      typeof i.billing_cycle === 'number'
        ? CYCLE_CODE_BY_INT[i.billing_cycle] || 'monthly'
        : i.billing_cycle || 'monthly';
    billingForm.auto_renew = !!i.auto_renew;
    billingBase = { ...billingForm };
  };
  /** 两个时间是不是同一秒（写法不同也算：带不带 T、带不带毫秒） */
  const sameSecond = (a: string, b: string) => {
    if (a === b) return true;
    if (!a || !b) return false;
    const x = dayjs(a);
    const y = dayjs(b);
    return x.isValid() && y.isValid() && x.unix() === y.unix();
  };
  const savingBilling = ref(false);
  /*
   * 只交改过的字段（后端是「没带的不改」）。以前不管改没改都把到期时间、周期一起交上去：
   * 页面开着的时候机器刚好续了费，存回去会把到期时间改回旧的；只想关掉自动续费，也顺带「改」了一次到期时间。
   */
  const saveBilling = async () => {
    const body: Record<string, any> = {};
    // 清空到期时间、清空金额不算改动：这两项不能改成空
    if (
      billingForm.expire_at &&
      !sameSecond(billingForm.expire_at, billingBase.expire_at)
    )
      body.expire_at = billingForm.expire_at;
    if (
      billingForm.current_price !== '' &&
      String(billingForm.current_price) !== String(billingBase.current_price)
    )
      body.current_price = String(billingForm.current_price);
    if (billingForm.billing_cycle !== billingBase.billing_cycle)
      body.billing_cycle = billingForm.billing_cycle;
    if (billingForm.auto_renew !== billingBase.auto_renew)
      body.auto_renew = billingForm.auto_renew;
    if (!Object.keys(body).length) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    savingBilling.value = true;
    try {
      await adminUpdateInstanceBilling(instanceId, body);
      KitMessage.success(t('已保存'));
      load();
    } catch (e: any) {
      KitMessage.error(e?.message || t('保存失败'));
    } finally {
      savingBilling.value = false;
    }
  };

  /**
   * 客户买的位置：地域 › 可用区 › 线路（第三步一期；没归线路的只有地域、可用区）。
   * 老数据里可用区直接选成了地域的，地域名和可用区名一样，只写一次（console/route-text.ts 的 placeText）。
   */
  const placeText = (x: any) => routePlaceText(x);
  /** 地域 › 可用区（不带线路） */
  const zoneText = (x: any) =>
    routePlaceText({ domain_name: x?.domain_name, region_name: x?.region_name });

  // ==================== 产品配置 ====================
  const specTemplates = ref<any[]>([]);
  const specsLoading = ref(false);
  const specForm = reactive<Record<string, any>>({});
  const extraSpecEntries = computed(() => {
    const known = new Set(specTemplates.value.map((x) => x.code));
    return toSpecEntries(inst.value?.specs).filter(
      (e) => !known.has(e.key) && !String(e.key).startsWith('_')
    );
  });
  const loadSpecs = async () => {
    if (!inst.value?.product_id) return;
    specsLoading.value = true;
    try {
      const tpls =
        (await adminListSpecTemplates(inst.value.product_id)).list || [];
      const withOpts = await Promise.all(
        tpls
          .filter((x: any) => x.status !== 0)
          .map(async (x: any) => {
            let options: any[] = [];
            if (x.input_type === 'select' || x.input_type === 'radio') {
              try {
                options = (await adminListSpecOptions(x.id)).list || [];
              } catch {
                options = [];
              }
            }
            return { ...x, options };
          })
      );
      specTemplates.value = withOpts;
    } catch {
      specTemplates.value = [];
    } finally {
      specsLoading.value = false;
    }
    const specs = inst.value?.specs || {};
    Object.keys(specForm).forEach((k) => delete specForm[k]);
    for (const tpl of specTemplates.value) {
      specForm[tpl.code] =
        specs[tpl.code] != null ? String(specs[tpl.code]) : '';
    }
    for (const e of extraSpecEntries.value) {
      specForm[e.key] = specs[e.key] != null ? String(specs[e.key]) : '';
    }
  };
  const savingSpecs = ref(false);
  const saveSpecs = async (syncRemote: boolean) => {
    if (syncRemote) {
      try {
        await ElMessageBox.confirm(
          t('将把新规格推送到渠道执行变配（可能重启实例）。确认继续？'),
          t('保存并同步远端'),
          { type: 'warning' }
        );
      } catch {
        return;
      }
    }
    savingSpecs.value = true;
    try {
      const specs: Record<string, any> = {};
      const before = inst.value?.specs || {};
      for (const [k, v] of Object.entries(specForm)) {
        if (v === '' || v == null) continue;
        const num = Number(v);
        const val =
          v !== '' && !Number.isNaN(num) && typeof before[k] !== 'string'
            ? num
            : v;
        if (String(before[k] ?? '') !== String(val)) specs[k] = val;
      }
      if (!Object.keys(specs).length) {
        KitMessage.info(t('规格没有变化'));
        return;
      }
      const res = await adminChangeInstanceSpecs(instanceId, {
        specs,
        sync_remote: syncRemote
      });
      KitMessage.success(
        syncRemote ? t('已保存，变配任务已排队') : t('已保存')
      );
      // 改后的配置违反了商品的组合规则：照改（这是改正数据的工具），只提醒一句
      if (res?.warnings?.length) {
        KitMessage.warning({
          message: t('改后的配置不满足组合规则：{list}', {
            list: res.warnings.join('；')
          }),
          plain: true,
          duration: 8000
        });
      }
      await load();
      loadSpecs();
      if (syncRemote) setTimeout(loadTasks, 1500);
    } catch (e: any) {
      KitMessage.error(e?.message || t('保存失败'));
    } finally {
      savingSpecs.value = false;
    }
  };

  // ==================== 用量 ====================
  const usageLoading = ref(false);
  const usageRows = ref<any[]>([]);
  const loadUsage = async () => {
    usageLoading.value = true;
    try {
      const d = await adminListUsageRecords({
        page: 1,
        limit: 100,
        service_instance_id: instanceId
      });
      usageRows.value = d.list;
    } catch {
      usageRows.value = [];
    } finally {
      usageLoading.value = false;
    }
  };

  // ==================== 能力 / 远端 / 电源 ====================
  const caps = ref<
    Partial<VMCapabilities> & Record<string, boolean | undefined>
  >({});
  const loadCaps = () =>
    adminVmOps
      .getVMCapabilities(instanceId)
      .then((c) => {
        caps.value = (c || {}) as any;
      })
      .catch(() => {});

  const remote = ref<{ status: string; metrics: Record<string, any> } | null>(
    null
  );
  const loadRemote = () =>
    adminVmOps
      .getRemoteStatus(instanceId)
      .then((d) => (remote.value = d))
      .catch(() => (remote.value = null));

  const powering = ref('');
  const doPower = (action: PowerAction) => {
    powering.value = action;
    adminVmOps
      .powerInstance(instanceId, action)
      .then(() => {
        KitMessage.success(
          {
            start: '开机指令已下发',
            stop: '关机指令已下发',
            reboot: '重启指令已下发',
            hard_stop: '硬关机指令已下发',
            hard_reboot: '硬重启指令已下发'
          }[action]
        );
        setTimeout(() => {
          loadRemote();
          loadHost();
        }, 3000);
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (powering.value = ''));
  };

  const onMoreOps = async (cmd: string) => {
    try {
      if (cmd === 'hard_stop' || cmd === 'hard_reboot') {
        await ElMessageBox.confirm(
          t('相当于直接断电，未保存的数据会丢失。仅在系统无响应时使用。'),
          cmd === 'hard_stop' ? t('硬关机') : t('硬重启'),
          { type: 'warning' }
        );
        doPower(cmd as PowerAction);
        return;
      }
      if (cmd === 'reset_password') {
        await ElMessageBox.confirm(
          t('将为该实例生成一个新的操作系统密码，旧密码立即失效。'),
          t('重置密码'),
          { type: 'warning' }
        );
        const pwd = await adminVmOps.resetInstancePassword(instanceId);
        await ElMessageBox.alert(pwd, t('新密码（只显示这一次）'), {
          confirmButtonText: t('已保存')
        });
        loadHost();
        return;
      }
      if (cmd === 'rescue_enter') {
        await ElMessageBox.confirm(
          t(
            '实例将重启进入救援系统（原系统盘以数据盘形式挂载），修复完成后请退出救援。'
          ),
          t('进入救援系统'),
          { type: 'warning' }
        );
        const pwd = await adminVmOps.rescueInstance(instanceId, 'enter');
        await ElMessageBox.alert(
          pwd || '-',
          t('救援环境临时密码（只显示这一次）')
        );
        setTimeout(() => {
          loadRemote();
          loadHost();
        }, 3000);
        return;
      }
      if (cmd === 'rescue_exit') {
        await adminVmOps.rescueInstance(instanceId, 'exit');
        KitMessage.success(t('已下发退出救援系统'));
        setTimeout(() => {
          loadRemote();
          loadHost();
        }, 3000);
      }
    } catch (e: any) {
      if (e === 'cancel' || e === 'close') return;
      KitMessage.error(e?.message || t('操作失败'));
    }
  };

  const consoleLoading = ref(false);
  const openConsole = () => {
    consoleLoading.value = true;
    adminVmOps
      .getConsoleURL(instanceId)
      .then((u) => window.open(u, '_blank'))
      .catch((e: Error) =>
        KitMessage.error(e.message || t('该渠道暂不支持控制台'))
      )
      .finally(() => (consoleLoading.value = false));
  };

  const onOpsChanged = () => {
    load();
    loadHost();
    setTimeout(loadRemote, 3000);
  };

  // ==================== 商务操作 ====================
  const renewVisible = ref(false);
  const renewForm = reactive({ billing_cycle: 1, periods: 1, reason: '' });
  /** 打开续费弹窗时这台实例的到期时间（接口给的原样）：提交时带上，到期日已经变了（刚刚有人续过）后端会拒绝 */
  let renewExpected: string | undefined;
  const openRenew = () => {
    renewExpected = inst.value?.expire_at || undefined;
    renewForm.billing_cycle =
      typeof inst.value?.billing_cycle === 'number'
        ? inst.value.billing_cycle
        : 1;
    renewForm.periods = 1;
    renewForm.reason = '';
    renewVisible.value = true;
  };
  const submitRenew = () => {
    acting.value = true;
    adminRenewInstance(instanceId, {
      billing_cycle: renewForm.billing_cycle,
      expected_expire_at: renewExpected,
      periods: renewForm.periods,
      reason: renewForm.reason || undefined
    })
      .then((res) => {
        renewVisible.value = false;
        // 上游没当场同步上时给提示和任务链接，不当成报错；续完仍是管理员暂停（E6）也在这里提示
        showRenewResult(res);
        load();
        loadRelated();
      })
      .catch((e: Error) => {
        // 后端的话原样提示（到期日变了、上一次还在续……不认错误码），重新取这台实例，看得到最新的到期时间
        KitMessage.error(e.message || t('续费失败'));
        load();
      })
      .finally(() => (acting.value = false));
  };

  const editVisible = ref(false);
  const editForm = reactive({ auto_renew: 0, remark: '' });
  const openEdit = () => {
    editForm.auto_renew = inst.value?.auto_renew || 0;
    editForm.remark = inst.value?.remark || '';
    editVisible.value = true;
  };
  const submitEdit = () => {
    acting.value = true;
    adminUpdateInstance(instanceId, {
      auto_renew: editForm.auto_renew,
      remark: editForm.remark || undefined
    })
      .then(() => {
        editVisible.value = false;
        KitMessage.success(t('已保存'));
        load().then(fillHostForm);
      })
      .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
      .finally(() => (acting.value = false));
  };

  const transferVisible = ref(false);
  const transferForm = reactive({ tenant_id: undefined as number | undefined });
  const openTransfer = () => {
    transferForm.tenant_id = undefined;
    transferVisible.value = true;
  };
  const submitTransfer = async () => {
    if (!transferForm.tenant_id) return;
    acting.value = true;
    try {
      const r = await adminTransferInstance(instanceId, transferForm.tenant_id);
      transferVisible.value = false;
      // 要到上游改归属的（回包带 notice）：写明机器会重启一次、内网 IP 可能会变
      showSyncResult(r?.notice, t('已转移'));
      load();
    } catch (e: any) {
      KitMessage.error(e?.message || t('转移失败'));
    } finally {
      acting.value = false;
    }
  };

  const activateVisible = ref(false);
  const activateForm = reactive({
    main_ip: '',
    port: 22,
    username: 'root',
    password: '',
    hostname: '',
    os_name: '',
    provisioner: '',
    external_id: ''
  });
  /** 激活表单里和主机信息对应的那几项，整理成比较用的形状（渠道 manual 在表单里显示成空） */
  const activateShape = (h: Partial<HostView> | null | undefined) => ({
    main_ip: h?.main_ip || '',
    port: h?.port || 0,
    username: h?.username || '',
    hostname: h?.hostname || '',
    os_name: h?.os_name || '',
    provisioner:
      h?.provisioner && h.provisioner !== 'manual' ? h.provisioner : '',
    external_id: h?.external_id || ''
  });
  const fillActivateForm = () => {
    const h = host.value;
    activateForm.main_ip = h?.main_ip || '';
    activateForm.port = h?.port || 22;
    activateForm.username = h?.username || 'root';
    activateForm.password = '';
    activateForm.hostname = h?.hostname || '';
    activateForm.os_name = h?.os_name || '';
    activateForm.provisioner =
      h?.provisioner && h.provisioner !== 'manual' ? h.provisioner : '';
    activateForm.external_id = h?.external_id || '';
  };
  const openActivate = () => {
    fillActivateForm();
    activateVisible.value = true;
  };
  /** 激活弹窗里点「重试」：重新取主机信息，取到了按它重填表单 */
  const retryActivateHost = async () => {
    await loadHost();
    if (hostGate.ready.value) fillActivateForm();
  };
  const submitActivate = async () => {
    // 主机信息没取到时，表单里的端口 22、root 这些只是默认值，交上去会盖掉机器现有的信息
    if (!hostGate.assertReady()) return;
    acting.value = true;
    try {
      // 只带和现有主机信息不一样的字段（后端是「没带的不改」；渠道留空时后端自己记成 manual）
      const body: Record<string, any> = pickChanged(
        activateShape(host.value),
        activateShape(activateForm)
      );
      if (activateForm.password) body.password = activateForm.password;
      host.value = await adminActivateInstance(instanceId, body);
      activateVisible.value = false;
      KitMessage.success(t('已激活'));
      reloadAll();
    } catch (e: any) {
      KitMessage.error(e?.message || t('激活失败'));
    } finally {
      acting.value = false;
    }
  };

  /*
   * 暂停 / 解除暂停 / 终止各有自己的权限点，和实例列表（instances/index.vue 的 v-permission）是同一组。
   * 以前这一页三个按钮谁都看得到，没有权限的管理员点了才被后端拒；现在没有权限就不显示。
   */
  const canSuspend = hasPermission('admin:service-instances::suspend:post');
  const canUnsuspend = hasPermission('admin:service-instances::unsuspend:post');
  const canTerminate = hasPermission('admin:service-instances::terminate:post');
  /** 运行中的实例才有「暂停」，已暂停的才有「解除暂停」；代理商自己停着的两个都有（再暂停 = 改成平台暂停） */
  const showSuspend = computed(
    () =>
      canSuspend &&
      (inst.value?.status === 1 || suspendedByDownstream(inst.value))
  );
  const showUnsuspend = computed(
    () => canUnsuspend && inst.value?.status === 2
  );

  // 暂停：打开弹窗填内部备注 / 给客户看的说明（都选填），提交和结果提示在弹窗里（SuspendDialog）。
  // 已暂停的实例用同一个弹窗只改给客户看的说明（mode = reason）：不操作机器、不动管理员备注，权限点和「暂停」是同一个
  const suspendVisible = ref(false);
  const suspendMode = ref<'suspend' | 'reason'>('suspend');
  const openSuspend = () => {
    suspendMode.value = 'suspend';
    suspendVisible.value = true;
  };
  const openReason = () => {
    suspendMode.value = 'reason';
    suspendVisible.value = true;
  };
  /** 弹窗做完了：改说明成功时带着客户现在看到的说明，先回填到提示条，再整页重新取（状态、操作记录跟着变） */
  const onSuspendDone = (r?: { suspend_reason: string }) => {
    if (r && inst.value)
      inst.value = { ...inst.value, suspend_reason: r.suspend_reason };
    reloadAll();
  };
  // 上游没当场同步上时（回包带 notice）给提示和任务链接，不当成报错
  const doUnsuspend = () =>
    adminUnsuspendInstance(instanceId)
      .then((r) => {
        showUnsuspendResult(r);
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  const doTerminate = () =>
    adminTerminateInstance(instanceId)
      .then((notice) => {
        showSyncResult(notice, t('已终止'));
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message));

  const reloadAll = async () => {
    await load();
    await Promise.all([
      loadHost(),
      loadCaps(),
      loadRemote(),
      loadTasks(),
      loadRelated()
    ]);
    loadSpecs();
    // 有上游的实例：上面查远端状态时后端可能刚读到上游到期，而实例是在那之前取的
    if (host.value?.provisioner && host.value.provisioner !== 'manual') {
      refreshUpstream();
    }
  };

  watch(tab, (v) => {
    if (v === 'usage' && !usageRows.value.length) loadUsage();
    if (v === 'logs') loadTasks();
  });
  useLive(['instances'], () => {
    load();
    loadTasks();
  });

  onMounted(() => {
    if (!instanceId) return;
    reloadAll();
  });
</script>

<style lang="scss" scoped>
  .inst-transfer-restart {
    margin-top: 8px;
  }
  .inst-place-alert {
    margin-bottom: 12px;
  }
  /* 客户备注（#110 A2）：只读，长的照原样换行 */
  .inst-customer-note {
    overflow-wrap: anywhere;
  }
  /* 管理员填的说明可能分了行，照原样分行 */
  .inst-suspend-reason {
    white-space: pre-line;
  }
  .inst-suspend-edit {
    margin-left: 12px;
    vertical-align: baseline;
  }
  .block-card {
    margin-bottom: 12px;
  }
  .kit-facts {
    /* 第三步一期多了一张「线路」：5 张一排 */
    grid-template-columns: repeat(5, minmax(0, 1fr));
  }
  /* 有上游到期的实例多一张「上游到期」：6 张一排，放不下时和别的一样折成 3 张、2 张一排 */
  .kit-facts.has-upstream {
    grid-template-columns: repeat(6, minmax(0, 1fr));
  }
  /* 上游先到期：时间标红 */
  .inst-upstream-fact.is-first .kit-fact__v {
    color: var(--el-color-danger);
  }
  .inst-upstream-fact .kit-fact__v {
    font-size: 16px;
  }
  @media (width <= 1500px) {
    .kit-facts.has-upstream {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }
  @media (width <= 1280px) {
    .kit-facts {
      grid-template-columns: repeat(3, minmax(0, 1fr));
    }
  }
  @media (width <= 1100px) {
    .kit-facts {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
  /* 到期时间下面的小字说明：单独占一行 */
  .expire-hint {
    display: block;
    line-height: 1.4;
    margin-top: 4px;
  }
  .host-form :deep(.el-form-item) {
    margin-bottom: 12px;
  }
  .host-form :deep(.el-form-item__label) {
    margin-bottom: 4px;
    font-size: 12px;
    line-height: 1.6;
    color: #6a7181;
  }
  .prov-status {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    min-height: 32px;
  }
  .os-dot {
    font-size: 14px;
  }
  .cmd-bar {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
  }
  .sub-title {
    margin: 6px 0 8px;
    font-size: 14px;
    font-weight: 600;
  }
</style>
