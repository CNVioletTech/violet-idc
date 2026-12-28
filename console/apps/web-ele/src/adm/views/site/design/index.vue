<!--
  官网管理 → 首页装修

  把官网首页「长什么样」的部分集中到一处：顶部导航、首屏轮播、快捷入口、数据指标、
  合作伙伴、官网商品、最新活动、各区块标题。这些原先要么没有入口，要么只能在「内容管理 → 内容板块」
  里手写 JSON —— 运营改一行字要先读懂一段 JSON，改错了还只能等官网白屏才发现。

  与「内容管理」的分工：
    内容管理 = 站点信息 / 解决方案 / 新闻资讯（一条条的数据）
    首页装修 = 首屏与各区块的呈现（版式与配图）
-->
<template>
  <kit-page>
    <template #title>
      <span class="design-sub">
        {{
          $t(
            '改完保存，官网刷新即生效。没配内容的栏目官网会整块隐藏，不会摆空架子。'
          )
        }}
      </span>
    </template>
    <template #actions>
      <el-button :icon="View" @click="openSite">{{ $t('预览官网') }}</el-button>
    </template>
    <kit-card class="is-tabs">
      <el-tabs v-model="tab">
        <!-- ============ 顶部导航（官网所有页面共用） ============ -->
        <el-tab-pane :label="$t('顶部导航')" name="nav">
          <div v-loading="navGate.loading.value">
            <NavEditor
              :block="navGate.data.value ?? undefined"
              :ready="navGate.canSave.value"
              :failed="navGate.failed.value"
              :error="navGate.error.value"
              @retry="reloadNav"
              @saved="reloadNav"
            />
          </div>
        </el-tab-pane>

        <!-- ============ 首屏轮播 ============ -->
        <el-tab-pane :label="$t('首屏轮播')" name="banner">
          <LoadGateNotice
            :failed="bannerGate.failed.value"
            :reason="bannerGate.error.value"
            @retry="reloadBanners"
          />
          <el-alert type="info" :closable="false" show-icon class="design-tip">
            {{
              $t(
                '一条轮播对应首屏的一屏内容，官网按排序显示已启用的前 5 条。可改：角标、标题、描述、按钮文字与链接、配图；标题里换行就分成两行显示，描述第一行是正文、后面每行是一条卖点。配图只用图片，2.5.0.0 起首屏不再播放视频，配了视频的那一屏改用内置插画。角标、描述、按钮留空的那一屏官网不显示对应位置；一条都没启用时，官网按在售的商品分类自动生成一屏。'
              )
            }}
          </el-alert>

          <div class="design-bar">
            <el-button type="primary" :icon="Plus" @click="openBanner()">{{
              $t('新增轮播')
            }}</el-button>
            <span class="design-count"
              >{{
                $t('已启用 {v1} / {v2}', {
                  v1: activeBanners,
                  v2: banners.length
                })
              }}</span
            >
            <span class="design-count">{{ $t('官网最多显示 5 张') }}</span>
          </div>

          <div v-loading="bannerGate.loading.value" class="banner-grid">
            <div v-for="(b, i) in banners" :key="b.id" class="banner-card">
              <div class="banner-cover">
                <!-- 2.5.0.0 起官网不播视频，这一屏用的是内置插画 -->
                <span
                  v-if="b.image_url && /\.(mp4|webm|ogg)(\?|#|$)/i.test(b.image_url)"
                  class="banner-art"
                  >{{ artLabel(b.theme) }} · {{ $t('视频不再显示') }}</span
                >
                <img v-else-if="b.image_url" :src="b.image_url" alt="" />
                <span v-else class="banner-art">{{ artLabel(b.theme) }}</span>
                <el-tag
                  class="banner-state"
                  :type="b.status === 1 ? 'success' : 'info'"
                  size="small"
                  effect="dark"
                >
                  {{ b.status === 1 ? t('已启用') : t('停用') }}
                </el-tag>
              </div>
              <div class="banner-body">
                <div class="banner-label">{{ b.label || '—' }}</div>
                <div class="banner-name">{{ b.title }}</div>
                <div class="banner-desc">{{ b.describe }}</div>
              </div>
              <div class="banner-foot">
                <el-button-group size="small">
                  <!-- 排序是逐条 PUT 的，不锁住的话连点两下会有两批写入交叉，
                       最后落库的序号取决于谁先返回 -->
                  <el-button
                    :icon="Top"
                    :disabled="saving || i === 0"
                    @click="moveBanner(i, -1)"
                  />
                  <el-button
                    :icon="Bottom"
                    :disabled="saving || i === banners.length - 1"
                    @click="moveBanner(i, 1)"
                  />
                </el-button-group>
                <div>
                  <el-button link type="primary" @click="openBanner(b)">{{
                    $t('编辑')
                  }}</el-button>
                  <el-button link type="danger" @click="onDelBanner(b)">{{
                    $t('删除')
                  }}</el-button>
                </div>
              </div>
            </div>
            <div
              v-if="!bannerGate.loading.value && !bannerGate.failed.value && !banners.length"
              class="design-empty"
            >
              {{ $t('还没有轮播。官网首屏按在售的商品分类自动生成一屏。') }}
            </div>
          </div>
        </el-tab-pane>

        <!-- ============ 快捷入口 ============ -->
        <el-tab-pane :label="$t('快捷入口')" name="entries">
          <LoadGateNotice
            :failed="entriesGate.failed.value"
            :reason="entriesGate.error.value"
            @retry="reloadEntries"
          />
          <el-alert type="info" :closable="false" show-icon class="design-tip">
            {{
              $t(
                '首屏轮播下方的那排入口卡片。链接只允许站内路径（以 / 开头）或 #锚点，填站外地址官网会忽略 —— 内容管理权限不该能往官网挂外链。'
              )
            }}
          </el-alert>
          <el-table :data="entries" v-loading="entriesGate.loading.value" border>
            <el-table-column :label="$t('图标')" width="130">
              <template #default="{ row }">
                <el-select v-model="row.icon" size="small">
                  <el-option
                    v-for="o in ENTRY_ICONS"
                    :key="o.value"
                    :label="o.label"
                    :value="o.value"
                  />
                </el-select>
              </template>
            </el-table-column>
            <el-table-column :label="$t('标题')" width="180">
              <template #default="{ row }">
                <el-input v-model="row.title" size="small" />
              </template>
            </el-table-column>
            <el-table-column :label="$t('说明')" min-width="220">
              <template #default="{ row }">
                <el-input v-model="row.desc" size="small" />
              </template>
            </el-table-column>
            <el-table-column :label="$t('链接')" min-width="200">
              <template #default="{ row }">
                <el-input
                  v-model="row.link"
                  size="small"
                  :placeholder="$t('http(s):// 或 /站内路径')"
                />
              </template>
            </el-table-column>
            <el-table-column :label="$t('操作')" width="70" align="center">
              <template #default="{ $index }">
                <el-button
                  link
                  type="danger"
                  @click="entries.splice($index, 1)"
                  >{{ $t('删除') }}</el-button
                >
              </template>
            </el-table-column>
          </el-table>
          <div class="design-bar design-bar-foot">
            <el-button
              :icon="Plus"
              :disabled="!entriesGate.canSave.value || entries.length >= 8"
              @click="
                entries.push({ icon: 'cart', title: '', desc: '', link: '' })
              "
            >
              {{ $t('添加一行') }}
            </el-button>
            <el-button
              type="primary"
              :loading="saving"
              :disabled="!entriesGate.canSave.value"
              @click="saveEntries"
              >{{ $t('保存') }}</el-button
            >
          </div>
        </el-tab-pane>

        <!-- ============ 数据指标 ============ -->
        <el-tab-pane :label="$t('数据指标')" name="stats">
          <LoadGateNotice
            :failed="statsGate.failed.value"
            :reason="statsGate.error.value"
            @retry="reloadStats"
          />
          <el-alert
            type="warning"
            :closable="false"
            show-icon
            class="design-tip"
          >
            {{
              $t(
                '这一栏是对外的经营性声明（可用性、节点数、客户数），官网**默认不显示**，也不带任何内置默认值 ——这些数字只有你能确认。填好并打开下面的开关才会出现在首页。'
              )
            }}
          </el-alert>
          <el-form inline class="design-switch">
            <el-form-item :label="$t('在官网显示')">
              <el-switch v-model="statsOn" :disabled="!statsGate.canSave.value" />
            </el-form-item>
          </el-form>
          <el-table :data="stats" v-loading="statsGate.loading.value" border>
            <el-table-column :label="$t('数值')" width="150">
              <template #default="{ row }">
                <el-input v-model="row.value" size="small" placeholder="99.9" />
              </template>
            </el-table-column>
            <el-table-column :label="$t('单位')" width="110">
              <template #default="{ row }">
                <el-input
                  v-model="row.suffix"
                  size="small"
                  :placeholder="$t('% / 万+')"
                />
              </template>
            </el-table-column>
            <el-table-column :label="$t('名称')" min-width="180">
              <template #default="{ row }">
                <el-input
                  v-model="row.label"
                  size="small"
                  :placeholder="$t('服务可用性')"
                />
              </template>
            </el-table-column>
            <el-table-column :label="$t('补充说明')" min-width="220">
              <template #default="{ row }">
                <el-input v-model="row.desc" size="small" />
              </template>
            </el-table-column>
            <el-table-column :label="$t('操作')" width="70" align="center">
              <template #default="{ $index }">
                <el-button
                  link
                  type="danger"
                  @click="stats.splice($index, 1)"
                  >{{ $t('删除') }}</el-button
                >
              </template>
            </el-table-column>
          </el-table>
          <div class="design-bar design-bar-foot">
            <el-button
              :icon="Plus"
              :disabled="!statsGate.canSave.value || stats.length >= 6"
              @click="
                stats.push({ value: '', suffix: '', label: '', desc: '' })
              "
            >
              {{ $t('添加一项') }}
            </el-button>
            <el-button
              type="primary"
              :loading="saving"
              :disabled="!statsGate.canSave.value"
              @click="saveStats"
              >{{ $t('保存') }}</el-button
            >
          </div>
        </el-tab-pane>

        <!-- ============ 合作伙伴 ============ -->
        <el-tab-pane :label="$t('合作伙伴')" name="partners">
          <LoadGateNotice
            :failed="partnersGate.failed.value"
            :reason="partnersGate.error.value"
            @retry="reloadPartners"
          />
          <el-alert
            type="warning"
            :closable="false"
            show-icon
            class="design-tip"
          >
            {{
              $t(
                '这一栏声明的是真实的商业合作关系，官网**默认不显示**。列出对方名称或使用其 logo 前，请确认合作属实且已获得对方许可 ——未经许可使用他人商标可能构成侵权。'
              )
            }}
          </el-alert>
          <el-form inline class="design-switch" :disabled="!partnersGate.canSave.value">
            <el-form-item :label="$t('在官网显示')">
              <el-switch v-model="partnersOn" />
            </el-form-item>
            <el-form-item :label="$t('标题')">
              <el-input
                v-model="partnersTitle"
                :placeholder="$t('合作伙伴')"
                style="width: 180px"
              />
            </el-form-item>
            <el-form-item :label="$t('副标题')">
              <el-input v-model="partnersSubtitle" style="width: 320px" />
            </el-form-item>
          </el-form>

          <div v-loading="partnersGate.loading.value" class="partner-grid">
            <div v-for="(p, i) in partners" :key="i" class="partner-card">
              <ImageField
                v-model="p.logo"
                :height="72"
                :placeholder="$t('上传 logo（可留空只显示文字）')"
              />
              <el-input
                v-model="p.name"
                size="small"
                :placeholder="$t('名称')"
                class="partner-name"
              />
              <el-button
                link
                type="danger"
                size="small"
                @click="partners.splice(i, 1)"
              >
                {{ $t('删除') }}
              </el-button>
            </div>
          </div>
          <div class="design-bar design-bar-foot">
            <el-button
              :icon="Plus"
              :disabled="!partnersGate.canSave.value || partners.length >= 24"
              @click="partners.push({ name: '', logo: '' })"
            >
              {{ $t('添加一个') }}
            </el-button>
            <el-button
              type="primary"
              :loading="saving"
              :disabled="!partnersGate.canSave.value"
              @click="savePartners"
              >{{ $t('保存') }}</el-button
            >
          </div>
        </el-tab-pane>

        <!-- ============ 区块文案 ============ -->
        <el-tab-pane :label="$t('官网商品')" name="products">
          <LoadGateNotice
            :failed="productsGate.failed.value"
            :reason="productsGate.error.value"
            @retry="reloadProducts"
          />
          <el-alert
            v-if="catalogError"
            type="warning"
            :closable="false"
            show-icon
            class="design-tip"
          >
            {{
              $t(
                '商品或分类列表没取到（{v1}），下拉里暂选不到商品；已有的官网配置照常能改和保存。',
                { v1: catalogError }
              )
            }}
            <el-button
              link
              type="primary"
              style="margin-left: 8px"
              @click="loadCatalog(true)"
              >{{ $t('重试') }}</el-button
            >
          </el-alert>
          <el-alert type="info" :closable="false" show-icon class="design-tip">
            {{
              $t(
                '三块互相独立：「热门推荐」是云服务能力区的第一个 tab，也是顶部「产品」菜单里的热门大卡；「云服务分类」是它后面的分类 tab，同时也是顶部「产品」菜单左侧的分类（选一级分类即可，它的二级分类和商品自动带上，菜单右侧按二级分类分组）；「核心产品」是首页中部的四张大卡。「云服务分类」留空时，官网自动展示已启用、且有上架商品的一级分类（按分类排序取前 6 个）；只有已上架的商品会出现在官网上。'
              )
            }}
          </el-alert>

          <el-form
            label-width="120px"
            class="design-products"
            v-loading="productsGate.loading.value"
            :disabled="!productsGate.canSave.value"
          >
            <div class="section-row">
              <div class="section-name">
                {{ $t('热门推荐')
                }}<small>{{ $t('云服务能力区 · 第一个 tab') }}</small>
              </div>
              <el-form-item :label="$t('推荐商品')">
                <el-select
                  v-model="hp.hot.products"
                  multiple
                  filterable
                  :multiple-limit="9"
                  :placeholder="$t('按顺序勾选，最多 9 个')"
                  style="width: 100%"
                >
                  <el-option
                    v-for="pr in allProducts"
                    :key="pr.id"
                    :value="pr.id"
                    :label="`${pr.name}　·　${pr.category_name || ''}`"
                    :disabled="pr.status !== 1"
                  />
                </el-select>
              </el-form-item>
              <el-form-item :label="$t('大卡标签')">
                <el-input
                  v-model="hp.hot.feature.label"
                  :placeholder="$t('留空用内置：推荐上云')"
                />
              </el-form-item>
              <el-form-item :label="$t('大卡标题')">
                <el-input
                  v-model="hp.hot.feature.title"
                  :placeholder="$t('留空用内置')"
                />
              </el-form-item>
              <el-form-item :label="$t('大卡说明')">
                <el-input
                  v-model="hp.hot.feature.description"
                  type="textarea"
                  :rows="2"
                  :placeholder="$t('留空用内置')"
                />
              </el-form-item>
              <el-form-item :label="$t('三个特点')">
                <div class="inline-inputs">
                  <el-input
                    v-for="i in 3"
                    :key="i"
                    v-model="hp.hot.feature.tags[i - 1]"
                    :placeholder="$t('特点') + i"
                  />
                </div>
              </el-form-item>
              <el-form-item :label="$t('两个指标')">
                <div class="inline-inputs">
                  <template v-for="i in 2" :key="i">
                    <el-input
                      v-model="hp.hot.feature.metrics[i - 1][0]"
                      :placeholder="$t('数值，如 29 元/月')"
                    />
                    <el-input
                      v-model="hp.hot.feature.metrics[i - 1][1]"
                      :placeholder="$t('说明，如 新用户起')"
                    />
                  </template>
                </div>
              </el-form-item>
            </div>

            <div class="section-row">
              <div class="section-name">
                {{ $t('云服务分类')
                }}<small>{{
                  $t('云服务能力区的分类 tab · 顶部「产品」菜单')
                }}</small>
              </div>
              <el-form-item :label="$t('每组显示数')">
                <el-input-number v-model="hp.limit" :min="1" :max="12" />
                <span class="hint">{{
                  $t(
                    '未指定商品时，每个二级分类（没有二级的就是整个分类）自动取前几个；指定了商品不受此限制'
                  )
                }}</span>
              </el-form-item>
              <el-form-item :label="$t('展示的分类')">
                <!-- 只能勾一级分类：二级分类跟着一级走，在菜单右侧按组显示 -->
                <el-tree-select
                  v-model="hp.categoryIds"
                  :data="categoryTree"
                  :props="categoryTreeProps"
                  node-key="id"
                  multiple
                  filterable
                  check-strictly
                  default-expand-all
                  :render-after-expand="false"
                  :placeholder="$t('按顺序勾选一级分类；留空则自动展示')"
                  style="width: 100%"
                />
              </el-form-item>
              <div v-for="cid in hp.categoryIds" :key="cid" class="sub-row">
                <div class="sub-name">{{ catName(cid) }}</div>
                <el-form-item :label="$t('官网显示名')">
                  <el-input
                    v-model="hp.cat[cid].name"
                    :placeholder="$t('留空用分类原名')"
                  />
                </el-form-item>
                <!-- 多行：第一行是说明，第二行起是官网分类介绍卡上的要点。
                     以前是单行输入框，带换行的内容在这里存一次就被拼成一行 -->
                <el-form-item :label="$t('分类说明')">
                  <el-input
                    v-model="hp.cat[cid].tagline"
                    type="textarea"
                    :autosize="{ minRows: 2, maxRows: 4 }"
                    :placeholder="$t('例如：弹性可扩展的云计算服务')"
                  />
                  <div class="form-hint">
                    {{
                      $t(
                        '第一行是一句话说明，第二行起每行一条要点（最多 3 条，显示在官网分类介绍卡上）'
                      )
                    }}
                  </div>
                </el-form-item>
                <el-form-item :label="$t('指定商品')">
                  <el-select
                    v-model="hp.cat[cid].products"
                    multiple
                    filterable
                    :placeholder="
                      $t('留空则自动取该分类（含二级分类）下已上架商品')
                    "
                    style="width: 100%"
                  >
                    <el-option
                      v-for="pr in productsOf(cid)"
                      :key="pr.id"
                      :value="pr.id"
                      :label="`${pr.name}　·　${pr.category_name || ''}${pr.status === 1 ? '' : '（未上架）'}`"
                      :disabled="pr.status !== 1"
                    />
                  </el-select>
                </el-form-item>
              </div>
            </div>

            <div class="section-row">
              <div class="section-name">
                {{ $t('核心产品') }}<small>{{ $t('首页中部四张大卡') }}</small>
              </div>
              <el-form-item :label="$t('展示商品')">
                <el-select
                  v-model="hp.featured"
                  multiple
                  filterable
                  :multiple-limit="4"
                  :placeholder="$t('按顺序勾选，最多 4 个')"
                  style="width: 100%"
                >
                  <el-option
                    v-for="pr in allProducts"
                    :key="pr.id"
                    :value="pr.id"
                    :label="`${pr.name}　·　${pr.category_name || ''}`"
                    :disabled="pr.status !== 1"
                  />
                </el-select>
                <span class="hint">{{
                  $t(
                    '卡片上的分类名、描述、卖点取自商品本身；描述按句号拆成卖点'
                  )
                }}</span>
              </el-form-item>
            </div>

            <el-form-item>
              <el-button
                type="primary"
                :loading="saving"
                :disabled="!productsGate.canSave.value"
                @click="saveHomeProducts"
                >{{ $t('保存') }}</el-button
              >
              <el-button
                v-if="hasAnyHomeProducts"
                :disabled="!productsGate.canSave.value"
                @click="clearHomeProducts"
                >{{ $t('清空（官网自动展示已上架商品）') }}</el-button
              >
            </el-form-item>
          </el-form>
        </el-tab-pane>
        <!-- ============ 最新活动（顶栏 HOT 菜单） ============ -->
        <el-tab-pane :label="$t('最新活动')" name="activities">
          <LoadGateNotice
            :failed="activitiesGate.failed.value"
            :reason="activitiesGate.error.value"
            @retry="reloadActivities"
          />
          <el-alert
            v-if="catalogError"
            type="warning"
            :closable="false"
            show-icon
            class="design-tip"
          >
            {{
              $t(
                '商品或分类列表没取到（{v1}），下拉里暂选不到商品；已有的官网配置照常能改和保存。',
                { v1: catalogError }
              )
            }}
            <el-button
              link
              type="primary"
              style="margin-left: 8px"
              @click="loadCatalog(true)"
              >{{ $t('重试') }}</el-button
            >
          </el-alert>
          <el-alert type="info" :closable="false" show-icon class="design-tip">
            {{
              $t(
                '首页「限时特惠」和活动页（/act/）的内容。第一个分类的第一条是大卡和活动页页头，其余是小卡。点击去向三选一：关联单个商品 → 该商品选购页（卡片显示起价；再填限量就显示已抢进度）；填了链接 → 该链接；都没有 → 自动生成的活动详情页（展开行里配商品与说明）。'
              )
            }}
          </el-alert>
          <div v-loading="activitiesGate.loading.value">
          <el-form inline style="margin-bottom: 8px" :disabled="!activitiesGate.canSave.value">
            <el-form-item :label="$t('侧栏标题')">
              <el-input v-model="actSummary.title" style="width: 220px" />
            </el-form-item>
            <el-form-item :label="$t('侧栏说明')">
              <el-input v-model="actSummary.subtitle" style="width: 380px" />
            </el-form-item>
            <el-form-item :label="$t('活动结束时间')">
              <el-date-picker
                v-model="actSummary.ends_at"
                type="datetime"
                value-format="YYYY-MM-DD HH:mm"
                format="YYYY-MM-DD HH:mm"
                :placeholder="$t('不填则首页不显示倒计时')"
                style="width: 240px"
              />
            </el-form-item>
                      <el-form-item :label="$t('活动开始时间')">
              <el-date-picker
                v-model="actSummary.starts_at"
                type="datetime"
                value-format="YYYY-MM-DD HH:mm"
                format="YYYY-MM-DD HH:mm"
                :placeholder="$t('限量进度从这时起算；不填按最近 30 天')"
                style="width: 300px"
              />
            </el-form-item>
            <el-form-item :label="$t('可领取的优惠券')">
              <el-select
                v-model="actSummary.coupons"
                multiple
                filterable
                :multiple-limit="6"
                :placeholder="$t('选了的优惠券会出现在活动页，客户登录后可以自己领')"
                style="width: 420px"
              >
                <el-option
                  v-for="c in couponTemplates"
                  :key="c.id"
                  :value="c.id"
                  :label="c.name"
                />
              </el-select>
            </el-form-item>
            <el-form-item :label="$t('活动规则')" style="display: flex">
              <el-input
                v-model="actSummary.rules"
                type="textarea"
                :rows="4"
                :placeholder="$t('每行一条，显示在活动页最下面；不填则不显示')"
                style="width: 720px"
              />
            </el-form-item>
          </el-form>
          <el-tabs v-model="actTab" type="card">
            <el-tab-pane
              v-for="(tb, ti) in actTabs"
              :key="tb.key"
              :name="tb.key"
              :label="tb.name || `分类 ${ti + 1}`"
            >
              <el-form inline style="margin: 8px 0">
                <el-form-item :label="$t('分类名')">
                  <el-input v-model="tb.name" style="width: 160px" />
                </el-form-item>
                <el-form-item :label="$t('分类说明')">
                  <el-input v-model="tb.desc" style="width: 300px" />
                </el-form-item>
                <el-form-item :label="$t('「查看全部」链接')">
                  <el-input v-model="tb.more_link" style="width: 220px" :placeholder="$t('/act/index.html 或 #锚点')" />
                </el-form-item>
                <el-form-item>
                  <el-button link type="danger" :disabled="actTabs.length <= 1" @click="actTabs.splice(ti, 1)">
                    {{ $t('删除分类') }}
                  </el-button>
                </el-form-item>
              </el-form>
              <el-table :data="tb.items" border size="small">
                <el-table-column type="expand" width="40">
                  <template #default="{ row }">
                    <div style="padding: 6px 12px 10px">
                      <el-form label-width="110px" size="small">
                        <el-form-item :label="$t('活动页商品')">
                          <el-select v-model="row.products" multiple filterable style="width: 100%" :placeholder="$t('活动页里展示的商品卡片（可多选，按选择顺序展示）')">
                            <el-option v-for="pr in allProducts" :key="pr.id" :value="pr.id" :label="pr.name" />
                          </el-select>
                        </el-form-item>
                        <el-form-item :label="$t('活动说明')">
                          <el-input v-model="row.content" type="textarea" :rows="4" :placeholder="$t('活动页正文，支持 # 标题、**加粗**、空行分段')" />
                        </el-form-item>
                        <div class="auth-help" style="font-size: 12px; color: #999">
                          {{ $t('没关联单个商品、也没填链接时，活动自动生成活动页 /act/detail.html?key=') }}{{ row.key }}
                        </div>
                      </el-form>
                    </div>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('标签')" width="120">
                  <template #default="{ row }">
                    <el-input v-model="row.tag" size="small" :placeholder="$t('限时权益')" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('状态')" width="120">
                  <template #default="{ row }">
                    <el-input v-model="row.status" size="small" :placeholder="$t('重点推荐')" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('标题')" width="180">
                  <template #default="{ row }">
                    <el-input v-model="row.title" size="small" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('说明')" min-width="220">
                  <template #default="{ row }">
                    <el-input v-model="row.desc" size="small" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('备注/时间')" width="150">
                  <template #default="{ row }">
                    <el-input v-model="row.note" size="small" :placeholder="$t('08.01 — 08.31')" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('限量(台)')" width="110">
                  <template #default="{ row }">
                    <el-input-number
                      v-model="row.limit"
                      :min="0"
                      :max="99999"
                      :controls="false"
                      size="small"
                      style="width: 84px"
                      :placeholder="$t('不限')"
                    />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('关联商品')" width="200">
                  <template #default="{ row }">
                    <el-select v-model="row.product_id" size="small" filterable clearable :placeholder="$t('不关联')" @change="(v: any) => onActProduct(row, v)">
                      <el-option v-for="pr in allProducts" :key="pr.id" :value="pr.id" :label="pr.name" />
                    </el-select>
                  </template>
                </el-table-column>
                <el-table-column :label="$t('链接')" width="200">
                  <template #default="{ row }">
                    <el-input v-model="row.link" size="small" :disabled="!!row.product_id" :placeholder="row.product_id ? $t('跟随商品') : $t('/站内路径 或 http(s)://')" />
                  </template>
                </el-table-column>
                <el-table-column :label="$t('操作')" width="70" align="center">
                  <template #default="{ $index }">
                    <el-button link type="danger" @click="tb.items.splice($index, 1)">{{ $t('删除') }}</el-button>
                  </template>
                </el-table-column>
              </el-table>
              <div class="design-bar design-bar-foot">
                <el-button :icon="Plus" :disabled="tb.items.length >= 6" @click="tb.items.push(emptyActivity())">
                  {{ $t('添加活动') }}
                </el-button>
              </div>
            </el-tab-pane>
          </el-tabs>
          <div class="design-bar design-bar-foot">
            <el-button
              :icon="Plus"
              :disabled="!activitiesGate.canSave.value || actTabs.length >= 6"
              @click="addActTab"
              >{{ $t('添加分类') }}</el-button
            >
            <el-button
              type="primary"
              :loading="saving"
              :disabled="!activitiesGate.canSave.value"
              @click="saveActivities"
              >{{ $t('保存') }}</el-button
            >
          </div>
          </div>
        </el-tab-pane>
        <!-- ============ 更多栏目（2.5.0.0 新官网的栏目，按字段定义生成表单） ============ -->
        <el-tab-pane :label="$t('更多栏目')" name="more">
          <el-tabs v-model="moreTab" tab-position="left" class="design-more">
            <el-tab-pane
              v-for="sc in BLOCK_SCHEMAS"
              :key="sc.key"
              :name="sc.key"
            >
              <template #label>
                <span class="design-more-label">
                  {{ $t(sc.name) }}
                  <i v-if="hasContent(sc.key)" class="design-more-dot"></i>
                </span>
              </template>
              <div v-loading="moreGateOf(sc.key).loading.value">
                <div class="design-more-where">
                  {{ $t('显示位置') }}：{{ $t(sc.where) }}
                </div>
                <BlockListEditor
                  v-if="moreTab === sc.key"
                  :schema="sc"
                  :block="moreGateOf(sc.key).data.value ?? undefined"
                  :ready="moreGateOf(sc.key).canSave.value"
                  :failed="moreGateOf(sc.key).failed.value"
                  :error="moreGateOf(sc.key).error.value"
                  @retry="reloadMore(sc.key)"
                  @saved="reloadMore(sc.key)"
                />
              </div>
            </el-tab-pane>
          </el-tabs>
        </el-tab-pane>
        <!-- 区块文案是旧官网（2.5.0.0 之前）各区块的标题，新官网不再读取；页签收起，数据不动 -->
        <el-tab-pane
          v-if="SHOW_LEGACY_SECTIONS"
          :label="$t('区块文案')"
          name="sections"
        >
          <LoadGateNotice
            :failed="sectionsGate.failed.value"
            :reason="sectionsGate.error.value"
            @retry="reloadSections"
          />
          <el-alert type="info" :closable="false" show-icon class="design-tip">
            {{
              $t(
                '改的是首页各区块的标题与副标题，正文仍由官网内置。留空则用内置文案。「产品与服务」「解决方案」「新闻动态」三块要在内容管理里配了内容才会出现在官网上。'
              )
            }}
          </el-alert>
          <el-form label-width="120px" class="design-sections">
            <div v-for="s in HOME_SECTIONS" :key="s.key" class="section-row">
              <div class="section-name">{{ s.name }}</div>
              <el-form-item :label="$t('标题')">
                <el-input
                  v-model="sections[s.key].title"
                  :placeholder="$t('留空用内置标题')"
                />
              </el-form-item>
              <el-form-item :label="$t('副标题')">
                <el-input
                  v-model="sections[s.key].subtitle"
                  :placeholder="$t('留空用内置副标题')"
                />
              </el-form-item>
            </div>
            <el-form-item>
              <el-button
                type="primary"
                :loading="saving"
                :disabled="!sectionsGate.canSave.value"
                @click="saveSections"
                >{{ $t('保存') }}</el-button
              >
            </el-form-item>
          </el-form>
        </el-tab-pane>
      </el-tabs>
    </kit-card>

    <!-- 轮播编辑 -->
    <el-dialog
      v-model="bannerVisible"
      :title="$t('首屏轮播')"
      width="720px"
      destroy-on-close
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('角标')">
          <el-input
            v-model="bannerForm.label"
            :placeholder="$t('如 限时特惠，留空则不显示')"
          />
        </el-form-item>
        <el-form-item :label="$t('标题')" required>
          <el-input v-model="bannerForm.title" />
          <div class="form-hint">{{
            $t('同时作为首屏左侧活动清单里的那一行，建议不超过 12 个字。')
          }}</div>
        </el-form-item>
        <el-form-item :label="$t('描述')">
          <el-input v-model="bannerForm.describe" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item :label="$t('按钮文字')">
          <el-input
            v-model="bannerForm.btn_text"
            :placeholder="$t('如 立即开始')"
          />
        </el-form-item>
        <el-form-item :label="$t('按钮链接')">
          <el-input
            v-model="bannerForm.btn_link"
            :placeholder="$t('http(s):// 或 /站内路径')"
          />
          <div class="form-hint">
            {{
              $t(
                '支持 http(s):// 绝对地址、/站内路径 与 #页内锚点。其它写法（如 javascript:）官网会丢弃并回落到 #。'
              )
            }}
          </div>
        </el-form-item>
        <el-form-item :label="$t('配图')">
          <ImageField
            v-model="bannerForm.image_url"
            :height="150"
            :placeholder="$t('上传首屏配图（建议 2400×900 以上），只用图片')"
          />
        </el-form-item>
        <el-form-item :label="$t('内置插画')">
          <el-select
            v-model="bannerForm.theme"
            :disabled="!!bannerForm.image_url"
          >
            <el-option
              v-for="o in BANNER_ARTS"
              :key="o.value"
              :label="o.label"
              :value="o.value"
            />
          </el-select>
          <div class="form-hint">
            {{
              $t(
                '配图留空时用内置插画。官网首屏只用图片：2.5.0.0 起不再播放视频，填的是视频时也用内置插画。'
              )
            }}
          </div>
        </el-form-item>
        <el-form-item :label="$t('排序')">
          <el-input-number v-model="bannerForm.sort" :min="0" />
        </el-form-item>
        <el-form-item :label="$t('启用')">
          <el-switch v-model="bannerActive" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="bannerVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="onSaveBanner">{{
          $t('保存')
        }}</el-button>
      </template>
    </el-dialog>
  </kit-page>
