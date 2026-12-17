<!--
  首次部署配置引导 + 部署自检。

  空系统部署完，管理员面对的是一个什么都没有的后台。这个条子回答
  「我现在该做什么」，并且**配完就自己消失** —— 常驻的提示会被当成装饰忽略掉。

  只提醒不拦截：管理员可能就是想先去别处看看。后端标了 required 的步骤会显著标出来
  （2.6.3.0 起授权不在其中：不领授权也能用全部功能，授权那一步只是可选项）。

  部署自检（deploy_issues）是另一类东西：不是「还没配」，而是「反代少了一行、
  某个功能已经在安静地坏着」。它们由后端从真实流量里认出来（少 X-Forwarded-Proto、
  少 WebSocket 升级头），所以**即使配置引导全部完成也要继续显示**，
  改好之后 24 小时内自然消失。这类问题客户自己是发现不了的 ——
  症状是「偶尔掉登录」「控制台有点卡」，没人会联想到 nginx 少了一行。

  后端标了 level=error 的用红色（目前只有「数据库缺表：请先运行 smart migrate」，2.6.3.0 主人 Q72：
  关了自动迁移、升级时没跑 smart migrate 的站，启动时查出缺表，后端就给这一条，建完表自己消失）。
  有就显示，没有就不显示。
-->
<template>
  <kit-card
    v-if="show"
    class="setup-guide"
    :body-style="{ padding: '14px 18px' }"
  >
    <!-- 部署自检：反代配置缺失。放在最上面 —— 它比「还没配商品」严重得多 -->
    <div v-if="issues.length" class="sg-issues">
      <el-alert
        v-for="it in issues"
        :key="it.key"
        :type="it.level === 'error' ? 'error' : 'warning'"
        :closable="false"
        show-icon
        class="sg-issue"
        :class="{ 'is-error': it.level === 'error' }"
      >
        <template #title>
          <span class="sg-issue-title">{{ $t(it.title) }}</span>
        </template>
        <div class="sg-issue-detail">{{ it.detail }}</div>
        <div class="sg-issue-fix">
          <code>{{ it.fix }}</code>
          <el-link type="primary" :underline="false" @click="copyFix(it.fix)">
            {{ $t('复制') }}
          </el-link>
        </div>
      </el-alert>
    </div>

    <div v-if="!status.completed" class="sg-head">
      <div>
        <span class="sg-title">
          {{ $t('初始配置') }}
        </span>
        <kit-text type="placeholder" size="sm" style="margin-left: 10px">
          {{ t('{v1}/{v2} 已完成', { v1: status.done, v2: status.total }) }}
        </kit-text>
      </div>
      <el-link :underline="false" type="info" @click="hidden = true">
        {{ $t('本次隐藏') }}
      </el-link>
    </div>

    <el-progress
      v-if="!status.completed"
      :percentage="percent"
      :status="blocked ? 'exception' : undefined"
      :stroke-width="6"
      :show-text="false"
      style="margin: 10px 0 14px"
    />

    <div v-if="!status.completed" class="sg-steps">
      <div
        v-for="s in status.steps"
        :key="s.key"
        class="sg-step"
        :class="{ 'is-done': s.done, 'is-blocking': !s.done && s.required }"
        @click="go(s)"
      >
        <span class="sg-dot">{{ s.done ? '✓' : '' }}</span>
        <div class="sg-body">
          <div class="sg-step-title">{{ $t(s.title) }}</div>
          <!-- 未完成时显示具体缺口，比笼统的「未配置」有用得多 -->
          <kit-text v-if="!s.done" type="placeholder" size="xs">
            {{ s.detail ? $t(s.detail) : $t(s.desc) }}
          </kit-text>
        </div>
      </div>
    </div>
  </kit-card>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useRouter } from 'vue-router';
  import { useI18n } from '#/admin/kit';
  import {
    getSetupStatus,
    type SetupStatus,
    type SetupStep
  } from '@/api/smart/admin-ops';
  import { hasPermission, KitMessage } from '#/admin/kit';

  defineOptions({ name: 'SetupGuide' });

  const { t } = useI18n();
  const router = useRouter();

  const status = ref<SetupStatus>({
    steps: [],
    total: 0,
    done: 0,
    completed: true,
    blocked: false
  });
  const loaded = ref(false);
  // 「本次隐藏」只在当前会话有效：刷新后还会出现。
  // 用 localStorage 永久隐藏的话，配置永远配不完也没人再提醒。
  const hidden = ref(false);

  const issues = computed(() => status.value.deploy_issues ?? []);
  // 配置引导做完了就不再显示；但部署问题是「已经在坏着」，配完也要报。
  const show = computed(
    () =>
      loaded.value &&
      !hidden.value &&
      (!status.value.completed || issues.value.length > 0)
  );
  const blocked = computed(() => status.value.blocked);
  const percent = computed(() =>
    status.value.total
      ? Math.round((status.value.done / status.value.total) * 100)
      : 0
  );

  // 修复方法是要粘到服务器上的 nginx 配置里的，手抄容易漏字符
  const copyFix = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      KitMessage.success(t('已复制'));
    } catch {
      // 非 https 或浏览器不给权限时剪贴板不可用，选中文本自己复制即可
      KitMessage.warning(t('复制失败，请手动复制'));
    }
  };

  // 后端给的 path 是硬编码的字符串，前端路由改了名它不会跟着变 ——
  // 「授权激活」就这么把新装系统的第一步指进过 404（写的 /system/license，
  // 当时的真实路由是 /sys/license，现为 /sys/authorization）。跳之前先解析一次：解析不出来就不跳，
  // 宁可这一条点不动，也不要把人扔进 404 再自己找路回来。
  const go = (s: SetupStep) => {
    if (s.done || !s.path) return;
    const target = router.resolve(s.path);
    if (!target.matched.length) {
      KitMessage.warning(
        t('这一步对应的页面没找到（{v1}），请从左侧菜单进入', { v1: s.path })
      );
      return;
    }
    router.push(s.path);
  };

  onMounted(async () => {
    // 没有「初始化向导-状态」权限的管理员不去请求（请求了也是 403），引导条不显示——和原来请求失败时一样
    if (!hasPermission('admin:setup:status:get')) {
      loaded.value = true;
      return;
    }
    try {
      status.value = await getSetupStatus();
    } catch {
      // 拿不到状态就当作已完成：引导是锦上添花，
      // 不该因为一个接口报错在工作台顶部糊一块错误提示
    } finally {
      loaded.value = true;
    }
  });
