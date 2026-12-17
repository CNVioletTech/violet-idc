<!-- 系统授权 -->
<template>
  <kit-page>
    <!-- 先把「授权是干什么用的」说清楚：不领授权也能用全部功能，
         授权只管两件事——在线更新和收费插件。免得管理员看到「未激活」以为系统有问题。 -->
    <div class="kit-hero">
      <img alt="" :src="art('icons-product-6')" />
      <div class="kit-hero__main">
        <h1>
          {{ versionLabel }}
          <el-tag v-if="service?.tier_name" effect="plain" size="small">
            {{ $t('售后服务') }}{{ $t('：') }}{{ service.tier_name }}
          </el-tag>
        </h1>
        <div class="kit-hero__meta">
          <span>{{ $t('不领授权也能使用全部功能') }}</span>
          <span>{{ $t('授权只管两件事：在线更新和收费插件') }}</span>
        </div>
      </div>
    </div>

    <!-- 未启用授权：明说，而不是显示「正常」。
         否则管理员分不清"没开这功能"和"开了且一切正常"。 -->
    <kit-card v-if="info && !info.enabled">
      <el-result icon="info" :title="$t('本部署未启用授权校验')">
        <template #sub-title>
          <div style="line-height: 1.9">
            {{ $t('全部功能照常使用，只是在线更新和收费插件用不了。') }}<br />
            {{ $t('当前程序版本') }}{{ $t('：') }}<b>{{ versionLabel }}</b>
            <template v-if="suspended.length">
              <br />{{ info.suspended_hint }}
              {{ $t('已停用的收费插件：{v1}', { v1: suspendedNames }) }}
            </template>
          </div>
        </template>
      </el-result>
    </kit-card>

    <template v-else-if="info?.status">
      <!-- 状态不正常时，把「怎么修」直接写在最显眼的位置。
           没激活不是故障：用蓝色的提示，不用警告色；别的状态也只影响在线更新和收费插件 -->
      <el-alert
        v-if="info.degraded"
        :type="alertType"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
      >
        <template #title>
          <b>{{
            st.state === 'unlicensed' ? $t('未激活（不是故障）') : $t(meta.text)
          }}</b>
        </template>
        <div style="line-height: 1.8">
          {{ st.message || impactText }}
          <template v-if="st.message && impactText">
            <br />{{ impactText }}
          </template>
          <template v-if="st.last_error">
            <br /><span style="opacity: 0.75"
              >{{ $t('最近一次失败原因') }}{{ $t('：') }}{{ st.last_error }}</span
            >
          </template>
          <div v-if="st.state === 'unlicensed' && info.claim_url">
            <el-link
              type="primary"
              :underline="false"
              :href="info.claim_url"
              target="_blank"
              rel="noopener"
              >{{ $t('去领免费授权码') }}</el-link
            >
          </div>
        </div>
      </el-alert>

      <!-- 售后服务到期：授权状态还是「正常」（已买插件照用）。停了什么看服务端给的 can_update / can_buy_plugin：
           挂在原有授权上的（Q69 甲，标准版到期最常见）只停售后和折扣，用提示色；另发的站点不能更新 / 不能买，用警告色 -->
      <el-alert
        v-if="expired && !unavailable"
        :type="expiry === 'limited' ? 'warning' : 'info'"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
      >
        <template #title>
          <b>{{
            expiry === 'covered'
              ? $t('这份授权挂的售后服务已到期')
              : $t('售后服务已到期')
          }}</b>
        </template>
        <div style="line-height: 1.8">
          {{ serviceExpiredText(service) }}
          <el-link
            v-if="service?.renew_url"
            type="primary"
            :underline="false"
            :href="service.renew_url"
            target="_blank"
            rel="noopener"
            style="margin-left: 6px"
            >{{ $t('去续费') }}</el-link
          >
        </div>
      </el-alert>

      <!-- 售后服务档位：授权服务器回连时给的，只用来显示。
           授权不可用（被吊销 / 证书过期 / 绑定不符）时这份 service 是最后一次回连成功时存下的：
           「在线更新」「购买插件」不能照抄当时的「可用 / 可以」，一律写「授权不可用」（联调问题 #3） -->
      <kit-card
        v-if="service"
        :header="$t('售后服务')"
        style="margin-bottom: 12px"
      >
        <template v-if="service.renew_url" #extra>
          <el-button
            size="small"
            tag="a"
            :href="service.renew_url"
            target="_blank"
            rel="noopener"
          >
            {{ paidTier(service) || expired ? $t('续费') : $t('了解售后服务') }}
          </el-button>
        </template>
        <el-descriptions :column="2" border>
          <el-descriptions-item :label="$t('当前服务档位')">
            <b>{{ service.tier_name || service.tier || '-' }}</b>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('服务到期')">
            {{ serviceUntilText(service) }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('在线更新')">
            <el-tag v-if="unavailable" size="small" type="warning">
              {{ $t('授权不可用') }}
            </el-tag>
            <el-tag
              v-else
              size="small"
              :type="service.can_update ? 'success' : 'info'"
            >
              {{ service.can_update ? $t('可用') : $t('不可用') }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('购买插件')">
            <el-tag v-if="unavailable" size="small" type="warning">
              {{ $t('授权不可用') }}
            </el-tag>
            <template v-else>
              <el-tag
                size="small"
                :type="service.can_buy_plugin ? 'success' : 'info'"
              >
                {{ service.can_buy_plugin ? $t('可以') : $t('不可以') }}
              </el-tag>
              <span
                v-if="service.can_buy_plugin"
                style="margin-left: 8px; color: var(--el-text-color-secondary)"
              >
                {{ $t('官方插件') }}
                {{ discountText(service.official_discount_bp) }}
              </span>
            </template>
          </el-descriptions-item>
          <el-descriptions-item
            v-if="service.sites_max > 0"
            :label="$t('服务站点数')"
            :span="2"
          >
            {{ service.sites_used }} / {{ service.sites_max }}
          </el-descriptions-item>
        </el-descriptions>
        <kit-text
          v-if="unavailable"
          type="placeholder"
          size="xs"
          style="display: block; margin-top: 8px"
        >
          {{
            $t(
              '授权不可用时在线更新已关闭、收费插件已停用；档位和到期日是最后一次验证成功时的记录，授权恢复后照常。'
            )
          }}
        </kit-text>
      </kit-card>

      <kit-card :header="$t('授权信息')">
        <template #extra>
          <el-button size="small" :loading="refreshing" @click="doRefresh">
            {{ $t('立即验证') }}
          </el-button>
          <el-button size="small" type="primary" @click="activeVisible = true">
            {{ st.state !== 'unlicensed' ? $t('更换授权') : $t('激活授权码') }}
          </el-button>
        </template>

        <el-descriptions :column="2" border>
          <el-descriptions-item :label="$t('状态')">
            <el-tag :type="meta.type" size="small">{{ $t(meta.text) }}</el-tag>
            <!-- 宽限期满不会只读，只是在线更新关掉、收费插件停用 -->
            <span
              v-if="st.state === 'grace'"
              style="margin-left: 8px; color: var(--el-color-warning)"
            >
              {{
                $t('{d} 天后在线更新关闭、收费插件停用', { d: st.days_left })
              }}
            </span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('被授权方')">
            {{ st.licensee || '-' }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('授权类型')">
            {{
              st.edition
                ? $t(LICENSE_EDITION_LABELS[st.edition] ?? st.edition)
                : '-'
            }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('程序版本')">
            {{ versionLabel }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('授权码')">
            <span style="font-family: monospace">{{
              st.license_id || '-'
            }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('证书到期')">
            {{ fmt(st.expires_at) }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('绑定域名')">
            {{ st.domain || $t('不限') }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('最后验证')">
            {{ st.last_checkin ? fmt(st.last_checkin) : $t('从未') }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('本机机器码')" :span="2">
            <span style="font-family: monospace">{{ info.machine_id }}</span>
            <el-link
              type="primary"
              :underline="false"
              style="margin-left: 10px"
              @click="copyMachineId"
              >{{ $t('复制') }}</el-link
            >
            <kit-text type="placeholder" size="xs" style="display: block">
              {{ $t('申请授权时需要把这串机器码提供给服务商') }}
            </kit-text>
          </el-descriptions-item>
        </el-descriptions>

        <!-- 限额只在真有限制时显示。空着的时候摆个「无」的表格没有意义，
             反而让人以为哪里没配对。 -->
        <template v-if="limitRows.length">
          <div style="margin: 18px 0 8px; font-weight: 600">
            {{ $t('授权限额') }}
          </div>
          <el-table :data="limitRows" size="small" border>
            <el-table-column prop="label" :label="$t('项目')" />
            <el-table-column prop="value" :label="$t('上限')" width="140" />
          </el-table>
        </template>

        <!-- 授权不可用时证书里的插件不能再叫「已解锁」：开着被停的标「已停用」；买了从没启用过的
             （开关关着，不在 suspended_plugins 里）不说「已停用」，单列「已购，授权恢复后可启用」（第四批 5） -->
        <div v-for="g in paidGroups" :key="g.key" class="paid-plugins">
          <div
            class="paid-plugins-head"
            style="margin: 18px 0 8px; font-weight: 600"
          >
            {{ $t(g.title) }}
          </div>
          <el-tag
            v-for="f in g.names"
            :key="f"
            size="small"
            :type="unavailable ? 'info' : 'primary'"
            style="margin: 0 6px 6px 0"
            >{{ f }}</el-tag
          >
          <kit-text
            v-if="g.key === 'off'"
            type="placeholder"
            size="xs"
            style="display: block"
          >
            {{ $t('授权恢复后自动恢复，不用重新启用、重新配置。') }}
          </kit-text>
        </div>

        <!-- 库里开着、现在因为授权停了的收费插件（后端 suspended_plugins）：写清是哪几个，给去插件管理的路 -->
        <div v-if="suspended.length" class="suspended-line">
          <el-tag size="small" type="warning">{{
            $t('已停用的收费插件：{v1}', { v1: suspendedNames })
          }}</el-tag>
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 8px"
            @click="goPlugins"
            >{{ $t('去插件管理') }}</el-link
          >
        </div>
      </kit-card>
    </template>

    <kit-card v-else v-loading="loading" style="min-height: 200px" />

    <!-- 激活 -->
    <kit-modal v-model="activeVisible" :title="$t('激活授权')" width="560px">
      <el-tabs v-model="activeTab">
        <el-tab-pane :label="$t('在线激活')" name="online">
          <el-form label-position="top">
            <el-form-item :label="$t('授权码')">
              <el-input
                v-model="licenseId"
                :placeholder="$t('一串 32 位字符')"
              />
            </el-form-item>
          </el-form>
          <kit-text type="placeholder" size="xs">
            {{ $t('需要本服务器能访问授权服务器。激活后每 7 天自动续期。') }}
          </kit-text>
          <!-- 授权按站点域名绑定，后端没配域名时会拒绝激活（并说明原因） -->
          <kit-text
            type="placeholder"
            size="xs"
            style="display: block; margin-top: 4px"
          >
            {{
              $t(
                '免费的社区授权码就能在线更新，实名后每人可以领一份。授权按站点域名绑定：配置文件里要填好 APP_LICENSE_DOMAIN（本站对外访问的域名）。'
              )
            }}
            <el-link
              v-if="info?.claim_url"
              type="primary"
              :underline="false"
              :href="info.claim_url"
              target="_blank"
              rel="noopener"
              >{{ $t('去领免费授权码') }}</el-link
            >
          </kit-text>
        </el-tab-pane>
        <el-tab-pane :label="$t('离线导入')" name="offline">
          <el-form label-position="top">
            <el-form-item :label="$t('授权证书')">
              <el-input
                v-model="token"
                type="textarea"
                :rows="6"
                :placeholder="'eyJhbGciOiJFZERTQSIs...'"
              />
            </el-form-item>
          </el-form>
          <kit-text type="placeholder" size="xs">
            {{
              $t(
                '服务器无法出网时使用。请把上面的机器码发给服务商，换取一份证书粘贴到这里。'
              )
            }}
          </kit-text>
        </el-tab-pane>
      </el-tabs>
      <template #footer>
        <el-button @click="activeVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="submitting" @click="submit">
          {{ $t('确定') }}
        </el-button>
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useRouter } from 'vue-router';
  import { art, useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { edition, loadEdition } from '#/console/edition';
  import {
    getLicenseInfo,
    notifyLicenseChanged,
    activateLicense,
    importLicense,
    refreshLicense,
    licenseUnavailable,
    LICENSE_EDITION_LABELS,
    LICENSE_STATE_META,
    type LicenseInfo
  } from '@/api/smart/license';
  import {
    discountText,
    paidTier,
    serviceExpiredText,
    serviceExpiry,
    serviceUntilText
  } from '@/api/smart/service';

  defineOptions({ name: 'SysLicense' });

  const { t } = useI18n();

  const info = ref<LicenseInfo | null>(null);
  const loading = ref(true);
  const refreshing = ref(false);
  const submitting = ref(false);
  const activeVisible = ref(false);
  const activeTab = ref('online');
  const licenseId = ref('');
  const token = ref('');

  const st = computed(() => info.value?.status as any);
  const meta = computed(
    () => LICENSE_STATE_META[st.value?.state] ?? LICENSE_STATE_META.unlicensed
  );

  /** 售后服务档位：授权服务器回连时给的，没激活、没回连过就没有 */
  const service = computed(() => info.value?.service ?? null);
  /** 这份授权挂的服务到期后停了什么：support_only 只停售后和折扣（Q69 甲），limited 不能更新 / 不能买，
   *  covered 账号名下还有别的有效服务、什么都没停 */
  const expiry = computed(() => serviceExpiry(service.value));
  const expired = computed(() => expiry.value !== 'none');
  /** 授权不可用：在线更新关了、收费插件停了（售后服务卡片里存的还是上一次回连成功时的 service） */
  const unavailable = computed(() => licenseUnavailable(st.value?.state));
  /** 库里开着、现在因为授权停了的收费插件（接口约定 10.2） */
  const suspended = computed(() => info.value?.suspended_plugins ?? []);
  const suspendedNames = computed(() =>
    suspended.value.map((p) => p.title || p.name).join(t('、'))
  );
  /**
   * 证书里的收费插件分几段显示。授权正常：一段「已解锁」。授权不可用：库里开着、被停了的（suspended_plugins）
   * 叫「已停用」；其余（买了没开过、开关关着的）叫「已购，授权恢复后可启用」，不说已停用（第四批 5）
   */
  const paidGroups = computed(() => {
    const names: string[] = st.value?.features ?? [];
    if (!names.length) return [];
    if (!unavailable.value)
      return [{ key: 'on', names, title: '已解锁的收费插件' }];
    const off = new Set(suspended.value.map((p) => p.name));
    return [
      {
        key: 'off',
        names: names.filter((n) => off.has(n)),
        title: '收费插件（授权不可用，已停用）'
      },
      {
        key: 'idle',
        names: names.filter((n) => !off.has(n)),
        title: '收费插件（已购，授权恢复后可启用）'
      }
    ].filter((g) => g.names.length);
  });
  const router = useRouter();
  const goPlugins = () => router.push('/platform/plugins');
  /** 界面上的版本号一律用后端给的 version_label */
  const versionLabel = computed(
    () =>
      info.value?.version_label ||
      edition.versionLabel ||
      info.value?.version ||
      ''
  );
  /** 横幅的颜色：没激活只是提示（不领授权也能用全部功能）；别的状态也只影响在线更新和收费插件，用警告色 */
  const alertType = computed(() =>
    st.value?.state === 'unlicensed' ? 'info' : 'warning'
  );
  /** 这个状态到底影响什么：一句话写死在前端，免得后端的说明没提到 */
  const impactText = computed(() => {
    const state = st.value?.state;
    if (state === 'unlicensed')
      return t(
        '全部功能照常使用。领一份免费的社区授权码并在这里激活后，就能在线更新、购买和使用收费插件。'
      );
    if (licenseUnavailable(state))
      return t(
        '在线更新已关闭，收费插件已停用；网站的其他功能照常使用。授权恢复后收费插件自动恢复，不用重新配置。'
      );
    if (state === 'grace')
      return t(
        '暂时连不上授权服务器，现在一切照常；宽限期满后在线更新会关闭、收费插件会停用，网站的其他功能不受影响。'
      );
    return '';
  });

  /** 限额键名转中文。未知的键原样显示——加了新限额忘了翻译时，
   *  显示英文键名总好过显示空白让人以为没配。 */
  const LIMIT_LABELS: Record<string, string> = {
    max_instances: '云主机实例数',
    max_tenants: '租户数',
    max_users: '用户数',
    max_admins: '管理员数'
  };
  const limitRows = computed(() =>
    Object.entries(st.value?.limits ?? {}).map(([k, v]) => ({
      label: LIMIT_LABELS[k] ? t(LIMIT_LABELS[k]) : k,
      value: v
    }))
  );

  // 授权接口给的是 Unix 秒（跨语言友好），不是 ISO 字符串，
  // 所以不能复用 fmtTime——那个收的是字符串。
  const fmt = (sec: number) =>
    sec > 0
      ? new Date(sec * 1000).toLocaleString('zh-CN', { hour12: false })
      : '-';

  const load = () =>
    getLicenseInfo()
      .then((d) => {
        info.value = d;
        // 通知全局横幅重新取状态
        notifyLicenseChanged();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (loading.value = false));

  const doRefresh = () => {
    refreshing.value = true;
    refreshLicense()
      .then(() => KitMessage.success(t('验证成功')))
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => {
        refreshing.value = false;
        // 成功失败都要重新拉状态。失败本身往往就是一次状态变更——
        // 服务器答「已吊销」时客户端会清掉证书，这时页面若不刷新，
        // 会继续显示「正常」，而在线更新和收费插件其实已经停了。
        load();
      });
  };

  const copyMachineId = async () => {
    const v = info.value?.machine_id ?? '';
    try {
      await navigator.clipboard.writeText(v);
      KitMessage.success(t('已复制'));
    } catch {
      // 非 HTTPS 下 clipboard API 不可用。内网部署走 http 是常态，
      // 不能因为复制不了就让人抄不到机器码。
      KitMessage.info(v);
    }
  };

  const submit = () => {
    const online = activeTab.value === 'online';
    const v = (online ? licenseId.value : token.value).trim();
    if (!v) {
      KitMessage.error(online ? t('请输入授权码') : t('请粘贴授权证书'));
      return;
    }
    submitting.value = true;
    (online ? activateLicense(v) : importLicense(v))
      .then(() => {
        KitMessage.success(t('激活成功'));
        activeVisible.value = false;
        licenseId.value = '';
        token.value = '';
        load();
      })
      .catch((e: Error) => {
        KitMessage.error(e.message);
        load();
      })
      .finally(() => (submitting.value = false));
  };

  onMounted(() => {
    loadEdition();
    load();
  });
</script>

<style scoped>
  .suspended-line {
    display: flex;
    align-items: center;
    margin-top: 12px;
  }
</style>
