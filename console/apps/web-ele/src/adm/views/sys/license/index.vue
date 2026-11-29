<!-- 系统授权 -->
<template>
  <kit-page>
    <!-- 未启用授权：明说，而不是显示「正常」。
         否则管理员分不清"没开这功能"和"开了且一切正常"。 -->
    <!-- 社区版：先把「授权是干什么用的」说清楚——不激活也能用全部功能，
         激活免费社区授权码只是为了在线更新（和解锁买过的收费插件）。
         免得管理员看到「未激活」以为系统有问题。 -->
    <div v-if="community" class="kit-hero">
      <img alt="" :src="art('icons-product-6')" />
      <div class="kit-hero__main">
        <h1>
          {{ versionLabel }}
          <el-tag effect="plain" size="small">{{ $t('社区版') }}</el-tag>
        </h1>
        <div class="kit-hero__meta">
          <span>{{ $t('社区版不激活也能使用全部功能') }}</span>
          <span>{{
            $t('激活免费社区授权码只是为了在线更新，以及解锁买过的收费插件')
          }}</span>
        </div>
      </div>
    </div>

    <kit-card v-if="info && !info.enabled">
      <el-result icon="info" :title="$t('本部署未启用授权校验')">
        <template #sub-title>
          <div style="line-height: 1.9">
            <template v-if="community">
              {{
                $t('社区版照常使用全部功能，只是在线更新和收费插件用不了。')
              }}<br />
            </template>
            <template v-else>
              {{ $t('当前版本无需授权即可使用全部功能。') }}<br />
            </template>
            {{ $t('当前程序版本') }}：<b>{{ versionLabel }}</b>
          </div>
        </template>
      </el-result>
    </kit-card>

    <template v-else-if="info?.status">
      <!-- 状态不正常时，把「怎么修」直接写在最显眼的位置 -->
      <!-- 社区版没激活不是故障：用蓝色的提示，不用警告色 -->
      <el-alert
        v-if="info.degraded"
        :type="alertType"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
      >
        <template #title>
          <b>{{
            community && st.state === 'unlicensed'
              ? $t('未激活（不是故障）')
              : meta.text
          }}</b>
        </template>
        <div style="line-height: 1.8">
          {{ st.message }}
          <template v-if="st.last_error">
            <br /><span style="opacity: 0.75"
              >{{ $t('最近一次失败原因') }}：{{ st.last_error }}</span
            >
          </template>
        </div>
      </el-alert>

      <kit-card :header="$t('授权信息')">
        <template #extra>
          <el-button size="small" :loading="refreshing" @click="doRefresh">
            {{ $t('立即验证') }}
          </el-button>
          <el-button size="small" type="primary" @click="activeVisible = true">
            {{
              st.state !== 'unlicensed'
                ? $t('更换授权')
                : community
                  ? $t('激活社区授权码')
                  : $t('激活')
            }}
          </el-button>
        </template>

        <el-descriptions :column="2" border>
          <el-descriptions-item :label="$t('状态')">
            <el-tag :type="meta.type" size="small">{{ meta.text }}</el-tag>
            <!-- 社区版没有只读降级，宽限期满只是在线更新关掉 -->
            <span
              v-if="st.state === 'grace'"
              style="margin-left: 8px; color: var(--el-color-warning)"
            >
              {{
                community
                  ? $t('{d} 天后在线更新关闭', { d: st.days_left })
                  : $t('{d} 天后进入只读模式', { d: st.days_left })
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

        <template v-if="st.features?.length">
          <div style="margin: 18px 0 8px; font-weight: 600">
            {{ $t('包含功能') }}
          </div>
          <el-tag
            v-for="f in st.features"
            :key="f"
            size="small"
            style="margin: 0 6px 6px 0"
            >{{ f }}</el-tag
          >
        </template>
      </kit-card>
    </template>

    <kit-card v-else v-loading="loading" style="min-height: 200px" />

    <!-- 激活 -->
    <kit-modal v-model="activeVisible" :title="$t('激活授权')" width="560px">
      <el-tabs v-model="activeTab">
        <el-tab-pane :label="$t('在线激活')" name="online">
          <el-form label-position="top">
            <el-form-item
              :label="community ? $t('社区授权码') : $t('授权码')"
            >
              <el-input
                v-model="licenseId"
                :placeholder="$t('服务商提供的一串 32 位字符')"
              />
            </el-form-item>
          </el-form>
          <kit-text type="placeholder" size="xs">
            {{ $t('需要本服务器能访问授权服务器。激活后每 7 天自动续期。') }}
          </kit-text>
          <!-- 社区授权按站点域名绑定，后端没配域名时会拒绝激活（并说明原因） -->
          <kit-text
            v-if="community"
            type="placeholder"
            size="xs"
            style="display: block; margin-top: 4px"
          >
            {{
              $t(
                '社区授权码免费领取，按站点域名绑定：配置文件里要填好 APP_LICENSE_DOMAIN（本站对外访问的域名）。'
              )
            }}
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
  import { setUnlicensed } from '@/utils/license-state';
  import { art, useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { edition, loadEdition } from '#/console/edition';
  import {
    getLicenseInfo,
    notifyLicenseChanged,
    activateLicense,
    importLicense,
    refreshLicense,
    LICENSE_EDITION_LABELS,
    LICENSE_STATE_META,
    type LicenseInfo
  } from '@/api/smart/license';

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

  /** 社区版构建：以授权接口为准，接口没给就看 /site/version */
  const community = computed(() =>
    info.value?.community !== undefined
      ? info.value.community
      : edition.edition === 'community'
  );
  /** 界面上的版本号一律用后端给的 version_label（社区版「2.5.0.0 社区版」） */
  const versionLabel = computed(
    () =>
      info.value?.version_label ||
      edition.versionLabel ||
      info.value?.version ||
      ''
  );
  /** 横幅的颜色：只读最重；社区版没激活只是提示（不激活也能用全部功能） */
  const alertType = computed(() => {
    const state = st.value?.state;
    if (state === 'readonly') return 'error';
    if (community.value && state === 'unlicensed') return 'info';
    return 'warning';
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
        // 拿到真实状态后校正全局"未激活"标记：激活成功后路由守卫才会放行其它页面。
        // 社区版未激活什么都不拦（后端也不回 71007），不置这个标记
        setUnlicensed(!d.community && st.value?.state === 'unlicensed');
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
        // 会继续显示「正常」，而系统其实已经降级了。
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