</template>

<script lang="ts" setup>
  import { ref, reactive, computed, onMounted, onActivated, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { Plus, View, Top, Bottom } from '@element-plus/icons-vue';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { createLoadGate, sameValue, type LoadGate } from '#/utils/load-gate';
  import { ElMessageBox } from 'element-plus';
  import ImageField from './components/image-field.vue';
  import NavEditor from './components/nav-editor.vue';
  import BlockListEditor from './components/block-list-editor.vue';
  import { BLOCK_SCHEMAS } from './components/block-schemas';
  import { normalizeTagline } from './tagline';
  import {
    listBanners,
    saveBanner,
    deleteBanner,
    listBlocks,
    saveBlock,
    deleteBlock,
    BANNER_ARTS,
    normalizeBannerArt,
    ENTRY_ICONS,
    HOME_SECTIONS,
    type SiteBanner,
    type SiteBlock
  } from '@/api/smart/site-cms';
  import {
    adminListProducts,
    adminListCategories,
    adminListCouponTemplates
  } from '@/api/smart/admin-catalog';

  defineOptions({ name: 'SiteDesign' });

  const { t } = useI18n();

  const tab = ref('banner');
  /** 旧官网的「区块文案」页签：新官网不用这些标题了 */
  const SHOW_LEGACY_SECTIONS = false;
  /** 「更多栏目」里当前选中的栏目 */
  const moreTab = ref(BLOCK_SCHEMAS[0].key);
  /**
   * 首页装修一块一个 load-gate（#124 2.7 / weba3-08）：
   * 某一块取数失败只拦这一块的保存，不影响其他页签独立取数和保存；
   * 没取到时按钮禁用且保存首行 assertReady() 拦下，不会把空默认值写回去覆盖官网配置。
   */
  const onBlocked = (why: string) =>
    KitMessage.error(why || t('数据没取到，不能保存'));
  const bannerGate = createLoadGate<SiteBanner[]>({ onBlocked });
  const navGate = createLoadGate<SiteBlock | null>({ onBlocked });
  const entriesGate = createLoadGate<SiteBlock | null>({ onBlocked });
  const statsGate = createLoadGate<SiteBlock | null>({ onBlocked });
  const partnersGate = createLoadGate<SiteBlock | null>({ onBlocked });
  const productsGate = createLoadGate<SiteBlock | null>({ onBlocked });
  const activitiesGate = createLoadGate<SiteBlock | null>({ onBlocked });
  const sectionsGate = createLoadGate<SiteBlock[]>({ onBlocked });
  const moreGates = new Map<string, LoadGate<SiteBlock | null>>();
  function moreGateOf(key: string): LoadGate<SiteBlock | null> {
    let g = moreGates.get(key);
    if (!g) {
      g = createLoadGate<SiteBlock | null>({ onBlocked });
      moreGates.set(key, g);
    }
    return g;
  }

  /** 这个栏目配没配内容：左侧栏目名后面的小圆点 */
  function hasContent(key: string) {
    const p = blockOf(key)?.payload;
    if (Array.isArray(p)) return p.length > 0;
    return !!p && typeof p === 'object' && Object.values(p).some((v) => !!v);
  }
  const saving = ref(false);
  /** 商品/分类目录取数失败时的非阻断提醒（无商品查看权限的角色照样可以改官网文字配置） */
  const catalogError = ref('');

  const banners = ref<SiteBanner[]>([]);
  const blocks = ref<SiteBlock[]>([]);

  /* ---------- 官网商品白名单（block_key = home_products） ----------
   * payload: { limit, categories:[{id,name,tagline,products}], hot:{products,feature}, featured:[id] }
   * tagline 是多行文本（第一行说明，第二行起每行一条要点），字符串里带 \n。
   * 三块独立，对应官网三个位置。与后端 sitecms/products.go 一致。 */
  type CatCfg = { name: string; tagline: string; products: number[] };
  const emptyFeature = () => ({
    label: '',
    title: '',
    description: '',
    tags: ['', '', ''] as string[],
    metrics: [
      ['', ''],
      ['', '']
    ] as [string, string][]
  });
  const hp = reactive({
    limit: 4,
    categoryIds: [] as number[],
    cat: {} as Record<number, CatCfg>,
    hot: { products: [] as number[], feature: emptyFeature() },
    featured: [] as number[]
  });
  const allCategories = ref<any[]>([]);
  const allProducts = ref<any[]>([]);

  /* ---------- 顶栏「最新活动」菜单（block_key = activities） ----------
   * payload: { tabs:[{key,name,desc,more_link,items:[{tag,status,title,desc,note,link,product_id}]}] }
   * title/subtitle 存侧栏总结。与 homepage/assets/js/site-bind.js 的 bindActivities 一致。 */
  type ActItem = { key: string; tag: string; status: string; title: string; desc: string; note: string; link: string; product_id: number | ''; products: number[]; content: string; limit: number };
  type ActTab = { key: string; name: string; desc: string; more_link: string; items: ActItem[] };
  const actTabs = ref<ActTab[]>([]);
  const actTab = ref('');
  const actSummary = reactive({
    title: '',
    subtitle: '',
    ends_at: '',
    starts_at: '',
    rules: '',
    coupons: [] as number[]
  });
  /** 可以放到活动页让客户自己领的优惠券（启用中的模板） */
  const couponTemplates = ref<{ id: number; name: string }[]>([]);
  async function loadCouponTemplates() {
    if (couponTemplates.value.length) return;
    try {
      const res: any = await adminListCouponTemplates({ page: 1, limit: 200 });
      couponTemplates.value = (res?.list ?? res ?? []).filter(
        (c: any) => c.status === undefined || c.status === 1
      );
    } catch {
      /* 取不到优惠券不影响编辑其它内容 */
    }
  }
  const newActKey = () => 'a' + Date.now().toString(36) + Math.random().toString(36).slice(2, 5);
  const emptyActivity = (): ActItem => ({ key: newActKey(), tag: '', status: '持续开放', title: '', desc: '', note: '', link: '', product_id: '', products: [], content: '', limit: 0 });
  function addActTab() {
    const key = 'tab' + Date.now().toString(36);
    actTabs.value.push({ key, name: '', desc: '', more_link: '', items: [emptyActivity()] });
    actTab.value = key;
  }
  /** 选了商品：标题/说明留空时用商品的，链接跟随商品 */
  function onActProduct(row: ActItem, v: any) {
    if (!v) return;
    const pr = allProducts.value.find((p) => p.id === v);
    if (!pr) return;
    if (!row.title) row.title = pr.name || '';
    if (!row.desc) row.desc = String(pr.description || pr.desc || '').replace(/<[^>]+>/g, '').slice(0, 60);
    row.link = '';
  }
  let activitiesBase: Record<string, any> | null = null;
  function buildActivitiesSnapshot() {
    const tabs = actTabs.value
      .map((t) => ({
        key: t.key,
        name: t.name.trim(),
        desc: t.desc.trim(),
        more_link: t.more_link.trim(),
        items: t.items
          .filter((x) => x.title.trim())
          .map((x) => ({
            ...x,
            product_id: x.product_id ? Number(x.product_id) : 0,
            products: (x.products || []).map(Number),
            limit: Number(x.limit) > 0 ? Number(x.limit) : 0
          }))
      }))
      .filter((t) => t.name && t.items.length);
    return {
      title: actSummary.title,
      subtitle: actSummary.subtitle,
      payload: {
        tabs,
        ends_at: actSummary.ends_at || '',
        starts_at: actSummary.starts_at || '',
        rules: actSummary.rules || '',
        coupons: [...actSummary.coupons]
      }
    };
  }
  function loadActivities(b?: SiteBlock | null) {
    const pl: any = b?.payload && !Array.isArray(b.payload) ? b.payload : {};
    actSummary.title = b?.title ?? '';
    actSummary.subtitle = b?.subtitle ?? '';
    actSummary.ends_at = typeof pl.ends_at === 'string' ? pl.ends_at : '';
    actSummary.starts_at = typeof pl.starts_at === 'string' ? pl.starts_at : '';
    actSummary.rules = typeof pl.rules === 'string' ? pl.rules : '';
    actSummary.coupons = Array.isArray(pl.coupons)
      ? pl.coupons.map(Number).filter((v: number) => v > 0)
      : [];
    loadCouponTemplates();
    actTabs.value = (Array.isArray(pl.tabs) ? pl.tabs : []).map(
      (t: any, i: number) => ({
        key: t.key || 'tab' + i,
        name: t.name || '',
        desc: t.desc || '',
        more_link: t.more_link || '',
        items: (Array.isArray(t.items) ? t.items : []).map(
          (x: any, j: number) => ({
            // 出厂数据没有 key：按「分类-序号」补一个稳定的，保存后落库
            key: x.key || `${t.key || 'tab' + i}-${j + 1}`,
            tag: x.tag || '',
            status: x.status || '',
            title: x.title || '',
            desc: x.desc || '',
            note: x.note || '',
            link: x.link || '',
            product_id: x.product_id ? Number(x.product_id) : '',
            products: Array.isArray(x.products)
              ? x.products
                  .map((v: any) => Number(v))
                  .filter((v: number) => v > 0)
              : [],
            content: x.content || '',
            // 限量台数：填了且关联了单个商品，官网卡片显示「已抢 xx%」
            limit: Number(x.limit) > 0 ? Number(x.limit) : 0
          })
        )
      })
    );
    if (!actTabs.value.length) addActTab();
    if (!actTabs.value.some((t) => t.key === actTab.value))
      actTab.value = actTabs.value[0].key;
    activitiesBase = buildActivitiesSnapshot();
  }
  function saveActivities() {
    if (!activitiesGate.assertReady()) return;
    const snap = buildActivitiesSnapshot();
    if (!snap.payload.tabs.length) {
      KitMessage.error(t('至少保留一个有活动的分类'));
      return;
    }
    if (activitiesBase && sameValue(activitiesBase, snap)) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    const b = activitiesGate.data.value;
    persist(
      {
        id: b?.id,
        block_key: 'activities',
        name: '最新活动',
        title: snap.title,
        subtitle: snap.subtitle,
        // ends_at：首页「限时特惠」的倒计时（2.5.0.0），空 = 不显示
        payload: snap.payload,
        scope: 'home',
        sort: b?.sort ?? 3,
        status: 1
      },
      reloadActivities
    );
  }
  /* 分类是两级的：接口回来的是树（一级在外层，二级在 children）。
   * 只让勾一级——二级分类和它们的商品由后端跟着一级一起带上；
   * 老配置里勾过的二级分类（分类后来被挪到某个一级下面了）照常显示、可以去掉。 */
  const categoryTree = computed(() => allCategories.value);
  const categoryTreeProps = {
    label: (d: any) =>
      `${d.name}（${d.code}）${d.status === 1 ? '' : '（已停用）'}`,
    children: 'children',
    disabled: (d: any) => !!d.parent_id
  };
  const flatCategories = computed(() => {
    const out: any[] = [];
    const walk = (list: any[]) =>
      (list || []).forEach((c) => {
        out.push(c);
        walk(c.children);
      });
    walk(allCategories.value);
    return out;
  });
  const catName = (id: number) =>
    flatCategories.value.find((c) => c.id === id)?.name ?? `#${id}`;
  /** 一个分类连同它所有子分类的 id */
  function subtreeIds(cid: number): Set<number> {
    const ids = new Set<number>([cid]);
    const walk = (list: any[]) =>
      (list || []).forEach((c) => {
        ids.add(c.id);
        walk(c.children);
      });
    walk(flatCategories.value.find((c) => c.id === cid)?.children);
    return ids;
  }
  const productsOf = (cid: number) => {
    const ids = subtreeIds(cid);
    return allProducts.value.filter((p) => ids.has(p.category_id));
  };
  const hasAnyHomeProducts = computed(
    () =>
      hp.categoryIds.length > 0 ||
      hp.hot.products.length > 0 ||
      hp.featured.length > 0
  );
  watch(
    () => hp.categoryIds.slice(),
    (ids) => {
      ids.forEach((id) => {
        if (!hp.cat[id]) hp.cat[id] = { name: '', tagline: '', products: [] };
      });
    }
  );

  async function loadCatalog(force = false) {
    if (!force && allCategories.value.length && allProducts.value.length) return;
    catalogError.value = '';
    try {
      const [c, p] = await Promise.all([
        adminListCategories({ page: 1, limit: 500 }),
        // 500 是后端 postgres.MaxPageLimit：传更大的数会被静默截到 500，
        // 那样这里会以为"取全了"其实没有
        adminListProducts({ page: 1, limit: 500 })
      ]);
      allCategories.value = (c as any).list ?? c ?? [];
      allProducts.value = (p as any).list ?? p ?? [];
    } catch (e: any) {
      // 目录接口失败（例如只有官网权限、没有商品查看权限）只影响商品下拉，
      // 绝不阻断或跳过官网商品 / 最新活动配置本身的回填与保存
      catalogError.value = e?.message || t('加载失败');
    }
  }

  let productsBase: Record<string, any> | null = null;
  function buildHomeProductsPayload() {
    const f = hp.hot.feature;
    const tags = f.tags.map((t) => t.trim()).filter(Boolean);
    const metrics = f.metrics
      .filter((m) => m[0].trim() || m[1].trim())
      .map((m) => [m[0].trim(), m[1].trim()]);
    return {
      limit: hp.limit,
      categories: hp.categoryIds.map((id) => ({
        id,
        name: hp.cat[id]?.name || undefined,
        // 多行：第一行说明，后面每行一条要点；换行原样存进去
        tagline: normalizeTagline(hp.cat[id]?.tagline) || undefined,
        products: hp.cat[id]?.products?.length
          ? [...hp.cat[id].products]
          : undefined
      })),
      hot: hp.hot.products.length
        ? {
            products: [...hp.hot.products],
            feature: {
              label: f.label.trim() || undefined,
              title: f.title.trim() || undefined,
              description: f.description.trim() || undefined,
              tags: tags.length ? tags : undefined,
              metrics: metrics.length ? metrics : undefined
            }
          }
        : undefined,
      featured: hp.featured.length ? [...hp.featured] : undefined
    };
  }

  function loadHomeProducts(b?: SiteBlock | null) {
    const pl =
      b?.payload && typeof b.payload === 'object' && !Array.isArray(b.payload)
        ? b.payload
        : {};
    hp.limit = Number(pl.limit) || 4;
    hp.categoryIds = [];
    hp.cat = {};
    (pl.categories ?? []).forEach((c: any) => {
      const id = Number(c.id);
      if (!id) return;
      hp.categoryIds.push(id);
      hp.cat[id] = {
        name: c.name ?? '',
        tagline: c.tagline ?? '',
        products: (c.products ?? []).map(Number)
      };
    });
    const f = emptyFeature();
    const pf = pl.hot?.feature ?? {};
    f.label = pf.label ?? '';
    f.title = pf.title ?? '';
    f.description = pf.description ?? '';
    (pf.tags ?? [])
      .slice(0, 3)
      .forEach((t: string, i: number) => (f.tags[i] = t ?? ''));
    (pf.metrics ?? []).slice(0, 2).forEach((m: any, i: number) => {
      f.metrics[i] = [m?.[0] ?? '', m?.[1] ?? ''];
    });
    hp.hot = { products: (pl.hot?.products ?? []).map(Number), feature: f };
    hp.featured = (pl.featured ?? []).map(Number);
    productsBase = buildHomeProductsPayload();
  }

  function saveHomeProducts() {
    if (!productsGate.assertReady()) return;
    const payload = buildHomeProductsPayload();
    if (productsBase && sameValue(productsBase, payload)) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    const b = productsGate.data.value;
    persist(
      {
        id: b?.id,
        block_key: 'home_products',
        name: '官网商品',
        scope: 'home',
        sort: b?.sort ?? 0,
        status: 1,
        payload
      },
      reloadProducts
    );
  }

  async function clearHomeProducts() {
    if (!productsGate.assertReady()) return;
    try {
      await ElMessageBox.confirm(
        t(
          '确定清空官网商品配置？分类说明、热门推荐和核心产品设置都会删掉，清空后官网将自动展示已上架商品。'
        ),
        t('确认清空'),
        {
          type: 'warning',
          confirmButtonText: t('确定清空'),
          cancelButtonText: t('取消')
        }
      );
    } catch {
      return;
    }
    const b = productsGate.data.value;
    if (!b?.id) {
      hp.categoryIds = [];
      hp.hot.products = [];
      hp.featured = [];
      return;
    }
    saving.value = true;
    try {
      await deleteBlock(b.id);
      KitMessage.success(t('已清空，官网自动展示已上架商品'));
      reloadProducts();
    } catch (e: any) {
      KitMessage.error(e.message || t('操作失败'));
    } finally {
      saving.value = false;
    }
  }

  const entries = ref<any[]>([]);
  const stats = ref<any[]>([]);
  const statsOn = ref(false);
  const partners = ref<{ name: string; logo: string }[]>([]);
  const partnersOn = ref(false);
  const partnersTitle = ref('');
  const partnersSubtitle = ref('');
  const sections = reactive<
    Record<string, { title: string; subtitle: string }>
  >(
    Object.fromEntries(
      HOME_SECTIONS.map((s) => [s.key, { title: '', subtitle: '' }])
    )
  );

  const activeBanners = computed(
    () => banners.value.filter((b) => b.status === 1).length
  );

  function artLabel(theme?: string) {
    const v = normalizeBannerArt(theme);
    return BANNER_ARTS.find((a) => a.value === v)?.label ?? '内置插画';
  }

  function openSite() {
    // 官网挂在根路径（生产由 nginx 的 location / 提供，开发由 vite 插件提供）
    window.open('/', '_blank');
  }

  /* ---------- 加载（一块一个门，各取各的） ---------- */

  function blockOf(key: string): SiteBlock | undefined {
    return blocks.value.find((b) => b.block_key === key);
  }

  /** payload 是 jsonb，历史数据里可能是对象、数组甚至字符串，统一成数组再用 */
  function asArray(payload: any): any[] {
    if (Array.isArray(payload)) return payload;
    return [];
  }

  async function fetchHomeBlock(key: string): Promise<SiteBlock | null> {
    const list = (await listBlocks('home')).list || [];
    blocks.value = list;
    return list.find((b) => b.block_key === key) ?? null;
  }

  async function reloadBanners() {
    const r = await bannerGate.load(async () => (await listBanners()).list || []);
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      banners.value = [];
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    banners.value = r.data;
  }

  async function reloadNav() {
    const r = await navGate.load(() => fetchHomeBlock('nav'));
    if (r.status === 'failed') KitMessage.error(r.message || t('加载失败'));
  }

  let entriesBase: any[] | null = null;
  async function reloadEntries() {
    entries.value = [];
    entriesBase = null;
    const r = await entriesGate.load(() => fetchHomeBlock('hero_cards'));
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    entries.value = asArray(r.data?.payload).map((x) => ({
      icon: x.icon || 'cart',
      title: x.title || '',
      desc: x.desc || '',
      link: x.link || ''
    }));
    entriesBase = entries.value.filter((x) => x.title.trim()).map((x) => ({ ...x }));
  }

  let statsBase: { on: boolean; rows: any[] } | null = null;
  async function reloadStats() {
    stats.value = [];
    statsOn.value = false;
    statsBase = null;
    const r = await statsGate.load(() => fetchHomeBlock('stats'));
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    stats.value = asArray(r.data?.payload).map((x) => ({
      value: x.value ?? '',
      suffix: x.suffix ?? '',
      label: x.label ?? '',
      desc: x.desc ?? ''
    }));
    statsOn.value = r.data?.status === 1;
    statsBase = {
      on: statsOn.value,
      rows: stats.value
        .filter((x) => String(x.value).trim() && x.label.trim())
        .map((x) => ({ ...x }))
    };
  }

  let partnersBase: {
    on: boolean;
    title: string;
    subtitle: string;
    rows: { name: string; logo: string }[];
  } | null = null;
  async function reloadPartners() {
    partners.value = [];
    partnersOn.value = false;
    partnersTitle.value = '';
    partnersSubtitle.value = '';
    partnersBase = null;
    const r = await partnersGate.load(() => fetchHomeBlock('partners'));
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    partners.value = asArray(r.data?.payload).map((x) =>
      typeof x === 'string'
        ? { name: x, logo: '' }
        : { name: x.name || '', logo: x.logo || '' }
    );
    partnersOn.value = r.data?.status === 1;
    partnersTitle.value = r.data?.title || '';
    partnersSubtitle.value = r.data?.subtitle || '';
    partnersBase = {
      on: partnersOn.value,
      title: partnersTitle.value,
      subtitle: partnersSubtitle.value,
      rows: partners.value
        .filter((x) => x.name.trim() || x.logo)
        .map((x) => ({ name: x.name.trim(), logo: x.logo }))
    };
  }

  async function reloadProducts() {
    productsBase = null;
    const [r] = await Promise.all([
      productsGate.load(() => fetchHomeBlock('home_products')),
      loadCatalog()
    ]);
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      hp.limit = 4;
      hp.categoryIds = [];
      hp.cat = {};
      hp.hot = { products: [], feature: emptyFeature() };
      hp.featured = [];
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    loadHomeProducts(r.data);
  }

  async function reloadActivities() {
    activitiesBase = null;
    const [r] = await Promise.all([
      activitiesGate.load(() => fetchHomeBlock('activities')),
      loadCatalog()
    ]);
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      actTabs.value = [];
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    loadActivities(r.data);
  }

  async function reloadMore(key = moreTab.value) {
    const gate = moreGateOf(key);
    const r = await gate.load(() => fetchHomeBlock(key));
    if (r.status === 'failed') KitMessage.error(r.message || t('加载失败'));
  }

  async function reloadSections() {
    const r = await sectionsGate.load(async () => {
      const list = (await listBlocks('home')).list || [];
      blocks.value = list;
      return list;
    });
    if (r.status === 'stale') return;
    if (r.status === 'failed') {
      KitMessage.error(r.message || t('加载失败'));
      return;
    }
    HOME_SECTIONS.forEach((s) => {
      const b = r.data.find((x) => x.block_key === s.key);
      sections[s.key].title = b?.title || '';
      sections[s.key].subtitle = b?.subtitle || '';
    });
  }

  async function reload() {
    if (tab.value === 'banner') return reloadBanners();
    if (tab.value === 'nav') return reloadNav();
    if (tab.value === 'entries') return reloadEntries();
    if (tab.value === 'stats') return reloadStats();
    if (tab.value === 'partners') return reloadPartners();
    if (tab.value === 'products') return reloadProducts();
    if (tab.value === 'activities') return reloadActivities();
    if (tab.value === 'more') return reloadMore(moreTab.value);
    if (tab.value === 'sections') return reloadSections();
  }

  watch(tab, reload);
  watch(moreTab, (k) => {
    if (tab.value === 'more') void reloadMore(k);
  });
  onMounted(reload);
  // 页签 keep-alive：分类/商品在别的页签改过之后切回来要能看到 → 重新激活时再拉
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) reload();
    activatedOnce = true;
  });

  /* ---------- 轮播 ---------- */

  const bannerVisible = ref(false);
  const bannerActive = ref(true);
  // 每次打开弹窗换成全新的表单对象，避免先编辑再新增带走上一条的 id（1.6 / weba3-01）
  const bannerForm = ref<SiteBanner>(emptyBanner());

  function emptyBanner(): SiteBanner {
    return {
      id: undefined,
      label: '',
      title: '',
      describe: '',
      btn_text: '',
      btn_link: '',
      theme: 'console',
      image_url: '',
      sort: 0,
      status: 1
    };
  }

  function openBanner(row?: SiteBanner) {
    bannerForm.value = row
      ? {
          ...emptyBanner(),
          id: row.id,
          label: row.label ?? '',
          title: row.title ?? '',
          describe: row.describe ?? '',
          btn_text: row.btn_text ?? '',
          btn_link: row.btn_link ?? '',
          // 老数据的 theme 可能还是 blue/purple 这类色名，下拉框里没有对应项，
          // 不归一化的话这一项显示成空白，保存时又把老值原样写回去
          theme: normalizeBannerArt(row.theme),
          image_url: row.image_url ?? '',
          sort: row.sort ?? 0,
          status: row.status ?? 1
        }
      : {
          ...emptyBanner(),
          // 新增时排到最后，省得插到中间还要手动改所有人的序号
          sort: banners.value.length
        };
    bannerActive.value = (row?.status ?? 1) === 1;
    bannerVisible.value = true;
  }

  async function onSaveBanner() {
    if (!bannerForm.value.title.trim()) {
      KitMessage.error(t('标题不能为空'));
      return;
    }
    saving.value = true;
    try {
      const f = bannerForm.value;
      const payload: SiteBanner = {
        label: f.label,
        title: f.title,
        describe: f.describe,
        btn_text: f.btn_text,
        btn_link: f.btn_link,
        theme: f.theme,
        image_url: f.image_url,
        sort: f.sort,
        status: bannerActive.value ? 1 : 0
      };
      if (f.id) payload.id = f.id;
      await saveBanner(payload);
      KitMessage.success(t('已保存，官网刷新即生效'));
      bannerVisible.value = false;
      reloadBanners();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }

  function onDelBanner(row: SiteBanner) {
    ElMessageBox.confirm(
      t('确定删除轮播「{v1}」？', { v1: row.title }),
      '删除确认',
      {
        type: 'warning'
      }
    )
      .then(async () => {
        try {
          await deleteBanner(row.id!);
          KitMessage.success(t('已删除'));
          reloadBanners();
        } catch (e: any) {
          KitMessage.error(e.message || t('删除失败'));
        }
      })
      .catch(() => {});
  }

  /**
   * 上移 / 下移。
   * 官网按 sort 升序排，所以换位之后要把整段的 sort 按下标重写一遍 ——
   * 只交换两条的 sort 值，在历史数据 sort 有重复（比如都是 0）时会换不动。
   */
  async function moveBanner(index: number, delta: number) {
    const target = index + delta;
    if (target < 0 || target >= banners.value.length) return;
    const list = banners.value.slice();
    [list[index], list[target]] = [list[target], list[index]];

    saving.value = true;
    try {
      for (let i = 0; i < list.length; i++) {
        if (list[i].sort !== i) {
          await saveBanner({ ...list[i], sort: i });
        }
      }
      KitMessage.success(t('顺序已更新'));
    } catch (e: any) {
      // 序号是一条条写的，中途失败就是写了一半。这时候界面上的顺序既不是
      // 原来的、也不是目标的，必须重新拉一次让它跟库里对齐。
      KitMessage.error(e.message || t('排序失败，已恢复为服务端的顺序'));
    } finally {
      saving.value = false;
      reloadBanners();
    }
  }

  /* ---------- 内容块保存 ---------- */

  async function persist(
    block: SiteBlock,
    afterSave: () => Promise<void> = reload,
    okText = '已保存，官网刷新即生效'
  ) {
    saving.value = true;
    try {
      await saveBlock(block);
      KitMessage.success(t(okText));
      await afterSave();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }

  function saveEntries() {
    if (!entriesGate.assertReady()) return;
    const rows = entries.value.filter((x) => x.title.trim());
    if (entriesBase && sameValue(entriesBase, rows)) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    const b = entriesGate.data.value;
    persist(
      {
        id: b?.id,
        block_key: 'hero_cards',
        name: '首屏快捷入口',
        payload: rows,
        scope: 'home',
        sort: b?.sort ?? 0,
        // 一行都没有时置为停用，官网会保留内置的四个入口而不是空一片
        status: rows.length ? 1 : 0
      },
      reloadEntries
    );
  }

  function saveStats() {
    if (!statsGate.assertReady()) return;
    const rows = stats.value.filter(
      (x) => String(x.value).trim() && x.label.trim()
    );
    if (statsOn.value && !rows.length) {
      KitMessage.error(t('至少填一项有效指标，或关掉「在官网显示」'));
      return;
    }
    const snap = { on: statsOn.value, rows };
    if (statsBase && sameValue(statsBase, snap)) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    const b = statsGate.data.value;
    persist(
      {
        id: b?.id,
        block_key: 'stats',
        name: '数据指标',
        payload: rows,
        scope: 'home',
        sort: b?.sort ?? 1,
        status: statsOn.value && rows.length ? 1 : 0
      },
      reloadStats
    );
  }

  function savePartners() {
    if (!partnersGate.assertReady()) return;
    const rows = partners.value
      .filter((x) => x.name.trim() || x.logo)
      .map((x) => ({ name: x.name.trim(), logo: x.logo }));
    if (partnersOn.value && !rows.length) {
      KitMessage.error(t('至少填一个伙伴，或关掉「在官网显示」'));
      return;
    }
    const snap = {
      on: partnersOn.value,
      title: partnersTitle.value,
      subtitle: partnersSubtitle.value,
      rows
    };
    if (partnersBase && sameValue(partnersBase, snap)) {
      KitMessage.info(t('没有改动，不用保存'));
      return;
    }
    const b = partnersGate.data.value;
    persist(
      {
        id: b?.id,
        block_key: 'partners',
        name: '合作伙伴',
        title: partnersTitle.value,
        subtitle: partnersSubtitle.value,
        payload: rows,
        scope: 'home',
        sort: b?.sort ?? 2,
        status: partnersOn.value && rows.length ? 1 : 0
      },
      reloadPartners
    );
  }

  async function saveSections() {
    if (!sectionsGate.assertReady()) return;
    saving.value = true;
    try {
      for (const s of HOME_SECTIONS) {
        const v = sections[s.key];
        const old = sectionsGate.data.value?.find((x) => x.block_key === s.key);
        // 没改过、库里也没有的区块不必写一条空记录进去
        if (!v.title && !v.subtitle && !old) continue;
        // 后端把空标题存成 NULL，列表接口回来是 ''，表单里也是 ''。
        // 直接比 old.title === (v.title || undefined) 永远不相等，
        // 结果每次保存都把九个区块全写一遍。两边都归一成 '' 再比。
        if (
          old &&
          (old.title ?? '') === v.title &&
          (old.subtitle ?? '') === v.subtitle
        ) {
          continue;
        }
        await saveBlock({
          id: old?.id,
          block_key: s.key,
          name: s.name,
          title: v.title,
          subtitle: v.subtitle,
          payload: old?.payload ?? {},
          scope: 'home',
          sort: old?.sort ?? 10,
          status: 1
        });
      }
      KitMessage.success(t('已保存，官网刷新即生效'));
      reloadSections();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }
</script>

<style lang="scss" scoped>
  // 页面标题后面的一句说明
  .design-sub {
    font-size: 13px;
    color: #6a7181;
  }

  .design-tip {
    margin-bottom: 14px;
  }

  .design-bar {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 14px;
  }

  .design-bar-foot {
    margin: 14px 0 0;
  }

  .design-count {
    font-size: 13px;
    color: #6a7181;
  }

  .design-switch {
    margin-bottom: 8px;
  }

  .design-empty {
    grid-column: 1 / -1;
    padding: 48px 0;
    font-size: 13px;
    color: #6a7181;
    text-align: center;
  }

  .banner-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: 16px;
  }

  .banner-card {
    display: flex;
    flex-direction: column;
    overflow: hidden;
    border: 1px solid hsl(var(--border));
    border-radius: 8px;
  }

  .banner-cover {
    position: relative;
    display: grid;
    place-items: center;
    height: 132px;
    background: var(--el-fill-color-lighter);

    img,
    video {
      width: 100%;
      height: 100%;
      object-fit: cover;
    }
  }

  .banner-art {
    color: var(--el-text-color-secondary);
    font-size: 13px;
  }

  .banner-state {
    position: absolute;
    top: 8px;
    right: 8px;
  }

  .banner-body {
    flex: 1;
    padding: 12px 14px;
  }

  .banner-label {
    color: var(--el-color-primary);
    font-size: 12px;
  }

  .banner-name {
    margin: 2px 0 6px;
    font-size: 15px;
    font-weight: 600;
  }

  .banner-desc {
    color: var(--el-text-color-secondary);
    font-size: 12.5px;
    line-height: 1.6;
    /* 描述长度不定，超过两行就截断，否则卡片高度参差不齐 */
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }

  .banner-foot {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: 8px 10px 8px 14px;
    border-top: 1px solid var(--el-border-color-lighter);
  }

  .partner-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: 16px;
  }

  .partner-card {
    padding: 12px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 8px;
  }

  .partner-name {
    margin-top: 8px;
  }

  .design-sections {
    max-width: 760px;
  }

  .section-row {
    padding: 12px 0 0;
    border-top: 1px solid var(--el-border-color-lighter);

    &:first-child {
      border-top: none;
    }
  }

  .section-name {
    margin-bottom: 8px;
    padding-left: 12px;
    font-weight: 600;
  }

  .form-hint {
    color: var(--el-text-color-secondary);
    font-size: 12px;
    line-height: 1.6;
  }
  .section-name small {
    margin-left: 10px;
    font-weight: normal;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
  .sub-row {
    margin: 8px 0 12px 24px;
    padding-left: 12px;
    border-left: 2px solid var(--el-border-color-light);
  }
  .sub-name {
    margin-bottom: 6px;
    font-weight: 600;
  }
  .inline-inputs {
    display: flex;
    gap: 8px;
    width: 100%;
  }
  .hint {
    margin-left: 10px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }
  .design-more :deep(.el-tabs__item) {
    justify-content: flex-start;
  }
  .design-more-label {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
  .design-more-dot {
    width: 6px;
    height: 6px;
    border-radius: 50%;
    background: var(--el-color-success);
  }
  .design-more-where {
    margin-bottom: 12px;
    font-size: 13px;
    color: var(--el-text-color-secondary);
  }
</style>
