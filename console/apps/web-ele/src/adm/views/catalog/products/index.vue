<!-- 商品管理（管理端） -->
<template>
  <kit-page :flex-table="true">
    <template #actions>
      <!-- 需求表 #3：从上游批量导入（魔方 V10、老财务），按权限点显示 -->
      <el-button v-if="canBatchImport" @click="openBatchImport">{{
        $t('从上游批量导入')
      }}</el-button>
      <el-button @click="openEdit()">{{ $t('新建商品') }}</el-button>
      <el-button type="success" @click="quickVisible = true">{{
        $t('快速新建')
      }}</el-button>
    </template>
    <div class="prod-layout">
      <!-- 左：分类树 -->
      <kit-card class="prod-cat" :body-style="{ padding: '6px 4px' }">
        <div class="prod-cat-title">{{ $t('商品分类') }}</div>
        <el-scrollbar class="prod-cat-scroll">
          <el-tree
            :data="treeData"
            node-key="id"
            :props="{ label: 'name', children: 'children' }"
            :current-node-key="currentCat"
            :expand-on-click-node="false"
            default-expand-all
            highlight-current
            @node-click="onCatClick"
          />
        </el-scrollbar>
        <!-- 分类多的时候分页（只在前端分，接口一次给全）：一页 10 个一级分类，「全部商品」每页都在 -->
        <el-pagination
          v-if="categories.length > CAT_PAGE_SIZE"
          v-model:current-page="catPage"
          class="prod-cat-pager"
          size="small"
          layout="prev, pager, next"
          :page-size="CAT_PAGE_SIZE"
          :pager-count="5"
          :total="categories.length"
        />
        <div v-if="categories.length > CAT_PAGE_SIZE" class="prod-cat-total">
          {{ t('共 {v1} 个', { v1: categories.length }) }}
        </div>
        <!-- 2.6.0.0 加的三样放在分类树下面，不占筛选栏（待定单 #24：1440 宽时筛选栏一行排得下） -->
        <div v-if="sources.length || canDeleted" class="prod-cat-more">
          <!-- 需求表 #16：按上游来源（对接平台 + 接入点）筛，批量导入的那批能一次筛出来 -->
          <el-select
            v-if="sources.length"
            v-model="where.source"
            :placeholder="$t('上游来源')"
            clearable
            filterable
            @change="onSourceChange"
          >
            <el-option
              v-for="s in sources"
              :key="sourceKey(s)"
              :label="sourceLabel(s, t)"
              :value="sourceKey(s)"
            />
          </el-select>
          <el-select
            v-if="sourceBatches.length"
            v-model="where.batch"
            :placeholder="$t('导入批次')"
            clearable
            @change="reload"
          >
            <el-option
              v-for="b in sourceBatches"
              :key="b.batch"
              :label="batchLabel(b, t)"
              :value="b.batch"
            />
          </el-select>
          <!-- 需求表 #13：删掉的商品在这里找回来（要「商品-已删除列表」权限点） -->
          <el-button
            v-if="canDeleted"
            class="prod-cat-deleted"
            text
            @click="deletedVisible = true"
            >{{ $t('已删除商品') }}</el-button
          >
        </div>
      </kit-card>

      <!-- 右：商品列表 -->
      <kit-card
        class="prod-main"
        :class="{ 'is-picking': picking }"
        :body-style="{ paddingTop: '8px' }"
        :flex-table="true"
      >
        <!-- 渠道插件升级后要重新同步的商品（老财务数量型配置项）：提示 + 一键同步 -->
        <UpstreamResyncBanner @synced="reload" />
        <kit-pro-table
          ref="tableRef"
          row-key="id"
          :columns="columns"
          :datasource="datasource"
          :show-overflow-tooltip="true"
          :tools="['size', 'maximized']"
          :pagination="{ pageSize: 20 }"
          cache-key="AdminProductsTable"
          @selection-change="onSelection"
          @done="onLoaded"
        >
          <template #tabs>
            <kit-status-tabs
              v-model="where.status"
              :options="PRODUCT_STATUS"
              @change="reload"
            />
          </template>
          <template #toolbar>
            <el-space wrap>
              <span v-if="currentCatName" class="prod-cur-cat"
                >分类：{{ currentCatName }}</span
              >
              <el-input
                v-model="where.name"
                :placeholder="$t('商品名称')"
                clearable
                style="width: 180px"
                @keyup.enter="reload"
                @clear="reload"
              />
              <el-button type="primary" @click="reload">{{
                $t('查询')
              }}</el-button>
              <!-- 需求表 #16：批量上架 / 下架 / 删除。勾了商品才出现（待定单 #24）：这一行换成批量操作条，
                   筛选条件和页面按钮先收起来（样式见 .is-picking），取消勾选就换回来 -->
              <div v-if="picking" class="prod-batch">
                <span class="prod-picked">{{
                  pickedAll
                    ? t('已选中筛选出的全部 {v1} 个商品', {
                        v1: pickedAll.length
                      })
                    : t('已选 {v1} 个', { v1: picked.length })
                }}</span>
                <el-button
                  v-if="canBatchStatus"
                  :disabled="!!batchBusy"
                  :loading="batchBusy === 'online'"
                  @click="doBatch('online')"
                  >{{ $t('批量上架') }}</el-button
                >
                <el-button
                  v-if="canBatchStatus"
                  :disabled="!!batchBusy"
                  :loading="batchBusy === 'offline'"
                  @click="doBatch('offline')"
                  >{{ $t('批量下架') }}</el-button
                >
                <el-button
                  v-if="canBatchDelete"
                  type="danger"
                  plain
                  :disabled="!!batchBusy"
                  :loading="batchBusy === 'delete'"
                  @click="doBatch('delete')"
                  >{{ $t('批量删除') }}</el-button
                >
                <span class="prod-picked">
                  <!-- 这一页全勾上了、筛出来的不止这一页：能一次把筛出来的全选上 -->
                  <el-link
                    v-if="!pickedAll && canPickAll"
                    type="primary"
                    :underline="false"
                    :disabled="pickingAll"
                    @click="pickAll"
                    >{{
                      t('选中筛选出的全部 {v1} 个', { v1: listTotal })
                    }}</el-link
                  >
                  <el-link
                    type="primary"
                    :underline="false"
                    @click="clearPicked"
                    >{{ $t('取消选择') }}</el-link
                  >
                </span>
              </div>
            </el-space>
          </template>
          <!-- 需求表 #15：在用台数，点了去实例列表看是哪些 -->
          <template #inuse="{ row }">
            <template v-if="inUseOf(row) > 0">
              <router-link
                v-if="canInstances"
                class="prod-link prod-inuse"
                :title="$t('查看这个商品在用的实例')"
                :to="instancesOfProduct(row.id)"
                >{{ inUseOf(row) }}</router-link
              >
              <b v-else class="prod-inuse">{{ inUseOf(row) }}</b>
            </template>
            <span v-else class="prod-inuse-none">0</span>
          </template>
          <template #status="{ row }">
            <el-tag
              size="small"
              :type="(PRODUCT_STATUS[row.status]?.type as any) || 'info'"
            >
              {{
                PRODUCT_STATUS[row.status]?.text ||
                t('未知({v1})', { v1: row.status })
              }}
            </el-tag>
          </template>
          <template #name="{ row }">
            <span>{{ row.name }}</span>
            <el-tag
              v-if="isFollowProduct(row)"
              size="small"
              type="success"
              style="margin-left: 6px"
              >{{ $t('跟随上游') }}</el-tag
            >
          </template>
          <template #action="{ row }">
            <el-link type="primary" :underline="false" @click="openEdit(row)">{{
              $t('编辑')
            }}</el-link>
            <el-divider direction="vertical" />
            <router-link
              class="prod-link"
              :to="'/catalog/products/' + row.id + '/pricing'"
              >{{ $t('计价') }}</router-link
            >
            <el-divider direction="vertical" />
            <router-link
              class="prod-link"
              :to="'/catalog/products/' + row.id + '/specs'"
              >{{ $t('规格') }}</router-link
            >
            <el-divider direction="vertical" />
            <template v-if="isFollowProduct(row)">
              <el-link
                type="primary"
                :underline="false"
                :disabled="syncingSpecs === row.id"
                @click="doResync(row)"
                >{{ $t('同步上游') }}</el-link
              >
              <el-divider direction="vertical" />
            </template>
            <template v-else-if="isUpstreamProduct(row)">
              <el-link
                type="primary"
                :underline="false"
                :disabled="syncingSpecs === row.id"
                @click="doSyncSpecs(row)"
                >{{ $t('同步上游规格') }}</el-link
              >
              <el-divider direction="vertical" />
            </template>
            <!-- 次要操作收进「更多」：一行塞八个链接会被表格截掉，内测客户找不到「删除」 -->
            <el-dropdown @command="(cmd: string) => onRowCommand(cmd, row)">
              <el-link type="primary" :underline="false">{{
                $t('更多')
              }}</el-link>
              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="addons">{{
                    $t('增值服务')
                  }}</el-dropdown-item>
                  <!-- 第三步一期：勾这个商品能卖哪些线路（直接打开编辑弹窗的「可售范围」页签） -->
                  <el-dropdown-item v-if="canScope" command="routes">{{
                    $t('可售范围')
                  }}</el-dropdown-item>
                  <el-dropdown-item
                    v-if="isFollowProduct(row)"
                    command="markup"
                    >{{ $t('加价规则') }}</el-dropdown-item
                  >
                  <el-dropdown-item command="clone">{{
                    $t('复制')
                  }}</el-dropdown-item>
                  <el-dropdown-item command="delete" divided>
                    <span style="color: var(--el-color-danger)">{{
                      $t('删除')
                    }}</span>
                  </el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </template>
        </kit-pro-table>
      </kit-card>
    </div>

    <kit-modal
      v-model="editVisible"
      :title="form.id ? t('编辑商品') + ' · ' + form.name : t('新建商品')"
      :width="editTab === 'scope' ? 'min(1080px, 96vw)' : '560px'"
    >
      <!-- 已有商品多一个「可售范围」页签（第三步一期，勾能卖的线路）；新建商品只有基本信息，不显示页签头 -->
      <el-tabs
        v-model="editTab"
        class="prod-edit-tabs"
        :class="{ 'prod-edit-tabs--single': !scopeTabShown }"
      >
        <el-tab-pane :label="$t('基本信息')" name="basic">
      <el-form ref="formRef" :model="form" :rules="rules" label-width="100px">
        <el-form-item :label="$t('商品名称')" prop="name"
          ><el-input v-model="form.name"
        /></el-form-item>
        <el-form-item :label="$t('商品编码')"
          ><el-input
            v-model="form.code"
            :disabled="!!form.id"
            :placeholder="$t('留空自动生成')"
        /></el-form-item>
        <el-form-item :label="$t('分类')" prop="category_id">
          <CategorySelect v-model="form.category_id" :data="categories" />
        </el-form-item>
        <el-form-item :label="$t('资源类型')" prop="resource_type_id">
          <el-select v-model="form.resource_type_id" style="width: 100%">
            <el-option
              v-for="r in resourceTypes"
              :key="r.id"
              :label="r.name"
              :value="r.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('计费类型')" prop="billing_type">
          <el-radio-group v-model="form.billing_type">
            <el-radio-button :value="1">{{ $t('包周期') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('按量') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('一次性') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('状态')">
          <el-radio-group v-model="form.status">
            <el-radio-button :value="1">{{ $t('上架') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('下架') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('草稿') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('描述')"
          ><el-input v-model="form.description" type="textarea" :rows="2"
        /></el-form-item>
        <!-- 实名要求（需求表 #12）：跟随全站 / 必须实名 / 不需要。不走商品保存接口，商品存好后单独存（见 submit） -->
        <component
          :is="ProductRealname"
          v-if="ProductRealname"
          ref="realnameRef"
          :product-id="form.id"
          :open-seq="editOpenSeq"
        />

        <!-- 资源类型、开通器列表没取到：开通参数是什么样不知道，这一块先不画，写明后果、给重试。
             这时保存不带开通参数（后端没带就整个不动），不会把区域、节点交成空的 -->
        <el-alert
          v-if="optionsGate.failed.value"
          data-provision-failed
          class="prod-provision-failed"
          type="error"
          :closable="false"
          show-icon
        >
          <template #title>
            <span>{{ $t('开通参数没取到') }}</span>
            <el-button
              link
              type="primary"
              style="margin-left: 8px; vertical-align: baseline"
              @click="reloadOptions"
              >{{ $t('重试') }}</el-button
            >
          </template>
          <div>{{ optionsGate.error.value }}</div>
          <div>
            {{
              form.id
                ? $t(
                    '现在保存不会改动这个商品的开通参数（区域、节点、固定配置都保持原样）；要改开通参数、换资源类型，请先点重试。'
                  )
                : $t('取到之前不能新建商品，请先点重试。')
            }}
          </div>
        </el-alert>
        <kit-text
          v-else-if="!optionsUsable"
          type="placeholder"
          size="sm"
          style="display: block"
          >{{ $t('正在取开通参数…') }}</kit-text
        >
        <!-- 开通参数：按资源类型绑定的 provisioner 动态渲染（组件与快速新建向导共用） -->
        <ProvisionParams
          ref="ppRef"
          :resource-type-id="form.resource_type_id"
          :resource-types="resourceTypes"
          :provisioners="provisioners"
          :params="provisionParams"
          :saved="savedParams"
          :saved-resource-type-id="savedResourceTypeId"
          :ready="optionsUsable"
        />
      </el-form>
        </el-tab-pane>
        <el-tab-pane
          v-if="scopeTabShown"
          :label="$t('可售范围')"
          name="scope"
          lazy
        >
          <ProductScope :product-id="form.id" :open-seq="editOpenSeq" />
        </el-tab-pane>
      </el-tabs>
      <template #footer>
        <template v-if="editTab === 'basic'">
          <el-button @click="editVisible = false">{{ $t('取消') }}</el-button>
          <el-button type="primary" :loading="saving" @click="submit">{{
            $t('保存')
          }}</el-button>
        </template>
        <el-button v-else @click="editVisible = false">{{
          $t('关闭')
        }}</el-button>
      </template>
    </kit-modal>
    <!-- 同步上游规格的结果：按成本价补的、先没放开的、低于成本的、写重的，逐项列出来 -->
    <kit-modal
      v-model="syncResultVisible"
      :title="$t('同步上游规格') + ' — ' + (syncResultRow?.name || '')"
      width="min(820px, 96vw)"
    >
      <SyncSpecsResult
        v-if="syncResultRow"
        :product-id="syncResultRow.id"
        :result="syncResult"
        :retrying="syncingSpecs === syncResultRow.id"
        show-retry
        @retry="runSyncSpecs(syncResultRow)"
      />
      <template #footer>
        <el-button type="primary" @click="syncResultVisible = false">{{
          $t('知道了')
        }}</el-button>
      </template>
    </kit-modal>
    <!-- 快速新建向导：一个弹窗走完 分类/资源类型 → 商品 → 开通参数 → 定价 → 规格 -->
    <!-- 跟随上游：改加价规则 / 转自定价 -->
    <kit-modal
      v-model="markupVisible"
      :title="$t('加价规则') + ' — ' + (markupRow?.name || '')"
      width="560px"
    >
      <el-form label-width="90px">
        <el-form-item :label="$t('定价基准')">
          <el-radio-group v-model="markupForm.basis">
            <el-radio value="cost">{{ $t('成本价（进货价）') }}</el-radio>
            <el-radio value="standard">{{
              $t('上游标准价（官网价）')
            }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('加价方式')">
          <el-radio-group v-model="markupForm.type">
            <el-radio value="fixed">{{ $t('固定加价') }}</el-radio>
            <el-radio value="percent">{{ $t('比例加价') }}</el-radio>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('数值')">
          <el-input v-model="markupForm.value" style="width: 160px">
            <template #append>{{
              markupForm.type === 'percent' ? '%' : currencyState.base
            }}</template>
          </el-input>
        </el-form-item>
        <el-form-item :label="$t('取整')">
          <el-select v-model="markupForm.rounding" style="width: 160px">
            <el-option value="cent" :label="$t('保留两位小数')" />
            <el-option value="dime_up" :label="$t('向上取到 0.1')" />
            <el-option value="yuan_up" :label="$t('向上取到整数')" />
          </el-select>
        </el-form-item>
        <kit-text type="placeholder" size="xs">
          {{
            $t(
              '固定加价只加在每个周期的整机价上；比例加价整机价和每个档位的差价都加。保存后按上次同步到的上游价重算，不会去打上游。'
            )
          }}
          <template v-if="markupForm.basis === 'standard'">
            {{
              $t(
                '按上游标准价定价时数值可以是负数表示折扣（如 -10 = 标准价九折）；若上游这次没给标准价会保存失败，先点「同步上游」重新拉一次价。'
              )
            }}
          </template>
        </kit-text>
      </el-form>
      <template #footer>
        <el-popconfirm
          :title="
            $t('转成自定价后价格保留，但不再跟随上游变动，也不能转回来。确定？')
          "
          @confirm="doFollowOff"
        >
          <template #reference>
            <el-button style="float: left" :loading="followOffLoading">{{
              $t('转为自定价')
            }}</el-button>
          </template>
        </el-popconfirm>
        <el-button @click="markupVisible = false">{{ $t('取消') }}</el-button>
        <el-button type="primary" :loading="markupSaving" @click="saveMarkup">{{
          $t('保存并重算')
        }}</el-button>
      </template>
    </kit-modal>
    <QuickCreate
      v-model="quickVisible"
      :categories="categoryFlat"
      :resource-types="resourceTypes"
      :provisioners="provisioners"
      @created="onQuickCreated"
    />
    <!-- 增值服务管理 -->
    <kit-modal
      v-model="addonVisible"
      :title="t('增值服务 - {v1}', { v1: addonProduct?.name || '' })"
      width="640px"
    >
      <el-alert
        type="info"
        :closable="false"
        style="margin-bottom: 10px"
        :title="
          $t(
            '客户下单时可勾选；随周期项按购买周期数计费，一次性项只收一次；必选项自动计入价格'
          )
        "
      />
      <el-space style="margin-bottom: 10px" wrap>
        <el-input
          v-model="addonForm.name"
          :placeholder="$t('名称')"
          style="width: 150px"
          size="small"
        />
        <el-input
          v-model="addonForm.price"
          :placeholder="$t('价格')"
          style="width: 100px"
          size="small"
        />
        <el-select
          v-model="addonForm.billing_type"
          style="width: 120px"
          size="small"
        >
          <el-option :label="$t('随周期')" :value="1" />
          <el-option :label="$t('一次性')" :value="3" />
        </el-select>
        <el-checkbox v-model="addonForm.required">{{ $t('必选') }}</el-checkbox>
        <el-button
          type="primary"
          size="small"
          :disabled="!addonForm.name.trim() || !addonForm.price"
          @click="saveAddon"
        >
          {{ addonForm.id ? t('保存') : t('添加') }}
        </el-button>
        <el-button v-if="addonForm.id" size="small" @click="resetAddonForm">{{
          $t('取消编辑')
        }}</el-button>
      </el-space>
      <el-table :data="addons" size="small" border>
        <template #empty>
          <el-empty
            :image-size="60"
            :description="$t('该商品还没有增值服务，在上方填写后点“添加”')"
          />
        </template>
        <el-table-column
          prop="name"
          :label="$t('名称')"
          min-width="140"
          show-overflow-tooltip
        />
        <el-table-column
          :label="$t('价格')"
          width="100"
          align="right"
          class-name="num-cell"
        >
          <template #default="{ row }"
            >{{ curSymbol }}{{ fmtMoney(row.price) }}</template
          >
        </el-table-column>
        <el-table-column :label="$t('计费')" width="90" align="center">
          <template #default="{ row }">{{
            row.billing_type === 3 ? t('一次性') : t('随周期')
          }}</template>
        </el-table-column>
        <el-table-column :label="$t('必选')" width="70" align="center">
          <template #default="{ row }"
            ><el-tag v-if="row.required" size="small" type="warning">{{
              $t('必选')
            }}</el-tag
            ><span v-else>-</span></template
          >
        </el-table-column>
        <el-table-column :label="$t('状态')" width="80" align="center">
          <template #default="{ row }">
            <el-switch
              :model-value="row.status === 1"
              @change="(v: any) => toggleAddon(row, !!v)"
            />
          </template>
        </el-table-column>
        <el-table-column :label="$t('操作')" width="110" align="center">
          <template #default="{ row }">
            <el-link
              type="primary"
              :underline="false"
              @click="editAddon(row)"
              >{{ $t('编辑') }}</el-link
            >
            <el-divider direction="vertical" />
            <el-popconfirm
              :title="$t('确认删除？')"
              @confirm="removeAddon(row)"
            >
              <template #reference
                ><el-link type="danger" :underline="false">{{
                  $t('删除')
                }}</el-link></template
              >
            </el-popconfirm>
          </template>
        </el-table-column>
      </el-table>
    </kit-modal>
    <!-- 需求表 #13：已删除商品的列表和恢复 -->
    <ProductDeleted
      v-model="deletedVisible"
      :can-restore="canRestore"
      :can-see-instances="canInstances"
      @restored="onRestored"
    />
    <!-- 需求表 #16：批量操作有跳过的时，列出跳过了哪些、为什么 -->
    <ProductBatchResult
      v-model="batchResultVisible"
      :kind="batchKind"
      :result="batchResult"
      :busy="batchBusy === 'offline'"
      :can-offline="canBatchStatus"
      :can-see-instances="canInstances"
      @offline="offlineSkipped"
    />
  </kit-page>
</template>

<script setup lang="ts">
  import { curSymbol, currencyState, loadCurrencies } from '@/utils/currency';
  import { escapeHtml } from '@/utils/markdown';
  loadCurrencies();
  import {
    ref,
    reactive,
    computed,
    defineAsyncComponent,
    onMounted,
    onActivated,
    nextTick
  } from 'vue';
  import type { Component } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import { hasPermission, useI18n } from '#/admin/kit';
  import { productListFilter } from '#/admin/product-list-filter';
  import {
    UPSTREAM_BATCH_PATH,
    upstreamBatchEntryShown
  } from '#/admin/upstream-batch-entry';
  import ProductScope from '#/views/admin/delivery/parts/product-scope.vue';
  // 2.6.0.0（需求表 #13–#16）：已删除商品、批量操作的结果两个弹窗，和它们背后的算法、接口
  import ProductBatchResult from '#/views/admin/catalog/parts/product-batch-result.vue';
  import ProductDeleted from '#/views/admin/catalog/parts/product-deleted.vue';
  import {
    BATCH_STATUS,
    batchLabel,
    batchSummary,
    collectAllProducts,
    deleteBlocked,
    filterableSources,
    INSTANCES_AUTHORITY,
    instancesOfProduct,
    inUseOf,
    pickedOf,
    sourceFilter,
    sourceKey,
    sourceLabel,
    type BatchKind,
    type PickedProduct
  } from '#/admin/product-ops';
  import { splitMarkupWarnings } from '#/admin/follow-markup';
  import {
    batchDeleteProducts,
    batchSetProductStatus,
    deleteProduct,
    listUpstreamSources,
    PRODUCT_PERMS,
    ProductInUseError,
    type BatchResult,
    type UpstreamSource
  } from '#/api/admin-products';
  // 这两个符号一直被用但从来没 import 过（TS 之前没检查到这个文件）
  import { KitMessage } from '#/admin/kit';
  import { ElMessageBox } from 'element-plus';
  import type { FormInstance, FormRules } from 'element-plus';
  import type {
    Columns,
    DatasourceFunction
  } from '#/admin/kit';
  import {
    adminListProducts,
    adminCreateProduct,
    adminUpdateProduct,
    adminCloneProduct,
    adminSyncUpstreamSpecs,
    adminResyncUpstream,
    adminSetProductMarkup,
    adminFollowOff,
    type MarkupRule,
    adminListCategories,
    categoryPathList,
    type AdminCategoryNode,
    adminListResourceTypes,
    PRODUCT_STATUS,
    adminListAddons,
    adminSaveAddon,
    adminDeleteAddon
  } from '@/api/smart/admin-catalog';
  import { listPlugins, type PluginItem } from '@/api/smart/admin-system';
  import { createLoadGate } from '#/utils/load-gate';
  import {
    buildSyncSpecsView,
    type SyncSpecsResult as SyncSpecsData
  } from '#/admin/sync-specs-result';
  import SyncSpecsResult from '#/views/admin/catalog/parts/sync-specs-result.vue';
  import ProvisionParams from './components/provision-params.vue';
  import QuickCreate from './components/quick-create.vue';
  import UpstreamResyncBanner from './components/upstream-resync-banner.vue';
  import {
    CAT_PAGE_SIZE,
    catPageOf,
    catPageSlice,
    clampCatPage
  } from '#/admin/product-cat-page';
  import CategorySelect from '@/views/catalog/categories/components/category-select.vue';
  import { fmtTime, fmtMoney } from '@/api/smart/finance';

  defineOptions({ name: 'AdminProducts' });

  const { t } = useI18n();

  const tableRef = ref<any>(null);
  const formRef = ref<FormInstance>();
  const where = reactive<{
    name?: string;
    status?: number;
    category_id?: number;
    /** 选中的上游来源（sourceKey：对接平台 + 接入点）和它下面的一批批量导入 */
    source?: string;
    batch?: string;
  }>({});
  const editVisible = ref(false);
  /** 编辑弹窗第几次打开：弹窗关掉不销毁内容，「可售范围」页签靠它在每次打开时重新取 */
  const editOpenSeq = ref(0);
  const saving = ref(false);
  /** 编辑弹窗的页签：基本信息 / 可售范围（第三步一期） */
  const editTab = ref<'basic' | 'scope'>('basic');
  const canScope = hasPermission('admin:products::routes:get');
  const scopeTabShown = computed(() => !!form.id && canScope);
  /**
   * 商品的「实名要求」（需求表 #12）：一项单独的设置，放在 views/admin/catalog/parts/product-realname.vue。
   * 这里按 glob 取，文件不在就不出这一项。
   */
  const realnameFiles = import.meta.glob(
    '../../../../views/admin/catalog/parts/product-realname.vue'
  );
  const realnameFile = Object.values(realnameFiles)[0];
  const ProductRealname: Component | null = realnameFile
    ? defineAsyncComponent(realnameFile as any)
    : null;
  const realnameRef = ref<any>(null);
  const categories = ref<AdminCategoryNode[]>([]); // 分类树（一级带 children，最多两级）

  // 左侧树数据：置顶“全部商品”虚拟根 + 分类树（分类多了分页，一页 10 个一级分类，见 admin/product-cat-page.ts）
  const catPage = ref(1);
  const treeData = computed(() => [
    { id: 0, name: t('全部商品'), children: [] },
    ...catPageSlice(categories.value, catPage.value)
  ]);
  const currentCat = ref<number>(0);
  // 分类拉回来以后：第一次（或带着筛选链过来时）翻到选中的分类那一页；
  // 平时只把页码收回范围里（去分类页删了几个再回来，停着的那一页可能没有了），不把管理员自己翻的页冲掉
  let catLocate = true;
  const syncCatPage = () => {
    if (catLocate && categories.value.length > 0) {
      catLocate = false;
      const p = catPageOf(categories.value, currentCat.value);
      if (p) {
        catPage.value = p;
        return;
      }
    }
    catPage.value = clampCatPage(catPage.value, categories.value.length);
  };
  // 扁平化分类树（子分类名称为「父 / 子」），供快速创建的下拉与当前分类提示
  const categoryFlat = computed(() => categoryPathList(categories.value));
  const currentCatName = computed(() =>
    currentCat.value
      ? categoryFlat.value.find((c) => c.id === currentCat.value)?.name || ''
      : ''
  );
  // 点击分类节点：过滤右侧商品（“全部商品” id=0 → 清空过滤）。
  // 点一级分类时后端连子分类的商品一起返回，看到的是整组
  const onCatClick = (node: any) => {
    currentCat.value = node.id;
    where.category_id = node.id > 0 ? node.id : undefined;
    reload();
  };
  /**
   * 从别处带着筛选链过来（批量导入的结果页点一个商品、点「去商品列表」）：地址上的 ?category_id=、?name=
   * 直接筛好，左边的分类树也选中那个分类。同一组筛选只套一次：页签切走再切回来时，不把管理员后来自己改的筛选冲掉。
   */
  const route = useRoute();
  let appliedFilter = '';
  const applyRouteFilter = () => {
    const f = productListFilter(route.query);
    if (!f || f.key === appliedFilter) return false;
    appliedFilter = f.key;
    currentCat.value = f.category_id ?? 0;
    where.category_id = f.category_id;
    where.name = f.name;
    catLocate = true;
    syncCatPage();
    return true;
  };
  // 表格挂上去就会取第一页：筛选要在那之前定好
  applyRouteFilter();
  const resourceTypes = ref<any[]>([]);

  const form = reactive<any>({
    id: 0,
    name: '',
    code: '',
    category_id: undefined,
    resource_type_id: undefined,
    billing_type: 1,
    status: 3,
    description: ''
  });

  // 开通器与商品级开通参数
  const provisioners = ref<PluginItem[]>([]);
  /**
   * 资源类型和开通器列表「取到没有」。开通参数有哪些项是从这两个列表算出来的：
   * 没取到就不知道字段表，这时把开通参数交上去只会是空的，后端当成「全清空」，区域、节点就没了。
   * 取失败的原因放出来（弹窗里显示、给重试），只认最后一次的回包。
   */
  const optionsGate = createLoadGate<{
    types: any[];
    plugins: PluginItem[];
  }>();
  /**
   * 手里有没有能用的列表：取到过、之后没有取失败。每次打开弹窗都会重新取一遍，
   * 重取的那一小会儿先按上一次的用（这两个列表很少变），免得开通参数每次打开都闪一下；重取失败就不能用了。
   */
  const optionsUsable = ref(false);

  // 增值服务
  const addonVisible = ref(false);
  const addonProduct = ref<any>(null);
  const addons = ref<any[]>([]);
  const addonForm = reactive<any>({
    id: 0,
    name: '',
    price: '',
    billing_type: 1,
    required: false
  });
  const resetAddonForm = () =>
    Object.assign(addonForm, {
      id: 0,
      name: '',
      price: '',
      billing_type: 1,
      required: false
    });
  const loadAddons = async () => {
    if (!addonProduct.value) return;
    addons.value = await adminListAddons(addonProduct.value.id);
  };
  const openAddons = async (row: any) => {
    addonProduct.value = row;
    resetAddonForm();
    addonVisible.value = true;
    loadAddons();
  };
  const saveAddon = () => {
    adminSaveAddon({
      id: addonForm.id || undefined,
      product_id: addonProduct.value?.id,
      name: addonForm.name,
      price: addonForm.price,
      billing_type: addonForm.billing_type,
      required: addonForm.required
    })
      .then(() => {
        KitMessage.success(t('已保存'));
        resetAddonForm();
        loadAddons();
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };
  const editAddon = (row: any) =>
    Object.assign(addonForm, {
      id: row.id,
      name: row.name,
      price: row.price,
      billing_type: row.billing_type,
      required: row.required
    });
  const toggleAddon = (row: any, on: boolean) =>
    adminSaveAddon({
      id: row.id,
      name: row.name,
      price: row.price,
      billing_type: row.billing_type,
      required: row.required,
      status: on ? 1 : 2
    })
      .then(loadAddons)
      .catch((e: Error) => KitMessage.error(e.message));
  const removeAddon = (row: any) =>
    adminDeleteAddon(row.id)
      .then(loadAddons)
      .catch((e: Error) => KitMessage.error(e.message));
  const provisionParams = reactive<Record<string, string>>({});
  const ppRef = ref<any>(null);
  /** 打开弹窗那一刻库里的开通参数（原样）和资源类型：开通参数组件靠它认出固定配置、换没换资源类型 */
  const savedParams = ref<Record<string, unknown>>({});
  const savedResourceTypeId = ref<number | undefined>(undefined);
  /** 商品编码自动生成：名称里的字母数字 + 时间戳 36 进制，保证唯一且可读 */
  const autoProductCode = (name: string) => {
    const base =
      (name || 'p')
        .replace(/[^a-zA-Z0-9]+/g, '')
        .toLowerCase()
        .slice(0, 20) || 'p';
    return `${base}_${Date.now().toString(36)}`;
  };
  const rules: FormRules = {
    name: [{ required: true, message: t('请输入名称'), trigger: 'blur' }],
    category_id: [
      { required: true, message: t('请选择分类'), trigger: 'change' }
    ],
    resource_type_id: [
      { required: true, message: t('请选择资源类型'), trigger: 'change' }
    ]
  };

  const columns = computed<Columns>(() => [
    // 有批量操作权限的才出勾选框
    ...(canBatch
      ? [{ type: 'selection' as const, columnKey: 'selection', width: 44 }]
      : []),
    { prop: 'id', label: 'ID', width: 70, align: 'center' },
    {
      prop: 'name',
      label: t('名称'),
      minWidth: 150,
      showOverflowTooltip: true,
      slot: 'name'
    },
    // 编码、分类的最小宽度收了一点（原来 110 / 180）：加了勾选框和「在用」两列以后，1440 宽的屏幕上
    // 「在用」要能不横向滚动就看到（右边的操作列是固定的，会盖住放不下的列）；宽屏上照旧按比例撑开
    {
      prop: 'code',
      label: t('编码'),
      minWidth: 100,
      showOverflowTooltip: true
    },
    {
      prop: 'category_name',
      label: t('分类'),
      minWidth: 110,
      showOverflowTooltip: true,
      formatter: (r: any) => r.category_name || '-'
    },
    {
      columnKey: 'status',
      label: t('状态'),
      slot: 'status',
      width: 90,
      align: 'center'
    },
    // 需求表 #15：还没终止的实例有几台（待开通、运行中、已暂停、已过期未释放）
    {
      columnKey: 'in_use',
      label: t('在用'),
      slot: 'inuse',
      width: 70,
      align: 'center'
    },
    {
      prop: 'created_at',
      label: t('创建时间'),
      width: 165,
      formatter: (r: any) => fmtTime(r.created_at)
    },
    {
      columnKey: 'action',
      label: t('操作'),
      // 次要动作已经收进「更多」，一行最多五个（上游商品多一个「同步上游规格」），280 够放。
      // 固定在右侧，窗口再窄也不会被横向滚动条带走。
      width: 280,
      align: 'center',
      fixed: 'right',
      slot: 'action'
    }
  ]);

  // ---------- 上游来源筛选（需求表 #16） ----------
  const canSources = hasPermission(PRODUCT_PERMS.sources);
  const sources = ref<UpstreamSource[]>([]);
  /** 选中的来源下批量导入过的批次 */
  const sourceBatches = computed(
    () =>
      sources.value.find((s) => sourceKey(s) === where.source)?.batches ?? []
  );
  const loadSources = () => {
    if (!canSources) return;
    listUpstreamSources()
      .then((all) => {
        const l = filterableSources(all);
        sources.value = l;
        // 选着的来源下已经没有商品了（刚批量删完）：筛选清掉
        if (where.source && !l.some((s) => sourceKey(s) === where.source)) {
          where.source = undefined;
          where.batch = undefined;
        }
      })
      .catch(() => {});
  };
  /** 列表带的筛选：名称、状态、分类，加上选中的上游来源 */
  const listQuery = () => {
    const { source, batch, ...rest } = where;
    return { ...rest, ...sourceFilter(sources.value, source, batch) };
  };
  /** 现在这一页是按什么筛出来的（「选中筛选出的全部」照它取，不看筛选框里后来又改了什么） */
  let loadedQuery: Record<string, unknown> = {};
  /**
   * 第几次取数。表格同时发出的几次取数只认最后一次（先发的后到就丢掉），
   * loadedQuery 也只认最后一次的，不然晚到的旧结果会把它改回旧筛选，「选中筛选出的全部」就按旧筛选取了
   */
  let listSeq = 0;
  const datasource: DatasourceFunction = async ({ page, limit }) => {
    const query = listQuery();
    const seq = ++listSeq;
    try {
      const d = await adminListProducts({ page, limit, ...query });
      if (seq === listSeq) loadedQuery = query;
      return d;
    } catch (e: any) {
      KitMessage.error(e.message);
      return { list: [], count: 0 };
    }
  };
  const reload = () => tableRef.value?.reload?.({ page: 1 });
  /** 改完数据以后刷新：留在当前页（这一页空了表格自己会退回上一页） */
  const refresh = () => {
    tableRef.value?.reload?.();
    loadSources();
  };
  const onSourceChange = () => {
    where.batch = undefined;
    reload();
  };

  // ---------- 多选和批量操作（需求表 #16） ----------
  const canBatchDelete = hasPermission(PRODUCT_PERMS.batchDelete);
  const canBatchStatus = hasPermission(PRODUCT_PERMS.batchStatus);
  const canBatch = canBatchDelete || canBatchStatus;
  /** 「在用」的数字、被拦下时的「查看在用实例」要能看实例列表 */
  const canInstances = hasPermission(INSTANCES_AUTHORITY);
  /** 这一页勾中的行 */
  const pageRows = ref<any[]>([]);
  /** 点了「选中筛选出的全部」以后：筛选出的所有商品（不止这一页） */
  const pickedAll = ref<PickedProduct[] | null>(null);
  const picked = computed<PickedProduct[]>(
    () => pickedAll.value ?? pickedOf(pageRows.value)
  );
  /** 勾了商品（待定单 #24）：筛选栏这一行换成批量操作条 */
  const picking = computed(() => canBatch && picked.value.length > 0);
  /** 这一页有几行、筛选出的一共多少 */
  const pageCount = ref(0);
  const listTotal = ref(0);
  const pickingAll = ref(false);
  const canPickAll = computed(
    () =>
      pageCount.value > 0 &&
      pageRows.value.length >= pageCount.value &&
      listTotal.value > pageCount.value
  );
  /** 表格每取完一次数加一：「选中筛选出的全部」取到一半列表变了，取回来的就不算数 */
  let loadSeq = 0;
  const onSelection = (rows: any[]) => {
    pageRows.value = rows;
    // 管理员又动了勾选：以他勾的这一页为准
    pickedAll.value = null;
  };
  const onLoaded = (r: { data: any[]; total: number }) => {
    loadSeq++;
    pageCount.value = r.data.length;
    listTotal.value = r.total;
    // 换了一页数据，表格自己会把勾选清掉
    pageRows.value = [];
    pickedAll.value = null;
  };
  const clearPicked = () => {
    tableRef.value?.getTableRef?.()?.clearSelection?.();
    pageRows.value = [];
    pickedAll.value = null;
  };
  /** 一页一页把筛选出的商品取全，再批量操作就是对这一整批 */
  const pickAll = async () => {
    if (pickingAll.value) return;
    pickingAll.value = true;
    const mine = loadSeq;
    const query = loadedQuery;
    try {
      const r = await collectAllProducts((page, limit) =>
        adminListProducts({ page, limit, ...query })
      );
      if (mine !== loadSeq) return;
      pickedAll.value = r.list;
      if (r.truncated) {
        KitMessage.warning(
          t('筛选出的商品太多，只选中了前 {v1} 个，做完这一批再选剩下的', {
            v1: r.list.length
          })
        );
      }
    } catch (e: any) {
      KitMessage.error(e?.message);
    } finally {
      pickingAll.value = false;
    }
  };

  /** 正在做哪一种批量操作（空 = 没在做） */
  const batchBusy = ref<'' | BatchKind>('');
  const batchKind = ref<BatchKind>('delete');
  const batchResult = ref<BatchResult | null>(null);
  const batchResultVisible = ref(false);
  const runBatch = async (kind: BatchKind, ids: number[]) => {
    if (batchBusy.value || !ids.length) return;
    batchBusy.value = kind;
    try {
      const r =
        kind === 'delete'
          ? await batchDeleteProducts(ids)
          : await batchSetProductStatus(ids, BATCH_STATUS[kind]);
      if (r.skipped.length) {
        // 有跳过的：列出来是哪些、为什么（批量删除时有实例在用的会被跳过）
        batchKind.value = kind;
        batchResult.value = r;
        batchResultVisible.value = true;
      } else {
        batchResultVisible.value = false;
        KitMessage.success(batchSummary(kind, r, t));
      }
    } catch (e: any) {
      KitMessage.error(e?.message);
    } finally {
      batchBusy.value = '';
      // 失败了也刷新：商品多的时候是分几次发的，前面几次可能已经做成
      clearPicked();
      refresh();
    }
  };
  const doBatch = async (kind: BatchKind) => {
    const items = picked.value;
    if (!items.length || batchBusy.value) return;
    const n = items.length;
    const using = items.filter((p) => p.in_use_count > 0).length;
    const message =
      kind === 'delete'
        ? t('确认删除选中的 {v1} 个商品？', { v1: n }) +
          (using > 0
            ? t('其中 {v1} 个还有实例在用，会自动跳过、不会删。', {
                v1: using
              })
            : t('删的时候如果发现有实例在用，会自动跳过。')) +
          t('删掉的商品可以在「已删除商品」里恢复。')
        : kind === 'offline'
          ? t(
              '确认下架选中的 {v1} 个商品？下架后前台不再展示、不能新购，已有客户照常续费、升级降级。',
              { v1: n }
            )
          : t(
              '确认上架选中的 {v1} 个商品？上架后客户就能看到、能购买，请先确认价格和开通参数都配好了。',
              { v1: n }
            );
    try {
      await ElMessageBox.confirm(
        message,
        kind === 'delete'
          ? t('批量删除')
          : kind === 'offline'
            ? t('批量下架')
            : t('批量上架'),
        {
          type: 'warning',
          confirmButtonText:
            kind === 'delete'
              ? t('删除')
              : kind === 'offline'
                ? t('按钮:下架')
                : t('按钮:上架'),
          cancelButtonText: t('取消')
        }
      );
    } catch {
      return;
    }
    await runBatch(
      kind,
      items.map((p) => p.id)
    );
  };
  /** 批量删除的结果里点「把在用的下架」 */
  const offlineSkipped = (ids: number[]) => runBatch('offline', ids);

  // ---------- 已删除商品（需求表 #13） ----------
  const canDeleted = hasPermission(PRODUCT_PERMS.deleted);
  const canRestore = hasPermission(PRODUCT_PERMS.restore);
  const deletedVisible = ref(false);
  const onRestored = () => refresh();
  const quickVisible = ref(false);
  const onQuickCreated = () => {
    reloadOptions();
    reload();
  };
  /** 「从上游批量导入」的入口：有「商品-批量导入上游目录」的权限点 */
  const canBatchImport = upstreamBatchEntryShown(hasPermission);
  const router = useRouter();
  const openBatchImport = () => router.push(UPSTREAM_BATCH_PATH);
  /** 转售商品才有「同步上游规格」：本地商品的配置是自己配的，没有上游可拉 */
  const isUpstreamProduct = (row: any) => {
    const p = row?.provision_params || {};
    return !!(p.upstream_product_id || p.upstream_pid);
  };
  const syncingSpecs = ref(0);
  /** 同步结果：有要站长处理的才弹出来（按成本价补的、先没放开的、低于成本的、写重的、后端的提示） */
  const syncResultVisible = ref(false);
  const syncResultRow = ref<any>(null);
  const syncResult = ref<SyncSpecsData | null>(null);
  /**
   * 点「同步上游规格」：先说清楚会发生什么，确认了才跑。
   * 以前点了就直接跑；同步会按上游成本价补新档位，站长得知道跑完要去计价页改售价。
   */
  const doSyncSpecs = (row: any) => {
    ElMessageBox.confirm(
      t(
        '规格会更新成上游现在的样子。你改过的售价不动；上游新增的档位、放大的数量范围先按上游成本价补上，结果里会列出来，请到计价页改成你的售价。'
      ),
      t('同步上游规格') + ' — ' + (row?.name || ''),
      {
        type: 'warning',
        confirmButtonText: t('开始同步'),
        cancelButtonText: t('取消')
      }
    )
      .then(() => runSyncSpecs(row))
      .catch(() => {});
  };
  /** 从上游拉可选配置项重建本地规格，并写回 spec_map；覆盖式，已下单实例的快照不受影响 */
  const runSyncSpecs = (row: any) => {
    syncingSpecs.value = row.id;
    return adminSyncUpstreamSpecs(row.id)
      .then((d: any) => {
        const view = buildSyncSpecsView(d);
        if (view.hasDetail) {
          // 按成本价补了哪些、哪些先没放开、哪些低于成本、后端的提示：都在结果页里逐项列出来。
          // 不给运营看到的话，购买页选 16 核价格不变，他只会觉得计价坏了
          syncResultRow.value = row;
          syncResult.value = d;
          syncResultVisible.value = true;
        } else {
          syncResultVisible.value = false;
          let msg = t('已从上游同步 {v1} 项规格', { v1: d?.synced ?? 0 });
          // 上游的组合规则（魔方云「高级规则」）一并同步，在「规格」页的「组合规则」页签里看
          if (Number(d?.rules ?? 0) > 0) {
            msg += t('、{n} 条组合规则', { n: d.rules });
          }
          if (Number(d?.priced ?? 0) > 0) {
            msg += t(
              '，并按上游价生成 {n} 项档位计价（成本价）。改售价：在本列表点该商品的「计价」→ 打开方案 → 「计价项」；下面提示里「需手填」的项也在那里填单价。',
              {
                n: d.priced
              }
            );
          }
          KitMessage.success(msg);
        }
        reload();
      })
      .catch((e: Error) => {
        // 「这次同步没有保存：……」里写了是哪个方案、怎么处理，一句话很长：
        // 用要点「知道了」才关的弹窗整句显示，不用几秒就消失的提示
        ElMessageBox.alert(
          e?.message || t('同步失败'),
          t('同步上游规格') + ' — ' + (row?.name || ''),
          { type: 'error', confirmButtonText: t('知道了') }
        ).catch(() => {});
      })
      .finally(() => (syncingSpecs.value = 0));
  };

  // ---------- 跟随上游 ----------
  const followStateOf = (row: any) => row?.extra?.upstream_follow;
  const isFollowProduct = (row: any) =>
    followStateOf(row)?.mode === 'follow';

  const describeChange = (c: any) => {
    const where =
      c.kind === 'cycle'
        ? t('基础价')
        : `${c.spec_name}${c.value ? ' ' + c.value : ''}`;
    return `${c.cycle_name} · ${where}：${c.old || '-'} → ${c.new}`;
  };

  /** 重同步：先拿差异清单给运营看，确认了才写。没有差异也要问一句——规格是要刷新的 */
  const doResync = async (row: any) => {
    syncingSpecs.value = row.id;
    try {
      const d: any = await adminResyncUpstream(row.id, false);
      const changes: any[] = d?.changes || [];
      const lines = changes.slice(0, 30).map(describeChange);
      if (changes.length > 30)
        lines.push(t('…共 {n} 处变化', { n: changes.length }));
      // 后端的提醒：「售价为负，已按 0 处理」的写进去就是 0 元在卖，排最前、标红（R5，口径同改加价规则）
      const { zeroed, others } = splitMarkupWarnings(d?.warnings);
      // 上游组合规则的变化（null = 这次没读到规则，原有规则不动）
      const ruleDiff = d?.rules;
      const ruleLines: string[] = ruleDiff
        ? [
            ...(ruleDiff.added || []).map((x: string) =>
              t('新增规则：{r}', { r: x })
            ),
            ...(ruleDiff.removed || []).map((x: string) =>
              t('删除规则：{r}', { r: x })
            )
          ]
        : [];
      // 规格名/档位名/警告都是上游返回的文本，拼 HTML 前必须转义
      const html = [
        changes.length
          ? `<div style="margin-bottom:6px">${escapeHtml(t('售价将有 {n} 处变化：', { n: changes.length }))}</div>`
          : `<div style="margin-bottom:6px">${escapeHtml(t('价格与上游一致，将只刷新规格档位。'))}</div>`,
        lines.length
          ? `<div style="max-height:260px;overflow:auto;font-size:13px">${lines.map((l) => `<div>${escapeHtml(String(l))}</div>`).join('')}</div>`
          : '',
        ruleLines.length
          ? `<div style="margin:8px 0 4px">${escapeHtml(t('组合规则有 {n} 处变化：', { n: ruleLines.length }))}</div><div style="max-height:200px;overflow:auto;font-size:13px">${ruleLines.map((l) => `<div>${escapeHtml(l)}</div>`).join('')}</div>`
          : '',
        zeroed.length || others.length
          ? `<div style="margin-top:8px">${[
              ...zeroed.map(
                (w) =>
                  `<div class="is-zeroed" style="color:var(--el-color-danger);font-weight:600">${escapeHtml(w)}</div>`
              ),
              ...others.map(
                (w) =>
                  `<div style="color:var(--el-color-warning)">${escapeHtml(w)}</div>`
              )
            ].join('')}</div>`
          : ''
      ].join('');
      await ElMessageBox.confirm(html, t('同步上游'), {
        dangerouslyUseHTMLString: true,
        confirmButtonText: t('确认写入'),
        cancelButtonText: t('取消')
      });
      const r: any = await adminResyncUpstream(row.id, true);
      KitMessage.success(
        t('已同步：{s} 项规格，{n} 处价格更新', {
          s: r?.specs ?? 0,
          n: (r?.changes || []).length
        }) +
          (r?.rules
            ? t('，组合规则 {n} 处变化', {
                n: (r.rules.added || []).length + (r.rules.removed || []).length
              })
            : '')
      );
      reload();
    } catch (e: any) {
      if (e !== 'cancel' && e?.message) KitMessage.error(e.message);
    } finally {
      syncingSpecs.value = 0;
    }
  };

  const markupVisible = ref(false);
  const markupSaving = ref(false);
  const markupRow = ref<any>(null);
  const markupForm = reactive<MarkupRule>({
    type: 'fixed',
    value: '0',
    rounding: 'cent',
    basis: 'cost'
  });
  const openMarkup = (row: any) => {
    markupRow.value = row;
    const m = followStateOf(row)?.markup || {};
    Object.assign(markupForm, {
      type: m.type || 'fixed',
      value: String(m.value ?? '0'),
      rounding: m.rounding || 'cent',
      // 基准要原样回填：丢了它，保存一次就把"按官网价九折"悄悄改回"按进货价加价"
      basis: m.basis === 'standard' ? 'standard' : 'cost'
    });
    markupVisible.value = true;
  };
  const saveMarkup = () => {
    if (!markupRow.value) return;
    if (!Number.isFinite(Number(markupForm.value))) {
      KitMessage.error(t('加价数值不是数字'));
      return;
    }
    if (markupForm.basis !== 'standard' && !(Number(markupForm.value) >= 0)) {
      KitMessage.error(t('加价数值须为非负数'));
      return;
    }
    markupSaving.value = true;
    adminSetProductMarkup(markupRow.value.id, { ...markupForm })
      .then((r: any) => {
        const msg = t('已重算：{n} 处价格更新', {
          n: (r?.changes || []).length
        });
        markupVisible.value = false;
        reload();
        // 后端的提醒（售价为负已按 0 处理、某个周期跳过了……）不能吞：有就弹框列出来（R5）。
        // 价格这时已经按新规则写进去了，按 0 处理的那几个周期现在是 0 元在卖，排最前、标红
        const { zeroed, others } = splitMarkupWarnings(r?.warnings);
        if (!zeroed.length && !others.length) {
          KitMessage.success(msg);
          return;
        }
        const li = (w: string, bad: boolean) =>
          bad
            ? `<li class="is-zeroed" style="color:var(--el-color-danger);font-weight:600">${escapeHtml(w)}</li>`
            : `<li>${escapeHtml(w)}</li>`;
        ElMessageBox.alert(
          [
            `<div style="line-height:1.7">${escapeHtml(msg)}</div>`,
            zeroed.length
              ? `<div style="margin-top:8px;color:var(--el-color-danger);font-weight:600">${escapeHtml(
                  t(
                    '按当前加价规则，有 {n} 个周期算出负价，已按 0 元处理，当前正以 0 元售卖。请修改加价规则后重新保存。',
                    { n: zeroed.length }
                  )
                )}</div>`
              : '',
            `<ul style="margin:8px 0 0;padding-left:18px;line-height:1.7">${[
              ...zeroed.map((w) => li(w, true)),
              ...others.map((w) => li(w, false))
            ].join('')}</ul>`
          ].join(''),
          t('加价规则'),
          {
            confirmButtonText: t('知道了'),
            dangerouslyUseHTMLString: true,
            type: zeroed.length ? 'error' : 'warning'
          }
        ).catch(() => {});
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (markupSaving.value = false));
  };
  const followOffLoading = ref(false);
  const doFollowOff = () => {
    if (!markupRow.value || followOffLoading.value) return;
    followOffLoading.value = true;
    adminFollowOff(markupRow.value.id)
      .then(() => {
        KitMessage.success(t('已转为自定价'));
        markupVisible.value = false;
        reload();
      })
      .catch((e: Error) => KitMessage.error(e.message))
      .finally(() => (followOffLoading.value = false));
  };

  /** 「更多」下拉的命令分发 */
  const onRowCommand = (cmd: string, row: any) => {
    if (cmd === 'addons') openAddons(row);
    else if (cmd === 'routes') openEdit(row, 'scope');
    else if (cmd === 'markup') openMarkup(row);
    else if (cmd === 'clone') doClone(row);
    else if (cmd === 'delete') askDelete(row);
  };

  // ---------- 删除一个商品：还有实例在用的不让删（需求表 #14） ----------
  const canUpdate = hasPermission('admin:products::put');
  /**
   * 被拦下：说清还有几台在用，上架 / 草稿的给「下架」（下架后不再卖，老客户照常用），
   * 能看实例列表的给「查看在用实例」。
   */
  const showDeleteBlocked = async (row: any, inUse: number) => {
    const b = deleteBlocked(row, inUse, t);
    const offline = b.canOffline && canUpdate;
    let action = '';
    try {
      await ElMessageBox.confirm(b.message, b.title, {
        type: 'warning',
        distinguishCancelAndClose: true,
        showCancelButton: offline || canInstances,
        confirmButtonText: offline
          ? t('按钮:下架')
          : canInstances
            ? t('查看在用实例')
            : t('知道了'),
        cancelButtonText:
          offline && canInstances ? t('查看在用实例') : t('关闭')
      });
      action = offline ? 'offline' : canInstances ? 'instances' : '';
    } catch (e) {
      action = e === 'cancel' && offline && canInstances ? 'instances' : '';
    }
    if (action === 'instances') {
      router.push(instancesOfProduct(row.id));
    } else if (action === 'offline') {
      adminUpdateProduct(row.id, { status: 2 })
        .then(() => {
          KitMessage.success(t('已下架「{v1}」', { v1: row.name }));
          refresh();
        })
        .catch((e: Error) => KitMessage.error(e.message));
    }
  };
  const askDelete = (row: any) => {
    // 列表上已经看得出有人在用：不用等点了「删除」再被后端拦
    if (inUseOf(row) > 0) {
      showDeleteBlocked(row, inUseOf(row));
      return;
    }
    ElMessageBox.confirm(
      t(
        '确认删除商品「{v1}」？删除后客户看不到、不能新购，可以在「已删除商品」里恢复。',
        { v1: row.name }
      ),
      t('提示'),
      {
        type: 'warning',
        confirmButtonText: t('删除'),
        cancelButtonText: t('取消')
      }
    )
      .then(() => doDelete(row))
      .catch(() => {});
  };

  /** 复制商品：连定价方案、规格模板、开通参数一起拷，副本下架；复制完直接打开编辑改名改价 */
  const doClone = (row: any) => {
    adminCloneProduct(row.id)
      .then((d: any) => {
        KitMessage.success(
          t('已复制为「{v1}（副本）」，默认下架', { v1: row.name })
        );
        reload();
        const id = Number(d?.id);
        if (id) {
          adminListProducts({ page: 1, limit: 1, id })
            .then((r: any) => r.list?.[0] && openEdit(r.list[0]))
            .catch(() => {});
        }
      })
      .catch((e: Error) => KitMessage.error(e.message));
  };

  const openEdit = (row?: any, tab: 'basic' | 'scope' = 'basic') => {
    editOpenSeq.value++;
    editTab.value = row && tab === 'scope' && canScope ? 'scope' : 'basic';
    reloadOptions();
    // 先清空旧参数
    Object.keys(provisionParams).forEach((k) => delete provisionParams[k]);
    // 库里的开通参数原样留一份（每次打开给一个新对象）：固定配置从这里认，保存时原样带回
    savedParams.value = row?.id ? { ...(row.provision_params || {}) } : {};
    savedResourceTypeId.value = row?.id ? row.resource_type_id : undefined;
    if (row) {
      Object.assign(form, {
        id: row.id,
        name: row.name,
        code: row.code,
        category_id: row.category_id,
        resource_type_id: row.resource_type_id,
        billing_type: row.billing_type || 1,
        status: row.status,
        description: row.description || ''
      });
      // 回填已存的开通参数
      const saved = row.provision_params || {};
      Object.keys(saved).forEach(
        (k) => (provisionParams[k] = String(saved[k]))
      );
    } else {
      Object.assign(form, {
        id: 0,
        name: '',
        code: '',
        category_id: undefined,
        resource_type_id: undefined,
        billing_type: 1,
        status: 3,
        description: ''
      });
    }
    editVisible.value = true;
    // 预拉动态选项（编辑同一资源类型时 watch 不触发，这里兜底回显标签）
    nextTick(() => ppRef.value?.preload?.());
  };

  const submit = () => {
    formRef.value?.validate?.((valid) => {
      if (!valid) return;
      saving.value = true;
      // 编码可不填：按名称拼一个（去空格的名称 + 短随机），客户看不到，只要唯一
      if (!form.code) form.code = autoProductCode(form.name);
      const body: any = {
        name: form.name,
        code: form.code,
        category_id: form.category_id,
        resource_type_id: form.resource_type_id,
        billing_type: form.billing_type,
        status: form.status,
        description: form.description || undefined
      };
      // 开通参数：资源类型和开通器列表取到了才交。
      //  - 列表还在取（第一次都没回来）：先不存，等一下；
      //  - 列表没取到：新建、换了资源类型的不让存（存出来是个没有开通参数的半截商品）；
      //    只改名字、状态这些的照常存，但不带 provision_params —— 后端没带就整个不动，
      //    带一个空的才是「字段表里的全清空」；
      //  - 取到了：有开通器的资源类型交字段表里填了的项；固定配置改过、或切了资源类型（例如从有开通器切到手工交付）
      //    也要交，让后端按新旧渠道字段表清理不再属于新渠道的旧键。
      if (optionsUsable.value) {
        const typeChanged =
          !!form.id && form.resource_type_id !== savedResourceTypeId.value;
        if (
          ppRef.value?.collect &&
          (ppRef.value.hasSchema || ppRef.value.extrasChanged || typeChanged)
        ) {
          body.provision_params = ppRef.value.collect();
        }
      } else if (optionsGate.loading.value) {
        saving.value = false;
        KitMessage.error(t('开通参数还在取，稍等一下再点保存'));
        return;
      } else if (
        !form.id ||
        form.resource_type_id !== savedResourceTypeId.value
      ) {
        saving.value = false;
        KitMessage.error(
          form.id
            ? t('开通参数没取到，现在不能换资源类型。请先点弹窗里的「重试」')
            : t('开通参数没取到，现在不能新建商品。请先点弹窗里的「重试」')
        );
        return;
      }
      const p = form.id
        ? adminUpdateProduct(form.id, body)
        : adminCreateProduct(body);
      p.then(async (d: any) => {
        // 实名要求不走商品保存接口：商品存好了再单独存，新建的用刚拿到的编号；没改过不发请求
        const id = Number(form.id || d?.id) || 0;
        const failed: string = (await realnameRef.value?.save?.(id)) || '';
        if (failed) {
          // 商品本身已经存好：留在弹窗里，新建的转成编辑这个商品（再点保存不会重复建一个）
          if (id) {
            form.id = id;
            savedResourceTypeId.value = form.resource_type_id;
          }
          KitMessage.error(
            t('商品已保存，但实名要求没有保存：{v1}', { v1: failed })
          );
          reload();
          return;
        }
        KitMessage.success(t('已保存'));
        editVisible.value = false;
        reload();
      })
        .catch((e: Error) => KitMessage.error(e.message))
        .finally(() => (saving.value = false));
    });
  };
  const doDelete = (row: any) =>
    deleteProduct(row.id)
      .then(() => {
        KitMessage.success(t('已删除'));
        refresh();
      })
      .catch((e: Error) => {
        // 点确认的这一会儿有人下单了（后端 60111）：一样拦下，列表上的数字也刷新
        if (e instanceof ProductInUseError) {
          showDeleteBlocked(row, e.inUse);
          refresh();
        } else {
          KitMessage.error(e.message);
        }
      });

  // 分类 / 资源类型 / 开通插件的选项。页签是 keep-alive 的：去分类页新建一个分类
  // 再切回来，onMounted 不会再跑，下拉里就永远没有新分类——所以每次页签重新激活
  // 和每次打开编辑弹窗都重新拉一遍（都是 ≤100 条的小列表）。
  const reloadOptions = () => {
    adminListCategories({ page: 1, limit: 100 })
      .then((d) => {
        categories.value = d.list;
        syncCatPage();
      })
      .catch(() => {});
    // 资源类型和开通器要一起取到才算数：缺哪个都算不出开通参数的字段表
    optionsGate
      .load(async () => {
        const [d, l] = await Promise.all([
          adminListResourceTypes({ page: 1, limit: 100 }),
          listPlugins('provisioner')
        ]);
        return { types: d.list, plugins: l };
      })
      .then((r) => {
        if (r.status === 'ok') {
          resourceTypes.value = r.data.types;
          provisioners.value = r.data.plugins;
          optionsUsable.value = true;
        } else if (r.status === 'failed') {
          optionsUsable.value = false;
        }
      });
    loadSources();
  };
  onMounted(reloadOptions);
  let activatedOnce = false;
  onActivated(() => {
    if (activatedOnce) {
      reloadOptions();
      // 页签留着的时候又带着新的筛选链过来
      if (applyRouteFilter()) reload();
    }
    activatedOnce = true;
  });
</script>

<style lang="scss" scoped>
  // 开通参数没取到的提示条
  .prod-provision-failed {
    margin-bottom: 12px;
  }
  .prod-edit-tabs--single > :deep(.el-tabs__header) {
    display: none;
  }
  .prod-layout {
    display: flex;
    gap: 12px;
    height: 100%;
    align-items: stretch;
  }
  .prod-cat {
    position: relative;
    flex: 0 0 220px;
    width: 220px;
    max-width: 220px;
    // 右边表格没几条的时候，分类这块也要放得下一页分类（10 个）加翻页和下面的筛选，不用滚
    min-height: 560px;
    overflow: hidden;

    // 分类卡片的高度跟着右边的表格卡片走，不让分类树把整行撑高：里面这块脱出来铺满卡片
    //（不占高度），卡片就只剩「和右边一样高」；树放不下的在 el-scrollbar 里滚，再多的翻页
    :deep(.kit-card__body) {
      position: absolute;
      inset: 0;
      display: flex;
      flex-direction: column;
      overflow: hidden;
    }
  }
  .prod-cat-title {
    padding: 8px 12px 10px;
    font-size: 14px;
    font-weight: 600;
  }
  .prod-cat-scroll {
    flex: 1;
    min-height: 0;
  }
  // 分类树的翻页：和右边表格同一个翻页组件，卡片只有 220px 宽，按钮收小一点、居中
  .prod-cat-pager {
    flex: none;
    justify-content: center;
    padding: 8px 0 2px;
  }
  // 翻页下面的「共 N 个」（一级分类的个数）
  .prod-cat-total {
    flex: none;
    padding: 0 0 6px;
    font-size: 12px;
    line-height: 18px;
    color: var(--el-text-color-secondary);
    text-align: center;
  }
  // 选择器写这么长是为了压过皮肤里给翻页按钮定的 30px（admin/shell/skin-clean.css）
  .prod-layout .prod-cat .prod-cat-pager.el-pagination {
    :deep(:is(.el-pager li, .btn-prev, .btn-next)) {
      width: auto;
      min-width: 22px;
      height: 24px;
      padding: 0 2px;
      margin: 0;
      font-size: 12px;
      line-height: 22px;
    }
  }
  .prod-main {
    flex: 1;
    min-width: 0;
  }
  // 窄屏下 220px 固定侧栏会把表格压到一百多像素，改为上下堆叠（同 market/buy）
  @media (max-width: 900px) {
    .prod-layout {
      flex-direction: column;
    }
    .prod-cat {
      flex: none;
      width: 100%;
      max-width: none;
      min-height: 0;

      :deep(.kit-card__body) {
        position: static;
      }
    }
    .prod-cat-scroll {
      flex: none;
      max-height: 180px;
    }
  }
  .prod-cur-cat {
    margin-right: 4px;
    font-size: 13px;
    color: #6a7181;
  }
  // 「在用」的台数：有人在用的加粗，点了去实例列表；没人用的淡一点
  .prod-inuse {
    font-weight: 600;
  }
  .prod-inuse-none {
    color: var(--el-text-color-placeholder);
  }
  // 分类树下面：2.6.0.0 加的上游来源筛选、导入批次、「已删除商品」入口。放这里不占筛选栏——
  // 筛选栏里只剩名称、状态、查询和页面按钮，1440 宽时一行排得下（待定单 #24）
  .prod-cat-more {
    display: flex;
    flex: none;
    flex-direction: column;
    gap: 8px;
    padding: 10px 8px 4px;
    margin-top: 6px;
    border-top: 1px solid var(--el-border-color-lighter);

    .el-select {
      width: 100%;
    }
  }
  .prod-cat-deleted {
    justify-content: flex-start;
    width: 100%;
    padding: 0 4px;
    margin: 0;
    color: var(--el-text-color-regular);
  }
  // 勾了商品以后的批量操作条：已选几个、批量上架 / 下架 / 删除、选中全部 / 取消选择
  .prod-batch {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
    align-items: center;

    .el-button + .el-button {
      margin-left: 0;
    }
  }
  .prod-picked {
    font-size: 13px;
    color: #6a7181;

    .el-link {
      vertical-align: baseline;

      + .el-link {
        margin-left: 10px;
      }
    }
  }
  // 勾了商品：筛选栏这一行只留批量操作条。筛选条件、状态、页面按钮只是看不见（visibility），照样占着位置，
  // 批量操作条盖在上面——这一行的高度不变，勾第一个的时候表格不会往下跳一下；屏幕窄、筛选栏折成两行时也一样
  .prod-main.is-picking :deep(.kit-pro-table__filters) {
    position: relative;

    > *,
    > .el-space > .el-space__item {
      visibility: hidden;
    }

    > .el-space > .el-space__item:has(> .prod-batch) {
      position: absolute;
      inset: 0 0 auto;
      visibility: visible;
    }
  }
  // 操作列里的 router-link 要和同排的 el-link 视觉一致（含 hover 反馈）
  .prod-link {
    color: var(--el-color-primary);
    transition: color 0.2s;

    &:hover {
      text-decoration: underline;
    }
  }
</style>
