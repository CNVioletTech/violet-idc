<!-- 登录注册设置：登录方式 / 注册强制绑定 / 验证码策略（site_configs 的 auth 分组） -->
<template>
  <kit-page>
    <template #actions>
      <el-button @click="reload">{{ $t('刷新') }}</el-button>
      <el-button type="primary" :loading="saving" @click="save">
        {{ $t('保存') }}
      </el-button>
    </template>
    <el-row :gutter="12">
      <el-col :lg="14" :md="24">
        <!-- 一组设置一张带标题的卡 -->
        <el-form label-width="180px" v-loading="loading" class="auth-form">
          <kit-card v-for="g in groups" :key="g.key" :header="$t(g.label)">
              <el-form-item
                v-for="c in g.items"
                :key="c.config_key"
                :label="$t(c.label || c.config_key)"
                :data-cfg-key="c.config_key"
              >
                <!-- 开了验证码登录自动注册：未注册的号码也会真的收到短信，发码人机验证被强制打开 -->
                <template
                  v-if="
                    c.config_key === 'auth.captcha_send_code' && autoRegisterOn
                  "
                >
                  <el-switch :model-value="true" disabled />
                  <div class="auth-help auth-help-warn">
                    {{
                      $t(
                        '已开启「验证码登录时自动注册」，发送验证码前强制人机验证，这里不能关闭'
                      )
                    }}
                  </div>
                </template>
                <el-switch
                  v-else-if="c.value_type === 'bool'"
                  v-model="c.config_value"
                  active-value="true"
                  inactive-value="false"
                />
                <el-input-number
                  v-else-if="c.value_type === 'number'"
                  :model-value="Number(c.config_value) || 0"
                  :min="0"
                  :step="1"
                  controls-position="right"
                  @update:model-value="
                    (v: number | undefined) => (c.config_value = String(v ?? 0))
                  "
                />
                <el-select
                  v-else-if="c.config_key === 'auth.register_require'"
                  v-model="c.config_value"
                  style="width: 260px"
                >
                  <el-option :label="$t('不强制')" value="none" />
                  <el-option :label="$t('必须绑定邮箱')" value="email" />
                  <el-option :label="$t('必须绑定手机号')" value="phone" />
                  <el-option :label="$t('邮箱 / 手机号至少一个')" value="either" />
                  <el-option :label="$t('邮箱和手机号都要')" value="both" />
                </el-select>
                <el-select
                  v-else-if="c.config_key === 'auth.captcha_provider'"
                  v-model="c.config_value"
                  style="width: 320px"
                >
                  <el-option
                    :label="
                      $t('自动（第一个已启用的验证码插件，否则内置图形验证码）')
                    "
                    value=""
                  />
                  <el-option
                    v-for="p in captchaPlugins"
                    :key="p.name"
                    :label="p.title + (p.enabled ? '' : $t('（未启用）'))"
                    :value="p.name"
                  />
                </el-select>
                <el-input
                  v-else
                  v-model="c.config_value"
                  style="width: 320px"
                />
                <div v-if="c.remark" class="auth-help">{{ $t(c.remark) }}</div>
                <!-- 关掉账号密码登录前，先说清楚会把多少人关在门外 -->
                <el-alert
                  v-if="
                    c.config_key === 'auth.login_password' &&
                    c.config_value === 'false'
                  "
                  type="warning"
                  :closable="false"
                  show-icon
                  :title="passwordOffWarning"
                  style="margin-top: 8px"
                />
              </el-form-item>
          </kit-card>
        </el-form>
      </el-col>
      <el-col :lg="10" :md="24">
        <kit-card :header="$t('当前生效预览')">
          <el-descriptions
            :column="1"
            border
            size="small"
            style="margin-bottom: 16px"
          >
            <el-descriptions-item :label="$t('验证码插件')">
              {{ providerTitle }}
              <el-tag
                v-if="effective?.captcha.mode === 'widget'"
                size="small"
                type="warning"
                style="margin-left: 6px"
                >{{ $t('第三方小组件') }}</el-tag
              >
              <el-tag v-else size="small" style="margin-left: 6px"
                >{{ $t('内置出题') }}</el-tag
              >
            </el-descriptions-item>
            <el-descriptions-item :label="$t('登录方式')">
              <el-tag
                v-if="effective?.login.password"
                size="small"
                style="margin-right: 4px"
                >{{ $t('账号密码') }}</el-tag
              >
              <el-tag
                v-if="effective?.login.email_code"
                size="small"
                type="success"
                style="margin-right: 4px"
                >{{ $t('邮箱验证码') }}</el-tag
              >
              <el-tag
                v-if="effective?.login.sms_code"
                size="small"
                type="success"
                >{{ $t('手机验证码') }}</el-tag
              >
              <span
                v-if="
                  effective &&
                  !effective.login.password &&
                  !effective.login.email_code &&
                  !effective.login.sms_code
                "
                style="color: var(--el-color-danger)"
              >
                {{ $t('没有任何可用的登录方式！') }}
              </span>
            </el-descriptions-item>
            <el-descriptions-item :label="$t('验证码登录自动注册')">
              <template
                v-if="
                  effective?.login.auto_register_sms ||
                  effective?.login.auto_register_email
                "
              >
                <el-tag
                  v-if="effective?.login.auto_register_sms"
                  size="small"
                  type="success"
                  style="margin-right: 4px"
                  >{{ $t('手机号') }}</el-tag
                >
                <el-tag
                  v-if="effective?.login.auto_register_email"
                  size="small"
                  type="success"
                  >{{ $t('邮箱') }}</el-tag
                >
              </template>
              <span
                v-else-if="savedAutoRegister"
                style="color: var(--el-color-warning)"
              >
                {{
                  $t(
                    '已开启但不生效：需开放注册、开启对应的验证码登录与通知插件，且「注册强制绑定」能被该渠道满足'
                  )
                }}
              </span>
              <span v-else>{{ $t('未开启') }}</span>
            </el-descriptions-item>
            <el-descriptions-item :label="$t('邮件 / 短信渠道')">
              <el-tag
                :type="effective?.register.email_available ? 'success' : 'info'"
                size="small"
                style="margin-right: 4px"
              >
                {{
                  effective?.register.email_available
                    ? $t('邮件已启用')
                    : $t('邮件未启用')
                }}
              </el-tag>
              <el-tag
                :type="effective?.register.sms_available ? 'success' : 'info'"
                size="small"
              >
                {{
                  effective?.register.sms_available
                    ? $t('短信已启用')
                    : $t('短信未启用')
                }}
              </el-tag>
            </el-descriptions-item>
          </el-descriptions>
          <div class="auth-help" style="margin-bottom: 8px">
            {{
              $t(
                '验证码题型、位数、尺寸在「插件管理 → 人机验证」里配置；邮件 / 短信验证码文案在「通知模板」的「验证码」事件下维护；用户协议 / 隐私政策在「网站公告」里新建，分类选「协议条款」并发布。'
              )
            }}
          </div>
          <div style="max-width: 360px">
            <captcha-box
              v-if="effective"
              ref="previewRef"
              :key="previewKey"
              :config="effective.captcha"
              v-model="previewValue"
            />
            <div style="margin-top: 8px">
              <el-button size="small" @click="previewRef?.refresh()"
                >{{ $t('换一道题') }}</el-button
              >
              <el-button
                size="small"
                type="primary"
                :disabled="!previewValue"
                @click="tryVerify"
              >
                {{ $t('试一试判题') }}
              </el-button>
            </div>
          </div>
        </kit-card>
      </el-col>
    </el-row>
  </kit-page>
