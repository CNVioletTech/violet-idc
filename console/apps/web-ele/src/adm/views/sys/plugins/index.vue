<!-- 插件管理（管理端）：按类型分组列出全部插件，启停 + 动态表单配置 -->
<template>
  <kit-page>
    <template #actions>
      <el-button :icon="UploadFilled" @click="openInstallWasm">
        {{ $t('安装 WASM 插件') }}
      </el-button>
      <el-button type="primary" :icon="Plus" @click="openAddExt">
        {{ $t('添加外部插件') }}
      </el-button>
    </template>

    <!-- 概览：先回答"有多少、开了几个、哪些还没配好" -->
    <smart-stat-grid :items="statCards" :loading="loading" min-width="240px" />

    <!-- 收费插件因为授权不可用停了（接口约定 4.2 第 5 条、10.4）：写清是哪几个、开关没动、恢复授权后自动恢复。
         不说的话和从没开过的插件一模一样，管理员会以为是谁把它关了（联调问题 #2） -->
    <el-alert
      v-if="suspended.length"
      type="warning"
      :closable="false"
      show-icon
      class="ph-suspended"
    >
      <template #title>
        {{
          t('授权不可用，这些收费插件已停用：{v1}', {
            v1: suspended.map(suspendedName).join(t('、'))
          })
        }}
      </template>
      <div>
        {{
          t(
            '开关和配置都没动，授权恢复后自动恢复，不用重新启用；停用期间只能关闭，不能启用。'
          )
        }}
        <el-link type="primary" :underline="false" @click="goLicense">{{
          t('去系统授权')
        }}</el-link>
      </div>
    </el-alert>

    <kit-card :body-style="{ padding: 0 }">
      <!-- 按类型筛；下面一行是搜索和一句说明 -->
      <kit-status-tabs
        v-model="typeFilter"
        chips
        empty-value=""
        :numeric="false"
        :options="{
          payment: $t('支付'),
          provisioner: $t('资源开通'),
          notification: $t('通知'),
          realname: $t('实名认证'),
          captcha: $t('人机验证'),
          registrar: $t('域名注册商'),
          mail_provider: $t('邮箱服务商'),
          addon: $t('功能')
        }"
        @change="load"
      />
      <div class="ph-bar">
        <el-input
          v-model="keyword"
          clearable
          :prefix-icon="Search"
          :placeholder="$t('搜索名称 / 标识 / 说明')"
          class="ph-search"
        />
        <kit-text type="secondary" size="sm">
          {{
            $t(
              '支付 / 资源开通 / 通知 / AI大模型等能力以插件形式提供，装即用、卸即走'
            )
          }}
        </kit-text>
      </div>

      <div v-loading="loading" class="ph-body">
        <!-- 按类型分组：7 个 AI 插件混在一堆里靠分组和搜索才找得到 -->
        <div v-for="g in groups" :key="g.type" class="ph-group">
          <div class="ph-group-head">
            <span class="ph-group-name">{{ $t(g.label) }}</span>
            <el-tag
              size="small"
              :type="g.enabled ? 'success' : 'info'"
              effect="plain"
            >
              {{
                $t('已启用 {v1} / {v2}', {
                  v1: g.enabled,
                  v2: g.items.length
                })
              }}
            </el-tag>
            <span class="ph-group-hint">{{ $t(g.hint) }}</span>
          </div>

          <div class="ph-grid">
            <div
              v-for="p in g.items"
              :key="p.name"
              class="pg-card"
              :class="{
                'pg-on': p.enabled,
                'pg-alert': p.enabled && missingOf(p).length
              }"
            >
              <div class="pg-top">
                <img class="pg-art" :src="art(typeArt(p.type))" alt="" />
                <div class="pg-name">
                  <span class="pg-title">{{ p.title }}</span>
                  <!-- WASM 插件在后端也算 external，靠 slug 是否在下方 WASM 列表里区分 -->
                  <el-tag
                    v-if="p.external && wasmSlugs.has(p.name)"
                    size="small"
                    type="primary"
                    effect="plain"
                    :title="
                      $t('沙箱插件：以 .wasm 文件安装，在本进程的沙箱里运行')
                    "
                  >
                    WASM
                  </el-tag>
                  <el-tag
                    v-else-if="p.external"
                    size="small"
                    type="warning"
                    effect="plain"
                    :title="
                      $t('进程外插件：由第三方自行部署，版本随远端清单走')
                    "
                  >
                    {{ $t('外部') }}
                  </el-tag>
                  <el-tag
                    size="small"
                    :type="stateTag(p).type"
                    :effect="p.enabled ? 'light' : 'plain'"
                  >
                    {{ stateTag(p).text }}
                  </el-tag>
                </div>
                <!-- 开关显示的是库里的开关（管理员点的那个），不是「现在生效吗」：
                     授权停用的插件开关还是开着的，可以关；没开着的授权恢复前开不了（后端会拒 71003） -->
                <el-switch
                  :model-value="switchedOn(p)"
                  :loading="toggling === p.name"
                  :disabled="enableLocked(p)"
                  :title="
                    enableLocked(p) ? t('授权不可用，恢复授权后才能启用') : ''
                  "
                  @change="(v: any) => toggle(p, v)"
                />
              </div>

              <kit-text type="placeholder" size="sm" class="pg-desc">
                {{ p.description || '暂无描述' }}
              </kit-text>

              <!-- 授权不可用：后端给的原因和怎么恢复 -->
              <div
                v-if="p.license_blocked && p.license_message"
                class="pg-tip pg-tip-warn"
              >
                <el-icon><WarningFilled /></el-icon>
                <span>{{ p.license_message }}</span>
              </div>

              <!-- 必填项没填就把话说清楚，避免"开了却不生效"的哑巴故障 -->
              <div
                v-if="missingOf(p).length"
                class="pg-tip"
                :class="p.enabled ? 'pg-tip-warn' : 'pg-tip-mute'"
              >
                <el-icon><WarningFilled /></el-icon>
                <span>
                  {{ p.enabled ? t('已启用但缺少') : t('启用前需填写')
                  }}{{ t('：') }}{{ missingOf(p).join(t('、')) }}
                </span>
              </div>

              <div class="pg-foot">
                <span class="pg-meta">{{ p.name }} · v{{ p.version }}</span>
                <el-button
                  v-if="p.config_schema && p.config_schema.length"
                  size="small"
                  :type="
                    p.enabled && missingOf(p).length ? 'primary' : 'default'
                  "
                  :icon="Setting"
                  @click="openConfig(p)"
                >
                  {{ $t('配置') }}
                </el-button>
                <el-button
                  v-if="p.type === 'provisioner' && p.config_schema?.length"
                  size="small"
                  @click="openEndpoints(p)"
                >
                  {{ $t('接入点') }}
                </el-button>
                <!-- 原来写的是 v-else，接在「接入点」按钮后面：有配置项的非开通类插件
                     会同时出现「配置」按钮和「无需配置」。改成只在确实没有配置项时显示 -->
                <span v-if="!p.config_schema?.length" class="pg-meta">{{
                  $t('无需配置')
                }}</span>
              </div>
            </div>
          </div>
        </div>

        <el-empty
          v-if="!loading && !groups.length"
          :image-size="80"
          :description="emptyText"
        >
          <el-button v-if="keyword" @click="keyword = ''">{{
            $t('清除搜索')
          }}</el-button>
        </el-empty>
      </div>
    </kit-card>

    <!-- 外部插件（进程外）：登记表，与上面的插件列表是两层 —— 这里停用 = 从插件列表消失 -->
    <kit-card :body-style="{ padding: 0 }">
      <template #header>
        <div class="ph-head">
          <div class="ph-intro">
            <span class="ph-title">{{ $t('外部插件') }}</span>
            <kit-text type="secondary" size="xs">
              {{
                $t(
                  '第三方自行部署的 HTTP 插件服务；登记后会出现在上方插件列表里，在那里启用并填写参数'
                )
              }}
            </kit-text>
          </div>
          <div class="ph-tools">
            <el-button
              :loading="extBusy === 'check'"
              :disabled="!!extBusy && extBusy !== 'check'"
              @click="checkExtUpdates"
            >
              {{ $t('检查更新') }}
            </el-button>
            <el-button :icon="Refresh" :loading="extLoading" @click="loadExt">
              {{ $t('刷新') }}
            </el-button>
          </div>
        </div>
      </template>
      <el-table :data="extList" size="small" v-loading="extLoading">
        <el-table-column
          prop="slug"
          :label="$t('标识')"
          min-width="130"
          show-overflow-tooltip
        />
        <el-table-column
          :label="$t('名称')"
          min-width="150"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span>{{ row.title }}</span>
            <el-tag
              v-if="!row.registered && row.enabled"
              size="small"
              type="warning"
              effect="plain"
              style="margin-left: 6px"
              :title="$t('已登记但当前进程未注册成功，可尝试「刷新清单」')"
            >
              {{ $t('未注册') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('类型')" width="100">
          <template #default="{ row }">
            {{ t(TYPE_LABEL[row.type]) || row.type }}
          </template>
        </el-table-column>
        <el-table-column :label="$t('版本')" min-width="150">
          <template #default="{ row }">
            <span>v{{ row.version }}</span>
            <!-- 外部服务的代码在开发方手里，这里升不了，只能提醒 -->
            <el-tooltip
              v-if="extHasUpdate(row)"
              :content="$t('请让插件开发方升级服务后点『刷新清单』')"
              placement="top"
            >
              <el-tag
                size="small"
                type="success"
                effect="plain"
                style="margin-left: 6px"
              >
                {{ t('有新版本 {v1}', { v1: row.latest_version }) }}
              </el-tag>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column
          prop="base_url"
          :label="$t('地址')"
          min-width="200"
          show-overflow-tooltip
        />
        <el-table-column :label="$t('在线状态')" min-width="170">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="HEALTH_TAG[row.health] || 'info'"
              effect="light"
            >
              {{ t(HEALTH_LABEL[row.health] || '未知') }}
            </el-tag>
            <span
              v-if="row.last_seen_at"
              class="pg-meta"
              style="margin-left: 6px"
            >
              {{ fmtTime(row.last_seen_at) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column :label="$t('登记状态')" width="90" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.enabled"
              :loading="extBusy === `enable-${row.id}`"
              @change="(v: any) => toggleExt(row, !!v)"
            />
          </template>
        </el-table-column>
        <el-table-column
          :label="$t('操作')"
          width="200"
          align="center"
          fixed="right"
        >
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              :disabled="!!extBusy"
              @click="refreshExt(row)"
              >{{ $t('刷新清单') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              type="primary"
              :underline="false"
              :disabled="!!extBusy"
              @click="healthExt(row)"
              >{{ $t('探活') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              type="danger"
              :underline="false"
              :disabled="!!extBusy"
              @click="removeExt(row)"
              >{{ $t('删除') }}</el-link
            >
          </template>
        </el-table-column>
        <template #empty>
          <el-empty :image-size="60" :description="$t('尚未登记外部插件')">
            <el-button type="primary" size="small" @click="openAddExt">
              {{ $t('添加外部插件') }}
            </el-button>
          </el-empty>
        </template>
      </el-table>
    </kit-card>

    <!-- WASM 插件：.wasm 文件在本进程沙箱里跑，同样是登记层 —— 停用 = 从插件列表消失 -->
    <kit-card :body-style="{ padding: 0 }">
      <template #header>
        <div class="ph-head">
          <div class="ph-intro">
            <span class="ph-title">{{ $t('WASM 插件') }}</span>
            <kit-text type="secondary" size="xs">
              {{
                $t(
                  '上传或从市场安装的 .wasm 插件，在沙箱里运行；安装后会出现在上方插件列表里，在那里启用并填写参数'
                )
              }}
            </kit-text>
          </div>
          <div class="ph-tools">
            <el-button
              :icon="Refresh"
              :loading="wasmLoading"
              :disabled="!!wasmBusy"
              @click="loadWasm"
            >
              {{ $t('刷新') }}
            </el-button>
            <el-button
              :loading="wasmBusy === 'check'"
              :disabled="!!wasmBusy && wasmBusy !== 'check'"
              @click="checkWasmUpdates"
            >
              {{ $t('检查更新') }}
            </el-button>
            <el-button
              type="primary"
              :icon="UploadFilled"
              @click="openInstallWasm"
            >
              {{ $t('安装 WASM 插件') }}
            </el-button>
          </div>
        </div>
      </template>
      <el-table :data="wasmList" size="small" v-loading="wasmLoading">
        <el-table-column
          prop="slug"
          :label="$t('标识')"
          min-width="130"
          show-overflow-tooltip
        />
        <el-table-column
          :label="$t('名称')"
          min-width="150"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <span>{{ row.title }}</span>
            <el-tag
              v-if="!row.registered && row.enabled"
              size="small"
              type="warning"
              effect="plain"
              style="margin-left: 6px"
              :title="$t('已安装但当前进程未注册成功，可尝试停用后重新启用')"
            >
              {{ $t('未注册') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('类型')" width="100">
          <template #default="{ row }">
            {{ t(TYPE_LABEL[row.type]) || row.type }}
          </template>
        </el-table-column>
        <el-table-column :label="$t('版本')" min-width="150">
          <template #default="{ row }">
            <span>v{{ row.version }}</span>
            <el-tag
              v-if="canUpgrade(row)"
              size="small"
              type="success"
              effect="plain"
              style="margin-left: 6px"
            >
              {{ t('可升级到 {v1}', { v1: row.latest_version }) }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('来源')" width="80" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.source === 'market' ? 'primary' : 'info'"
              effect="plain"
            >
              {{ row.source === 'market' ? t('市场') : t('上传') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('签名')" width="80" align="center">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.signed ? 'success' : 'warning'"
              effect="light"
            >
              {{ row.signed ? t('已签名') : t('未签名') }}
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('大小')" width="90" align="right">
          <template #default="{ row }">{{ fmtSize(row.size) }}</template>
        </el-table-column>
        <el-table-column :label="$t('登记状态')" width="90" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.enabled"
              :loading="wasmBusy === `enable-${row.id}`"
              @change="(v: any) => toggleWasm(row, !!v)"
            />
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="130" align="center">
          <template #default="{ row }">
            <template v-if="row.source === 'market' || row.latest_version">
              <el-link
                type="primary"
                :underline="false"
                :disabled="!!wasmBusy"
                @click="upgradeWasm(row)"
                >{{ $t('升级') }}</el-link
              >
              <el-divider direction="vertical" />
            </template>
            <el-link
              type="danger"
              :underline="false"
              :disabled="!!wasmBusy"
              @click="removeWasm(row)"
              >{{ $t('删除') }}</el-link
            >
          </template>
        </el-table-column>
        <template #empty>
          <el-empty :image-size="60" :description="$t('尚未安装 WASM 插件')">
            <el-button type="primary" size="small" @click="openInstallWasm">
              {{ $t('安装 WASM 插件') }}
            </el-button>
          </el-empty>
        </template>
      </el-table>
    </kit-card>

    <!-- 安装 WASM 插件：上传文件（可先预览清单）或从市场按标识安装 -->
    <kit-modal
      v-model="installWasmVisible"
      :title="t('安装 WASM 插件')"
      width="640px"
      @closed="resetInstallWasm"
    >
      <el-tabs v-model="wasmTab">
        <el-tab-pane :label="t('上传文件')" name="upload">
          <el-form label-width="100px" @submit.prevent>
            <el-form-item :label="$t('插件文件')" required>
              <el-upload
                :auto-upload="false"
                :show-file-list="false"
                accept=".wasm"
                :on-change="onWasmFile"
                class="wasm-upload"
              >
                <el-button :icon="UploadFilled">
                  {{ $t('选择 .wasm 文件') }}
                </el-button>
              </el-upload>
              <div class="pc-hint">
                <template v-if="wasmFile">
                  <el-tag size="small" effect="plain">
                    {{ wasmFile.name }}
                  </el-tag>
                  <span>{{ fmtSize(wasmFile.size) }}</span>
                </template>
                <span v-else-if="wasmMaxBytes">
                  {{ t('单个文件不超过 {v1}', { v1: fmtSize(wasmMaxBytes) }) }}
                </span>
              </div>
            </el-form-item>
            <el-form-item :label="$t('发布签名')" :required="!wasmLocalDev">
              <el-input
                v-model="wasmSignature"
                type="textarea"
                :rows="3"
                :placeholder="$t('发布方给的 Ed25519 签名（base64）')"
              />
              <div class="pc-hint">
                <span>
                  {{ $t('生产环境必须提供发布签名，与文件不匹配会拒绝安装') }}
                </span>
                <span v-if="wasmLocalDev">
                  {{ $t('；当前为本地环境，可留空') }}
                </span>
              </div>
            </el-form-item>
          </el-form>

          <!-- 清单预览：安装前看清插件到底声明了什么、要访问哪些域名 -->
          <template v-if="wasmManifest">
            <el-divider content-position="left">
              <kit-text size="sm" type="placeholder">
                {{ $t('清单预览') }}
              </kit-text>
            </el-divider>
            <el-descriptions :column="2" size="small" border class="ext-desc">
              <el-descriptions-item :label="$t('标识')">{{
                wasmManifest.name
              }}</el-descriptions-item>
              <el-descriptions-item :label="$t('类型')">
                {{ t(TYPE_LABEL[wasmManifest.type]) || wasmManifest.type }}
              </el-descriptions-item>
              <el-descriptions-item :label="$t('名称')">{{
                wasmManifest.title
              }}</el-descriptions-item>
              <el-descriptions-item :label="$t('版本')"
                >v{{ wasmManifest.version }}</el-descriptions-item
              >
              <el-descriptions-item :label="$t('契约版本')">{{
                wasmManifest.contract
              }}</el-descriptions-item>
              <el-descriptions-item :label="$t('需要授权')">
                {{ wasmManifest.requires_license ? t('是') : t('否') }}
              </el-descriptions-item>
              <el-descriptions-item :label="$t('能力')" :span="2">
                <template v-if="wasmManifest.capabilities?.length">
                  <el-tag
                    v-for="c in wasmManifest.capabilities"
                    :key="c"
                    size="small"
                    effect="plain"
                    style="margin-right: 4px"
                    >{{ c }}</el-tag
                  >
                </template>
                <span v-else class="pg-meta">{{ $t('无可选能力') }}</span>
              </el-descriptions-item>
              <el-descriptions-item :label="$t('允许访问的域名')" :span="2">
                <template v-if="wasmManifest.host_allow?.length">
                  <el-tag
                    v-for="h in wasmManifest.host_allow"
                    :key="h"
                    size="small"
                    type="warning"
                    effect="plain"
                    style="margin-right: 4px"
                    >{{ h }}</el-tag
                  >
                </template>
                <span v-else class="pg-meta">{{ $t('不访问外网') }}</span>
              </el-descriptions-item>
              <el-descriptions-item
                v-if="wasmManifest.description"
                :label="$t('说明')"
                :span="2"
              >
                {{ wasmManifest.description }}
              </el-descriptions-item>
            </el-descriptions>
            <el-table
              v-if="wasmManifest.config_schema?.length"
              :data="wasmManifest.config_schema"
              size="small"
              style="margin-top: 10px"
            >
              <el-table-column
                prop="key"
                :label="$t('配置项')"
                min-width="140"
              />
              <el-table-column
                prop="label"
                :label="$t('名称')"
                min-width="140"
              />
              <el-table-column prop="type" :label="$t('类型')" width="90" />
              <el-table-column :label="$t('必填')" width="70" align="center">
                <template #default="{ row }">{{
                  row.required ? t('是') : ''
                }}</template>
              </el-table-column>
            </el-table>
            <kit-text
              v-else
              type="placeholder"
              size="sm"
              style="margin-top: 10px"
            >
              {{ $t('该插件无需配置项') }}
            </kit-text>
          </template>
        </el-tab-pane>

        <el-tab-pane :label="t('从市场安装')" name="market">
          <el-form label-width="100px" @submit.prevent>
            <el-form-item :label="$t('插件标识')" required>
              <el-input
                v-model="wasmMarketSlug"
                clearable
                :placeholder="$t('例如 sms_aliyun')"
                @keyup.enter="installWasmFromMarket"
              />
              <div class="pc-hint">
                {{
                  $t(
                    '从门户插件市场下载最新版并校验签名后安装；已安装的同标识插件会被升级'
                  )
                }}
              </div>
            </el-form-item>
          </el-form>
        </el-tab-pane>
      </el-tabs>

      <template #footer>
        <el-button @click="installWasmVisible = false">
          {{ $t('取消') }}
        </el-button>
        <template v-if="wasmTab === 'upload'">
          <el-button :loading="wasmInspecting" @click="inspectWasm">{{
            $t('预览清单')
          }}</el-button>
          <el-button
            type="primary"
            :loading="wasmInstalling"
            @click="uploadWasm"
            >{{ $t('安装') }}</el-button
          >
        </template>
        <el-button
          v-else
          type="primary"
          :loading="wasmInstalling"
          @click="installWasmFromMarket"
          >{{ $t('安装') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 添加外部插件：先测试连接看清单，再登记 -->
    <kit-modal
      v-model="addExtVisible"
      :title="t('添加外部插件')"
      width="640px"
      @closed="resetAddExt"
    >
      <el-form label-width="100px" @submit.prevent>
        <el-form-item :label="$t('插件地址')" required>
          <el-input
            v-model="addExtForm.base_url"
            placeholder="https://plugin.example.com"
            clearable
          />
          <div class="pc-hint">
            <span>{{
              $t('生产环境只允许 https:// 地址（配置与密钥会随请求下发）')
            }}</span>
            <span v-if="allowInsecure">
              {{ $t('；当前为本地/开发环境，允许 http://') }}
            </span>
          </div>
        </el-form-item>
        <el-form-item :label="$t('签名密钥')" required>
          <el-input
            v-model="addExtForm.secret"
            type="password"
            show-password
            :placeholder="$t('与插件服务约定的 HMAC 签名密钥')"
          />
        </el-form-item>
      </el-form>

      <!-- 测试连接结果：让人在登记前看清远端到底声明了什么 -->
      <template v-if="probeResult">
        <el-divider content-position="left">
          <kit-text size="sm" type="placeholder">{{ $t('清单预览') }}</kit-text>
        </el-divider>
        <el-descriptions :column="2" size="small" border class="ext-desc">
          <el-descriptions-item :label="$t('标识')">{{
            probeResult.name
          }}</el-descriptions-item>
          <el-descriptions-item :label="$t('类型')">
            {{ t(TYPE_LABEL[probeResult.type]) || probeResult.type }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('名称')">{{
            probeResult.title
          }}</el-descriptions-item>
          <el-descriptions-item :label="$t('版本')"
            >v{{ probeResult.version }}</el-descriptions-item
          >
          <el-descriptions-item :label="$t('契约版本')">{{
            probeResult.contract
          }}</el-descriptions-item>
          <el-descriptions-item :label="$t('需要授权')">
            {{ probeResult.requires_license ? t('是') : t('否') }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('能力')" :span="2">
            <template v-if="probeResult.capabilities?.length">
              <el-tag
                v-for="c in probeResult.capabilities"
                :key="c"
                size="small"
                effect="plain"
                style="margin-right: 4px"
                >{{ c }}</el-tag
              >
            </template>
            <span v-else class="pg-meta">{{ $t('无可选能力') }}</span>
          </el-descriptions-item>
          <el-descriptions-item
            v-if="probeResult.description"
            :label="$t('说明')"
            :span="2"
          >
            {{ probeResult.description }}
          </el-descriptions-item>
        </el-descriptions>
        <el-table
          v-if="probeResult.config_schema?.length"
          :data="probeResult.config_schema"
          size="small"
          style="margin-top: 10px"
        >
          <el-table-column prop="key" :label="$t('配置项')" min-width="140" />
          <el-table-column prop="label" :label="$t('名称')" min-width="140" />
          <el-table-column prop="type" :label="$t('类型')" width="90" />
          <el-table-column :label="$t('必填')" width="70" align="center">
            <template #default="{ row }">{{
              row.required ? t('是') : ''
            }}</template>
          </el-table-column>
        </el-table>
        <kit-text v-else type="placeholder" size="sm" style="margin-top: 10px">
          {{ $t('该插件无需配置项') }}
        </kit-text>
      </template>

      <template #footer>
        <el-button @click="addExtVisible = false">{{ $t('取消') }}</el-button>
        <el-button :loading="probing" @click="probeExt">{{
          $t('测试连接')
        }}</el-button>
        <el-button type="primary" :loading="addingExt" @click="submitAddExt">{{
          $t('登记')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 配置弹窗（按插件声明的 schema 动态渲染） -->
    <kit-modal
      v-model="configVisible"
      :title="t('配置 · {v1}', { v1: current?.title || '' })"
      width="560px"
    >
      <div v-if="current" class="pc-meta">
        <el-tag size="small" effect="plain">{{
          t(TYPE_LABEL[current.type]) || current.type
        }}</el-tag>
        <el-tag
          size="small"
          :type="stateTag(current).type"
          :effect="current.enabled ? 'light' : 'plain'"
        >
          {{ stateTag(current).text }}
        </el-tag>
        <span class="pg-meta">{{ current.name }} · v{{ current.version }}</span>
      </div>

      <el-alert
        type="info"
        :closable="false"
        show-icon
        class="pc-alert"
        :title="
          hasSecret
            ? t('密钥类字段已配置时显示为 ******')
            : t('保存后即时生效，无需重启服务')
        "
        :description="
          hasSecret
            ? '保持原样即不修改，重新填写才会覆盖；保存后即时生效。'
            : undefined
        "
      />

      <div class="pc-form">
        <el-form label-width="150px">
          <el-form-item
            v-for="f in current?.config_schema || []"
            :key="f.key"
            :label="besideSwitch(f) ? '' : f.label"
            :required="f.required"
          >
            <template v-if="f.type === 'switch'">
              <el-switch
                v-model="configForm[f.key]"
                active-value="1"
                inactive-value="0"
                :aria-label="f.label"
              />
              <!-- 文案太长、标签栏放不下的开关：字写在开关旁边，点字也能开关 -->
              <span
                v-if="besideSwitch(f)"
                class="pc-switch-label"
                @click="flipSwitch(f)"
                >{{ f.label }}</span
              >
            </template>
            <el-select
              v-else-if="f.type === 'select'"
              v-model="configForm[f.key]"
              :placeholder="$t('请选择')"
              style="width: 100%"
            >
              <el-option
                v-for="o in f.options || []"
                :key="o.value"
                :value="o.value"
                :label="o.label"
              />
            </el-select>
            <el-input
              v-else-if="f.type === 'textarea'"
              v-model="configForm[f.key]"
              type="textarea"
              :rows="3"
              :placeholder="placeholderOf(f)"
            />
            <el-input
              v-else
              v-model="configForm[f.key]"
              :type="isSecret(f) ? 'password' : 'text'"
              :show-password="isSecret(f)"
              :placeholder="placeholderOf(f)"
            />

            <div v-if="f.help || isMasked(f)" class="pc-hint">
              <el-tag
                v-if="isMasked(f)"
                size="small"
                type="success"
                effect="plain"
                >{{ $t('已配置') }}</el-tag
              >
              <span v-if="f.help">{{ f.help }}</span>
            </div>
          </el-form-item>
        </el-form>
      </div>

      <template #footer>
        <!-- 钉钉/企微/Webhook 不需要收件人，可以直接从这里发一条测试消息；
             用的是已保存的配置，结果里带插件报的原话（key 未配置 / errcode 之类） -->
        <el-tooltip
          v-if="current && canTestNotify(current)"
          :content="
            $t(
              '使用已保存的配置发送一条测试消息（改动后请先保存）；同一账号 60 秒内只能测一次'
            )
          "
          placement="top"
        >
          <el-button
            :loading="testing"
            style="float: left"
            @click="testNotifyPlugin"
            >{{ $t('发送测试') }}</el-button
          >
        </el-tooltip>
        <el-button @click="configVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="submitConfig">{{
          $t('保存')
        }}</el-button>
      </template>
    </kit-modal>

    <!-- 接入点管理：同一 provisioner 多集群/多上游，各自一份连接配置 -->
    <kit-modal
      v-model="epVisible"
      :title="t('接入点 · {v1}', { v1: epPlugin?.title || '' })"
      width="620px"
    >
      <el-alert
        type="info"
        :closable="false"
        show-icon
        :title="$t('商品的「开通参数」里可选择接入点；不选则使用插件全局配置')"
        style="margin-bottom: 12px"
      />
      <el-table :data="epList" size="small" v-loading="epLoading">
        <el-table-column prop="title" :label="$t('名称')" min-width="140" />
        <el-table-column :label="$t('状态')" width="90" align="center">
          <template #default="{ row }">
            <el-tag size="small" :type="row.enabled ? 'success' : 'info'">{{
              row.enabled ? t('启用') : t('停用')
            }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="150" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              @click="openEpEdit(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :width="250"
              :title="
                t('删除接入点「{v1}」？有存活实例引用时会被拒绝。', {
                  v1: row.title
                })
              "
              @confirm="removeEp(row)"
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
      <div style="margin-top: 10px">
        <el-button type="success" size="small" @click="openEpEdit()">{{
          $t('新建接入点')
        }}</el-button>
      </div>
      <!-- 新建/编辑表单（按插件 ConfigSchema 渲染，同全局配置） -->
      <template v-if="epFormVisible">
        <el-divider content-position="left">
          <kit-text size="sm" type="placeholder">{{
            epForm.id ? t('编辑接入点') : t('新建接入点')
          }}</kit-text>
        </el-divider>
        <el-form label-width="150px">
          <el-form-item :label="$t('接入点名称')" required>
            <el-input
              v-model="epForm.title"
              :placeholder="$t('如「华东集群1」「上游A」')"
            />
          </el-form-item>
          <el-form-item :label="$t('启用')">
            <el-switch v-model="epForm.enabled" />
          </el-form-item>
          <el-form-item
            v-for="f in epPlugin?.config_schema || []"
            :key="f.key"
            :label="f.label"
            :required="f.required"
          >
            <el-switch
              v-if="f.type === 'switch'"
              v-model="epForm.config[f.key]"
              active-value="1"
              inactive-value="0"
            />
            <el-select
              v-else-if="f.type === 'select'"
              v-model="epForm.config[f.key]"
              :placeholder="$t('请选择')"
              style="width: 100%"
            >
              <el-option
                v-for="o in f.options || []"
                :key="o.value"
                :value="o.value"
                :label="o.label"
              />
            </el-select>
            <el-input
              v-else-if="f.type === 'textarea'"
              v-model="epForm.config[f.key]"
              type="textarea"
              :rows="3"
            />
            <el-input
              v-else
              v-model="epForm.config[f.key]"
              :type="f.secret ? 'password' : 'text'"
              :show-password="!!f.secret"
              :placeholder="
                f.secret
                  ? '已配置时显示为 ******，保持原样即不修改'
                  : f.help || ''
              "
            />
          </el-form-item>
        </el-form>
        <div style="text-align: right">
          <el-button size="small" @click="epFormVisible = false">{{
            $t('收起')
          }}</el-button>
          <el-button
            type="primary"
            size="small"
            :loading="epSaving"
            @click="submitEp"
            >{{ $t('保存接入点') }}</el-button
          >
        </div>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script lang="ts">
  /**
   * 带 ?add=external 进来、抹掉参数以后要由「新的页面实例」来弹添加框时记在这里。
   * 要跨实例，所以放在模块里而不是 setup 里，见下面的 takeAddQuery。
   */
  let addAfterRemount = false;
</script>

<script setup lang="ts">
  import {
    ref,
    reactive,
    computed,
    onActivated,
    onMounted,
    watch
  } from 'vue';
  import {
    useRoute,
    useRouter,
    type RouteLocationNormalized
  } from 'vue-router';
  import { getTabKey } from '@vben/stores';
  import { art, useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import {
    Search,
    Setting,
    WarningFilled,
    Grid,
    CircleCheckFilled,
    MagicStick,
    Plus,
    Refresh,
    UploadFilled
  } from '@element-plus/icons-vue';
  import type { UploadFile } from 'element-plus';
  import SmartStatGrid, {
    type StatItem
  } from '@/components/smart/StatGrid.vue';
  import { setPluginEnabledWithConsent } from '#/admin/registrar-consent';
  import { LICENSE_PATH } from '@/utils/license-state';
  import {
    listPlugins,
    savePluginConfig,
    listExternalPlugins,
    probeExternalPlugin,
    addExternalPlugin,
    deleteExternalPlugin,
    setExternalPluginEnabled,
    refreshExternalPlugin,
    checkExternalPluginHealth,
    checkExternalPluginUpdates,
    listWasmPlugins,
    inspectWasmPlugin,
    uploadWasmPlugin,
    installWasmPluginFromMarket,
    checkWasmPluginUpdates,
    upgradeWasmPlugin,
    setWasmPluginEnabled,
    deleteWasmPlugin,
    type PluginItem,
    type PluginConfigField,
    type ExternalPluginItem,
    type ExternalPluginManifest,
    type WasmPluginItem,
    type WasmPluginManifest
  } from '@/api/smart/admin-system';

  import {
    listProvEndpoints,
    createProvEndpoint,
    updateProvEndpoint,
    deleteProvEndpoint,
    sendTestNotify,
    type ProvEndpoint
  } from '@/api/smart/admin-ops';

  defineOptions({ name: 'SysPlugins' });

  const { t } = useI18n();

  // ==================== 接入点管理 ====================
  const epVisible = ref(false);
  const epLoading = ref(false);
  const epSaving = ref(false);
  const epFormVisible = ref(false);
  const epPlugin = ref<PluginItem | null>(null);
  const epList = ref<ProvEndpoint[]>([]);
  const epForm = reactive<{
    id: number;
    title: string;
    enabled: boolean;
    config: Record<string, string>;
  }>({ id: 0, title: '', enabled: true, config: {} });

  const loadEps = () => {
    if (!epPlugin.value) return;
    epLoading.value = true;
    listProvEndpoints(epPlugin.value.name)
      .then((d) => (epList.value = d.list))
      .catch((e: Error) => KitMessage.error(e.message || t('加载失败')))
      .finally(() => (epLoading.value = false));
  };

  const openEndpoints = (p: PluginItem) => {
    epPlugin.value = p;
    epFormVisible.value = false;
    epVisible.value = true;
    loadEps();
  };

  const openEpEdit = (row?: ProvEndpoint) => {
    const cfg: Record<string, string> = {};
    for (const f of epPlugin.value?.config_schema || []) {
      cfg[f.key] = row?.config?.[f.key] ?? String(f.default ?? '');
    }
    Object.assign(epForm, {
      id: row?.id || 0,
      title: row?.title || '',
      enabled: row ? !!row.enabled : true,
      config: cfg
    });
    epFormVisible.value = true;
  };

  const submitEp = () => {
    if (!epPlugin.value) return;
    if (!epForm.title.trim()) {
      KitMessage.warning(t('请填写接入点名称'));
      return;
    }
    epSaving.value = true;
    const p = epForm.id
      ? updateProvEndpoint(epForm.id, {
          title: epForm.title.trim(),
          enabled: epForm.enabled,
          config: epForm.config
        })
      : createProvEndpoint({
          plugin_name: epPlugin.value.name,
          title: epForm.title.trim(),
          enabled: epForm.enabled,
          config: epForm.config
        });
    p.then(() => {
      KitMessage.success(t('已保存'));
      epFormVisible.value = false;
      loadEps();
    })
      .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
      .finally(() => (epSaving.value = false));
  };

  const removeEp = (row: ProvEndpoint) =>
    deleteProvEndpoint(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        loadEps();
      })
      .catch((e: Error) =>
        KitMessage.error(e.message || t('删除失败（可能有实例仍在使用）'))
      );

  const TYPE_LABEL: Record<string, string> = {
    payment: '支付',
    provisioner: '资源开通',
    notification: '通知',
    realname: '实名认证',
    captcha: '人机验证',
    registrar: '域名注册商',
    mail_provider: '邮箱服务商',
    addon: '功能'
  };

  /** 分组标题下的一句话说明：让运维知道这类插件到底管什么 */
  const TYPE_HINT: Record<string, string> = {
    payment: '用户下单时可选的收款渠道',
    provisioner: '支付成功后自动开通、变更云资源',
    notification: '订单、告警、工单等消息的发送通道',
    realname:
      '用户在线实名核验渠道。按次向平台收费，免费次数与超出后的收费金额在这里配',
    addon: '大模型等增值能力，填好 API Key 并启用后生效',
    registrar:
      '域名从哪家注册商买。启用后到「域名业务 › 后缀与价格」同步后缀；外部插件会经手客户的实名证件，启用时要确认',
    mail_provider:
      '企业邮箱从哪家服务商开。启用后到「企业邮箱 › 版本与价格」同步版本和成本价',
    captcha:
      '登录 / 注册 / 发送验证码前的人机验证。内置图形验证码开箱即用；极验、Turnstile 启用并填好密钥后，在「登录注册设置」里选用'
  };

  const TYPE_ORDER = [
    'payment',
    'provisioner',
    'notification',
    'realname',
    'captcha',
    'registrar',
    'mail_provider',
    'addon'
  ];

  const loading = ref(false);
  /**
   * 一进来就只看某一类：「设置总览」里支付方式、发送通道这几行的「去修改」带 ?type=payment 之类；
   * 路由 meta.pluginType 也认（批次 A 的临时「接入点」入口用过，现在接入点有了独立页）
   */
  const initialType = (() => {
    const r = useRoute();
    const v = String(r.meta.pluginType ?? r.query.type ?? '');
    return TYPE_ORDER.includes(v) ? v : '';
  })();
  const typeFilter = ref(initialType);
  /** 插件卡片上的配图：按类型取 3D 图标（src/assets/line） */
  const TYPE_ART: Record<string, string> = {
    payment: 'icons-promo-3',
    provisioner: 'icons-product-1',
    notification: 'icons-promo-4',
    realname: 'icons-feature-6',
    captcha: 'icons-product-3',
    registrar: 'icons-domain',
    mail_provider: 'icons-product-mail',
    ai: 'icons-feature-1',
    domain: 'icons-product-4',
    mail: 'icons-product-mail'
  };
  const typeArt = (type: string) => TYPE_ART[type] || 'icons-feature-2';
  const keyword = ref('');
  const toggling = ref('');
  const plugins = ref<PluginItem[]>([]);

  /** 必填但既没配置值也没有默认值的字段名，用于提示"开了却不生效" */
  const missingOf = (p: PluginItem) =>
    (p.config_schema || [])
      .filter(
        (f) =>
          f.required &&
          !String(p.config?.[f.key] ?? '').trim() &&
          !String(f.default ?? '').trim()
      )
      .map((f) => f.label);

  const enabledCount = computed(
    () => plugins.value.filter((p) => p.enabled).length
  );
  const pendingCount = computed(
    () => plugins.value.filter((p) => p.enabled && missingOf(p).length).length
  );
  const aiPlugins = computed(() =>
    plugins.value.filter((p) => p.name.startsWith('ai_'))
  );
  const aiEnabled = computed(
    () => aiPlugins.value.filter((p) => p.enabled).length
  );

  const statCards = computed<StatItem[]>(() => {
    const items: StatItem[] = [
      {
        label: t('插件总数'),
        value: plugins.value.length,
        unit: t('个'),
        icon: Grid,
        art: 'icons-feature-2',
        tone: 'info',
        sub: typeFilter.value
          ? t('仅看{v1}类', { v1: TYPE_LABEL[typeFilter.value] || '' })
          : t('全部类型')
      },
      {
        label: t('已启用'),
        value: enabledCount.value,
        unit: t('个'),
        icon: CircleCheckFilled,
        art: 'icons-product-3',
        tone: 'success',
        emphasis: true,
        sub: t('未启用 {v1} 个', {
          v1: plugins.value.length - enabledCount.value
        })
      },
      {
        label: t('待完善配置'),
        value: pendingCount.value,
        unit: t('个'),
        icon: WarningFilled,
        art: 'icons-promo-6',
        tone: pendingCount.value ? 'danger' : 'info',
        emphasis: true,
        sub: pendingCount.value
          ? t('已启用但必填项为空')
          : t('已启用插件均已配好')
      }
    ];
    // 只在当前视图确实有 AI 插件时才出这张卡，避免筛支付时显示 0/0
    if (aiPlugins.value.length) {
      items.push({
        label: t('AI 大模型'),
        value: `${aiEnabled.value}/${aiPlugins.value.length}`,
        unit: t('家'),
        icon: MagicStick,
        tone: 'primary',
        emphasis: true,
        sub: aiEnabled.value
          ? t('按优先级取第一个可用')
          : t('启用任一家后即可用')
      });
    }
    return items;
  });

  /** 关键词过滤只在已加载列表上做，不额外发请求 */
  const matched = computed(() => {
    const kw = keyword.value.trim().toLowerCase();
    if (!kw) return plugins.value;
    return plugins.value.filter((p) =>
      [p.title, p.name, p.description].some((s) =>
        (s || '').toLowerCase().includes(kw)
      )
    );
  });

  const groups = computed(() => {
    const map = new Map<string, PluginItem[]>();
    matched.value.forEach((p) => {
      const arr = map.get(p.type);
      if (arr) {
        arr.push(p);
      } else {
        map.set(p.type, [p]);
      }
    });
    const rank = (t: string) => TYPE_ORDER.indexOf(t) + 1 || 99;
    return [...map.keys()]
      .sort((a, b) => rank(a) - rank(b))
      .map((t) => {
        const items = map.get(t) || [];
        return {
          type: t,
          label: TYPE_LABEL[t] || t,
          hint: TYPE_HINT[t] || '',
          items,
          enabled: items.filter((p) => p.enabled).length
        };
      });
  });

  const emptyText = computed(() => {
    const kw = keyword.value.trim();
    if (kw) return t('没有匹配「{v1}」的插件', { v1: kw });
    return typeFilter.value
      ? t('暂无{v1}类插件', { v1: TYPE_LABEL[typeFilter.value] || '' })
      : '暂无插件';
  });

  const load = async () => {
    loading.value = true;
    try {
      plugins.value = await listPlugins(typeFilter.value || undefined);
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      loading.value = false;
    }
  };

  /** 授权不可用时只挡新单的插件类型（后端 plugin.NewOnlyGate）：状态标签、横幅里的说法 */
  const NEW_ONLY_TAG: Record<string, string> = {
    mail_provider: '授权不可用，已暂停新开通',
    provisioner: '授权不可用，已暂停新开通',
    registrar: '授权不可用，已暂停新注册'
  };
  const NEW_ONLY_NOTE: Record<string, string> = {
    mail_provider: '（只暂停新开通）',
    provisioner: '（只暂停新开通）',
    registrar: '（只暂停新注册）'
  };
  /** 库里的开关（管理员点的那个）。老后端不给 switched_on，就是 enabled */
  const switchedOn = (p: PluginItem) => p.switched_on ?? p.enabled;
  /** 授权不可用、开关又没开着：开不了（后端拒 71003），开关置灰。开着的照样能关 */
  const enableLocked = (p: PluginItem) =>
    !!p.license_blocked && !switchedOn(p);
  /** 卡片、配置弹窗上的状态标签：授权停用的要和「从没开过」分得开（接口约定 4.2 第 5 条） */
  const stateTag = (
    p: PluginItem
  ): { text: string; type: 'info' | 'success' | 'warning' } => {
    if (p.license_blocked && switchedOn(p))
      return {
        // 开通类、注册商、邮箱服务商只挡新单，已有的实例 / 域名 / 邮箱照常管理
        // （主人 Q71、复查 smart-2，后端 license_message 也是这么说的）
        text: NEW_ONLY_TAG[p.type]
          ? t(NEW_ONLY_TAG[p.type]!)
          : t('授权不可用，已停用'),
        type: 'warning'
      };
    // 开关关着、授权不可用（含买了从没启用过的）：开不了，标「授权不可用」，不说「已停用」——它本来就没开（第四批 5）
    if (p.license_blocked) return { text: t('授权不可用'), type: 'info' };
    return p.enabled
      ? { text: t('已启用'), type: 'success' }
      : { text: t('未启用'), type: 'info' };
  };
  /** 开关开着、因为授权不可用停了的收费插件（页面顶上那条横幅列它们） */
  const suspended = computed(() =>
    plugins.value.filter((p) => p.license_blocked && switchedOn(p))
  );
  /** 横幅里的插件名；只挡新单的注明只暂停了什么 */
  const suspendedName = (p: PluginItem) =>
    NEW_ONLY_NOTE[p.type] ? p.title + t(NEW_ONLY_NOTE[p.type]!) : p.title;
  const goLicense = () => router.push(LICENSE_PATH);

  const toggle = (p: PluginItem, enabled: boolean) => {
    toggling.value = p.name;
    // 外部注册商插件启用前要确认「证件会发到该插件服务器」，见 admin/registrar-consent.ts
    setPluginEnabledWithConsent(p.name, enabled)
      .then((done) => {
        if (!done) return;
        p.switched_on = enabled;
        // 授权停用的关掉以后照旧列着（买过），只是开关关了；它本来就不生效
        p.enabled = enabled && !p.license_blocked;
        KitMessage.success(enabled ? t('已启用') : t('已停用'));
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (toggling.value = ''));
  };

  // 配置
  const configVisible = ref(false);
  const saving = ref(false);
  const current = ref<PluginItem | null>(null);
  const configForm = reactive<Record<string, string>>({});

  const isSecret = (f: PluginConfigField) =>
    f.type === 'password' || !!f.secret;
  /** 服务端对已填的密钥只回 ******，据此标注"已配置" */
  const isMasked = (f: PluginConfigField) =>
    (current.value?.config?.[f.key] ?? '') === '******';
  const hasSecret = computed(() =>
    (current.value?.config_schema || []).some(isSecret)
  );
  /**
   * 开关的文案在左边的标签栏里放不放得下。标签栏宽 150px（el-form 的 label-width），右边留 12px 的空，
   * 字是 14px：全角字一个按 14px 算，半角字按 8px 估。
   * 支付宝、微信的「已签约：xxx」开关（需求表 #4，后台按渠道勾选已签约的支付产品）文案很长，
   * 「已签约：JSAPI 支付（微信里打开的网页）」在标签栏里会折成三行、行距又是 32px，和右边的说明对不上。
   * 放不下的就把标签栏空着，字写在开关旁边；短的（放得下的）照旧在标签栏里。
   */
  const LABEL_ROOM = 150 - 12;
  const labelWidth = (label: string) =>
    [...label].reduce(
      (w, ch) => w + ((ch.codePointAt(0) ?? 0) > 0xff ? 14 : 8),
      0
    );
  const besideSwitch = (f: PluginConfigField) =>
    f.type === 'switch' && labelWidth(f.label || '') > LABEL_ROOM;
  /** 点开关旁边的文案：和点开关一样（开关存 "1" / "0"） */
  const flipSwitch = (f: PluginConfigField) => {
    configForm[f.key] = configForm[f.key] === '1' ? '0' : '1';
  };

  // 只有确实已配置（回显 ******）时才说"保持原样"，否则空字段提示会自相矛盾
  const placeholderOf = (f: PluginConfigField) =>
    isSecret(f) && isMasked(f)
      ? '保持 ****** 即不修改，重填即覆盖'
      : t('请输入{v1}', { v1: f.label });

  const openConfig = (p: PluginItem) => {
    current.value = p;
    Object.keys(configForm).forEach((k) => delete configForm[k]);
    for (const f of p.config_schema || []) {
      configForm[f.key] = p.config[f.key] ?? f.default ?? '';
    }
    configVisible.value = true;
  };

  // 运营侧通知渠道（后端 notify_service.IsOpsChannel 同一份名单）：
  // 寻址在插件配置里，不需要收件人，才能从配置弹窗里直接发测试
  const OPS_NOTIFY_PLUGINS = ['dingtalk', 'wecom', 'webhook'];
  const canTestNotify = (p: PluginItem) =>
    p.type === 'notification' && OPS_NOTIFY_PLUGINS.includes(p.name);

  const testing = ref(false);
  const testNotifyPlugin = () => {
    const p = current.value;
    if (!p) return;
    if (!p.enabled) {
      KitMessage.warning(t('插件未启用，请先启用并保存配置再测试'));
      return;
    }
    testing.value = true;
    sendTestNotify({ channels: [p.name] })
      .then((d) => {
        const mine = (d.results || []).find((r) => r.channel === p.name);
        if (mine?.ok) {
          KitMessage.success(t('测试消息已发送，请到群/接收端确认'));
          return;
        }
        // 把插件报的原话给管理员看：「机器人 key 未配置」「errcode=93000 invalid webhook url」
        const reason =
          mine?.error ||
          d.results?.map((r) => `${r.channel}: ${r.error || ''}`).join('; ') ||
          t('未发送');
        KitMessage.error({ message: reason, duration: 6000 });
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (testing.value = false));
  };

  const submitConfig = () => {
    if (!current.value) return;
    saving.value = true;
    savePluginConfig(current.value.name, { ...configForm })
      .then(() => {
        KitMessage.success(t('已保存'));
        configVisible.value = false;
        load();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
      .finally(() => (saving.value = false));
  };

  // ==================== 外部插件（进程外）登记 ====================
  const HEALTH_TAG: Record<string, 'success' | 'danger' | 'info'> = {
    online: 'success',
    offline: 'danger',
    unknown: 'info'
  };
  const HEALTH_LABEL: Record<string, string> = {
    online: '在线',
    offline: '离线',
    unknown: '未知'
  };

  const extLoading = ref(false);
  /** 正在进行的行级操作，如 enable-3 / refresh-3；非空时禁掉其它操作按钮 */
  const extBusy = ref('');
  const extList = ref<ExternalPluginItem[]>([]);
  const allowInsecure = ref(false);

  const fmtTime = (v: string) => {
    const d = new Date(v);
    return isNaN(d.getTime()) ? v : d.toLocaleString();
  };

  const loadExt = async () => {
    extLoading.value = true;
    try {
      const d = await listExternalPlugins();
      extList.value = d.list;
      allowInsecure.value = d.allow_insecure;
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      extLoading.value = false;
    }
  };

  /** 登记级启停会影响上方插件列表，所以三边一起刷 */
  const reloadAll = () => Promise.all([load(), loadExt(), loadWasm()]);

  const extHasUpdate = (row: ExternalPluginItem) =>
    !!row.latest_version && row.latest_version !== row.version;

  const checkExtUpdates = () => {
    extBusy.value = 'check';
    checkExternalPluginUpdates()
      .then((m) => {
        const n = extList.value.filter((p) => {
          const latest = m[p.slug] || '';
          return latest && latest !== p.version;
        }).length;
        KitMessage.success(
          n ? t('{v1} 个插件有新版本', { v1: n }) : t('均为最新')
        );
        return loadExt();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (extBusy.value = ''));
  };

  const toggleExt = (row: ExternalPluginItem, enabled: boolean) => {
    extBusy.value = `enable-${row.id}`;
    setExternalPluginEnabled(row.id, enabled)
      .then(() => {
        row.enabled = enabled;
        KitMessage.success(enabled ? t('已启用') : t('已停用'));
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (extBusy.value = ''));
  };

  const refreshExt = (row: ExternalPluginItem) => {
    extBusy.value = `refresh-${row.id}`;
    refreshExternalPlugin(row.id)
      .then((m) => {
        KitMessage.success(
          t('清单已刷新，当前版本 {v1}', { v1: m.version || row.version })
        );
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (extBusy.value = ''));
  };

  const healthExt = (row: ExternalPluginItem) => {
    extBusy.value = `health-${row.id}`;
    checkExternalPluginHealth(row.id)
      .then((d) => {
        row.health = d.health;
        if (d.health === 'online') {
          row.last_seen_at = new Date().toISOString();
          KitMessage.success(t('插件在线'));
        } else {
          KitMessage.warning(d.error || t('插件离线'));
        }
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (extBusy.value = ''));
  };

  const removeExt = (row: ExternalPluginItem) => {
    ElMessageBox.confirm(
      t(
        '删除后该插件将从插件列表消失，已填写的参数不会保留。确认删除「{v1}」？',
        {
          v1: row.title
        }
      ),
      t('删除外部插件'),
      { type: 'warning' }
    )
      .then(() => {
        extBusy.value = `remove-${row.id}`;
        return deleteExternalPlugin(row.id)
          .then(() => {
            KitMessage.success(t('已删除'));
            reloadAll();
          })
          .catch((e: Error) => KitMessage.error(e.message || t('删除失败')))
          .finally(() => (extBusy.value = ''));
      })
      .catch(() => {});
  };

  // 添加弹窗：测试连接 → 看清单 → 登记
  const addExtVisible = ref(false);
  const probing = ref(false);
  const addingExt = ref(false);
  const probeResult = ref<ExternalPluginManifest | null>(null);
  const addExtForm = reactive({ base_url: '', secret: '' });

  const openAddExt = () => {
    addExtVisible.value = true;
  };
  const resetAddExt = () => {
    addExtForm.base_url = '';
    addExtForm.secret = '';
    probeResult.value = null;
  };
  /** 地址与密钥都填了才放行；返回整理后的地址（去掉尾部斜杠） */
  const validAddExt = () => {
    const url = addExtForm.base_url.trim().replace(/\/+$/, '');
    if (!url) {
      KitMessage.warning(t('请填写插件地址'));
      return null;
    }
    if (!/^https?:\/\//i.test(url)) {
      KitMessage.warning(t('插件地址必须是 http(s):// 开头的完整地址'));
      return null;
    }
    if (!addExtForm.secret.trim()) {
      KitMessage.warning(t('请填写签名密钥'));
      return null;
    }
    return url;
  };

  const probeExt = () => {
    const url = validAddExt();
    if (!url) return;
    probing.value = true;
    probeExternalPlugin(url, addExtForm.secret.trim())
      .then((m) => {
        probeResult.value = m;
        KitMessage.success(t('连接成功'));
      })
      .catch((e: Error) => {
        probeResult.value = null;
        KitMessage.error(e.message || t('连接失败'));
      })
      .finally(() => (probing.value = false));
  };

  const submitAddExt = () => {
    const url = validAddExt();
    if (!url) return;
    addingExt.value = true;
    addExternalPlugin(url, addExtForm.secret.trim())
      .then(() => {
        KitMessage.success(t('已登记，请在插件列表里启用并填写参数'));
        addExtVisible.value = false;
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('登记失败')))
      .finally(() => (addingExt.value = false));
  };

  // ==================== WASM 插件（沙箱） ====================
  const wasmLoading = ref(false);
  /** 正在进行的操作，如 enable-3 / upgrade-3 / check；非空时禁掉其它操作按钮 */
  const wasmBusy = ref('');
  const wasmList = ref<WasmPluginItem[]>([]);
  const wasmLocalDev = ref(false);
  const wasmMaxBytes = ref(0);
  /** 主插件列表里区分「WASM」和「外部」标签用 */
  const wasmSlugs = computed(() => new Set(wasmList.value.map((w) => w.slug)));

  const fmtSize = (bytes: number) => {
    const n = Number(bytes) || 0;
    if (n >= 1024 * 1024) return `${(n / 1024 / 1024).toFixed(2)} MB`;
    return `${(n / 1024).toFixed(1)} KB`;
  };
  const canUpgrade = (row: WasmPluginItem) =>
    !!row.latest_version && row.latest_version !== row.version;

  const loadWasm = async () => {
    wasmLoading.value = true;
    try {
      const d = await listWasmPlugins();
      wasmList.value = d.list;
      wasmLocalDev.value = d.local_dev;
      wasmMaxBytes.value = d.max_bytes;
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      wasmLoading.value = false;
    }
  };

  const toggleWasm = (row: WasmPluginItem, enabled: boolean) => {
    wasmBusy.value = `enable-${row.id}`;
    setWasmPluginEnabled(row.id, enabled)
      .then(() => {
        row.enabled = enabled;
        KitMessage.success(enabled ? t('已启用') : t('已停用'));
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (wasmBusy.value = ''));
  };

  const checkWasmUpdates = () => {
    wasmBusy.value = 'check';
    checkWasmPluginUpdates()
      .then((m) => {
        const n = wasmList.value.filter((w) => {
          const latest = m[w.slug] || '';
          return latest && latest !== w.version;
        }).length;
        KitMessage.success(
          n ? t('{v1} 个插件有新版本', { v1: n }) : t('所有插件均已是最新')
        );
        return loadWasm();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('操作失败')))
      .finally(() => (wasmBusy.value = ''));
  };

  const upgradeWasm = (row: WasmPluginItem) => {
    wasmBusy.value = `upgrade-${row.id}`;
    upgradeWasmPlugin(row.id)
      .then((r) => {
        KitMessage.success(t('已升级到 {v1}', { v1: r.version }));
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('升级失败')))
      .finally(() => (wasmBusy.value = ''));
  };

  const removeWasm = (row: WasmPluginItem) => {
    ElMessageBox.confirm(
      t(
        '删除后该插件将从插件列表消失，已填写的参数不会保留。确认删除「{v1}」？',
        { v1: row.title }
      ),
      t('删除 WASM 插件'),
      { type: 'warning' }
    )
      .then(() => {
        wasmBusy.value = `remove-${row.id}`;
        return deleteWasmPlugin(row.id)
          .then(() => {
            KitMessage.success(t('已删除'));
            reloadAll();
          })
          .catch((e: Error) => KitMessage.error(e.message || t('删除失败')))
          .finally(() => (wasmBusy.value = ''));
      })
      .catch(() => {});
  };

  // 安装弹窗：上传（可先预览清单）/ 从市场按标识安装
  const installWasmVisible = ref(false);
  const wasmTab = ref<'upload' | 'market'>('upload');
  const wasmFile = ref<File | null>(null);
  const wasmSignature = ref('');
  const wasmManifest = ref<WasmPluginManifest | null>(null);
  const wasmMarketSlug = ref('');
  const wasmInspecting = ref(false);
  const wasmInstalling = ref(false);

  const openInstallWasm = () => {
    installWasmVisible.value = true;
  };
  const resetInstallWasm = () => {
    wasmTab.value = 'upload';
    wasmFile.value = null;
    wasmSignature.value = '';
    wasmManifest.value = null;
    wasmMarketSlug.value = '';
  };

  /** 选文件即校验后缀与大小；换文件后之前的清单预览作废 */
  const onWasmFile = (uf: UploadFile) => {
    const raw = uf.raw;
    if (!raw) return;
    if (!/\.wasm$/i.test(raw.name)) {
      KitMessage.warning(t('只能选择 .wasm 文件'));
      return;
    }
    if (wasmMaxBytes.value && raw.size > wasmMaxBytes.value) {
      KitMessage.warning(
        t('文件超过大小上限 {v1}', { v1: fmtSize(wasmMaxBytes.value) })
      );
      return;
    }
    wasmFile.value = raw;
    wasmManifest.value = null;
  };

  const validWasmUpload = () => {
    if (!wasmFile.value) {
      KitMessage.warning(t('请先选择 .wasm 文件'));
      return false;
    }
    return true;
  };

  const inspectWasm = () => {
    if (!validWasmUpload()) return;
    wasmInspecting.value = true;
    inspectWasmPlugin(wasmFile.value as File)
      .then((m) => {
        wasmManifest.value = m;
      })
      .catch((e: Error) => {
        wasmManifest.value = null;
        KitMessage.error(e.message || t('清单解析失败'));
      })
      .finally(() => (wasmInspecting.value = false));
  };

  const uploadWasm = () => {
    if (!validWasmUpload()) return;
    const sig = wasmSignature.value.trim();
    if (!sig && !wasmLocalDev.value) {
      KitMessage.warning(t('请填写发布签名'));
      return;
    }
    wasmInstalling.value = true;
    uploadWasmPlugin(wasmFile.value as File, sig)
      .then(() => {
        KitMessage.success(t('已安装，请在插件列表里启用并填写参数'));
        installWasmVisible.value = false;
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('安装失败')))
      .finally(() => (wasmInstalling.value = false));
  };

  const installWasmFromMarket = () => {
    const slug = wasmMarketSlug.value.trim();
    if (!slug) {
      KitMessage.warning(t('请填写插件标识'));
      return;
    }
    wasmInstalling.value = true;
    installWasmPluginFromMarket(slug)
      .then(() => {
        KitMessage.success(t('已安装，请在插件列表里启用并填写参数'));
        installWasmVisible.value = false;
        reloadAll();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('安装失败')))
      .finally(() => (wasmInstalling.value = false));
  };

  // 插件市场「去添加外部插件」带 ?add=external 过来，直接弹添加框；
  // 弹完把 ?add 从地址里抹掉，不然刷新、后退回来又弹一次。
  // 新控制台没开 keep-alive，onActivated 不会触发：进页面（onMounted）和同一页面上参数变化（watch）都要处理。
  // 外壳按 getTabKey（默认是完整地址）给页面做 key：抹掉 ?add 后 key 变了，会换一个新的页面实例，
  // 在这个实例上打开的弹框跟着一起丢。这种情况只记下来，等新实例挂上以后由它来弹。
  const route = useRoute();
  const router = useRouter();
  const ownKey = getTabKey(route);
  const takeAddQuery = () => {
    // key 已经不是自己的：说明外壳正在换实例，交给新实例处理
    if (route.query.add === undefined || getTabKey(route) !== ownKey) return;
    const { add, ...query } = route.query;
    const target = { hash: route.hash, path: route.path, query };
    if (add === 'external') {
      const nextKey = getTabKey(
        router.resolve(target) as RouteLocationNormalized
      );
      if (nextKey === ownKey) openAddExt();
      else addAfterRemount = true;
    }
    router.replace(target).then((failure) => {
      // 没跳成（被别的跳转打断等）：还是这一页，就地弹，别把记号留给下一次进页面
      if (failure && addAfterRemount) {
        addAfterRemount = false;
        openAddExt();
      }
    });
  };
  const takePendingAdd = () => {
    if (!addAfterRemount) return;
    addAfterRemount = false;
    openAddExt();
  };

  onMounted(() => {
    takePendingAdd();
    takeAddQuery();
  });
  watch(() => route.query.add, takeAddQuery);

  // 页签 keep-alive 时切回来要重拉，否则别处改了状态这里看不到；第一次激活就是挂载，上面已处理过
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) {
      reloadAll();
      takePendingAdd();
      takeAddQuery();
    }
    activatedOnce = true;
  });

  load();
  loadExt();
  loadWasm();
</script>

<style lang="scss" scoped>
  .ph-head {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    align-items: center;
    justify-content: space-between;
    padding: 10px 0;
  }

  .ph-intro {
    display: flex;
    flex-direction: column;
    font-weight: 400;
  }

  .ph-title {
    font-size: 14px;
    font-weight: 600;
  }

  // 类型页签下面的那一行：搜索框和一句说明
  .ph-bar {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    align-items: center;
    padding: 12px 16px;
  }

  .ph-tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }

  .ph-search {
    width: 260px;
  }

  .ph-body {
    min-height: 200px;
    padding: 4px 16px 16px;
  }

  .ph-group + .ph-group {
    margin-top: 20px;
  }

  .ph-group-head {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;
    margin-bottom: 10px;
  }

  .ph-group-name {
    font-size: 14px;
    font-weight: 600;
    color: var(--el-text-color-primary);
  }

  .ph-group-hint {
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  // auto-fit 网格代替 el-col：不用算 span，卡片天然等高、天然撑满
  .ph-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(280px, 1fr));
    gap: 12px;
  }

  // 一张插件一张卡：左上角是类型的图标，状态看名字后面的标签和右边的开关。
  // 没启用的卡片图标是灰的，一屏十几张时一眼分得出开没开
  .pg-card {
    display: flex;
    flex-direction: column;
    padding: 14px 16px 12px;
    background: hsl(var(--card));
    border: 1px solid hsl(var(--border));
    border-radius: 8px;

    &:hover {
      border-color: #c5cad5;
    }
  }

  .pg-alert {
    border-color: #f3cfa2;
  }

  .pg-top {
    display: flex;
    gap: 12px;
    align-items: center;
  }

  .pg-art {
    flex: none;
    width: 40px;
    height: 40px;
    object-fit: contain;
  }

  .pg-card:not(.pg-on) .pg-art {
    filter: grayscale(1);
    opacity: 0.6;
  }

  .pg-name {
    display: flex;
    flex: 1;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    min-width: 0;
  }

  .pg-title {
    font-size: 14px;
    font-weight: 600;
    line-height: 22px;
  }

  .pg-desc {
    display: block;
    margin: 10px 0;
    font-size: 13px;
    line-height: 1.6;
    color: #6a7181;
  }

  .pg-tip {
    display: flex;
    align-items: flex-start;
    gap: 6px;
    padding: 6px 10px;
    margin-bottom: 10px;
    font-size: 12px;
    line-height: 18px;
    border-radius: 6px;
  }

  .pg-tip-warn {
    color: var(--el-color-warning);
    background: var(--el-color-warning-light-9);
  }

  // 横幅后面紧跟的是卡片（kit-page 给卡片留了上边距），这里只管和上面统计卡的间距
  .ph-suspended {
    margin-top: 12px;
  }

  .pg-tip-mute {
    color: var(--el-text-color-secondary);
    background: var(--el-fill-color-light);
  }

  // 贴底对齐：各卡描述长短不一时按钮仍在同一水平线上
  .pg-foot {
    display: flex;
    gap: 8px;
    align-items: center;
    justify-content: space-between;
    padding-top: 10px;
    margin-top: auto;
    border-top: 1px solid #eef0f4;
  }

  .pg-meta {
    font-size: 12px;
    color: var(--el-text-color-placeholder);
    word-break: break-all;
  }

  .pc-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 8px;
    margin-bottom: 12px;
  }

  .pc-alert {
    margin-bottom: 14px;
  }

  // 阿里云/微信这类含大段私钥的表单会很长，弹窗内滚动而不是把页面撑高
  .pc-form {
    max-height: 56vh;
    overflow-y: auto;
  }

  .ext-desc {
    margin-bottom: 4px;
  }

  // 写在开关旁边的文案（标签栏放不下的那种）：占满这一行剩下的地方，再长就在这里面折行
  .pc-switch-label {
    flex: 1;
    min-width: 0;
    margin-left: 10px;
    font-size: 14px;
    line-height: 22px;
    color: var(--el-text-color-regular);
    cursor: pointer;
  }

  .pc-hint {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    width: 100%;
    margin-top: 4px;
    font-size: 12px;
    line-height: 18px;
    color: var(--el-text-color-secondary);
  }
</style>
