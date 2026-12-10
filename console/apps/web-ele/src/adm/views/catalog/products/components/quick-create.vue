<!-- 快速新建商品向导：一个弹窗走完
     ① 基本信息（分类/资源类型可就地新建）→ ② 开通参数 → ③ 规格（套预设/跳过）
     → ④ 定价（月付价 + 各周期折扣自动推算；规格单价按数量计价）→ 提交。
     之前要跨 分类页/商品页/定价页/规格页 四处、开 7～8 个弹窗。
     提交用的还是原有各接口（创建接口现在都回 id）；中途失败会把已建的商品删掉，不留半成品。 -->
<template>
  <kit-modal
    :model-value="modelValue"
    :title="$t('快速新建商品')"
    width="800px"
    :close-on-click-modal="false"
    @update:model-value="(v: boolean) => emit('update:modelValue', v)"
  >
    <el-steps
      :active="step"
      finish-status="success"
      simple
      style="margin-bottom: 18px"
    >
      <el-step :title="$t('基本信息')" />
      <el-step :title="$t('开通参数')" />
      <template v-if="followMode">
        <el-step :title="$t('上游预览与加价')" />
      </template>
      <template v-else>
        <el-step :title="$t('规格')" />
        <el-step :title="$t('定价')" />
      </template>
    </el-steps>

    <el-form ref="formRef" :model="form" :rules="rules" label-width="96px">
      <!-- ① 基本信息 -->
      <template v-if="step === 0">
        <el-form-item :label="$t('商品名称')" prop="name">
          <el-input
            v-model="form.name"
            :placeholder="$t('如：香港 CN2 云主机')"
          />
        </el-form-item>
        <el-form-item :label="$t('分类')" prop="category_id">
          <el-select
            v-if="!newCategory"
            v-model="form.category_id"
            filterable
            style="width: 100%"
            :placeholder="$t('选择分类')"
          >
            <el-option
              v-for="c in categories"
              :key="c.id"
              :value="c.id"
              :label="c.name"
            />
          </el-select>
          <el-input
            v-else
            v-model="newCategoryName"
            :placeholder="$t('新分类名称')"
          />
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 8px"
            @click="newCategory = !newCategory"
          >
            {{ newCategory ? $t('选已有') : $t('+ 新建分类') }}
          </el-link>
        </el-form-item>
        <el-form-item :label="$t('资源类型')" prop="resource_type_id">
          <el-select
            v-if="!newResType"
            v-model="form.resource_type_id"
            style="width: 100%"
            :placeholder="$t('选择资源类型（决定用哪个开通器）')"
          >
            <el-option
              v-for="r in resourceTypes"
              :key="r.id"
              :value="r.id"
              :label="
                r.name +
                (r.provisioner_type && r.provisioner_type !== 'manual'
                  ? `（${provisionerTitle(r.provisioner_type)}）`
                  : '')
              "
            />
          </el-select>
          <div v-else style="display: flex; gap: 8px; width: 100%">
            <el-input
              v-model="newResTypeName"
              :placeholder="$t('新资源类型名称')"
            />
            <el-select v-model="newResTypeProvisioner" style="width: 220px">
              <el-option value="manual" :label="$t('手动开通（不对接）')" />
              <el-option
                v-for="p in provisioners"
                :key="p.name"
                :value="p.name"
                :label="p.title"
              />
            </el-select>
          </div>
          <el-link
            type="primary"
            :underline="false"
            style="margin-left: 8px"
            @click="newResType = !newResType"
          >
            {{ newResType ? $t('选已有') : $t('+ 新建资源类型') }}
          </el-link>
        </el-form-item>
        <!-- 跟随上游定价只进商业版：社区版里只有自定价，不出这一项 -->
        <el-form-item v-if="editionHas('upstream')" :label="$t('定价方式')">
          <el-radio-group v-model="form.pricing_mode">
            <el-radio value="custom">{{ $t('自定价') }}</el-radio>
            <el-radio value="follow" :disabled="!hasProvisioner">{{
              $t('跟随上游')
            }}</el-radio>
          </el-radio-group>
          <kit-text
            type="placeholder"
            size="xs"
            style="display: block; line-height: 1.5"
          >
            {{
              form.pricing_mode === 'follow'
                ? $t(
                    '名称、规格、档位、周期和原价从上游一次拉入，售价 = 原价 + 加价规则；上游改了可一键重同步'
                  )
                : $t(
                    '规格和售价自己填；转售商品也可以先「跟随上游」，之后再转成自定价'
                  )
            }}
          </kit-text>
        </el-form-item>
        <el-form-item :label="$t('计费类型')">
          <el-radio-group v-model="form.billing_type">
            <el-radio-button :value="1">{{ $t('包周期') }}</el-radio-button>
            <el-radio-button :value="2">{{ $t('按量') }}</el-radio-button>
            <el-radio-button :value="3">{{ $t('一次性') }}</el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item :label="$t('描述')">
          <el-input v-model="form.description" type="textarea" :rows="2" />
        </el-form-item>
        <el-form-item :label="$t('商品编码')">
          <el-input v-model="form.code" :placeholder="$t('留空自动生成')" />
        </el-form-item>
      </template>

      <!-- ② 开通参数 -->
      <template v-else-if="step === 1">
        <el-alert
          v-if="!effectiveResourceType || !hasProvisioner"
          type="info"
          :closable="false"
          :title="
            $t('该资源类型不对接开通器（手动开通），没有开通参数，直接下一步')
          "
          style="margin-bottom: 10px"
        />
        <ProvisionParams
          v-if="effectiveResourceType && hasProvisioner"
          ref="ppRef"
          :resource-type-id="effectiveResourceType.id"
          :resource-types="effectiveResourceTypes"
          :provisioners="provisioners"
          :params="provisionParams"
          :hidden-keys="SPEC_FALLBACK_KEYS"
        />
        <kit-text
          v-if="effectiveResourceType && hasProvisioner"
          type="placeholder"
          size="xs"
        >
          {{
            $t(
              '系统盘 / 数据盘 / 带宽 / IP 数在下一步「规格」里定（客户可选或固定值），这里不用填'
            )
          }}
        </kit-text>
      </template>

      <!-- ③' 跟随上游：预览与加价 -->
      <template v-else-if="step === 2 && followMode">
        <el-form-item :label="$t('加价规则')">
          <div class="qc-markup">
            <el-select
              v-model="markup.basis"
              style="width: 168px"
              :title="$t('定价基准')"
            >
              <el-option value="cost" :label="$t('成本价（进货价）')" />
              <el-option
                value="standard"
                :label="$t('上游标准价（官网价）')"
                :disabled="stdUnsupported"
              >
                {{ $t('上游标准价（官网价）') }}
                <span v-if="stdUnsupported" class="qc-opt-hint">{{
                  $t('该渠道无标准价')
                }}</span>
              </el-option>
            </el-select>
            <el-select v-model="markup.type" style="width: 120px">
              <el-option value="fixed" :label="$t('固定加价')" />
              <el-option value="percent" :label="$t('比例加价')" />
            </el-select>
            <el-input v-model="markup.value" style="width: 120px">
              <template #append>{{
                markup.type === 'percent' ? '%' : currencyState.base
              }}</template>
            </el-input>
            <el-select v-model="markup.rounding" style="width: 150px">
              <el-option value="cent" :label="$t('保留两位小数')" />
              <el-option value="dime_up" :label="$t('向上取到 0.1')" />
              <el-option value="yuan_up" :label="$t('向上取到整数')" />
            </el-select>
            <el-button :loading="previewLoading" @click="loadPreview">{{
              $t('重算')
            }}</el-button>
          </div>
          <kit-text
            type="placeholder"
            size="xs"
            style="display: block; line-height: 1.5"
          >
            {{
              $t(
                '固定加价只加在每个周期的整机价上（每单加一次）；比例加价整机价和每个档位的差价都按比例加'
              )
            }}
            <template v-if="markup.basis === 'standard'">
              {{
                $t(
                  '按上游标准价（官网价）定价：数值可以填负数表示折扣，如 -10 表示按标准价九折卖'
                )
              }}
            </template>
            <template v-else-if="stdUnsupported">
              {{ $t('该渠道拿不到上游官网标准价，只能按成本价定价') }}
            </template>
          </kit-text>
        </el-form-item>
        <el-alert
          v-if="previewError"
          type="error"
          :closable="false"
          :title="previewError"
          style="margin-bottom: 10px"
        />
        <div
          v-loading="previewLoading"
          :element-loading-text="
            $t('正在向上游逐周期、逐档位询价，档位多的商品要一两分钟，请稍候…')
          "
          style="min-height: 120px"
        >
          <template v-if="preview">
            <el-alert
              v-for="(w, i) in preview.warnings || []"
              :key="i"
              type="warning"
              :closable="false"
              :title="w"
              style="margin-bottom: 6px"
            />
            <!-- 要导入后到计价页手填价格的规格（后端 specs[].needs_manual_price，3314649c 起） -->
            <UpstreamManualPrice
              :specs="preview.specs"
              :cycles="preview.cycles"
            />
            <kit-text
              v-if="
                preview.upstream_currency &&
                preview.base_currency &&
                preview.upstream_currency !== preview.base_currency
              "
              type="placeholder"
              size="xs"
              style="display: block; margin-bottom: 6px"
            >
              {{
                $t(
                  '上游按 {a} 标价，已按汇率 1 {a} = {r} {b} 折算成本位币再加价',
                  {
                    a: preview.upstream_currency,
                    b: preview.base_currency,
                    r: preview.convert_rate
                  }
                )
              }}
            </kit-text>
            <div class="qc-sub">{{ $t('周期与整机价') }}</div>
            <kit-text
              type="placeholder"
              size="xs"
              style="display: block; margin-bottom: 6px"
            >
              {{
                $t(
                  '上游价是默认配置的整机价（各部件默认档之和 + 上游周期基础价，可选的数据盘不计）；下面各档位显示的是相对默认配置的差价'
                )
              }}
              {{
                $t(
                  '成本价是上游按我们的等级折扣给的进货价，标准价是上游官网未打折的价；毛利 = 售价 − 成本价。各档位每格读作「成本价 / 标准价 → 售价」，上游没给标准价时显示 —'
                )
              }}
            </kit-text>
            <el-table :data="preview.cycles" size="small" border>
              <el-table-column
                :label="$t('本地周期')"
                prop="cycle_name"
                width="110"
              />
              <el-table-column
                :label="$t('上游周期')"
                prop="upstream_name"
                width="110"
              />
              <el-table-column
                :label="
                  $t('上游成本价') +
                  (preview.upstream_currency
                    ? '（' + preview.upstream_currency + '）'
                    : '')
                "
                width="140"
              >
                <template #default="{ row }">
                  <span class="qc-up">{{ row.upstream_price }}</span>
                </template>
              </el-table-column>
              <el-table-column
                :label="
                  $t('上游标准价') +
                  (preview.upstream_currency
                    ? '（' + preview.upstream_currency + '）'
                    : '')
                "
                width="140"
              >
                <template #default="{ row }">
                  <span class="qc-up">{{ row.upstream_std_price || '—' }}</span>
                </template>
              </el-table-column>
              <el-table-column
                :label="
                  $t('售价') +
                  (preview.base_currency
                    ? '（' + preview.base_currency + '）'
                    : '')
                "
                width="120"
              >
                <template #default="{ row }"
                  ><b>{{ row.price }}</b></template
                >
              </el-table-column>
              <el-table-column
                :label="
                  $t('毛利') +
                  (preview.base_currency
                    ? '（' + preview.base_currency + '）'
                    : '')
                "
                width="120"
              >
                <template #default="{ row }">
                  <span :class="{ 'qc-loss': Number(row.margin) < 0 }">{{
                    row.margin ?? '—'
                  }}</span>
                </template>
              </el-table-column>
              <el-table-column :label="$t('默认配置')">
                <template #default="{ row }">{{
                  row.default_config || '-'
                }}</template>
              </el-table-column>
            </el-table>
            <template v-for="sp in preview.specs" :key="sp.code">
              <div v-if="sp.priced" class="qc-sub" style="margin-top: 12px">
                {{ sp.name }}（{{ sp.code }}）{{
                  sp.tiered
                    ? $t(
                        '按量阶梯：数量落在区间内时 单价×数量+固定费，已扣掉默认配置那份'
                      )
                    : sp.per_unit
                      ? $t('按量：每单位价')
                      : $t('相对默认档的差价')
                }}
              </div>
              <el-table
                v-if="sp.priced && sp.tiered"
                :data="tierRows(sp)"
                size="small"
                border
              >
                <el-table-column :label="$t('区间')" width="140">
                  <template #default="{ row }">{{
                    tierRangeText(row, sp.unit)
                  }}</template>
                </el-table-column>
                <el-table-column
                  v-for="cy in preview.cycles"
                  :key="cy.cycle"
                  :label="cy.cycle_name"
                >
                  <template #default="{ row }">
                    <span class="qc-up">{{
                      tierText(sp.upstream_tiers?.[String(cy.cycle)], row.start)
                    }}</span>
                    <span class="qc-up">
                      /
                      {{
                        tierText(
                          sp.upstream_std_tiers?.[String(cy.cycle)],
                          row.start
                        )
                      }}</span
                    >
                    →
                    <b>{{
                      tierText(sp.tiers?.[String(cy.cycle)], row.start)
                    }}</b>
                  </template>
                </el-table-column>
              </el-table>
              <el-table
                v-else-if="sp.priced && !sp.per_unit"
                :data="sp.options"
                size="small"
                border
              >
                <el-table-column :label="$t('档位')" prop="label" width="140" />
                <el-table-column
                  v-for="cy in preview.cycles"
                  :key="cy.cycle"
                  :label="cy.cycle_name"
                >
                  <template #default="{ row }">
                    <span class="qc-up">{{
                      deltaText(row.upstream_prices[String(cy.cycle)])
                    }}</span>
                    <span class="qc-up">
                      /
                      {{
                        deltaText(row.upstream_std_prices?.[String(cy.cycle)])
                      }}</span
                    >
                    → <b>{{ deltaText(row.prices[String(cy.cycle)]) }}</b>
                  </template>
                </el-table-column>
              </el-table>
              <el-table v-else-if="sp.priced" :data="[sp]" size="small" border>
                <el-table-column :label="$t('单位')" width="140">
                  <template #default
                    >{{ $t('每') }} {{ sp.unit || '1' }}</template
                  >
                </el-table-column>
                <el-table-column
                  v-for="cy in preview.cycles"
                  :key="cy.cycle"
                  :label="cy.cycle_name"
                >
                  <template #default>
                    <span class="qc-up">{{
                      sp.upstream_unit_prices?.[String(cy.cycle)] ?? '—'
                    }}</span>
                    <span class="qc-up">
                      /
                      {{
                        sp.upstream_std_unit_prices?.[String(cy.cycle)] ?? '—'
                      }}</span
                    >
                    → <b>{{ sp.unit_prices?.[String(cy.cycle)] ?? '—' }}</b>
                  </template>
                </el-table-column>
              </el-table>
            </template>
            <kit-text
              type="placeholder"
              size="xs"
              style="display: block; margin-top: 8px"
            >
              {{
                $t(
                  '不标价的规格（区域、线路、镜像等）会照常建成可选项，不参与计价'
                )
              }}
            </kit-text>
          </template>
        </div>
        <el-form-item :label="$t('创建后上架')" style="margin-top: 12px">
          <el-switch v-model="form.publish" />
        </el-form-item>
      </template>

      <!-- ③ 规格 -->
      <template v-else-if="step === 2">
        <el-radio-group v-model="form.preset" style="display: block">
          <div v-for="p in SPEC_PRESETS" :key="p.key" class="qc-preset">
            <el-radio :value="p.key">
              <b>{{ p.title }}</b>
              <span class="qc-preset-desc">{{ p.description }}</span>
            </el-radio>
            <div
              v-if="p.items.length && form.preset === p.key"
              class="qc-preset-items"
            >
              <!-- 每项三种模式：客户可选=建规格（滑块/下拉）；固定值=不建规格、写进开通参数按此值开通；不启用=两边都不带 -->
              <div v-for="it in p.items" :key="it.code" class="qc-spec-row">
                <span class="qc-spec-name"
                  >{{ it.name }}（{{ it.code
                  }}{{ it.unit ? '，' + it.unit : '' }}）</span
                >
                <el-radio-group v-model="specModes[it.code]" size="small">
                  <el-radio-button value="choose">{{
                    $t('客户可选')
                  }}</el-radio-button>
                  <el-radio-button value="fixed">{{
                    $t('固定值')
                  }}</el-radio-button>
                  <el-radio-button value="off">{{
                    $t('不启用')
                  }}</el-radio-button>
                </el-radio-group>
                <!-- 客户可选的展现形式：滑块自由拖 / 档位只给固定几档（如 CPU 2、4、8 核） -->
                <template
                  v-if="
                    specModes[it.code] === 'choose' &&
                    it.input_type !== 'select'
                  "
                >
                  <el-select
                    v-model="specWidget[it.code]"
                    size="small"
                    style="width: 92px"
                  >
                    <el-option value="slider" :label="$t('滑块')" />
                    <el-option value="options" :label="$t('档位')" />
                  </el-select>
                  <el-input
                    v-if="specWidget[it.code] === 'options'"
                    v-model="specTiers[it.code]"
                    size="small"
                    style="width: 150px"
                    :placeholder="$t('如 2,4,8')"
                  >
                    <template v-if="it.unit" #suffix>{{ it.unit }}</template>
                  </el-input>
                </template>
                <!-- 固定值：下拉型选一档，数值型直接填 -->
                <el-select
                  v-if="specModes[it.code] === 'fixed' && it.options?.length"
                  v-model="specFixed[it.code]"
                  size="small"
                  style="width: 150px"
                >
                  <el-option
                    v-for="o in it.options"
                    :key="o.value"
                    :value="o.value"
                    :label="o.label"
                  />
                </el-select>
                <el-input
                  v-else-if="specModes[it.code] === 'fixed'"
                  v-model="specFixed[it.code]"
                  size="small"
                  style="width: 110px"
                  :placeholder="it.default_value || '0'"
                >
                  <template v-if="it.unit" #suffix>{{ it.unit }}</template>
                </el-input>
              </div>
            </div>
          </div>
        </el-radio-group>
        <kit-text type="placeholder" size="xs">
          {{
            $t(
              '规格建好后可在「规格」页逐条微调（取值范围、默认值、选项与价格系数）'
            )
          }}
        </kit-text>
      </template>

      <!-- ④ 定价 -->
      <template v-else>
        <el-alert
          type="info"
          :closable="false"
          :title="
            $t(
              '填月付价，其它周期按「月数 ×（1 − 折扣）」自动算出，手动改过的周期不再覆盖；最终价 = 基础价 + Σ 规格数量 × 规格单价'
            )
          "
          style="margin-bottom: 10px"
        />
        <div class="qc-sub">{{ $t('周期价格') }}</div>
        <el-table :data="cycles" size="small" border>
          <el-table-column width="52" align="center">
            <template #default="{ row }"
              ><el-checkbox v-model="row.enabled"
            /></template>
          </el-table-column>
          <el-table-column :label="$t('周期')" width="90">
            <template #default="{ row }">{{ row.label }}</template>
          </el-table-column>
          <el-table-column :label="$t('折扣 %')" width="110">
            <template #default="{ row }">
              <el-input
                v-if="row.cycle !== 1"
                v-model="row.discount"
                :disabled="!row.enabled"
                placeholder="0"
                @input="row.manual = false"
              />
              <span v-else>—</span>
            </template>
          </el-table-column>
          <el-table-column :label="$t('基础价（元）')">
            <template #default="{ row }">
              <el-input
                v-model="row.price"
                :disabled="!row.enabled"
                placeholder="0.00"
                @input="row.cycle !== 1 && (row.manual = true)"
              />
            </template>
          </el-table-column>
          <el-table-column :label="$t('续费价（元，可空）')">
            <template #default="{ row }">
              <el-input
                v-model="row.renewal"
                :disabled="!row.enabled"
                :placeholder="$t('同基础价')"
              />
            </template>
          </el-table-column>
        </el-table>

        <template v-if="unitSpecs.length">
          <div class="qc-sub" style="margin-top: 14px">
            {{
              $t(
                '规格单价（元 / 月）：滑块按客户选的数量 × 单价；档位则每一档单独填月价；其它周期按上表折扣推算'
              )
            }}
          </div>
          <el-table :data="unitSpecs" size="small" border>
            <el-table-column :label="$t('规格')" width="140">
              <template #default="{ row }"
                >{{ row.name }}（{{ row.code }}）</template
              >
            </el-table-column>
            <el-table-column :label="$t('单位')" width="90">
              <template #default="{ row }">{{ row.unit || '-' }}</template>
            </el-table-column>
            <el-table-column :label="$t('单价（元/单位/月）')">
              <template #default="{ row }">
                <div v-if="isTierRow(row.code)" class="qc-tiers">
                  <span
                    v-for="v in parseTiers(row.code)"
                    :key="v"
                    class="qc-tier"
                  >
                    <span class="qc-tier__v">{{ tierLabel(row.code, v) }}</span>
                    <el-input
                      v-model="row.tierPrices[v]"
                      placeholder="0"
                      style="width: 90px"
                    />
                  </span>
                  <kit-text
                    v-if="!parseTiers(row.code).length"
                    type="placeholder"
                    size="xs"
                  >
                    {{ $t('先回上一步填可选档位') }}
                  </kit-text>
                </div>
                <el-input
                  v-else
                  v-model="row.unitPrice"
                  placeholder="0 = 不按此规格计价"
                />
              </template>
            </el-table-column>
          </el-table>
        </template>

        <el-form-item :label="$t('币种')" style="margin-top: 12px">
          <el-select v-model="form.currency" style="width: 140px">
            <el-option
              v-for="c in currencyOptions"
              :key="c.code"
              :value="c.code"
              :label="c.code + (c.is_base ? $t('（本位币）') : '')"
            />
          </el-select>
        </el-form-item>
        <el-form-item :label="$t('创建后上架')">
          <el-switch v-model="form.publish" />
          <kit-text type="placeholder" size="xs" style="margin-left: 10px">
            {{ $t('不上架的话在商品列表里随时可以改状态') }}
          </kit-text>
        </el-form-item>
      </template>
    </el-form>

    <template #footer>
      <el-button v-if="step > 0" @click="step--">{{ $t('上一步') }}</el-button>
      <el-button v-if="step < lastStep" type="primary" @click="next">{{
        $t('下一步')
      }}</el-button>
      <el-button
        v-else
        type="primary"
        :loading="submitting"
        :disabled="followMode && (!preview || previewStale)"
        @click="submit"
        >{{ $t('创建商品') }}</el-button
      >
    </template>
  </kit-modal>
