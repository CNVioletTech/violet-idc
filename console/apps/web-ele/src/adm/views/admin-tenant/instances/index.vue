<template>
  <kit-page :flex-table="true">
    <kit-card :body-style="{ paddingTop: '8px' }" :flex-table="true">
      <kit-pro-table
        ref="tableRef"
        row-key="id"
        :columns="columns"
        :datasource="datasource"
        :show-overflow-tooltip="true"
        :tools="['size']"
        cache-key="AdminInstances"
      >
        <template #tabs>
          <kit-status-tabs
            v-model="where.status"
            :options="SI_STATUS"
            @change="reload"
          />
        </template>
        <template #toolbar>
          <el-space wrap>
            <!-- 按商品筛（2.6.0.0）：商品列表的「在用」数字带 ?product_id= 链过来；条件摆在这里，点 × 清掉 -->
            <el-tag
              v-if="where.product_id"
              class="inst-product-filter"
              closable
              size="large"
              :title="$t('只显示这个商品的实例，点 × 取消')"
              @close="clearProduct"
              >{{ productFilterLabel(where.product_id, productName) }}</el-tag
            >
            <!-- 按用户 ID 查（需求 #11）：就是「租户」列名字下面的那个 ID -->
            <el-input
              v-model="where.user_id"
              class="inst-user-id"
              :placeholder="$t('用户 ID')"
              clearable
              maxlength="18"
              :formatter="digitsOnly"
              :parser="digitsOnly"
              style="width: 120px"
              @keyup.enter="reload"
              @clear="reload"
            />
            <el-input
              v-model="where.ip"
              :placeholder="$t('IP')"
              clearable
              style="width: 180px"
              @keyup.enter="reload"
            />
            <el-input
              v-model="where.external_id"
              :placeholder="$t('云主机 ID')"
              clearable
              style="width: 160px"
              @keyup.enter="reload"
            />
            <!-- 第三步一期：按客户买的线路筛（线路页「实例数」点进来带 ?route_id=） -->
            <el-select
              v-if="canRoutes || where.route_id"
              v-model="where.route_id"
              :placeholder="$t('线路')"
              clearable
              filterable
              style="width: 180px"
              @change="onRouteFilter"
            >
              <el-option
                v-for="r in routeOptions"
                :key="r.id"
                :label="`${r.zone_name} · ${r.name}`"
                :value="r.id"
              />
            </el-select>
            <el-select
              v-model="where.provision_status"
              :placeholder="$t('开通状态')"
              clearable
              style="width: 140px"
            >
              <el-option
                v-for="(s, k) in PROVISION_STATUS"
                :key="k"
                :label="s.text"
                :value="k"
              />
            </el-select>
            <!-- 只看上游先到期的（需求 #10）：本地到期比上游晚，客户以为没到期、上游可能先停机 -->
            <el-checkbox
              v-model="where.upstream_first"
              class="inst-upstream-first"
              @change="reload"
              >{{ $t('只看上游先到期') }}</el-checkbox
            >
            <el-button type="primary" @click="reload">{{
              $t('查询')
            }}</el-button>
          </el-space>
        </template>
        <!-- 租户：名字点了去用户详情，下面小字「ID n」（需求 #11） -->
        <template #tenant="{ row }">
          <TenantCell
            :name="row.tenant_name"
            :tenant-id="row.tenant_id"
            :user-id="row.user_id"
          />
        </template>
        <template #host="{ row }">
          <div v-if="row._host" class="inst-host">
            <span class="inst-ip">{{ row._host.main_ip || '-' }}</span>
            <el-tag
              v-if="
                row._host.power_status && row._host.power_status !== 'unknown'
              "
              size="small"
              effect="plain"
              :type="POWER_STATUS[row._host.power_status]?.type || 'info'"
              >{{
                POWER_STATUS[row._host.power_status]?.text ||
                row._host.power_status
              }}</el-tag
            >
          </div>
          <span v-else>-</span>
          <!-- 渠道 / 开通状态：原来单独一列，1440 宽放不下，并到 IP 下面一行 -->
          <template v-if="row._host">
            <div class="inst-prov">
              <span>{{ row._host.provisioner || '-' }}</span>
              <el-tag
                v-if="row._host.provision_status !== 'none'"
                size="small"
                :type="
                  PROVISION_STATUS[row._host.provision_status]?.type || 'info'
                "
                >{{
                  PROVISION_STATUS[row._host.provision_status]?.text ||
                  row._host.provision_status
                }}</el-tag
              >
            </div>
          </template>
        </template>
        <!-- 实例：名字点了进详情；下面一行小字是实例 ID 和商品（原来各占一列，并进来） -->
        <template #name="{ row }">
          <el-link
            type="primary"
            :underline="false"
            @click="router.push(`/res/instances/${row.id}`)"
            >{{ row.name }}</el-link
          >
          <div class="inst-sub" :title="row.product_name || undefined">
            <span class="inst-id">#{{ row.id }}</span>
            <template v-if="row.product_name"> · {{ row.product_name }}</template>
          </div>
        </template>
        <!-- 客户买的地域 / 可用区 / 线路（第三步一期）：待开通的手工交付实例照这个去开机 -->
        <template #place="{ row }">
          <template v-if="row.route_name || row.domain_name">
            <div v-if="row.route_name" class="inst-route">
              {{ row.route_name }}
            </div>
            <div class="inst-zone">
              {{ zoneText(row) }}
            </div>
          </template>
          <span v-else>-</span>
        </template>
        <template #status="{ row }">
          <el-tag
            size="small"
            :type="(SI_STATUS[row.status]?.type as any) || 'info'"
            >{{ SI_STATUS[row.status]?.text || row.status }}</el-tag
          >
        </template>
        <template #expire="{ row }">
          <div class="inst-expire">
            <span>{{ fmtTime(row.expire_at) }}</span>
            <el-tag
              v-if="expireHint(row)"
              size="small"
              :type="expireHint(row)?.type as any"
            >
              {{ expireHint(row)?.text }}
            </el-tag>
          </div>
          <!--
            上游先到期（需求 #10，后端给的 upstream_first）：本地这个到期时间比上游晚，客户以为没到期、上游可能先停机。
            标签紧跟在本地到期时间下面，再下面才是上游到期时间（见下）。
            鼠标放上去看上游哪天到期、早多少、该怎么办（一整句话，限宽折行，不然是横贯半个屏幕的一长条）。
          -->
          <div v-if="upstreamExpiry(row)?.first" class="inst-expire-up">
            <el-tooltip
              placement="top"
              :content="upstreamFirstTip(row, fmtTime)"
              :popper-style="{ maxWidth: '360px' }"
            >
              <el-tag size="small" type="danger">{{
                $t('上游先到期')
              }}</el-tag>
            </el-tooltip>
          </div>
          <!--
            上游到期（需求 #10）：最近一次读到的上游到期时间，下面小字「读取于 …」。原来单独一列，
            1440 宽放不下（要横向滚动才看得到），并到本地到期时间下面。
            上游先到期（后端给的 upstream_first）的时间标红，鼠标放到红色的时间上也能看到为什么。
            没有上游、还没读到过的不出这两行。
          -->
          <div v-if="upstreamExpiry(row)" class="inst-upbox">
            <div class="inst-up-line">
              <span
                v-if="!upstreamExpiry(row)!.noExpiry"
                class="inst-up-label"
                >{{ $t('上游到期') }}</span
              >
              <span
                class="inst-up"
                :class="{ 'is-first': upstreamExpiry(row)!.first }"
                :title="
                  upstreamExpiry(row)!.first
                    ? upstreamFirstTip(row, fmtTime)
                    : undefined
                "
              >
                <template v-if="upstreamExpiry(row)!.noExpiry">{{
                  $t('上游不限期')
                }}</template>
                <template v-else>{{
                  fmtTime(row.upstream_expire_at)
                }}</template>
              </span>
            </div>
            <div v-if="upstreamExpiry(row)!.readAt" class="inst-up-read">
              {{ $t('读取于') }} {{ fmtTime(row.upstream_expire_read_at) }}
            </div>
          </div>
        </template>
        <template #action="{ row }">
          <!-- 暂停走弹窗（#100）：内部备注和给客户看的说明分开填，都可以不填 -->
          <!-- 代理商自己停着的（已暂停）也给「暂停」：改成平台暂停，他就不能自己恢复 -->
          <el-link
            v-if="row.status === 1 || (canSuspend && suspendedByDownstream(row))"
            v-permission="'admin:service-instances::suspend:post'"
            type="warning"
            :underline="false"
            @click="openSuspend(row)"
            >{{ $t('暂停') }}</el-link
          >
          <el-divider
            v-if="canSuspend && suspendedByDownstream(row)"
            direction="vertical"
          />
          <el-link
            v-if="row.status === 2"
            v-permission="'admin:service-instances::unsuspend:post'"
            type="success"
            :underline="false"
            @click="doUnsuspend(row)"
            >{{ $t('恢复') }}</el-link
          >
          <template v-if="row.status !== 4">
            <!-- 待开通/已过期时前面没有暂停或恢复，补分隔线会变成悬空竖线 -->
            <el-divider
              v-if="row.status === 1 || row.status === 2"
              direction="vertical"
            />
            <!-- 已暂停的可以单独改给客户看的说明（#100）：只改说明，不操作机器；权限点和「暂停」是同一个 -->
            <template v-if="row.status === 2 && canSuspend">
              <el-link
                type="primary"
                :underline="false"
                @click="openReason(row)"
                >{{ $t('修改说明') }}</el-link
              >
              <el-divider direction="vertical" />
            </template>
            <el-link
              type="primary"
              :underline="false"
              @click="openRenew(row)"
              >{{ $t('续费') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-link
              type="info"
              :underline="false"
              @click="openInstEdit(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="$t('确认终止该实例？不可恢复')"
              @confirm="doTerminate(row)"
            >
              <template #reference
                ><el-link
                  v-permission="'admin:service-instances::terminate:post'"
                  type="danger"
                  :underline="false"
                  >{{ $t('终止') }}</el-link
                ></template
              >
            </el-popconfirm>
          </template>
        </template>
      </kit-pro-table>
    </kit-card>
    <!-- 编辑实例（备注/自动续费） -->
    <kit-modal
      v-model="instEditVisible"
      :title="'编辑实例 ' + (instEditRow?.name || '')"
      width="440px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('自动续费')">
          <el-switch
            v-model="instEditForm.auto_renew"
            :active-value="1"
            :inactive-value="0"
          />
        </el-form-item>
        <el-form-item :label="$t('备注')">
          <el-input
            v-model="instEditForm.remark"
            type="textarea"
            :rows="2"
            maxlength="200"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="instEditVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="instSaving"
          @click="submitInstEdit"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </kit-modal>

    <!-- 暂停：内部备注（客户看不到）和给客户看的说明分开；已暂停的行用同一个弹窗只改给客户看的说明 -->
    <SuspendDialog
      v-model="suspendVisible"
      :mode="suspendMode"
      :instance="suspendRow"
      @done="onSuspendDone"
    />

    <!-- 管理端续费（直接延长周期，不走订单） -->
    <kit-modal
      v-model="renewVisible"
      :title="'续费 ' + (renewRow?.name || '')"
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
        v-if="renewKeepsAdminSuspend(renewRow)"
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
        <el-button @click="renewVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="renewing" @click="submitRenew">{{
          $t('确认续费')
        }}</el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>