</script>

<style lang="scss" scoped>
  .setup-guide {
    margin-bottom: 16px;
  }

  .sg-issues {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  // 引导条还在时，两块内容之间要有分隔；引导条没了就不留空
  .sg-issues:not(:last-child) {
    margin-bottom: 14px;
  }

  .sg-issue-title {
    font-weight: 600;
  }

  // 红色那类（数据库缺表）比反代少一行严重得多，标题再大一号
  .sg-issue.is-error .sg-issue-title {
    font-size: 15px;
  }

  .sg-issue-detail {
    font-size: 12px;
    line-height: 1.7;
  }

  .sg-issue-fix {
    display: flex;
    align-items: center;
    gap: 10px;
    margin-top: 6px;

    code {
      flex: 1;
      min-width: 0;
      padding: 4px 8px;
      border-radius: 4px;
      background: var(--el-fill-color);
      font-size: 12px;
      // 配置片段可能很长，宁可横向滚动也不要撑破卡片
      overflow-x: auto;
      white-space: pre;
    }
  }

  .sg-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }

  .sg-title {
    font-size: 15px;
    font-weight: 600;
  }

  .sg-steps {
    display: flex;
    flex-wrap: wrap;
    gap: 10px 20px;
  }

  .sg-step {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    min-width: 190px;
    cursor: pointer;
    padding: 6px 10px;
    border-radius: 6px;
    transition: background-color 0.15s;

    &:hover {
      background: var(--el-fill-color-light);
    }

    // 已完成的不再可点，也不该继续抢注意力
    &.is-done {
      cursor: default;
      opacity: 0.55;

      &:hover {
        background: transparent;
      }
    }

    // 后端标了 required 的步骤要一眼看见
    &.is-blocking .sg-step-title {
      color: var(--el-color-danger);
      font-weight: 600;
    }
  }

  .sg-dot {
    flex: none;
    width: 18px;
    height: 18px;
    margin-top: 2px;
    border-radius: 50%;
    border: 1px solid var(--el-border-color);
    font-size: 12px;
    line-height: 16px;
    text-align: center;
    color: #fff;

    .is-done & {
      background: var(--el-color-success);
      border-color: var(--el-color-success);
    }

    .is-blocking & {
      border-color: var(--el-color-danger);
    }
  }

  .sg-step-title {
    font-size: 13px;
    line-height: 1.5;
  }
</style>