</template>

<script lang="ts" setup>
  import { ref, computed, nextTick, watch, onMounted } from 'vue';
  import { useRoute } from 'vue-router';
  import { KitMessage, useI18n } from '#/admin/kit';
  import { focusConfigField } from '#/admin/config-focus';
  import { siteConfigHome } from '#/admin/site-config-home';
  import CaptchaBox from '@/components/smart/captcha/CaptchaBox.vue';
  import {
    listSiteConfigs,
    saveSiteConfigs,
    type SiteConfigItem
  } from '@/api/smart/site-cms';
  import { listPlugins, type PluginItem } from '@/api/smart/admin-system';
  import {
    getAuthOptions,
    getContactlessUsers,
    type AuthOptions,
    type CaptchaPayload
  } from '@/api/smart/auth-extra';
  import request from '@/utils/request';
  import type { ApiResult } from '@/api';

  defineOptions({ name: 'SysAuthSettings' });

  const { t } = useI18n();

  const loading = ref(false);
  const saving = ref(false);
  const configs = ref<SiteConfigItem[]>([]);
  const captchaPlugins = ref<PluginItem[]>([]);
  const effective = ref<AuthOptions | null>(null);
  const previewRef = ref<InstanceType<typeof CaptchaBox> | null>(null);
  const previewValue = ref<CaptchaPayload | null>(null);
  const previewKey = ref(0);

  const GROUPS: { key: string; label: string; keys: string[] }[] = [
    {
      key: 'login',
      label: '登录方式',
      keys: [
        'auth.login_password',
        'auth.login_email_code',
        'auth.login_sms_code',
        'auth.login_code_auto_register'
      ]
    },
    {
      key: 'register',
      label: '注册',
      keys: [
        'auth.register_enabled',
        'auth.register_require',
        'auth.agreement_required'
      ]
    },
    // 管理员相关的开关。自助改密那条不走菜单权限（后端把它放行了，
    // 否则首次部署强制改密会死锁），只能在这里开关。
    { key: 'admin', label: '管理员', keys: ['auth.admin_self_password'] },
    {
      key: 'captcha',
      label: '人机验证',
      keys: [
        'auth.captcha_provider',
        'auth.captcha_login',
        'auth.captcha_register',
        'auth.captcha_send_code',
        'auth.captcha_admin_login'
      ]
    },
    {
      key: 'code',
      label: '邮件 / 短信验证码',
      keys: [
        'auth.code_ttl_minutes',
        'auth.code_send_interval',
        'auth.code_daily_limit',
        'auth.code_length'
      ]
    }
  ];

  const groups = computed(() => {
    const used = new Set<string>();
    const out = GROUPS.map((g) => ({
      key: g.key,
      label: g.label,
      items: g.keys
        .map((k) => configs.value.find((c) => c.config_key === k))
        .filter((c): c is SiteConfigItem => {
          if (c) used.add(c.config_key);
          return !!c;
        })
    }));
    const rest = configs.value.filter((c) => !used.has(c.config_key));
    if (rest.length) out.push({ key: 'other', label: '其它', items: rest });
    return out.filter((g) => g.items.length);
  });

  const cfgValue = (key: string) =>
    configs.value.find((c) => c.config_key === key)?.config_value;
  /** 表单里（未保存也算）验证码登录自动注册开着没有 */
  const autoRegisterOn = computed(
    () => cfgValue('auth.login_code_auto_register') === 'true'
  );
  /** 上次保存的自动注册开关：预览区要拿它解释"开了但不生效" */
  const savedAutoRegister = ref(false);

  /** 没绑手机号也没绑邮箱的账号数；null = 还没查 / 查不到（比如当前角色没有这个权限点） */
  const contactless = ref<{ count: number; oauth_only: number } | null>(null);
  let contactlessLoaded = false;
  const loadContactless = async () => {
    if (contactlessLoaded) return;
    contactlessLoaded = true;
    try {
      contactless.value = await getContactlessUsers();
    } catch {
      contactless.value = null;
    }
  };
  const passwordOffWarning = computed(() => {
    const st = contactless.value;
    if (!st) return t('关闭后，没有绑定手机号或邮箱的用户将无法登录');
    let msg =
      st.count > 0
        ? t('有 {v1} 个用户没有绑定手机号或邮箱，关闭后将无法登录', {
            v1: st.count
          })
        : t('所有用户都绑定了手机号或邮箱，关闭后可用验证码登录');
    if (st.oauth_only > 0) {
      msg += t(
        '（另有 {v1} 个只绑定了第三方登录的用户不受影响，仍可用第三方登录）',
        { v1: st.oauth_only }
      );
    }
    return msg;
  });
  watch(
    () => cfgValue('auth.login_password'),
    (v) => {
      if (v === 'false') loadContactless();
    }
  );

  const providerTitle = computed(() => {
    const name = effective.value?.captcha.provider;
    if (!name) return t('（未配置）');
    return captchaPlugins.value.find((p) => p.name === name)?.title ?? name;
  });

  const reload = async () => {
    loading.value = true;
    try {
      const [cfg, plugins, eff] = await Promise.all([
        listSiteConfigs(),
        listPlugins('captcha').catch(() => [] as PluginItem[]),
        getAuthOptions()
      ]);
      // 哪一项归这一页是 admin/site-config-home.ts 定的，「设置总览」也按它指路
      configs.value = (cfg.list ?? [])
        .filter((c) => siteConfigHome(c.config_group) === 'auth')
        .sort((a, b) => (a.sort ?? 0) - (b.sort ?? 0));
      captchaPlugins.value = plugins;
      effective.value = eff;
      savedAutoRegister.value =
        cfgValue('auth.login_code_auto_register') === 'true';
      // 关闭密码登录后再保存：人数可能变了，下次需要时重查
      contactlessLoaded = false;
      if (cfgValue('auth.login_password') === 'false') loadContactless();
      previewKey.value++;
      previewValue.value = null;
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      loading.value = false;
    }
  };

  const save = async () => {
    saving.value = true;
    try {
      await saveSiteConfigs(configs.value);
      KitMessage.success(t('已保存，立即生效'));
      await reload();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  };

  /** 管理员自己体验一下当前验证码能不能判对 */
  const tryVerify = async () => {
    const v = previewValue.value;
    if (!v) return;
    try {
      const res = await request.post<ApiResult<unknown>>('/v1/captcha/verify', {
        id: v.captcha_id ?? '',
        answer: v.captcha_code ?? '',
        token: v.captcha_token ?? ''
      });
      if (res.data.code === 0) KitMessage.success(t('判题通过'));
      else KitMessage.error(res.data.message || t('判题未通过'));
    } catch (e: any) {
      KitMessage.error(e.message || t('判题未通过'));
    } finally {
      previewRef.value?.refresh();
    }
  };

  // 从「设置总览」点「去修改」带着 ?key=配置键 过来：取到以后把那一项滚到眼前、亮一下。
  // 页面已经开着时再带一个键过来也认（这一页在菜单表里标了 fullPathKey: false，不会重新挂载）
  const route = useRoute();
  const focusByKey = async () => {
    if (!route.query.key || route.path !== '/sys/auth-settings') return;
    await nextTick();
    focusConfigField(route.query.key);
  };
  onMounted(async () => {
    await reload();
    await focusByKey();
  });
  watch(() => route.query.key, focusByKey);
</script>

<style lang="scss" scoped>
  .auth-form .kit-card + .kit-card {
    margin-top: 12px;
  }

  .auth-form :deep(.kit-card__body) {
    padding-bottom: 2px;
  }

  .auth-help {
    width: 100%;
    font-size: 12px;
    line-height: 1.6;
    color: #6a7181;
  }

  .auth-help-warn {
    color: var(--el-color-warning);
  }
</style>