</template>

<script setup lang="ts">
  import { ref, reactive, computed, watch } from 'vue';
  import { useI18n } from '#/admin/kit';
  import { KitMessage } from '#/admin/kit';
  import { editionHas } from '#/console/edition';
  import type { FormInstance, FormRules } from 'element-plus';
  import {
    adminCreateCategory,
    adminCreateResourceType,
    adminCreateProduct,
    adminDeleteProduct,
    adminUpstreamPreview,
    adminImportUpstreamProduct,
    type MarkupRule,
    adminCreatePricingPlan,
    adminBatchSavePricingItems,
    adminListPricingItems,
    adminBatchSavePricingTiers,
    adminCreateSpecTemplate,
    adminBatchSaveSpecOptions,
    adminListResourceTypes
  } from '@/api/smart/admin-catalog';
  import type { PluginItem } from '@/api/smart/admin-system';
  import type { CurrencyRow } from '@/api/smart/currency';
  import ProvisionParams from './provision-params.vue';
  import UpstreamManualPrice from './upstream-manual-price.vue';
  import { SPEC_PRESETS, type SpecPresetItem } from '../../spec-presets';
  import { currencyState, loadCurrencies } from '@/utils/currency';
  loadCurrencies();

  /** 这些插件兜底字段与规格步骤重叠，向导里隐藏——同一件事只在规格步骤填一次 */
  const SPEC_FALLBACK_KEYS = [
    'system_disk_size',
    'data_disk_size',
    'in_bw',
    'out_bw',
    'ip_num',
    'network_type',
    'snap_num',
    'backup_num'
  ];

  const props = defineProps<{
    modelValue: boolean;
    categories: { id: number; name: string }[];
    resourceTypes: any[];
    provisioners: PluginItem[];
  }>();
  const emit = defineEmits<{
    (e: 'update:modelValue', v: boolean): void;
    (e: 'created', id: number): void;
  }>();
  const { t } = useI18n();

  const step = ref(0);
  const formRef = ref<FormInstance>();
  const ppRef = ref<any>(null);
  const submitting = ref(false);
  const form = reactive({
    name: '',
    code: '',
    category_id: undefined as number | undefined,
    resource_type_id: undefined as number | undefined,
    billing_type: 1,
    description: '',
    currency: currencyState.base,
    preset: 'vm',
    publish: true,
    /** custom=自定价（原流程） follow=跟随上游（拉规格与原价，套加价规则） */
    pricing_mode: 'custom' as 'custom' | 'follow'
  });
  const followMode = computed(() => form.pricing_mode === 'follow');
  const lastStep = computed(() => (followMode.value ? 2 : 3));
  const markup = reactive<MarkupRule>({
    type: 'fixed',
    value: '0',
    rounding: 'cent',
    basis: 'cost'
  });
  const preview = ref<any>(null);
  const previewLoading = ref(false);
  const previewError = ref('');
  /** 加价规则改过但还没点「重算」：预览和规则对不上，不许创建 */
  const previewStale = ref(false);
  /** 这个渠道这次没拿到上游官网标准价（老版本魔方、老财务面）：按标准价定价那档禁选 */
  const stdUnsupported = computed(
    () => !!preview.value && preview.value.std_price_supported === false
  );
  /** 档位差价怎么显示：0 = 含在基础价；正数带 +；负数原样（上游把更便宜的档排在默认档后面） */
  const deltaText = (v: string | undefined | null) => {
    if (v == null || v === '') return '—';
    const n = Number(v);
    if (!Number.isFinite(n)) return v;
    if (n === 0) return t('含在基础价');
    return n > 0 ? `+${v}` : v;
  };
  /** 阶梯规格的行：取第一个有阶梯的周期当骨架，各周期按 start 对齐 */
  const tierRows = (sp: any) => {
    const tiers = sp.tiers || {};
    for (const key of Object.keys(tiers)) {
      if (Array.isArray(tiers[key]) && tiers[key].length) return tiers[key];
    }
    return [];
  };
  const tierRangeText = (row: any, unit: string) => {
    const u = unit || '';
    if (!row.end) return `${row.start}${u} ${t('起')}`;
    return `${row.start}-${Number(row.end) - 1}${u}`;
  };
  /** 阶梯差价：单价×数量 ± 固定费；单价与固定费都为 0 就是"含在基础价" */
  const tierText = (tiers: any[] | undefined, start: string) => {
    const tr = (tiers || []).find((x: any) => x.start === start);
    if (!tr) return '—';
    const flat = Number(tr.flat);
    if (Number(tr.unit) === 0 && flat === 0) return t('含在基础价');
    const sign = flat < 0 ? '−' : '+';
    return `${tr.unit}/${t('单位')} ${sign} ${Math.abs(flat).toFixed(2)}`;
  };
  watch(markup, () => {
    if (preview.value) previewStale.value = true;
  });
  /** 标价币种可选项：已启用币种；没拉到就只有本位币 */
  const currencyOptions = computed(() => {
    const enabled = currencyState.list.filter((c) => c.enabled);
    return enabled.length
      ? enabled
      : [{ code: currencyState.base, is_base: true } as CurrencyRow];
  });
  const newCategory = ref(false);
  const newCategoryName = ref('');
  const newResType = ref(false);
  const newResTypeName = ref('');
  const newResTypeProvisioner = ref('manual');
  const provisionParams = reactive<Record<string, string>>({});
  /** 就地新建的资源类型：进入第 ② 步时先真正创建，好让开通参数组件按它的 provisioner 渲染 */
  const createdResType = ref<any>(null);
  const createdCategoryId = ref<number>(0);

  const provisionerTitle = (name: string) =>
    props.provisioners.find((p) => p.name === name)?.title || name;
  const effectiveResourceTypes = computed(() =>
    createdResType.value
      ? [...props.resourceTypes, createdResType.value]
      : props.resourceTypes
  );
  const effectiveResourceType = computed(
    () =>
      createdResType.value ||
      props.resourceTypes.find((r) => r.id === form.resource_type_id)
  );
  const hasProvisioner = computed(() => {
    const pt = effectiveResourceType.value?.provisioner_type;
    return !!pt && pt !== 'manual';
  });

  // ---------- 定价：周期与折扣 ----------
  // months：该周期折合多少个月；hourly 用 1/720（30 天 × 24 小时）
  const cycles = reactive([
    {
      cycle: 1,
      label: t('月付'),
      months: 1,
      enabled: true,
      discount: '0',
      price: '',
      renewal: '',
      manual: false
    },
    {
      cycle: 2,
      label: t('季付'),
      months: 3,
      enabled: true,
      discount: '5',
      price: '',
      renewal: '',
      manual: false
    },
    {
      cycle: 3,
      label: t('半年付'),
      months: 6,
      enabled: true,
      discount: '10',
      price: '',
      renewal: '',
      manual: false
    },
    {
      cycle: 4,
      label: t('年付'),
      months: 12,
      enabled: true,
      discount: '15',
      price: '',
      renewal: '',
      manual: false
    },
    {
      cycle: 5,
      label: t('按小时'),
      months: 1 / 720,
      enabled: false,
      discount: '0',
      price: '',
      renewal: '',
      manual: false
    }
  ]);
  const money2 = (n: number) => (Math.round(n * 100) / 100).toFixed(2);
  /** 按月付价与折扣推算其它周期（手动改过的不动） */
  const deriveCyclePrices = () => {
    const monthly = Number(cycles[0].price);
    if (!(monthly >= 0) || cycles[0].price === '') return;
    for (const c of cycles) {
      if (c.cycle === 1 || c.manual) continue;
      const off = Math.min(Math.max(Number(c.discount) || 0, 0), 100) / 100;
      const v = monthly * c.months * (1 - off);
      c.price =
        c.cycle === 5 ? (Math.round(v * 10000) / 10000).toFixed(4) : money2(v);
    }
  };
  watch(
    () => [cycles[0].price, ...cycles.map((c) => c.discount)],
    deriveCyclePrices
  );
  /** 周期倍率：该周期的规格单价 = 月单价 × months × (1 − 折扣) */
  const cycleFactor = (c: (typeof cycles)[number]) =>
    c.months * (1 - Math.min(Math.max(Number(c.discount) || 0, 0), 100) / 100);

  // ---------- 规格单价（滑块/输入型按数量计价；下拉型靠选项的价格系数） ----------
  const unitSpecs = computed(() => {
    const preset = SPEC_PRESETS.find((p) => p.key === form.preset);
    return unitPriceRows.filter(
      (r) =>
        preset?.items.some((it) => it.code === r.code) &&
        specModes[r.code] === 'choose'
    );
  });
  const unitPriceRows = reactive<
    {
      code: string;
      name: string;
      unit: string;
      unitPrice: string;
      tierPrices: Record<string, string>;
    }[]
  >([]);
  /** 每个规格项的模式：choose=客户可选（建规格） fixed=固定值（写进开通参数） off=不启用 */
  const specModes = reactive<Record<string, 'choose' | 'fixed' | 'off'>>({});
  const specFixed = reactive<Record<string, string>>({});
  /** 客户可选的形式：slider=滑块，options=档位（select，逗号分隔的数值档） */
  const specWidget = reactive<Record<string, 'slider' | 'options'>>({});
  const specTiers = reactive<Record<string, string>>({});
  const presetItem = (code: string) =>
    SPEC_PRESETS.find((p) => p.key === form.preset)?.items.find(
      (it) => it.code === code
    );
  /** 预设里选项值全是数字的下拉（快照数/盘性能档位等）：能按档单独定价 */
  const isNumericSelect = (it?: SpecPresetItem) =>
    !!it &&
    it.input_type === 'select' &&
    !!it.options?.length &&
    it.options.every((o) => o.value !== '' && !isNaN(Number(o.value)));
  /** 档位值：预设下拉取选项值；滑块转档位取逗号/空格分隔的输入 → 去重、按数值升序 */
  const parseTiers = (code: string) => {
    const it = presetItem(code);
    const raw = isNumericSelect(it)
      ? (it!.options || []).map((o) => o.value)
      : (specTiers[code] || '')
          .split(/[,，\s]+/)
          .map((v) => v.trim())
          .filter((v) => v !== '' && Number(v) >= 0);
    return [...new Set(raw)].sort((a, b) => Number(a) - Number(b));
  };
  const tierLabel = (code: string, v: string) => {
    const it = presetItem(code);
    return (
      it?.options?.find((o) => o.value === v)?.label ?? `${v}${it?.unit || ''}`
    );
  };
  const isTierRow = (code: string) =>
    specModes[code] === 'choose' &&
    (specWidget[code] === 'options' || isNumericSelect(presetItem(code)));
  watch(
    () => form.preset,
    () => {
      unitPriceRows.splice(0, unitPriceRows.length);
      const preset = SPEC_PRESETS.find((p) => p.key === form.preset);
      for (const it of preset?.items || []) {
        if (specModes[it.code] === undefined)
          specModes[it.code] = it.optional ? 'off' : 'choose';
        if (specFixed[it.code] === undefined)
          specFixed[it.code] = it.default_value || it.options?.[0]?.value || '';
        if (specWidget[it.code] === undefined) specWidget[it.code] = 'slider';
        if (specTiers[it.code] === undefined) specTiers[it.code] = '';
        // 非数值下拉（如独服 CPU 型号）靠选项的价格系数计价，不进单价表
        if (it.input_type === 'select' && !isNumericSelect(it)) continue;
        unitPriceRows.push({
          code: it.code,
          name: it.name,
          unit: it.unit || '',
          unitPrice: '',
          tierPrices: {}
        });
      }
    },
    { immediate: true }
  );

  const rules = computed<FormRules>(() => ({
    name: [{ required: true, message: t('请输入商品名称'), trigger: 'blur' }],
    category_id: newCategory.value
      ? []
      : [{ required: true, message: t('请选择分类'), trigger: 'change' }],
    resource_type_id: newResType.value
      ? []
      : [{ required: true, message: t('请选择资源类型'), trigger: 'change' }]
  }));

  const autoCode = (name: string) => {
    const base =
      (name || 'p')
        .replace(/[^a-zA-Z0-9]+/g, '')
        .toLowerCase()
        .slice(0, 20) || 'p';
    return `${base}_${Date.now().toString(36)}`;
  };

  /** 就地新建分类/资源类型：进入第 ② 步前落库（资源类型的 provisioner 决定第 ② 步长什么样） */
  const ensureCategoryAndResType = async () => {
    if (newCategory.value && !createdCategoryId.value) {
      if (!newCategoryName.value.trim()) throw new Error(t('请输入新分类名称'));
      const r: any = await adminCreateCategory({
        name: newCategoryName.value.trim(),
        code: autoCode(newCategoryName.value),
        status: 1,
        sort_order: 0
      });
      createdCategoryId.value = Number(r?.id);
      if (!createdCategoryId.value) throw new Error(t('分类创建失败'));
    }
    if (newResType.value && !createdResType.value) {
      if (!newResTypeName.value.trim())
        throw new Error(t('请输入新资源类型名称'));
      const r: any = await adminCreateResourceType({
        name: newResTypeName.value.trim(),
        code: autoCode(newResTypeName.value),
        provisioner_type: newResTypeProvisioner.value,
        status: 1,
        sort_order: 0
      });
      const id = Number(r?.id);
      if (!id) throw new Error(t('资源类型创建失败'));
      const list: any = await adminListResourceTypes({ page: 1, limit: 100 });
      createdResType.value = (list.list || []).find(
        (x: any) => x.id === id
      ) || {
        id,
        name: newResTypeName.value,
        provisioner_type: newResTypeProvisioner.value
      };
    }
  };

  /** 跟随上游要交给后端的开通参数：接入点 / 上游商品 / 固定配置项，只带非空值 */
  const collectProvisionParams = () => {
    const pp: Record<string, string> = {};
    for (const [k, v] of Object.entries(provisionParams)) {
      if (v !== undefined && v !== null && String(v).trim() !== '')
        pp[k] = String(v);
    }
    return pp;
  };

  // 请求序号：连点两次「重算」时，慢的旧响应不能盖掉新的
  let previewSeq = 0;
  const loadPreview = async () => {
    const rt = effectiveResourceType.value;
    if (!rt) return;
    const seq = ++previewSeq;
    previewLoading.value = true;
    previewError.value = '';
    try {
      const d = await adminUpstreamPreview({
        resource_type_id: rt.id,
        ...collectProvisionParams(),
        markup_type: markup.type,
        markup_value: markup.value,
        rounding: markup.rounding,
        markup_basis: markup.basis || 'cost'
      });
      if (seq !== previewSeq) return;
      preview.value = d;
      previewStale.value = false;
    } catch (e: any) {
      if (seq !== previewSeq) return;
      preview.value = null;
      previewError.value = e?.message || t('读取上游失败');
    } finally {
      if (seq === previewSeq) previewLoading.value = false;
    }
  };

  const next = async () => {
    if (step.value === 0) {
      const ok = await formRef.value?.validate?.().catch(() => false);
      if (!ok) return;
      try {
        await ensureCategoryAndResType();
      } catch (e: any) {
        KitMessage.error(e?.message || t('创建失败'));
        return;
      }
      if (followMode.value && !hasProvisioner.value) {
        KitMessage.warning(t('该资源类型不对接上游，只能自定价'));
        form.pricing_mode = 'custom';
      }
    }
    if (step.value === 1 && followMode.value) {
      const pp = collectProvisionParams();
      if (!pp.upstream_product_id && !pp.upstream_pid) {
        KitMessage.warning(t('请先选择上游商品'));
        return;
      }
      step.value++;
      loadPreview();
      return;
    }
    step.value++;
  };

  /** 跟随上游：一个接口把商品、规格、方案、档位价全建好 */
  const submitFollow = async () => {
    if (!preview.value) {
      KitMessage.error(previewError.value || t('先拿到上游预览再创建'));
      return;
    }
    if (previewStale.value) {
      KitMessage.warning(t('加价规则已改动，请先点「重算」刷新预览'));
      return;
    }
    if (!Number.isFinite(Number(markup.value))) {
      KitMessage.error(t('加价数值不是数字'));
      return;
    }
    // 按上游标准价定价时负数是折扣（-10 = 官网价九折）；按成本价定价时负数就是亏本卖
    if (markup.basis !== 'standard' && !(Number(markup.value) >= 0)) {
      KitMessage.error(t('加价数值须为非负数'));
      return;
    }
    submitting.value = true;
    try {
      const r: any = await adminImportUpstreamProduct({
        name: form.name,
        code: form.code || undefined,
        description: form.description || undefined,
        category_id: newCategory.value
          ? createdCategoryId.value
          : form.category_id,
        resource_type_id: newResType.value
          ? createdResType.value?.id
          : form.resource_type_id,
        billing_type: form.billing_type,
        status: form.publish ? 1 : 3,
        provision_params: collectProvisionParams(),
        markup: { ...markup }
      });
      const productId = Number(r?.id);
      KitMessage.success(
        t('商品已创建：{c} 个周期、{s} 项规格', {
          c: r?.cycles ?? 0,
          s: r?.specs ?? 0
        }) +
          (Number(r?.rules ?? 0) > 0
            ? t('、{n} 条组合规则', { n: r.rules })
            : '') +
          (form.publish ? t('，已上架') : '')
      );
      emit('created', productId);
      emit('update:modelValue', false);
      reset();
    } catch (e: any) {
      KitMessage.error(e?.message || t('创建失败'));
    } finally {
      submitting.value = false;
    }
  };

  const validatePricing = () => {
    const enabled = cycles.filter((c) => c.enabled);
    if (!enabled.length) return t('至少勾选一个周期');
    if (enabled.some((c) => c.price === '' || !(Number(c.price) >= 0)))
      return t('请填写已勾选周期的基础价');
    const badPrice = (p: string) => p !== '' && !(Number(p) >= 0);
    if (
      unitSpecs.value.some((r) =>
        isTierRow(r.code)
          ? Object.values(r.tierPrices).some(badPrice)
          : badPrice(r.unitPrice)
      )
    ) {
      return t('规格单价须为非负数');
    }
    return '';
  };

  const submit = async () => {
    if (followMode.value) {
      await submitFollow();
      return;
    }
    const msg = validatePricing();
    if (msg) {
      KitMessage.error(msg);
      return;
    }
    submitting.value = true;
    let productId = 0;
    try {
      const body: any = {
        name: form.name,
        code: form.code || autoCode(form.name),
        category_id: newCategory.value
          ? createdCategoryId.value
          : form.category_id,
        resource_type_id: newResType.value
          ? createdResType.value?.id
          : form.resource_type_id,
        billing_type: form.billing_type,
        status: form.publish ? 1 : 0,
        description: form.description || undefined
      };
      // 开通参数组件只在第 ② 步挂载，提交时 ppRef 已经是 null —— 直接从向导持有的
      // 参数对象取（组件原地写在这个对象上），只带非空值
      {
        const pp: Record<string, string> = {};
        if (hasProvisioner.value) {
          for (const [k, v] of Object.entries(provisionParams)) {
            if (v !== undefined && v !== null && String(v).trim() !== '')
              pp[k] = String(v);
          }
        }
        // 「固定值」的规格：不建规格模板，按规格编码写进开通参数（插件按同名键兜底取值）
        const presetSel = SPEC_PRESETS.find((p) => p.key === form.preset);
        for (const it of presetSel?.items || []) {
          if (specModes[it.code] === 'fixed') {
            const v =
              String(specFixed[it.code] ?? '').trim() || it.default_value || '';
            if (v !== '') pp[it.code] = v;
          }
        }
        if (Object.keys(pp).length) body.provision_params = pp;
      }
      const r: any = await adminCreateProduct(body);
      productId = Number(r?.id);
      if (!productId) throw new Error(t('商品创建失败'));

      // 规格模板（先建：定价项按规格编码计价，规格页也能看到）
      const preset = SPEC_PRESETS.find((p) => p.key === form.preset);
      let sort = 0;
      for (const it of preset?.items || []) {
        if (specModes[it.code] !== 'choose') continue; // 固定值/不启用：不建规格
        // 档位：把滑块改成下拉，档位值来自逗号分隔输入；数值档照样参与「数量 × 规格单价」计价
        const asOptions =
          it.input_type !== 'select' && specWidget[it.code] === 'options';
        const tierValues = asOptions ? parseTiers(it.code) : [];
        if (asOptions && !tierValues.length) {
          throw new Error(
            t('「{name}」选了档位形式，请填可选档位（如 2,4,8）', {
              name: it.name
            })
          );
        }
        const sr: any = await adminCreateSpecTemplate(productId, {
          product_id: productId,
          name: it.name,
          code: it.code,
          input_type: asOptions ? 'select' : it.input_type,
          unit: it.unit || '',
          // 接口契约：min/max/step 是字符串，required 是 0/1
          min_value:
            it.min_value !== undefined ? String(it.min_value) : undefined,
          max_value:
            it.max_value !== undefined ? String(it.max_value) : undefined,
          step: it.step !== undefined ? String(it.step) : undefined,
          default_value: asOptions ? tierValues[0] : it.default_value || '',
          required: it.required === false ? 0 : 1,
          sort_order: sort++,
          status: 1
        });
        const tid = Number(sr?.id);
        if (tid && asOptions) {
          await adminBatchSaveSpecOptions(
            tid,
            tierValues.map((v, i) => ({
              label: `${v}${it.unit ? ' ' + it.unit : ''}`,
              value: v,
              price_factor: '1', // 数值档按「数量 × 规格单价」计价，系数留 1
              sort_order: i,
              status: 1
            }))
          );
        }
        if (tid && it.options?.length) {
          await adminBatchSaveSpecOptions(
            tid,
            it.options.map((o, i) => ({ ...o, sort_order: i, status: 1 }))
          );
        }
      }

      // 定价方案：每个勾选周期一张；规格单价按周期倍率折算成该方案的计价项
      const priced = unitSpecs.value.filter(
        (r) => !isTierRow(r.code) && Number(r.unitPrice) > 0
      );
      // 档位规格：每一档一个价，用计价引擎的「阶梯」表达——区间 [本档, 下一档) 的固定费 = 该档月价
      const tieredRows = unitSpecs.value.filter(
        (r) =>
          isTierRow(r.code) &&
          parseTiers(r.code).some((v) => Number(r.tierPrices[v]) > 0)
      );
      // 小时付保留 4 位小数，其它周期 2 位
      const amt = (n: number, cycle: number) =>
        cycle === 5 ? (Math.round(n * 10000) / 10000).toFixed(4) : money2(n);
      for (const c of cycles.filter((x) => x.enabled)) {
        const pr: any = await adminCreatePricingPlan(productId, {
          product_id: productId,
          name: c.label,
          billing_type: form.billing_type,
          billing_cycle: c.cycle,
          base_price: money2(Number(c.price)),
          renewal_price: c.renewal ? money2(Number(c.renewal)) : '',
          currency: form.currency,
          priority: 1,
          status: 1
        });
        const planId = Number(pr?.id);
        if (planId && (priced.length || tieredRows.length)) {
          const factor = cycleFactor(c);
          await adminBatchSavePricingItems(planId, [
            ...priced.map((r, i) => ({
              spec_code: r.code,
              name: r.name,
              price_type: 'per_unit',
              unit_price: amt(Number(r.unitPrice) * factor, c.cycle),
              unit: r.unit,
              min_quantity: 0,
              sort_order: i
            })),
            ...tieredRows.map((r, i) => ({
              spec_code: r.code,
              name: r.name,
              price_type: 'tiered',
              unit_price: '0',
              unit: r.unit,
              min_quantity: 0,
              sort_order: priced.length + i
            }))
          ]);
          if (tieredRows.length) {
            // 批量保存不回传 id，按 spec_code 从列表里找回来再挂阶梯
            const d: any = await adminListPricingItems(planId, {
              page: 1,
              limit: 100
            });
            const items: any[] = d?.list || [];
            for (const r of tieredRows) {
              const item = items.find((x) => x.spec_code === r.code);
              if (!item?.id)
                throw new Error(
                  t('计价项「{name}」未找到，无法保存档位价格', {
                    name: r.name
                  })
                );
              const vals = parseTiers(r.code);
              await adminBatchSavePricingTiers(
                item.id,
                vals.map((v, i) => ({
                  start_quantity: v,
                  end_quantity: vals[i + 1] ?? '',
                  unit_price: '0',
                  flat_price: amt(
                    Number(r.tierPrices[v] || 0) * factor,
                    c.cycle
                  )
                }))
              );
            }
          }
        }
      }
      KitMessage.success(t('商品已创建') + (form.publish ? t('，已上架') : ''));
      emit('created', productId);
      emit('update:modelValue', false);
      reset();
    } catch (e: any) {
      // 半成品比没有更麻烦：定价/规格没建全的商品客户下不了单，直接删掉让人重来
      if (productId) await adminDeleteProduct(productId).catch(() => {});
      KitMessage.error(e?.message || t('创建失败'));
    } finally {
      submitting.value = false;
    }
  };

  const reset = () => {
    step.value = 0;
    Object.assign(form, {
      name: '',
      code: '',
      category_id: undefined,
      resource_type_id: undefined,
      billing_type: 1,
      description: '',
      currency: currencyState.base,
      preset: 'vm',
      publish: true,
      pricing_mode: 'custom'
    });
    Object.assign(markup, {
      type: 'fixed',
      value: '0',
      rounding: 'cent',
      basis: 'cost'
    });
    preview.value = null;
    previewStale.value = false;
    previewError.value = '';
    newCategory.value = false;
    newCategoryName.value = '';
    newResType.value = false;
    newResTypeName.value = '';
    newResTypeProvisioner.value = 'manual';
    createdResType.value = null;
    createdCategoryId.value = 0;
    Object.keys(provisionParams).forEach((k) => delete provisionParams[k]);
    const defaults = ['0', '5', '10', '15', '0'];
    cycles.forEach((c, i) =>
      Object.assign(c, {
        enabled: i < 4,
        discount: defaults[i],
        price: '',
        renewal: '',
        manual: false
      })
    );
    unitPriceRows.forEach((r) => {
      r.unitPrice = '';
      r.tierPrices = {};
    });
    Object.keys(specModes).forEach((k) => delete specModes[k]);
    Object.keys(specFixed).forEach((k) => delete specFixed[k]);
    Object.keys(specWidget).forEach((k) => delete specWidget[k]);
    Object.keys(specTiers).forEach((k) => delete specTiers[k]);
    const preset = SPEC_PRESETS.find((p) => p.key === form.preset);
    for (const it of preset?.items || []) {
      specModes[it.code] = it.optional ? 'off' : 'choose';
      specFixed[it.code] = it.default_value || it.options?.[0]?.value || '';
      specWidget[it.code] = 'slider';
      specTiers[it.code] = '';
    }
  };

  watch(
    () => props.modelValue,
    (v) => {
      if (v) reset();
    }
  );
</script>

<style lang="scss" scoped>
  .qc-opt-hint {
    margin-left: 8px;
    font-size: 12px;
    color: var(--el-text-color-placeholder);
  }
  .qc-loss {
    color: var(--el-color-danger);
  }
  .qc-markup {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .qc-up {
    color: var(--el-text-color-secondary);
  }
  .qc-preset {
    padding: 8px 10px;
    border: 1px solid var(--el-border-color-lighter);
    border-radius: 6px;
    margin-bottom: 8px;
  }
  .qc-preset-desc {
    margin-left: 8px;
    color: var(--el-text-color-secondary);
    font-size: 12px;
  }
  .qc-preset-items {
    margin: 6px 0 0 24px;
  }
  .qc-spec-row {
    display: flex;
    align-items: center;
    gap: 10px;
    margin: 4px 0;
  }
  .qc-spec-name {
    width: 220px;
    font-size: 12.5px;
    color: var(--el-text-color-regular);
  }
  .qc-tiers {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px 14px;
  }
  .qc-tier {
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }
  .qc-tier__v {
    white-space: nowrap;
  }
  .qc-sub {
    font-size: 13px;
    font-weight: 600;
    margin-bottom: 6px;
  }
</style>
