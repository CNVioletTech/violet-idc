<!-- 插件市场 -->
<template>
  <kit-page>
    <kit-card v-if="data && !data.enabled">
      <el-result icon="info" :title="$t('未配置插件市场')">
        <template #sub-title>{{ data.message }}</template>
      </el-result>
    </kit-card>

    <template v-else>
      <!-- 目录拉不到时仍显示缓存内容，只在顶上挂一条提示。
           整页报错的话，明明能看的信息也看不到了。 -->
      <el-alert
        v-if="data?.warning"
        type="warning"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
        :title="$t('插件市场暂时不可达，以下为最近一次的缓存内容')"
      >
        <div class="hint">{{ data.warning }}</div>
      </el-alert>
      <!-- 刷新时顺带回连授权服务器没成功：是被拒（吊销、域名不符）还是连不上，后端分开说好了；
           和上面那条分开放——被拒时目录是新拉的，不是「市场不可达」 -->
      <el-alert
        v-if="data?.license_warning"
        type="warning"
        :closable="false"
        show-icon
        style="margin-bottom: 12px"
        :title="$t('本站授权没有刷新成功')"
      >
        <div class="hint">{{ data.license_warning }}</div>
      </el-alert>

      <!-- 我的档位（接口约定 7.2）：买了售后服务的显示档位和官方插件折扣；服务到期的提示续费 -->
      <el-alert
        v-if="note === 'tier'"
        type="success"
        :closable="false"
        show-icon
        class="tier-note"
      >
        <template #title>
          {{ $t('当前服务档位') }}{{ $t('：') }}<b>{{ service?.tier_name }}</b
          ><template v-if="isDiscount(service?.official_discount_bp)"
            >{{ $t('，') }}{{ $t('官方插件') }}
            {{ discountText(service?.official_discount_bp) }}</template
          >
        </template>
        <div class="hint">
          {{
            $t(
              '下面的折后价按本站授权所属账号的档位估算，实际价格以官网下单页为准。'
            )
          }}
        </div>
      </el-alert>
      <el-alert
        v-else-if="note === 'expired'"
        type="warning"
        :closable="false"
        show-icon
        class="tier-note"
      >
        <template #title>
          {{ $t('售后服务已到期，续费后才能购买插件') }}
          <el-link
            v-if="service?.renew_url"
            type="primary"
            :underline="false"
            :href="service.renew_url"
            target="_blank"
            rel="noopener"
            style="margin-left: 8px"
            >{{ $t('去续费') }}</el-link
          >
        </template>
        <div class="hint">{{ $t('已经买的插件照常使用。') }}</div>
      </el-alert>

      <kit-card>
        <template #header>
          <div class="bar">
            <el-radio-group v-model="filter" size="small">
              <el-radio-button value="">{{ $t('全部') }}</el-radio-button>
              <el-radio-button value="owned">{{ $t('我的') }}</el-radio-button>
              <el-radio-button value="not_owned">{{
                $t('未获取')
              }}</el-radio-button>
            </el-radio-group>
            <el-input
              v-model="keyword"
              clearable
              size="small"
              :placeholder="$t('搜索插件')"
              style="width: 200px"
            />
            <div style="flex: 1"></div>
            <span class="hint"
              >{{ $t('当前程序版本') }}
              {{ edition.versionLabel || data?.version }}</span
            >
            <el-button size="small" :loading="loading" @click="load(true)">
              {{ $t('刷新') }}
            </el-button>
          </div>
        </template>

        <div v-loading="loading" class="grid">
          <div v-for="p in shown" :key="p.slug" class="card" @click="open(p)">
            <div class="card__head">
              <div class="card__title">{{ p.title }}</div>
              <el-tag size="small" :type="MARKET_STATUS[p.status].type">
                {{ $t(MARKET_STATUS[p.status].text) }}
              </el-tag>
            </div>
            <div class="card__slug mono">{{ p.slug }}</div>
            <div class="card__summary">{{ p.summary || '-' }}</div>
            <div class="card__foot">
              <span v-if="p.kind" class="hint">{{
                PLUGIN_KINDS[p.kind] ? $t(PLUGIN_KINDS[p.kind]) : p.kind
              }}</span>
              <span
                v-if="p.delivery && DELIVERY_LABEL[p.delivery]"
                class="hint"
              >
                {{ $t('交付') }}{{ $t('：') }}{{ $t(DELIVERY_LABEL[p.delivery]) }}
              </span>
              <span v-if="p.latest_version" class="hint mono">
                v{{ p.latest_version }}
              </span>
              <div style="flex: 1"></div>
              <!-- 只按月卖的写「¥x / 月」，不写「免费」（priceLabel） -->
              <span class="price-box">
                <s v-if="labelOf(p).old" class="price-old">{{
                  labelOf(p).old
                }}</s>
                <span class="price">{{ labelOf(p).now }}</span>
              </span>
            </div>
            <!-- 没买服务的：告诉他三档各打几折（都不打折的插件没有这行） -->
            <div v-if="priceOf(p).tiers.length" class="hint card__tiers">
              {{ tiersText(p) }}
            </div>
            <!-- 装 WASM / 接外部服务不用进详情，卡片上就能动手 -->
            <div
              v-if="p.status === 'installable' || p.status === 'external'"
              class="card__act"
              @click.stop
            >
              <template v-if="p.status === 'installable'">
                <el-button
                  type="primary"
                  size="small"
                  :loading="installing === p.slug"
                  :disabled="!!installing && installing !== p.slug"
                  @click="install(p)"
                >
                  {{ $t('安装') }}
                </el-button>
              </template>
              <template v-else>
                <el-button type="primary" size="small" @click="goAddExternal">
                  {{ $t('去添加外部插件') }}
                </el-button>
                <span v-if="p.install_hint" class="hint card__hint">
                  {{ p.install_hint }}
                </span>
              </template>
            </div>
          </div>
          <el-empty
            v-if="!loading && !shown.length"
            :description="$t('没有匹配的插件')"
            style="grid-column: 1 / -1"
          />
        </div>
        <div v-if="shown.length" class="hint price-note">
          {{
            $t(
              '收费插件在官网购买，按站点授权解锁；这里的价格仅供参考，实际价格以官网下单页为准。'
            )
          }}
        </div>
      </kit-card>
    </template>

    <!-- 详情 -->
    <kit-modal v-model="detailVisible" :title="cur?.title ?? ''" width="880px">
      <template v-if="cur">
        <el-alert
          :type="hintType"
          :closable="false"
          show-icon
          style="margin-bottom: 14px"
        >
          <template #title>{{ $t(MARKET_STATUS[cur.status].text) }}</template>
          <div style="line-height: 1.8">{{ cur.hint }}</div>
        </el-alert>

        <el-descriptions :column="3" border size="small">
          <el-descriptions-item :label="$t('标识')">
            <span class="mono">{{ cur.slug }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('类型')">
            {{
              PLUGIN_KINDS[cur.kind]
                ? $t(PLUGIN_KINDS[cur.kind])
                : cur.kind || '-'
            }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('价格')">
            <template v-if="labelOf(cur).old">
              <s class="price-old">{{ labelOf(cur).old }}</s>
              <b class="price">{{ labelOf(cur).now }}</b>
            </template>
            <template v-else>{{ labelOf(cur).now }}</template>
            <!-- 既能买断又能按月的，月价另起一行；只按月卖的上面已经是月价 -->
            <div
              v-if="priceOf(cur).original > 0 && priceOf(cur).monthly > 0"
              class="hint"
            >
              {{ $t('按月') }}{{ $t('：') }}<template v-if="priceOf(cur).mine">
                <s class="price-old">{{ fmtPrice(priceOf(cur).monthly) }}</s>
                {{ fmtPrice(priceOf(cur).mine!.monthly) }}</template
              ><template v-else>{{ fmtPrice(priceOf(cur).monthly) }}</template>
              {{ $t('/ 月') }}
            </div>
            <div v-if="priceOf(cur).tiers.length" class="hint">
              {{ tiersText(cur) }}
            </div>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('交付')">
            {{
              cur.delivery && DELIVERY_LABEL[cur.delivery]
                ? $t(DELIVERY_LABEL[cur.delivery])
                : '-'
            }}
          </el-descriptions-item>
          <el-descriptions-item :label="$t('最新版本')">
            <span class="mono">{{ cur.latest_version || '-' }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('需要版本')">
            <span class="mono">{{
              cur.since_version ? '≥ ' + cur.since_version : '-'
            }}</span>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('程序已包含')">
            <el-tag size="small" :type="cur.in_binary ? 'success' : 'info'">
              {{ cur.in_binary ? $t('是') : $t('否') }}
            </el-tag>
          </el-descriptions-item>
          <el-descriptions-item :label="$t('授权包含')">
            <el-tag size="small" :type="cur.entitled ? 'success' : 'info'">
              {{ cur.entitled ? $t('是') : $t('否') }}
            </el-tag>
          </el-descriptions-item>
        </el-descriptions>

        <div class="tabs">
          <el-tabs v-model="tab">
            <el-tab-pane :label="$t('介绍')" name="intro">
              <div
                v-if="cur.description"
                class="markdown-body md"
                v-html="renderMarkdown(cur.description)"
              ></div>
              <el-empty v-else :description="$t('暂无介绍')" />
            </el-tab-pane>
            <el-tab-pane v-if="docs.length" :label="$t('文档')" name="docs">
              <div class="doc">
                <el-menu :default-active="docSlug" @select="pickDoc">
                  <el-menu-item v-for="d in docs" :key="d.slug" :index="d.slug">
                    {{ d.title }}
                  </el-menu-item>
                </el-menu>
                <div v-loading="docLoading" class="doc__body">
                  <div
                    v-if="docContent"
                    class="markdown-body md"
                    v-html="renderMarkdown(docContent)"
                  ></div>
                  <el-empty v-else :description="$t('从左侧选择一篇文档')" />
                </div>
              </div>
            </el-tab-pane>
          </el-tabs>
        </div>
      </template>

      <template #footer>
        <el-button @click="detailVisible = false">{{ $t('关闭') }}</el-button>
        <el-button
          v-if="cur?.status === 'need_upgrade'"
          type="primary"
          @click="goUpdate"
          >{{ $t('去升级') }}</el-button
        >
        <el-button
          v-else-if="cur?.status === 'owned'"
          type="primary"
          @click="goPlugins"
        >
          {{ $t('去启用') }}
        </el-button>
        <el-button
          v-else-if="cur?.status === 'installable'"
          type="primary"
          :loading="installing === cur.slug"
          @click="install(cur)"
        >
          {{ $t('安装') }}
        </el-button>
        <el-button
          v-else-if="cur?.status === 'external'"
          type="primary"
          @click="goAddExternal"
        >
          {{ $t('去添加外部插件') }}
        </el-button>
        <el-link
          v-else-if="cur?.homepage"
          type="primary"
          :underline="false"
          :href="safeUrl(cur.homepage)"
          target="_blank"
          rel="noopener noreferrer"
          style="margin-left: 12px"
          >{{ $t('插件主页') }}</el-link
        >
      </template>
    </kit-modal>
  </kit-page>
</template>

<script setup lang="ts">
  import { ref, computed, onMounted } from 'vue';
  import { useRouter } from 'vue-router';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { edition, loadEdition } from '#/console/edition';
  import 'github-markdown-css/github-markdown-light.css';
  import { renderMarkdown, safeUrl } from '@/utils/markdown';
  import { installWasmPluginFromMarket } from '@/api/smart/admin-system';
  import {
    listMarket,
    getMarketDetail,
    getMarketDoc,
    fmtPrice,
    marketPrice,
    priceLabel,
    marketServiceNote,
    MARKET_STATUS,
    PLUGIN_KINDS,
    DELIVERY_LABEL,
    TIER_NAMES,
    type MarketItem,
    type MarketDoc
  } from '@/api/smart/plugin-market';
  import { discountText, isDiscount } from '@/api/smart/service';

  defineOptions({ name: 'SysPluginMarket' });

  const router = useRouter();
  const { t } = useI18n();

  const data = ref<Awaited<ReturnType<typeof listMarket>> | null>(null);
  const loading = ref(true);
  const filter = ref('');
  const keyword = ref('');

  const detailVisible = ref(false);
  const cur = ref<MarketItem | null>(null);
  const docs = ref<MarketDoc[]>([]);
  const tab = ref('intro');
  const docSlug = ref('');
  const docContent = ref('');
  const docLoading = ref(false);

  /** 本站授权归属账号的售后服务档位（没激活、没拿到是 null） */
  const service = computed(() => data.value?.service ?? null);
  /** 页面顶上那一条：tier 显示档位和折扣，expired 提示续费，none 不显示 */
  const note = computed(() => marketServiceNote(service.value));
  /** 一个插件的价格怎么显示：原价、我的折后价、三档各打几折 */
  const priceOf = (p: MarketItem) => marketPrice(p, service.value);
  const labelOf = (p: MarketItem) => priceLabel(priceOf(p));
  /** 「标准版 8 折 · 企业版 7 折 · 定制版 6 折」 */
  const tiersText = (p: MarketItem) =>
    priceOf(p)
      .tiers.map((x) => `${t(TIER_NAMES[x.tier])} ${discountText(x.bp)}`)
      .join(' · ');

  const shown = computed(() => {
    const list = data.value?.list ?? [];
    const kw = keyword.value.trim().toLowerCase();
    return list.filter((p) => {
      // 「我的」= 已获取，含待启用、已启用、需升级三种；
      // 它们的共同点是「买过」，这正是用户筛这一项时想看的。
      if (filter.value === 'owned' && !p.entitled) return false;
      if (filter.value === 'not_owned' && p.entitled) return false;
      if (!kw) return true;
      return (
        p.title.toLowerCase().includes(kw) ||
        p.slug.toLowerCase().includes(kw) ||
        (p.summary ?? '').toLowerCase().includes(kw)
      );
    });
  });

  /** 正在安装的插件 slug；市场安装要下载验签，同一时间只放一个 */
  const installing = ref('');

  const hintType = computed(() => {
    const s = cur.value?.status;
    if (s === 'enabled') return 'success';
    if (s === 'owned') return 'warning';
    if (s === 'need_upgrade') return 'error';
    return 'info';
  });

  const load = (refresh = false) => {
    loading.value = true;
    return listMarket(refresh)
      .then((d) => (data.value = d))
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (loading.value = false));
  };

  const open = (p: MarketItem) => {
    cur.value = p;
    docs.value = [];
    docContent.value = '';
    docSlug.value = '';
    tab.value = 'intro';
    detailVisible.value = true;
    // 列表接口不带详细介绍和文档目录（列表要轻），选中时才拉
    getMarketDetail(p.slug)
      .then((d) => {
        // 详情里没带的字段（比如按档位算的折后价）沿用列表里的
        if (d.data) cur.value = { ...p, ...d.data };
        docs.value = d.docs ?? [];
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };

  const pickDoc = (slug: string) => {
    if (!cur.value) return;
    docSlug.value = slug;
    docLoading.value = true;
    docContent.value = '';
    getMarketDoc(cur.value.slug, slug)
      .then((d) => (docContent.value = d.content ?? ''))
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (docLoading.value = false));
  };

  const goUpdate = () => {
    detailVisible.value = false;
    router.push('/sys/update');
  };
  const goPlugins = () => {
    detailVisible.value = false;
    router.push('/platform/plugins');
  };
  /** 外部服务要在插件管理里填地址和密钥；带 add=external 让那边直接弹添加框 */
  const goAddExternal = () => {
    detailVisible.value = false;
    router.push({ path: '/platform/plugins', query: { add: 'external' } });
  };

  const install = (p: MarketItem) => {
    if (installing.value) return;
    installing.value = p.slug;
    installWasmPluginFromMarket(p.slug)
      .then(() => {
        KitMessage.success(t('已安装，请在插件管理里启用并填写参数'));
        detailVisible.value = false;
        // 装完状态就变了（installable → owned），列表要重拉才对得上
        return load(true);
      })
      .catch((e: Error) => KitMessage.error(e.message || t('安装失败')))
      .finally(() => (installing.value = ''));
  };

  onMounted(() => {
    loadEdition();
    load();
  });
</script>

<style lang="scss" scoped>
  .bar {
    display: flex;
    align-items: center;
    gap: 10px;
  }

  .hint {
    color: var(--el-text-color-secondary);
    font-size: 12px;
  }

  .mono {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  }

  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: 12px;
    min-height: 120px;
  }

  .card {
    padding: 14px 16px;
    border: 1px solid var(--el-border-color-light);
    border-radius: 6px;
    cursor: pointer;
    transition: all 0.2s;

    &:hover {
      border-color: var(--el-color-primary);
      box-shadow: var(--el-box-shadow-light);
    }
  }

  .card__head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
  }

  .card__title {
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .card__slug {
    margin-top: 2px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  .card__summary {
    margin-top: 8px;
    font-size: 13px;
    line-height: 1.6;
    color: var(--el-text-color-regular);
    height: 42px;
    overflow: hidden;
  }

  .card__foot {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 10px;
  }

  .card__act {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 10px;
    padding-top: 10px;
    border-top: 1px dashed var(--el-border-color-lighter);
    cursor: default;
  }

  .card__hint {
    flex: 1;
    min-width: 0;
    line-height: 1.5;
    overflow: hidden;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
  }

  .price {
    font-weight: 600;
    color: var(--el-color-danger);
  }

  .price-box {
    display: inline-flex;
    align-items: baseline;
    gap: 6px;
  }

  .price-old {
    margin-right: 4px;
    font-size: 12px;
    color: var(--el-text-color-placeholder);
  }

  .tier-note {
    margin-bottom: 12px;
  }

  .price-note {
    margin-top: 12px;
  }

  .card__tiers {
    margin-top: 6px;
    text-align: right;
  }

  .tabs {
    margin-top: 16px;
  }

  .md {
    max-height: 420px;
    overflow: auto;
    font-size: 14px;
  }

  .doc {
    display: flex;
    gap: 14px;

    .el-menu {
      width: 180px;
      flex-shrink: 0;
    }
  }

  .doc__body {
    flex: 1;
    min-width: 0;
    min-height: 200px;
  }
</style>
