<template>
  <kit-page>
    <!-- 站点信息页签的主要按钮放在页头，表单再长也够得着 -->
    <template v-if="tab === 'config'" #actions>
      <el-button @click="addConfigVisible = true">{{
        $t('新增配置项')
      }}</el-button>
      <el-button type="primary" :loading="saving" @click="onSaveConfigs">
        {{ $t('保存') }}
      </el-button>
    </template>
    <kit-card class="is-tabs">
      <el-tabs v-model="tab">
        <!-- ============ 站点配置 ============ -->
        <el-tab-pane :label="$t('站点信息')" name="config">
          <!-- 配置项按分组分段渲染：一长串平铺的输入框看不出哪些是联系方式、
               哪些是页脚/SEO，运营改一个字段要从头找到尾 -->
          <el-form label-width="130px" v-loading="loading">
            <el-empty
              v-if="!configs.length && !loading"
              :description="
                $t('还没有任何站点配置项，点下面的「新增配置项」自定义一个')
              "
            />
            <!-- 一组配置一个带标题的块，两栏排：单列铺满整页右边一大片空白 -->
            <div class="cfg-groups">
              <section v-for="g in configGroups" :key="g.key" class="tb-blk">
                <h3>{{ $t(g.label) }}</h3>
                <div class="cfg-pad">
                <el-form-item
                  v-for="c in g.items"
                  :key="c.config_key"
                  :label="$t(c.label || c.config_key)"
                  :data-cfg-key="c.config_key"
                >
                  <!-- 品牌主色：预设色 + 自定义 + 预览 + 对比度提醒 -->
                  <BrandColorField
                    v-if="c.config_key === 'site.brand_color'"
                    v-model="c.config_value"
                  />
                  <!-- 登录页卖点：最多 3 条，存 JSON -->
                  <SellingPointsField
                    v-else-if="c.config_key === 'login.selling_points'"
                    v-model="c.config_value"
                  />
                  <!-- 站点 Logo / 浏览器图标：支持上传，上传后控制台左上角、登录页、官网顶栏都用它 -->
                  <ImageField
                    v-else-if="c.value_type === 'image'"
                    v-model="c.config_value"
                    :height="c.config_key === 'site.favicon' ? 64 : 96"
                    :placeholder="
                      c.config_key === 'site.logo'
                        ? $t('上传 Logo（建议透明底 PNG/SVG，高度 ≥ 60px）')
                        : $t('上传图片')
                    "
                  />
                  <!-- 功能开关：存 "true"/"false" 文本，画成开关 -->
                  <el-switch
                    v-else-if="c.value_type === 'bool'"
                    :model-value="c.config_value !== 'false'"
                    @change="
                      (v: any) => (c.config_value = v ? 'true' : 'false')
                    "
                  />
                  <el-input
                    v-else
                    v-model="c.config_value"
                    :type="
                      c.value_type === 'textarea' || c.value_type === 'json'
                        ? 'textarea'
                        : 'text'
                    "
                    :rows="c.value_type === 'json' ? 4 : undefined"
                  />
                  <div class="config-key">
                    {{ c.config_key }}{{ c.remark ? ' · ' + $t(c.remark) : '' }}
                  </div>
                  <div
                    v-if="hintOf(c.config_key)"
                    class="config-hint"
                    :class="{ 'is-warn': c.config_key === 'login.background' }"
                  >
                    {{ $t(hintOf(c.config_key)) }}
                  </div>
                </el-form-item>
                </div>
              </section>
            </div>
            <el-form-item v-if="configs.length" label-width="0" class="cfg-foot">
              <el-button
                type="primary"
                :loading="saving"
                @click="onSaveConfigs"
              >
                {{ $t('保存') }}
              </el-button>
              <el-button @click="addConfigVisible = true">{{
                $t('新增配置项')
              }}</el-button>
            </el-form-item>
          </el-form>
        </el-tab-pane>

        <!-- ============ 解决方案 ============ -->
        <el-tab-pane :label="$t('解决方案')" name="solution">
          <div style="margin-bottom: 12px">
            <el-button type="primary" @click="openSolution()">{{
              $t('新增方案')
            }}</el-button>
          </div>
          <el-table :data="solutions" v-loading="loading" stripe>
            <el-table-column prop="sort" :label="$t('排序')" width="70" />
            <el-table-column prop="name" :label="$t('名称')" width="120" />
            <el-table-column
              prop="solution_key"
              :label="$t('标识')"
              width="130"
            />
            <el-table-column prop="title" :label="$t('标题')" min-width="180" />
            <el-table-column :label="$t('能力点')" min-width="180">
              <template #default="{ row }">
                <el-tag
                  v-for="p in row.points"
                  :key="p"
                  size="small"
                  style="margin-right: 4px"
                >
                  {{ p }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column :label="$t('操作')" width="140" align="right">
              <template #default="{ row }">
                <el-button link type="primary" @click="openSolution(row)">{{
                  $t('编辑')
                }}</el-button>
                <el-button link type="danger" @click="onDelSolution(row)">{{
                  $t('删除')
                }}</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- ============ 新闻 ============ -->
        <el-tab-pane :label="$t('新闻资讯')" name="article">
          <div style="margin-bottom: 12px">
            <el-button type="primary" @click="openArticle()">{{
              $t('新增文章')
            }}</el-button>
          </div>
          <el-table :data="articles" v-loading="loading" stripe>
            <el-table-column
              prop="published_at"
              :label="$t('发布日期')"
              width="120"
            />
            <el-table-column prop="category" :label="$t('分类')" width="110" />
            <el-table-column
              prop="title"
              :label="$t('标题')"
              min-width="220"
              show-overflow-tooltip
            />
            <el-table-column prop="views" :label="$t('浏览')" width="80" />
            <el-table-column :label="$t('状态')" width="90">
              <template #default="{ row }">
                <el-tag
                  :type="row.status === 1 ? 'success' : 'info'"
                  size="small"
                >
                  {{ row.status === 1 ? t('已发布') : t('草稿') }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column :label="$t('操作')" width="140" align="right">
              <template #default="{ row }">
                <el-button link type="primary" @click="openArticle(row)">{{
                  $t('编辑')
                }}</el-button>
                <el-button link type="danger" @click="onDelArticle(row)">{{
                  $t('删除')
                }}</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>

        <!-- ============ 内容块（兜底的 JSON 编辑） ============ -->
        <!-- 官网「关于我们」页留言表单收到的线索（2.5.0.0） -->
        <el-tab-pane :label="$t('客户留言')" name="lead">
          <div style="display: flex; gap: 12px; margin-bottom: 12px">
            <el-radio-group v-model="leadStatus" @change="reloadLeads(1)">
              <el-radio-button value="">{{ $t('全部') }}</el-radio-button>
              <el-radio-button value="0">{{ $t('未处理') }}</el-radio-button>
              <el-radio-button value="1">{{ $t('已处理') }}</el-radio-button>
            </el-radio-group>
          </div>
          <el-table :data="leads" v-loading="loading" stripe>
            <el-table-column prop="created_at" :label="$t('时间')" width="150" />
            <el-table-column prop="name" :label="$t('称呼')" width="120" />
            <el-table-column prop="contact" :label="$t('联系方式')" width="190" />
            <el-table-column
              prop="message"
              :label="$t('需求描述')"
              min-width="260"
              show-overflow-tooltip
            />
            <el-table-column :label="$t('跟进备注')" min-width="180">
              <template #default="{ row }">
                <el-input
                  v-model="row.remark"
                  size="small"
                  maxlength="200"
                  :placeholder="$t('写完点右边的按钮保存')"
                />
              </template>
            </el-table-column>
            <el-table-column :label="$t('状态')" width="90">
              <template #default="{ row }">
                <el-tag :type="row.status === 1 ? 'success' : 'warning'">{{
                  row.status === 1 ? $t('已处理') : $t('未处理')
                }}</el-tag>
              </template>
            </el-table-column>
            <el-table-column :label="$t('操作')" width="190" fixed="right">
              <template #default="{ row }">
                <el-button
                  link
                  type="primary"
                  @click="onSaveLead(row, row.status === 1 ? 0 : 1)"
                  >{{
                    row.status === 1 ? $t('改回未处理') : $t('标记已处理')
                  }}</el-button
                >
                <el-button link @click="onSaveLead(row, row.status)">{{
                  $t('存备注')
                }}</el-button>
                <el-button link type="danger" @click="onDelLead(row)">{{
                  $t('删除')
                }}</el-button>
              </template>
            </el-table-column>
          </el-table>
          <el-pagination
            v-model:current-page="leadPage"
            :total="leadTotal"
            :page-size="20"
            layout="total, prev, pager, next"
            style="margin-top: 12px"
            @current-change="reloadLeads"
          />
        </el-tab-pane>

        <el-tab-pane :label="$t('内容板块')" name="block">
          <el-alert
            type="info"
            :closable="false"
            show-icon
            style="margin-bottom: 12px"
          >
            {{
              $t(
                '首屏轮播、快捷入口、数据指标、合作伙伴与各区块标题请到「官网管理 →首页装修」里编辑， 那边是表单，不用手写 JSON。这里保留原始 JSON视图，只用于排查问题或改上面没覆盖到的字段。'
              )
            }}
          </el-alert>
          <el-table :data="blocks" v-loading="loading" stripe>
            <el-table-column prop="name" :label="$t('板块')" width="180" />
            <el-table-column prop="block_key" :label="$t('标识')" width="140" />
            <el-table-column
              prop="title"
              :label="$t('标题')"
              min-width="180"
              show-overflow-tooltip
            />
            <el-table-column :label="$t('状态')" width="90">
              <template #default="{ row }">
                <el-tag
                  :type="row.status === 1 ? 'success' : 'info'"
                  size="small"
                >
                  {{ row.status === 1 ? t('显示') : t('隐藏') }}
                </el-tag>
              </template>
            </el-table-column>
            <el-table-column :label="$t('操作')" width="100" align="right">
              <template #default="{ row }">
                <el-button link type="primary" @click="openBlock(row)">{{
                  $t('编辑')
                }}</el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
      </el-tabs>
    </kit-card>

    <!-- 新增站点配置项 -->
    <el-dialog
      v-model="addConfigVisible"
      :title="$t('新增配置项')"
      width="460px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('配置键')" required>
          <el-input
            v-model="newConfig.config_key"
            :placeholder="$t('如 contact.wechat')"
          />
        </el-form-item>
        <el-form-item :label="$t('显示名')" required>
          <el-input
            v-model="newConfig.label"
            :placeholder="$t('如 客服微信')"
          />
        </el-form-item>
        <el-form-item :label="$t('分组')">
          <el-select v-model="newConfig.config_group">
            <el-option
              v-for="g in CONFIG_GROUPS"
              :key="g.key"
              :label="$t(g.label)"
              :value="g.key"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('控件')">
          <el-select v-model="newConfig.value_type">
            <el-option :label="$t('单行文本')" value="text" />
            <el-option :label="$t('多行文本')" value="textarea" />
            <el-option :label="$t('图片地址')" value="image" />
            <el-option label="JSON" value="json" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="addConfigVisible = false">{{
          $t('取消')
        }}</el-button>
        <el-button type="primary" @click="onAddConfig">{{
          $t('添加')
        }}</el-button>
      </template>
    </el-dialog>

    <!-- 解决方案编辑 -->
    <el-dialog v-model="solutionVisible" :title="$t('解决方案')" width="680px">
      <el-form label-width="90px">
        <el-form-item :label="$t('标识')" required>
          <el-input
            v-model="solutionForm.solution_key"
            :placeholder="$t('如 ecommerce')"
          />
          <div style="font-size: 12px; color: #999; line-height: 1.6">
            会出现在详情页地址里：/solution/标识.html，只用字母、数字和连字符
          </div>
        </el-form-item>
        <el-form-item :label="$t('名称')" required>
          <el-input v-model="solutionForm.name" />
        </el-form-item>
        <el-form-item :label="$t('标题')">
          <el-input v-model="solutionForm.title" />
        </el-form-item>
        <el-form-item :label="$t('描述')">
          <el-input v-model="solutionForm.description" type="textarea" />
        </el-form-item>
        <el-form-item :label="$t('能力点')">
          <el-input
            v-model="pointsText"
            type="textarea"
            :rows="4"
            :placeholder="$t('每行一个')"
          />
          <div style="font-size: 12px; color: #999; line-height: 1.6">
            旧版字段。下面填了「方案优势」就以方案优势为准；没填时官网把这里每行当一条要点显示。
          </div>
        </el-form-item>
        <el-form-item :label="$t('业务痛点')">
          <div style="width: 100%">
            <div
              v-for="(a, i) in solutionPains"
              :key="i"
              style="display: flex; gap: 8px; margin-bottom: 8px"
            >
              <el-input
                v-model="a.title"
                :placeholder="$t('标题，如 大促一来就卡')"
                maxlength="16"
                style="width: 190px"
              />
              <el-input
                v-model="a.desc"
                :placeholder="$t('客户会遇到的具体情况')"
                maxlength="120"
              />
              <el-button link type="danger" @click="solutionPains.splice(i, 1)">{{
                $t('删除')
              }}</el-button>
            </div>
            <el-button
              size="small"
              :disabled="solutionPains.length >= 3"
              @click="solutionPains.push({ title: '', desc: '' })"
              >{{ $t('添加一条（最多 3 条）') }}</el-button
            >
            <div style="font-size: 12px; color: #999; line-height: 1.6">
              显示在方案详情页最上面的「你可能正遇到这些问题」；不填则不显示这一段
            </div>
          </div>
        </el-form-item>
        <el-form-item :label="$t('方案优势')">
          <div style="width: 100%">
            <div
              v-for="(a, i) in solutionAdvs"
              :key="i"
              style="display: flex; gap: 8px; margin-bottom: 8px"
            >
              <el-input
                v-model="a.title"
                :placeholder="$t('标题，如 峰值扛得住')"
                maxlength="16"
                style="width: 190px"
              />
              <el-input
                v-model="a.desc"
                :placeholder="$t('一两句说明')"
                maxlength="120"
              />
              <el-button link type="danger" @click="solutionAdvs.splice(i, 1)">{{
                $t('删除')
              }}</el-button>
            </div>
            <el-button
              size="small"
              :disabled="solutionAdvs.length >= 6"
              @click="solutionAdvs.push({ title: '', desc: '' })"
              >{{ $t('添加一条（最多 6 条）') }}</el-button
            >
          </div>
        </el-form-item>
        <el-form-item :label="$t('推荐商品')">
          <el-select
            v-model="solutionForm.product_ids"
            multiple
            filterable
            :multiple-limit="3"
            :placeholder="$t('最多选 3 个，显示在首页方案卡和详情页的「推荐配置」')"
            style="width: 100%"
          >
            <el-option
              v-for="pr in solutionProducts"
              :key="pr.id"
              :value="pr.id"
              :label="pr.name"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('头图')">
          <ImageField
            v-model="solutionForm.image_url"
            :height="110"
            :placeholder="$t('不传则用内置配图')"
          />
        </el-form-item>
        <el-form-item :label="$t('排序')">
          <el-input-number v-model="solutionForm.sort" :min="0" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="solutionVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="onSaveSolution">{{
          $t('保存')
        }}</el-button>
      </template>
    </el-dialog>

    <!-- 文章编辑 -->
    <el-dialog v-model="articleVisible" :title="$t('文章')" width="720px">
      <!-- 编辑文章前先按编号取全文（正文、封面、带时分的发布时间）；没取到不能保存，免得覆盖原文 -->
      <LoadGateNotice
        v-if="articleEditing"
        :failed="articleGate.failed.value"
        :reason="articleGate.error.value"
        :title="$t('文章全文没取到，不能保存')"
        @retry="loadEditingArticle(articleEditingId)"
      />
      <el-form
        label-width="90px"
        v-loading="articleEditing && articleGate.loading.value"
        :disabled="articleEditing && !articleGate.canSave.value"
      >
        <el-form-item :label="$t('标题')" required>
          <el-input v-model="articleForm.title" />
        </el-form-item>
        <el-form-item :label="$t('分类')">
          <el-input
            v-model="articleForm.category"
            :placeholder="$t('如 产品发布')"
          />
        </el-form-item>
        <el-form-item :label="$t('摘要')">
          <el-input v-model="articleForm.summary" type="textarea" />
        </el-form-item>
        <el-form-item :label="$t('正文')">
          <el-input
            v-model="articleForm.content"
            type="textarea"
            :rows="8"
            :placeholder="
              $t(
                '支持常用 HTML 排版标签（如 <p>、<h3>、<ul> 等），保存时会自动过滤脚本等不安全标签'
              )
            "
          />
        </el-form-item>
        <el-form-item :label="$t('发布日期')">
          <el-input
            v-model="articleForm.published_at"
            :placeholder="$t('YYYY-MM-DD 或 YYYY-MM-DD HH:mm:ss，留空为当前时间')"
          />
        </el-form-item>
        <el-form-item :label="$t('置顶')">
          <el-switch v-model="articleForm.pinned" />
        </el-form-item>
        <el-form-item :label="$t('已发布')">
          <el-switch v-model="articleActive" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="articleVisible = false">{{ $t('取消') }}</el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="articleEditing && !articleGate.canSave.value"
          @click="onSaveArticle"
          >{{ $t('保存') }}</el-button
        >
      </template>
    </el-dialog>

    <!-- 内容块编辑（JSON） -->
    <el-dialog v-model="blockVisible" :title="$t('内容板块')" width="720px">
      <el-form label-width="90px">
        <el-form-item :label="$t('板块')">
          <el-input v-model="blockForm.name" disabled />
        </el-form-item>
        <el-form-item :label="$t('标题')">
          <el-input v-model="blockForm.title" />
        </el-form-item>
        <el-form-item :label="$t('副标题')">
          <el-input v-model="blockForm.subtitle" />
        </el-form-item>
        <el-form-item :label="$t('内容 JSON')">
          <el-input v-model="payloadText" type="textarea" :rows="14" />
          <div v-if="payloadError" style="color: #f56c6c; font-size: 12px">
            {{ payloadError }}
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="blockVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="saving" @click="onSaveBlock">{{
          $t('保存')
        }}</el-button>
      </template>
    </el-dialog>
  </kit-page>