<script setup lang="ts">
  import { ref, reactive, computed, onMounted, watch } from 'vue';
  import { useLive } from '@/utils/live';
  import { hasPermission, useI18n } from '#/admin/kit';
  import { useRoute, useRouter } from 'vue-router';
  import { listRoutes, type Route } from '#/api/admin-routes';
  import { KitMessage } from '#/admin/kit';
  import { suspendedByDownstream } from '#/admin/suspend-form';
  import { showSyncResult } from '#/admin/sync-notice';
  import { showUnsuspendResult } from '#/admin/unsuspend-result';
  import {
    RENEW_KEEPS_SUSPEND_TIP,
    renewKeepsAdminSuspend,
    showRenewResult
  } from '#/admin/renew-result';
  import { placeText } from '#/console/route-text';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import SuspendDialog from '@/components/smart/instance/SuspendDialog.vue';
  import TenantCell from '@/components/smart/TenantCell.vue';
  import {
    digitsOnly,
    positiveId,
    productFilterLabel,
    upstreamExpiry,
    upstreamFirstTip
  } from '#/admin/instance-list';
  import {
    adminListInstances,
    adminUnsuspendInstance,
    adminTerminateInstance,
    adminRenewInstance,
    adminUpdateInstance,
    fmtTime,
    expireHint,
    SI_STATUS
  } from '@/api/smart/finance';
  import {
    adminListInstanceHosts,
    PROVISION_STATUS,
    POWER_STATUS
  } from '@/api/smart/admin-instance';
  defineOptions({ name: 'AdminInstances' });

  const { t } = useI18n();
  const router = useRouter();
  const tableRef = ref<any>(null);
  const currentRoute = useRoute();
  const where = reactive<{
    status?: number;
    ip?: string;
    external_id?: string;
    provision_status?: string;
    route_id?: number;
    /** 按商品筛：只从地址上的 ?product_id= 来（商品列表「在用」数字链过来），页面上是一个能点掉的标签 */
    product_id?: number;
    /** 按用户 ID 查：输入框里只留数字，所以是字符串 */
    user_id?: string;
    /** 只看上游先到期的 */
    upstream_first?: boolean;
  }>({
    route_id: Number(currentRoute.query.route_id) || undefined,
    product_id: positiveId(currentRoute.query.product_id)
  });

  /* 按线路筛（第三步一期）：下拉的选项要线路的查看权限 */
  const canRoutes = hasPermission('admin:routes:get');
  /** 地域 › 可用区：老数据里可用区直接选成了地域的，两个名字一样，只写一次 */
  const zoneText = (row: any) =>
    placeText({ domain_name: row?.domain_name, region_name: row?.region_name });
  const routeOptions = ref<Route[]>([]);
  onMounted(async () => {
    if (!canRoutes) return;
    try {
      routeOptions.value = (await listRoutes({ limit: 500, page: 1 })).list;
    } catch {
      /* 取不到就只能按地址带的线路筛 */
    }
  });
  const onRouteFilter = () => {
    router.replace({
      query: {
        ...currentRoute.query,
        route_id: where.route_id ? String(where.route_id) : undefined
      }
    });
    reload();
  };
  // 页签是 keep-alive 的：从线路页再点进来时地址上的 route_id 变了，跟着筛
  watch(
    () => currentRoute.query.route_id,
    (v) => {
      if (currentRoute.path !== '/res/instances') return;
      const id = Number(v) || undefined;
      if (id !== where.route_id) {
        where.route_id = id;
        reload();
      }
    }
  );
  /* 按商品筛：名字后端随列表一起回（filter_product_name，商品删了也有名字）；没回就写「商品 #id」 */
  const productName = ref('');
  const clearProduct = () => {
    where.product_id = undefined;
    productName.value = '';
    router.replace({
      query: { ...currentRoute.query, product_id: undefined }
    });
    reload();
  };
  // 页签是 keep-alive 的：从商品列表再点另一个商品进来时地址上的 product_id 变了，跟着筛
  // （和上面的 route_id 一个做法：人在这一页时以地址为准，地址上没有了就不筛）
  watch(
    () => currentRoute.query.product_id,
    (v) => {
      if (currentRoute.path !== '/res/instances') return;
      const id = positiveId(v);
      if (id !== where.product_id) {
        where.product_id = id;
        productName.value = '';
        reload();
      }
    }
  );
  /**
   * 列（2026-12 主人定）：1440 宽要一屏放下。原来 11 列加起来 1781px，1440 宽、展开左边菜单时表格只有约 1120px，
   * 「到期时间」「上游到期」要横向滚动才看得到。相关的列并成一列、分两行显示，信息一个不少：
   *  - 「ID」「商品」并进「实例」：第一行实例名（点了进详情），第二行小字「#ID · 商品」；
   *  - 「渠道 / 开通」并进「IP」：第一行 IP + 电源状态，第二行渠道 + 开通状态；
   *  - 「上游到期」并进「到期时间」：第一行本地到期 + 倒计时，下面是「上游先到期」标签、上游到期时间、读取时间
   *    （只有接了上游的实例才有这几行）；
   *  - 「线路 / 可用区」「租户」「状态」「操作」不变（本来就是一格两行或一个标签）。
   * 现在 7 列加起来 1110（实例按最小宽度）；更窄的屏照旧横向滚动。筛选、点实例名 / 租户名跳转都没动。
   */
  const columns = computed<Columns>(() => [
    {
      columnKey: 'name',
      label: t('实例 / 商品'),
      minWidth: 196,
      slot: 'name',
      // 两行（名字 + ID · 商品），自己截断并带 title，不用表格的溢出提示
      showOverflowTooltip: false
    },
    {
      columnKey: 'tenant',
      label: t('租户'),
      width: 116,
      slot: 'tenant',
      // 这一格是两行（名字 + ID），名字自己截断并带 title，不用表格的溢出提示
      showOverflowTooltip: false
    },
    {
      columnKey: 'place',
      label: t('线路 / 可用区'),
      slot: 'place',
      width: 124
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 84,
      align: 'center'
    },
    // 主机维度：IP / 渠道与开通状态来自 service_instance_hosts，按页批量补
    {
      columnKey: 'host',
      label: t('IP / 渠道开通'),
      width: 160,
      slot: 'host',
      showOverflowTooltip: false
    },
    // 光看时间戳挑不出谁快到期了，与用户端实例列表同款倒计时标记；
    // 上游先到期的下面多一行「上游先到期」标签（自己带提示，不用表格的溢出提示），再下面是上游到期和读取时间。
    // 列宽按最长的一行留：「2026/12/24 10:03:59 + 剩 12 天」和「读取于 2026/12/19 20:57:51」
    {
      columnKey: 'expire_at',
      label: t('到期 / 上游到期'),
      width: 214,
      slot: 'expire',
      showOverflowTooltip: false
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 已暂停的行多一个「修改说明」：恢复 | 修改说明 | 续费 | 编辑 | 终止，放不下时折成两行
      width: 216,
      align: 'center',
      slot: 'action',
      fixed: 'right',
      showOverflowTooltip: false
    }
  ]);
  const datasource: DatasourceFunction = async ({ page, limit }) => {
    try {
      const asked = where.product_id;
      const res = await adminListInstances({
        page,
        limit,
        ...where,
        // 不勾就不带这个参数（后端：不传 / false 都不筛）
        upstream_first: where.upstream_first ? true : undefined
      });
      // 筛选标签上的商品名；回来时筛选已经换了（清掉、换了商品）就不认这次的名字
      if (asked && asked === where.product_id) {
        productName.value = res.filter_product_name || '';
      }
      const ids = (res.list || []).map((r: any) => r.id).filter(Boolean);
      if (ids.length) {
        try {
          const hosts = await adminListInstanceHosts(ids);
          for (const r of res.list as any[]) {
            r._host = hosts?.[String(r.id)] || null;
          }
        } catch {
          // 主机信息补不上不影响列表本身
        }
      }
      return res;
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  useLive(['instances', 'orders'], () => tableRef.value?.reload?.());
  // 暂停：打开弹窗填内部备注 / 给客户看的说明（都选填）。以前这里固定传「管理员操作」当原因，
  // 后端把它写进管理员备注，每暂停一次就把这台实例原来的备注冲掉；现在不填就不传。
  const suspendVisible = ref(false);
  const suspendMode = ref<'suspend' | 'reason'>('suspend');
  const suspendRow = ref<any>(null);
  const openSuspend = (r: any) => {
    suspendRow.value = r;
    suspendMode.value = 'suspend';
    suspendVisible.value = true;
  };
  // 已暂停的实例只改给客户看的说明：同一个弹窗（mode = reason），权限点和「暂停」是同一个
  const canSuspend = hasPermission('admin:service-instances::suspend:post');
  const openReason = (r: any) => {
    suspendRow.value = r;
    suspendMode.value = 'reason';
    suspendVisible.value = true;
  };
  /** 弹窗做完了：暂停后回到第一页重新取（和原来一样）；只改了说明的留在当前这一页重新取 */
  const onSuspendDone = () =>
    suspendMode.value === 'reason' ? tableRef.value?.reload?.() : reload();
  const instEditVisible = ref(false);
  const instSaving = ref(false);
  const instEditRow = ref<any>(null);
  const instEditForm = reactive({ auto_renew: 0, remark: '' });
  const openInstEdit = (r: any) => {
    instEditRow.value = r;
    instEditForm.auto_renew = r.auto_renew || 0;
    instEditForm.remark = r.remark || '';
    instEditVisible.value = true;
  };
  const submitInstEdit = () => {
    instSaving.value = true;
    adminUpdateInstance(instEditRow.value.id, {
      auto_renew: instEditForm.auto_renew,
      remark: instEditForm.remark || undefined
    })
      .then(() => {
        instEditVisible.value = false;
        KitMessage.success(t('已保存'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message || t('保存失败')))
      .finally(() => (instSaving.value = false));
  };

  const renewVisible = ref(false);
  const renewing = ref(false);
  const renewRow = ref<any>(null);
  const renewForm = reactive({ billing_cycle: 1, periods: 1, reason: '' });
  /** 打开续费弹窗时这台实例的到期时间（接口给的原样）：提交时带上，到期日已经变了（刚刚有人续过）后端会拒绝 */
  let renewExpected: string | undefined;
  const openRenew = (r: any) => {
    renewRow.value = r;
    renewExpected = r.expire_at || undefined;
    renewForm.billing_cycle = r.billing_cycle || 1;
    renewForm.periods = 1;
    renewForm.reason = '';
    renewVisible.value = true;
  };
  const submitRenew = () => {
    renewing.value = true;
    adminRenewInstance(renewRow.value.id, {
      billing_cycle: renewForm.billing_cycle,
      expected_expire_at: renewExpected,
      periods: renewForm.periods,
      reason: renewForm.reason || undefined
    })
      .then((res) => {
        renewVisible.value = false;
        // 上游没同步上、续完仍是管理员暂停（E6），都在这里提示
        showRenewResult(res);
        reload();
      })
      .catch((e: Error) => {
        // 后端的话原样提示（到期日变了、上一次还在续……不认错误码）；列表留在当前页重新取，看得到最新的到期时间
        KitMessage.error(e.message || t('续费失败'));
        tableRef.value?.reload?.();
      })
      .finally(() => (renewing.value = false));
  };

  const doUnsuspend = (r: any) =>
    adminUnsuspendInstance(r.id)
      .then((r) => {
        showUnsuspendResult(r);
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  const doTerminate = (r: any) =>
    adminTerminateInstance(r.id, '管理员终止')
      .then((notice) => {
        showSyncResult(notice, t('已终止'));
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message));
</script>

<style lang="scss" scoped>
  .inst-route {
    font-weight: 600;
    line-height: 1.4;
  }
  .inst-zone {
    font-size: 12px;
    line-height: 1.4;
    color: var(--el-text-color-secondary);
  }
  /* 实例名下面的小字：#ID · 商品 */
  .inst-sub {
    overflow: hidden;
    font-size: 12px;
    line-height: 1.4;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .inst-id {
    font-variant-numeric: tabular-nums;
  }
  /* IP 下面那一行：渠道 + 开通状态 */
  .inst-prov {
    margin-top: 2px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
  /* 本地到期下面的上游到期：前面一个小字「上游」 */
  .inst-upbox {
    margin-top: 3px;
  }
  .inst-up-line {
    display: flex;
    gap: 6px;
    align-items: baseline;
    font-size: 12px;
  }
  .inst-up-label {
    color: var(--el-text-color-secondary);
  }
  .inst-host,
  .inst-prov {
    display: flex;
    /* 一行放不下（IP 长、状态名长）时标签折到下一行，不被裁掉 */
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 6px;
    white-space: nowrap;
  }
  .inst-ip {
    font-variant-numeric: tabular-nums;
  }
  .inst-expire {
    display: flex;
    /* 时间和倒计时标签一行放不下时，标签折到下一行，不被裁掉 */
    flex-wrap: wrap;
    align-items: center;
    gap: 2px 6px;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  /* 上游先到期的标签：在本地到期时间下面单独一行 */
  .inst-expire-up {
    margin-top: 2px;
    line-height: 1;
  }
  .inst-up {
    line-height: 1.4;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    /* 上游先到期：时间标红，鼠标放上去有说明 */
    &.is-first {
      font-weight: 600;
      color: var(--el-color-danger);
      cursor: help;
    }
  }
  .inst-up-read {
    font-size: 12px;
    line-height: 1.4;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
    color: var(--el-text-color-secondary);
  }
  .inst-product-filter {
    max-width: 320px;
    :deep(.el-tag__content) {
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  }
</style>