</template>

<script lang="ts" setup>
  import { useI18n } from '#/admin/kit';
  import { ref, reactive, computed, nextTick, onMounted, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import { KitMessage } from '#/admin/kit';
  import LoadGateNotice from '#/admin/load-gate-notice.vue';
  import { createLoadGate } from '#/utils/load-gate';
  import { focusConfigField } from '#/admin/config-focus';
  import { siteConfigHome } from '#/admin/site-config-home';
  import { siteConfigHint } from '#/admin/settings-overview';
  import { adminListProducts } from '@/api/smart/admin-catalog';
  import { ElMessageBox } from 'element-plus';
  import {
    listSiteConfigs,
    saveSiteConfigs,
    listSolutions,
    saveSolution,
    deleteSolution,
    listArticles,
    getArticle,
    saveArticle,
    deleteArticle,
    listBlocks,
    saveBlock,
    type SiteConfigItem,
    type SiteSolution,
    type SiteLead,
    listLeads,
    updateLead,
    deleteLead,
    type SiteArticle,
    type SiteBlock
  } from '@/api/smart/site-cms';
  import ImageField from '@/views/site/design/components/image-field.vue';
  import BrandColorField from './components/brand-color-field.vue';
  import SellingPointsField from './components/selling-points-field.vue';
  import { loadSiteBrand } from '@/utils/site-brand';

  const { t } = useI18n();

  const tab = ref('config');
  const loading = ref(false);
  const saving = ref(false);

  const configs = ref<SiteConfigItem[]>([]);
  const solutions = ref<SiteSolution[]>([]);
  const articles = ref<SiteArticle[]>([]);
  const blocks = ref<SiteBlock[]>([]);

  /* ---------- 客户留言 ---------- */
  const leads = ref<SiteLead[]>([]);
  const leadStatus = ref('');
  const leadPage = ref(1);
  const leadTotal = ref(0);
  async function loadLeads() {
    const res = await listLeads({
      page: leadPage.value,
      limit: 20,
      status: leadStatus.value
    });
    leads.value = (res.list || []).map((x) => ({ ...x, remark: x.remark || '' }));
    leadTotal.value = res.count || 0;
  }
  async function reloadLeads(page?: number) {
    if (page) leadPage.value = page;
    loading.value = true;
    try {
      await loadLeads();
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      loading.value = false;
    }
  }
  async function onSaveLead(row: SiteLead, status: number) {
    try {
      await updateLead(row.id, { status, remark: row.remark || '' });
      KitMessage.success(t('已保存'));
      reloadLeads();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    }
  }
  function onDelLead(row: SiteLead) {
    ElMessageBox.confirm(t('确定删除这条留言吗？'), t('提示'), { type: 'warning' })
      .then(() => deleteLead(row.id))
      .then(() => {
        KitMessage.success(t('已删除'));
        reloadLeads();
      })
      .catch(() => {});
  }

  /* ---------- 加载 ---------- */
  async function reload() {
    loading.value = true;
    try {
      if (tab.value === 'config')
        configs.value = (await listSiteConfigs()).list || [];
      else if (tab.value === 'solution')
        solutions.value = (await listSolutions()).list || [];
      else if (tab.value === 'article')
        articles.value = (await listArticles(1, 50)).list || [];
      else if (tab.value === 'lead') await loadLeads();
      else if (tab.value === 'block')
        blocks.value = (await listBlocks()).list || [];
    } catch (e: any) {
      KitMessage.error(e.message || t('加载失败'));
    } finally {
      loading.value = false;
    }
  }
  watch(tab, reload);
  // 从「设置总览」点「去修改」带着 ?key=配置键 过来：站点信息取到以后把那一项滚到眼前、亮一下。
  // 页面已经开着时再带一个键过来也认（这一页在菜单表里标了 fullPathKey: false，不会重新挂载）
  const route = useRoute();
  const focusByKey = async () => {
    if (!route.query.key || route.path !== '/site/content') return;
    if (tab.value !== 'config') {
      tab.value = 'config';
      await reload();
    }
    await nextTick();
    focusConfigField(route.query.key);
  };
  onMounted(async () => {
    await reload();
    await focusByKey();
  });
  watch(() => route.query.key, focusByKey);

  /* ---------- 站点配置 ---------- */
  /** 后端 config_group 的取值与中文名；未知分组兜底成「其它」，不会被吞掉 */
  const CONFIG_GROUPS = [
    { key: 'basic', label: '基本信息' },
    { key: 'company', label: '公司信息' },
    { key: 'contact', label: '联系方式' },
    { key: 'footer', label: '页脚与备案' },
    { key: 'seo', label: 'SEO' },
    { key: 'features', label: '功能开关' },
    { key: 'console', label: '控制台' }
  ];

  /** 部分配置项下面多一行说明（说清楚显示在哪、留空会怎样） */
  const CONFIG_HINTS: Record<string, string> = {
    'site.slogan': '显示在登录页品牌区。留空则不显示。',
    'site.brand_color':
      '官网、登录页、用户端控制台、管理后台都用这个颜色（2.5.0.0 起官网也跟随）；留空为系统默认蓝。用户在控制台「主题设置」里自己选过颜色的，以用户的为准。独立商店的模板自带配色，不受影响。',
    'login.background':
      '显示在登录页左侧品牌区（手机上是顶部横条），会自动裁切并加深色遮罩；建议 1920×1080 以上、画面主体靠左。不上传则用品牌色渐变。2.4.0 起不再铺满整页。',
    'login.selling_points':
      '最多 3 条，显示在登录页品牌区标语下方。不填则不显示。',
    'features.instance_transfer':
      '客户之间自助转移实例。关掉后不能再发起和接受，已有的记录照常能看；过户记录和强制取消在「资源与实例 › 过户记录」。'
  };

  /** 一项下面的说明：这一页自己写的优先，没有的用「设置总览」里那一句（下单必须实名这几个开关拦什么、不拦什么） */
  const hintOf = (key: string) => CONFIG_HINTS[key] || siteConfigHint(key);

  const configGroups = computed(() => {
    const known = CONFIG_GROUPS.map((g) => ({
      ...g,
      items: [] as SiteConfigItem[]
    }));
    const other = {
      key: 'other',
      label: t('其它'),
      items: [] as SiteConfigItem[]
    };
    configs.value.forEach((c) => {
      // auth 分组有专门的「登录注册设置」页（带开关/下拉），menu 分组由「菜单定制」页维护，
      // 这里不重复显示成文本框。哪一项归哪一页是 admin/site-config-home.ts 定的，「设置总览」也按它指路
      if (siteConfigHome(c.config_group) !== 'content') return;
      const g = known.find((x) => x.key === (c.config_group || 'basic'));
      (g ?? other).items.push(c);
    });
    return [...known, other].filter((g) => g.items.length);
  });

  const addConfigVisible = ref(false);
  const newConfig = reactive<SiteConfigItem>({
    config_key: '',
    config_value: '',
    value_type: 'text',
    config_group: 'basic',
    label: '',
    sort: 900
  });

  function onAddConfig() {
    const key = newConfig.config_key.trim();
    if (!key || !newConfig.label?.trim()) {
      return KitMessage.error(t('配置键与显示名不能为空'));
    }
    if (configs.value.some((c) => c.config_key === key)) {
      return KitMessage.error(t('该配置键已存在'));
    }
    // 只加到表单里，点「保存」才落库——批量保存接口本身就是 upsert
    configs.value.push({ ...newConfig, config_key: key });
    addConfigVisible.value = false;
    Object.assign(newConfig, {
      config_key: '',
      config_value: '',
      value_type: 'text',
      config_group: 'basic',
      label: '',
      sort: 900
    });
  }

  async function onSaveConfigs() {
    saving.value = true;
    try {
      await saveSiteConfigs(configs.value);
      KitMessage.success(t('已保存，官网刷新即生效'));
      // 品牌色、登录页内容在本页面就要生效（品牌色改了整个后台立刻换色）
      loadSiteBrand(true);
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }

  /* ---------- 解决方案 ---------- */
  const solutionVisible = ref(false);
  // 每次打开弹窗整份换成全新的表单对象，不能在旧对象上 Object.assign，
  // 否则先编辑再新增会带着上一条的 id 把老方案覆盖掉（weba3-01）
  const solutionForm = ref<SiteSolution>(emptySolution());
  const pointsText = ref('');
  /** 方案优势（2.5.0.0）与推荐商品的候选列表 */
  const solutionAdvs = ref<{ title: string; desc: string }[]>([]);
  const solutionPains = ref<{ title: string; desc: string }[]>([]);
  const solutionProducts = ref<{ id: number; name: string }[]>([]);
  async function loadSolutionProducts() {
    if (solutionProducts.value.length) return;
    try {
      // 500 是后端分页上限
      const p: any = await adminListProducts({ page: 1, limit: 500 });
      solutionProducts.value = p?.list ?? p ?? [];
    } catch {
      /* 取不到商品不影响编辑其它字段 */
    }
  }

  function emptySolution(): SiteSolution {
    return {
      id: undefined,
      solution_key: '',
      name: '',
      title: '',
      description: '',
      points: [],
      image_url: '',
      advantages: [],
      pains: [],
      product_ids: [],
      sort: 0,
      status: 1
    };
  }
  function openSolution(row?: SiteSolution) {
    solutionForm.value = row
      ? {
          ...emptySolution(),
          id: row.id,
          solution_key: row.solution_key ?? '',
          name: row.name ?? '',
          title: row.title ?? '',
          description: row.description ?? '',
          points: [...(row.points || [])],
          image_url: row.image_url ?? '',
          advantages: (row.advantages || []).map((a) => ({ ...a })),
          pains: (row.pains || []).map((a) => ({ ...a })),
          product_ids: [...(row.product_ids || [])],
          sort: row.sort ?? 0,
          status: row.status ?? 1
        }
      : emptySolution();
    solutionAdvs.value = (row?.advantages || []).map((a) => ({ ...a }));
    solutionPains.value = (row?.pains || []).map((a) => ({ ...a }));
    loadSolutionProducts();
    pointsText.value = (row?.points || []).join('\n');
    solutionVisible.value = true;
  }
  async function onSaveSolution() {
    if (
      !solutionForm.value.solution_key.trim() ||
      !solutionForm.value.name.trim()
    ) {
      return KitMessage.error(t('标识与名称不能为空'));
    }
    saving.value = true;
    try {
      const base = solutionForm.value;
      const payload: SiteSolution = {
        solution_key: base.solution_key,
        name: base.name,
        title: base.title,
        description: base.description,
        image_url: base.image_url,
        product_ids: [...(base.product_ids || [])],
        sort: base.sort,
        status: base.status,
        points: pointsText.value
          .split('\n')
          .map((s) => s.trim())
          .filter(Boolean),
        advantages: solutionAdvs.value
          .map((a) => ({ title: a.title.trim(), desc: a.desc.trim() }))
          .filter((a) => a.title),
        pains: solutionPains.value
          .map((a) => ({ title: a.title.trim(), desc: a.desc.trim() }))
          .filter((a) => a.title)
      };
      if (base.id) payload.id = base.id;
      await saveSolution(payload);
      KitMessage.success(t('已保存'));
      solutionVisible.value = false;
      reload();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }
  function onDelSolution(row: SiteSolution) {
    confirmDelete(t('确定删除方案「{v1}」？', { v1: row.name }), () =>
      deleteSolution(row.id!)
    );
  }

  /* ---------- 文章 ---------- */
  const articleVisible = ref(false);
  // 每次打开弹窗用全新表单对象，绝不复用上一篇残留的 id / 正文 / 封面 / 浏览量（cont-03 + weba3-01）
  const articleForm = ref<SiteArticle>(emptyArticle());
  const articleActive = ref(true);
  const articleEditing = ref(false);
  const articleEditingId = ref(0);
  /** 打开编辑时库里原来有没有正文：用户主动删空时带上 clear_content: true */
  const articleHadContent = ref(false);
  const articleGate = createLoadGate<SiteArticle>({
    onBlocked: (why) =>
      KitMessage.error(why || t('文章全文没取到，不能保存'))
  });

  function emptyArticle(): SiteArticle {
    return {
      id: undefined,
      category: '',
      title: '',
      summary: '',
      content: '',
      cover_url: '',
      published_at: '',
      pinned: false,
      status: 1
    };
  }
  async function loadEditingArticle(id: number) {
    if (!id) return;
    const r = await articleGate.load(() => getArticle(id));
    if (r.status !== 'ok') return;
    const a = r.data;
    articleForm.value = {
      ...emptyArticle(),
      id: a.id,
      category: a.category ?? '',
      title: a.title ?? '',
      summary: a.summary ?? '',
      content: a.content ?? '',
      cover_url: a.cover_url ?? '',
      published_at: a.published_at ?? '',
      pinned: !!a.pinned,
      status: a.status ?? 1
    };
    articleHadContent.value = (a.content ?? '').trim().length > 0;
    articleActive.value = (a.status ?? 1) === 1;
  }
  function openArticle(row?: SiteArticle) {
    articleForm.value = emptyArticle();
    articleHadContent.value = false;
    if (row?.id) {
      articleEditing.value = true;
      articleEditingId.value = row.id;
      articleActive.value = (row.status ?? 1) === 1;
      articleVisible.value = true;
      void loadEditingArticle(row.id);
    } else {
      articleEditing.value = false;
      articleEditingId.value = 0;
      articleGate.reset();
      articleActive.value = true;
      articleVisible.value = true;
    }
  }
  watch(articleVisible, (v) => {
    if (!v) articleGate.reset();
  });
  async function onSaveArticle() {
    if (articleEditing.value && !articleGate.assertReady()) return;
    if (!articleForm.value.title.trim())
      return KitMessage.error(t('标题不能为空'));
    saving.value = true;
    try {
      const f = articleForm.value;
      const payload: SiteArticle = {
        category: f.category,
        title: f.title,
        summary: f.summary,
        content: f.content,
        published_at: f.published_at,
        pinned: f.pinned,
        status: articleActive.value ? 1 : 0
      };
      if (articleEditing.value && f.id) {
        payload.id = f.id;
        if (f.cover_url) payload.cover_url = f.cover_url;
        if (articleHadContent.value && !(f.content ?? '').trim()) {
          payload.clear_content = true;
        }
      }
      await saveArticle(payload);
      KitMessage.success(t('已保存'));
      articleVisible.value = false;
      reload();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }
  function onDelArticle(row: SiteArticle) {
    confirmDelete(t('确定删除文章「{v1}」？', { v1: row.title }), () =>
      deleteArticle(row.id!)
    );
  }

  /* ---------- 内容块 ---------- */
  const blockVisible = ref(false);
  const blockForm = reactive<SiteBlock>({
    block_key: '',
    name: '',
    title: '',
    subtitle: '',
    payload: {},
    scope: 'home',
    sort: 0,
    status: 1
  });
  const payloadText = ref('');
  const payloadError = ref('');

  function openBlock(row: SiteBlock) {
    Object.assign(blockForm, { ...row });
    payloadText.value = JSON.stringify(row.payload ?? {}, null, 2);
    payloadError.value = '';
    blockVisible.value = true;
  }
  async function onSaveBlock() {
    // JSON 先校验再提交：让用户在原地看到语法错误，而不是提交后被后端拒绝
    let payload: any;
    try {
      payload = JSON.parse(payloadText.value || '{}');
      payloadError.value = '';
    } catch (e: any) {
      payloadError.value = 'JSON 格式错误：' + e.message;
      return;
    }
    saving.value = true;
    try {
      await saveBlock({ ...blockForm, payload });
      KitMessage.success(t('已保存'));
      blockVisible.value = false;
      reload();
    } catch (e: any) {
      KitMessage.error(e.message || t('保存失败'));
    } finally {
      saving.value = false;
    }
  }

  /* ---------- 公共 ---------- */
  function confirmDelete(text: string, fn: () => Promise<any>) {
    ElMessageBox.confirm(text, '删除确认', { type: 'warning' })
      .then(async () => {
        try {
          await fn();
          KitMessage.success(t('已删除'));
          reload();
        } catch (e: any) {
          KitMessage.error(e.message || t('删除失败'));
        }
      })
      .catch(() => {});
  }
</script>

<style lang="scss" scoped>
  // 配置分组：两栏；每组是一个带标题的边框块（客户端详情页的 .tb-blk）
  .cfg-groups {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 12px;
    align-items: start;
  }

  .cfg-groups .tb-blk {
    margin-bottom: 0;
  }

  .cfg-pad {
    padding: 16px 16px 0;
  }

  // 显示名长的（「强制实名（全站默认，可在可用区覆盖）」这三个全站默认开关）会折成两三行：
  // 标签按内容长高，不然折下来的字压在下一项上。2.6.0.1 起这些开关只在这一页改，要看得清
  .cfg-pad :deep(.el-form-item__label) {
    height: auto;
    min-height: 32px;
    padding-top: 6px;
    padding-bottom: 6px;
    line-height: 20px;
    overflow-wrap: anywhere;
    white-space: normal;
  }

  .cfg-foot {
    margin: 16px 0 0;
  }

  .config-key {
    width: 100%;
    margin-top: 2px;
    font-family: ui-monospace, 'SF Mono', Menlo, monospace;
    font-size: 12px;
    line-height: 1.6;
    color: #9aa0ad;
  }

  @media (width <= 1100px) {
    .cfg-groups {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  .config-hint {
    width: 100%;
    margin-top: 2px;
    font-size: 12px;
    line-height: 1.6;
    color: #6a7181;

    &.is-warn {
      color: var(--el-color-warning);
    }
  }
</style>
