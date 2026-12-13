<script lang="ts" setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { useTabbarStore } from '@vben/stores';

import { money } from '#/api/shop';
import { parseDesc } from '#/api/storefront';
import { editionHas } from '#/console/edition';
import { t } from '#/console/i18n';
import OsIcon from '#/views/instance/parts/os-icon.vue';

import { OFF_SALE_TEXT, useConfigure } from './use-configure';

/**
 * 配置并购买一个商品（登录后控制台里的版式）。
 * 对应原型 reports/console-2026-11.prototype.html 的「选购页」：
 * 左边分段选配，右边吸顶的配置概要，底部固定应付金额和两个按钮。
 *
 * 选配、组合规则联动、试算、加车和下单的逻辑都在 use-configure.ts，
 * 和访客看到的官网版式（guest-configure.vue）共用，这里只管版式。
 * 商品勾了线路时，「地域」一段换成「地域 → 可用区 → 线路」（第三步一期）；没勾的和原来一模一样。
 * 商品所在的分类停用 / 删掉后（offSale，2.6.0.0）：页面照常能看，顶上写明暂不可购买，两个按钮禁用。
 */
const {
  addonAmount,
  addonOn,
  addons,
  busy,
  chosenAddons,
  cycles,
  cycleText,
  editingLine,
  families,
  imageVersion,
  isGroupedOs,
  osGroupsOf,
  pickSpecFamily,
  specFamily,
  specVersions,
  fields,
  form,
  hi,
  images,
  inputs,
  lines,
  lo,
  load,
  loading,
  MAX_QTY,
  missing,
  needRealname,
  offSale,
  optionsOf,
  pickRegion,
  pickRoute,
  pickZone,
  placementsFailed,
  placeRegion,
  placeRegions,
  placeRoute,
  placeZone,
  placeZones,
  regionBuyable,
  routeMode,
  routeReason,
  zoneBuyable,
  originalTotal,
  pickedImage,
  pickFamily,
  price,
  product,
  quoteError,
  quoting,
  regions,
  resumed,
  routeChanged,
  saved,
  setQuantity,
  setSpec,
  specs,
  specText,
  stepOf,
  stepSpec,
  submit,
  toggleAddon,
  total,
  versionCount,
  versions,
  visibleSpecs,
} = useConfigure();

/** 商品简介只取第一行：后面的「名称：值」行是给官网商品卡用的规格，不是一句话介绍 */
const intro = computed(() => parseDesc(product.value?.description).intro);

/**
 * 多页签开着时，把这一页的页签标题换成商品名（不然开几个商品都叫「配置商品」分不清）。
 * 这一页没开页签缓存，离开就销毁；仍然只在地址还是自己的时候设，免得跳走的那一下改到别的页签头上。
 * 取仓库出错（比如单测里没装 pinia）不影响页面。
 */
const tabRoute = useRoute();
const ownPath = tabRoute?.path;
watch(
  () => product.value?.name,
  (name) => {
    if (!name || !tabRoute || tabRoute.path !== ownPath) return;
    try {
      const tabs = useTabbarStore();
      tabs.setUpdateTime();
      void tabs.setTabTitle(tabRoute, name);
    } catch {
      /* 页签标题只是锦上添花 */
    }
  },
  { immediate: true },
);

/** 数值型规格下面那句「可选 1 到 64，每次 2」：四种情况各写一整句 */
function rangeHint(sp: Parameters<typeof lo>[0]) {
  const args = { max: hi(sp), min: lo(sp), step: stepOf(sp) };
  if (args.max > 0)
    return args.step > 1
      ? t('可选 {min} 到 {max}，每次 {step}', args)
      : t('可选 {min} 到 {max}', args);
  return args.step > 1
    ? t('可选 {min}，每次 {step}', args)
    : t('可选 {min}', args);
}

/* 底部价格条的左边界：等于内容区的左边界 */
const root = ref<HTMLElement>();
let ro: ResizeObserver | undefined;
let dockTimers: Array<ReturnType<typeof setTimeout>> = [];
function placeDock() {
  const el = root.value;
  if (el) {
    el.style.setProperty(
      '--dock-left',
      `${Math.max(0, Math.round(el.getBoundingClientRect().left))}px`,
    );
  }
}

onMounted(() => {
  load();
  placeDock();
  // 页面切换有一小段滑入动画，动画中量到的位置是偏的：动画结束时再量，
  // 另外隔一会儿补量几次（动画被打断时收不到结束事件）
  dockTimers = [300, 600, 1200].map((ms) => setTimeout(placeDock, ms));
  window.addEventListener('transitionend', placeDock, true);
  window.addEventListener('animationend', placeDock, true);
  // 侧栏展开 / 收起、窗口缩放都会让内容区变宽变窄
  if (root.value && typeof ResizeObserver !== 'undefined') {
    ro = new ResizeObserver(placeDock);
    ro.observe(root.value);
  }
  window.addEventListener('resize', placeDock);
});
onBeforeUnmount(() => {
  dockTimers.forEach((timer) => clearTimeout(timer));
  ro?.disconnect();
  window.removeEventListener('transitionend', placeDock, true);
  window.removeEventListener('animationend', placeDock, true);
  window.removeEventListener('resize', placeDock);
});
</script>

<template>
  <div ref="root" v-loading="loading" class="cf">
    <header class="cf-head">
      <RouterLink class="cf-back" to="/buy">{{ t('选购产品') }}</RouterLink>
      <template v-if="product">
        <h1>{{ product.name }}</h1>
        <p v-if="intro" class="sc-muted sc-small">{{ intro }}</p>
      </template>
    </header>

    <div v-if="missing" class="sc-card cf-missing">
      <p>{{ t('这个商品不存在或已下架') }}</p>
      <RouterLink class="sc-btn" to="/buy">{{ t('回到选购产品') }}</RouterLink>
    </div>

    <div v-else-if="product" class="cf-body">
      <div class="cf-main">
        <!-- 分类停用 / 删掉了：目录里已经看不到这个商品，知道地址还能打开这一页。先说清楚不能买 -->
        <p v-if="offSale" class="cf-need cf-off" role="alert">
          {{ t('这个商品暂不可购买，不能加入购物车或下单。') }}
          <RouterLink to="/buy">{{ t('看看其它商品') }}</RouterLink>
        </p>
        <p v-if="resumed" class="cf-resumed">
          {{
            editionHas('membership')
              ? t(
                  '登录前选好的配置已经带回来了，价格按你的会员等级重新算过。密码这类内容没有保存，要重新填。',
                )
              : t(
                  '登录前选好的配置已经带回来了，价格按你的账号重新算过。密码这类内容没有保存，要重新填。',
                )
          }}
          <b v-if="routeChanged">{{
            t('线路和登录前选的不一样了，见下面的说明。')
          }}</b>
        </p>
        <!-- 线路没取到：不知道商品勾没勾线路，不当成老商品——说清楚、给重试，取到之前不让提交 -->
        <section v-if="placementsFailed" class="sc-card cf-sec" role="alert">
          <h2>{{ t('地域与线路') }}</h2>
          <p class="cf-row cf-need">
            {{ t('线路信息没有取到，暂时不能加入购物车或下单。') }}
            <button class="cf-retry" type="button" @click="load()">
              {{ t('重试') }}
            </button>
          </p>
        </section>
        <!-- 商品勾了线路：地域 → 可用区 → 线路依次选；不能买的列出来置灰写原因 -->
        <section v-else-if="routeMode" class="sc-card cf-sec">
          <h2>{{ t('地域与线路') }}</h2>
          <p v-if="routeChanged" class="cf-need cf-changed" role="alert">
            {{ routeChanged }}
          </p>
          <p v-if="placeRegions.length === 0" class="cf-row cf-hint">
            {{ t('这个商品暂时没有可选的线路，请联系客服。') }}
          </p>
          <template v-else>
            <div class="cf-row">
              <label>{{ t('地域') }}</label>
              <div class="cf-opts">
                <button
                  v-for="r in placeRegions"
                  :key="r.id"
                  :aria-pressed="form.regionId === r.id"
                  class="cf-opt"
                  :class="{
                    on: form.regionId === r.id,
                    dim: !regionBuyable(r),
                  }"
                  type="button"
                  @click="pickRegion(r.id)"
                >
                  {{ r.name }}
                  <small v-if="!regionBuyable(r)">{{ t('暂无可售') }}</small>
                </button>
              </div>
            </div>
            <div class="cf-row">
              <label>{{ t('可用区') }}</label>
              <div class="cf-opts">
                <button
                  v-for="z in placeZones"
                  :key="z.id"
                  :aria-pressed="form.zoneId === z.id"
                  class="cf-opt"
                  :class="{ on: form.zoneId === z.id, dim: !zoneBuyable(z) }"
                  type="button"
                  @click="pickZone(z.id)"
                >
                  {{ z.name }}
                  <small v-if="z.sold_out">{{ t('售罄') }}</small>
                  <small v-else-if="!zoneBuyable(z)">{{ t('暂无可售') }}</small>
                </button>
              </div>
            </div>
            <div class="cf-row">
              <label>{{ t('线路') }}</label>
              <div>
                <div class="cf-routes">
                  <button
                    v-for="r in placeZone?.routes ?? []"
                    :key="r.id"
                    :aria-disabled="!r.purchasable"
                    :aria-pressed="form.routeId === r.id"
                    class="cf-route"
                    :class="{ on: form.routeId === r.id, off: !r.purchasable }"
                    :title="
                      r.purchasable
                        ? ''
                        : t('{name}：{reason}', {
                            name: r.name,
                            reason: routeReason(r),
                          })
                    "
                    type="button"
                    @click="pickRoute(r)"
                  >
                    <b>{{ r.name }}</b>
                    <small v-if="r.subtitle">{{ r.subtitle }}</small>
                    <em v-if="!r.purchasable">{{ routeReason(r) }}</em>
                  </button>
                </div>
                <p v-if="placeZone && !zoneBuyable(placeZone)" class="cf-hint">
                  {{ t('这个可用区现在没有能买的线路，换一个可用区看看。') }}
                </p>
                <p v-else class="cf-hint">
                  {{ t('购买后不能更换地域和线路，选离你的用户近的。') }}
                </p>
                <!-- 实名要求可能来自商品、可用区或全站开关（后端按「商品 → 可用区 → 全站」算好了，2.6.0.0 起商品也能单独设） -->
                <p v-if="needRealname" class="cf-need">
                  {{
                    t(
                      '这个商品或所选可用区要求先完成实名认证，没认证的付款前会被拦下。',
                    )
                  }}
                  <RouterLink to="/account/realname">{{
                    t('去认证')
                  }}</RouterLink>
                </p>
              </div>
            </div>
          </template>
        </section>

        <section v-if="regions.length > 0" class="sc-card cf-sec">
          <h2>{{ t('地域') }}</h2>
          <div class="cf-row">
            <label>{{ t('地域') }}</label>
            <div>
              <div class="cf-opts">
                <button
                  v-for="r in regions"
                  :key="r.id"
                  class="cf-opt"
                  :class="{ on: form.regionId === r.id }"
                  type="button"
                  @click="form.regionId = r.id"
                >
                  {{ r.name }}
                </button>
              </div>
              <p class="cf-hint">
                {{ t('购买后不能更换地域，选离你的用户近的。') }}
              </p>
            </div>
          </div>
        </section>

        <section v-if="visibleSpecs.length > 0" class="sc-card cf-sec">
          <h2>{{ t('规格') }}</h2>
          <div v-for="sp in visibleSpecs" :key="sp.code" class="cf-row">
            <label>{{ sp.name }}</label>
            <div>
              <!-- 系统选项多（老财务上游的系统是一项规格，几十个）：先选系统，再选版本 -->
              <div v-if="isGroupedOs(sp)" class="cf-osgroup">
                <div class="cf-oses">
                  <button
                    v-for="g in osGroupsOf(sp)"
                    :key="g.family"
                    :aria-pressed="specFamily(sp) === g.family"
                    class="cf-os"
                    :class="{ on: specFamily(sp) === g.family }"
                    type="button"
                    @click="pickSpecFamily(sp, g.family)"
                  >
                    <OsIcon bare :name="g.family" :size="26" />
                    <span>
                      <b>{{ g.family }}</b>
                      <small>{{
                        specFamily(sp) === g.family
                          ? specText(sp)
                          : t('{n} 个版本', { n: g.items.length })
                      }}</small>
                    </span>
                  </button>
                </div>
                <div class="cf-opts">
                  <button
                    v-for="v in specVersions(sp)"
                    :key="v.item.id"
                    class="cf-opt"
                    :class="{
                      on: String(specs[sp.code]) === String(v.item.value),
                    }"
                    type="button"
                    @click="specs[sp.code] = String(v.item.value)"
                  >
                    {{ v.version }}
                  </button>
                </div>
              </div>
              <div v-else-if="sp.options?.length" class="cf-opts">
                <button
                  v-for="o in optionsOf(sp)"
                  :key="o.id"
                  class="cf-opt"
                  :class="{ on: String(specs[sp.code]) === String(o.value) }"
                  type="button"
                  @click="specs[sp.code] = String(o.value)"
                >
                  {{ o.label }}
                </button>
              </div>
              <template v-else>
                <span class="cf-stepper">
                  <button
                    :aria-label="t('减少{name}', { name: sp.name })"
                    type="button"
                    @click="stepSpec(sp, -1)"
                  >
                    −
                  </button>
                  <input
                    :aria-label="sp.name"
                    inputmode="numeric"
                    :value="specs[sp.code]"
                    @change="
                      setSpec(
                        sp,
                        Number(($event.target as HTMLInputElement).value),
                      )
                    "
                  />
                  <button
                    :aria-label="t('增加{name}', { name: sp.name })"
                    type="button"
                    @click="stepSpec(sp, 1)"
                  >
                    +
                  </button>
                </span>
                <span v-if="sp.unit" class="cf-unit">{{ sp.unit }}</span>
                <p class="cf-hint">{{ rangeHint(sp) }}</p>
              </template>
            </div>
          </div>
        </section>

        <section
          v-if="images.length > 0 || fields.length > 0"
          class="sc-card cf-sec"
        >
          <h2>{{ t('系统与登录') }}</h2>
          <template v-if="images.length > 0">
            <div class="cf-row">
              <label>{{ t('操作系统') }}</label>
              <div class="cf-oses">
                <button
                  v-for="f in families"
                  :key="f"
                  class="cf-os"
                  :class="{ on: form.osFamily === f }"
                  type="button"
                  @click="pickFamily(f)"
                >
                  <OsIcon bare :name="f" :size="26" />
                  <span>
                    <b>{{ f }}</b>
                    <small>{{
                      form.osFamily === f && pickedImage
                        ? imageVersion(pickedImage)
                        : t('{n} 个版本', { n: versionCount(f) })
                    }}</small>
                  </span>
                </button>
              </div>
            </div>
            <div class="cf-row">
              <label>{{ t('版本') }}</label>
              <div class="cf-opts">
                <button
                  v-for="v in versions"
                  :key="v.os_id"
                  class="cf-opt"
                  :class="{ on: form.osId === v.os_id }"
                  type="button"
                  @click="form.osId = v.os_id"
                >
                  {{ imageVersion(v) }}
                </button>
              </div>
            </div>
          </template>
          <div v-for="f in fields" :key="f.key" class="cf-row">
            <label :for="`f-${f.key}`"
              >{{ f.label }}<i v-if="f.required">{{ t('必填') }}</i></label
            >
            <div>
              <div v-if="f.type === 'select'" class="cf-opts">
                <button
                  v-for="o in f.options ?? []"
                  :key="o.value"
                  class="cf-opt"
                  :class="{ on: inputs[f.key] === o.value }"
                  type="button"
                  @click="
                    inputs[f.key] =
                      inputs[f.key] === o.value && !f.required ? '' : o.value
                  "
                >
                  {{ o.label }}
                </button>
              </div>
              <textarea
                v-else-if="f.type === 'textarea'"
                :id="`f-${f.key}`"
                v-model="inputs[f.key]"
                class="cf-field"
                rows="3"
              ></textarea>
              <input
                v-else
                :id="`f-${f.key}`"
                v-model="inputs[f.key]"
                autocomplete="off"
                class="cf-field"
                :placeholder="f.required ? '' : t('留空自动生成')"
                :type="f.type === 'password' ? 'password' : 'text'"
              />
              <p v-if="f.help" class="cf-hint">{{ f.help }}</p>
            </div>
          </div>
        </section>

        <section v-if="addons.length > 0" class="sc-card cf-sec">
          <h2>{{ t('增值服务') }}</h2>
          <div class="cf-addons">
            <button
              v-for="a in addons"
              :key="a.id"
              :aria-pressed="addonOn(a)"
              class="cf-addon"
              :class="{ on: addonOn(a), fixed: a.required }"
              type="button"
              @click="toggleAddon(a)"
            >
              <span>
                <b>{{ a.name }}</b>
                <span v-if="a.required" class="sc-small sc-muted">{{
                  t('（必选）')
                }}</span>
                <span
                  v-if="a.description"
                  class="sc-small sc-muted cf-addon-desc"
                >
                  {{ a.description }}
                </span>
              </span>
              <span class="cf-addon-price">
                ¥{{ money(a.price)
                }}<small>
                  {{ a.billing_type === 3 ? t('一次') : t('每周期') }}</small
                >
              </span>
            </button>
          </div>
        </section>

        <section class="sc-card cf-sec">
          <h2>{{ t('购买量') }}</h2>
          <div class="cf-row">
            <label>{{ t('时长') }}</label>
            <div>
              <div v-if="cycles.length > 0" class="cf-opts">
                <button
                  v-for="c in cycles"
                  :key="c.value"
                  class="cf-opt"
                  :class="{ on: form.cycle === c.value }"
                  type="button"
                  @click="form.cycle = c.value"
                >
                  {{ t(c.text) }}
                </button>
              </div>
              <p v-else class="cf-hint">
                {{ t('这个商品暂时没有可买的周期，请联系客服。') }}
              </p>
            </div>
          </div>
          <div class="cf-row">
            <label>{{ t('数量') }}</label>
            <div>
              <span class="cf-stepper">
                <button
                  :aria-label="t('减少数量')"
                  type="button"
                  @click="setQuantity(form.quantity - 1)"
                >
                  −
                </button>
                <input
                  :aria-label="t('数量')"
                  inputmode="numeric"
                  :value="form.quantity"
                  @change="
                    setQuantity(
                      Number(($event.target as HTMLInputElement).value),
                    )
                  "
                />
                <button
                  :aria-label="t('增加数量')"
                  type="button"
                  @click="setQuantity(form.quantity + 1)"
                >
                  +
                </button>
              </span>
              <span class="cf-unit">{{ t('最多 {n}', { n: MAX_QTY }) }}</span>
            </div>
          </div>
        </section>
      </div>

      <aside class="sc-card cf-sum">
        <h2>{{ t('配置概要') }}</h2>
        <dl>
          <template v-if="routeMode">
            <dt>{{ t('地域与线路') }}</dt>
            <dd>
              <span>{{ t('地域') }}</span
              ><span>{{ placeRegion?.name || t('未选') }}</span>
            </dd>
            <dd>
              <span>{{ t('可用区') }}</span
              ><span>{{ placeZone?.name || t('未选') }}</span>
            </dd>
            <dd>
              <span>{{ t('线路') }}</span
              ><span>{{ placeRoute?.name || t('未选') }}</span>
            </dd>
          </template>
          <template v-if="regions.length > 0">
            <dt>{{ t('地域') }}</dt>
            <dd>
              <span>{{ t('地域') }}</span>
              <span>{{
                regions.find((r) => r.id === form.regionId)?.name
              }}</span>
            </dd>
          </template>
          <template v-if="visibleSpecs.length > 0">
            <dt>{{ t('规格') }}</dt>
            <dd v-for="sp in visibleSpecs" :key="sp.code">
              <span>{{ sp.name }}</span>
              <span>{{ specText(sp) }}</span>
            </dd>
          </template>
          <template v-if="pickedImage || fields.length > 0">
            <dt>{{ t('系统与登录') }}</dt>
            <dd v-if="pickedImage">
              <span>{{ t('系统') }}</span
              ><span><OsIcon :name="pickedImage.os_name" /></span>
            </dd>
            <dd v-for="f in fields" :key="f.key">
              <span>{{ f.label }}</span>
              <span>
                {{
                  f.type === 'password'
                    ? inputs[f.key]
                      ? t('已填写')
                      : t('自动生成')
                    : inputs[f.key] ||
                      (f.required ? t('未填写') : t('自动生成'))
                }}
              </span>
            </dd>
          </template>
          <dt>{{ t('购买量') }}</dt>
          <dd>
            <span>{{ t('时长') }}</span
            ><span>{{ cycleText || t('未选') }}</span>
          </dd>
          <dd>
            <span>{{ t('数量') }}</span
            ><span>{{ form.quantity }}</span>
          </dd>
          <template v-if="price">
            <dt>{{ t('费用明细') }}</dt>
            <dd v-for="l in lines" :key="l.name">
              <span>{{ l.name }}</span
              ><span>¥{{ money(l.amount) }}</span>
            </dd>
            <dd v-for="a in chosenAddons" :key="a.id">
              <span>{{ a.name }}</span
              ><span>¥{{ money(addonAmount(a)) }}</span>
            </dd>
            <dd v-if="saved > 0" class="cf-saved">
              <span>{{ t('优惠') }}</span
              ><span>−¥{{ money(saved) }}</span>
            </dd>
            <dd class="cf-total">
              <span>{{ t('合计') }}</span
              ><b>¥{{ money(total) }}</b>
            </dd>
          </template>
        </dl>
      </aside>
    </div>

    <div v-if="product && !missing" class="cf-dock">
      <div>
        <div class="sc-muted sc-small">{{ t('应付') }}</div>
        <div class="cf-price" :class="{ dim: quoting }">
          {{ price ? `¥${money(total)}` : '—' }}
        </div>
      </div>
      <div class="sc-muted sc-small cf-dock-note">
        <template v-if="offSale">{{ t(OFF_SALE_TEXT) }}</template>
        <template v-else-if="quoteError">{{ quoteError }}</template>
        <template v-else-if="saved > 0">
          {{
            t('原价 ¥{price}，已省 ¥{saved}', {
              price: money(originalTotal),
              saved: money(saved),
            })
          }}
        </template>
      </div>
      <span class="cf-sp"></span>
      <button
        class="sc-btn cf-big"
        :disabled="busy !== '' || offSale"
        :title="offSale ? t(OFF_SALE_TEXT) : undefined"
        type="button"
        @click="submit('cart')"
      >
        {{ editingLine ? t('保存到购物车') : t('加入购物车') }}
      </button>
      <button
        class="sc-btn sc-btn--pri cf-big"
        :disabled="busy !== '' || offSale"
        :title="offSale ? t(OFF_SALE_TEXT) : undefined"
        type="button"
        @click="submit('buy')"
      >
        {{ t('立即购买') }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.cf {
  min-height: 240px;
  padding-bottom: 72px;
  font-size: 14px;
}

.cf-head {
  padding: 12px 24px 14px;
  background: hsl(var(--card));
  border-bottom: 1px solid var(--sc-split, hsl(var(--border)));
}

.cf-back {
  font-size: 13px;
  color: hsl(var(--muted-foreground));
}

.cf-back::before {
  content: '‹ ';
}

.cf-back:hover {
  color: hsl(var(--primary));
}

.cf-head h1 {
  font-size: 16px;
  font-weight: 600;
}

.cf-missing {
  padding: 48px 16px;
  margin: 16px;
  text-align: center;
}

.cf-missing .sc-btn {
  margin-top: 14px;
}

.cf-body {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 320px;
  gap: 16px;
  align-items: start;
  padding: 16px;
}

.cf-sec {
  padding-bottom: 6px;
  margin-bottom: 16px;
}

.cf-sec:last-child {
  margin-bottom: 0;
}

.cf-sec > h2,
.cf-sum > h2 {
  padding: 16px 24px 4px;
  font-size: 16px;
  font-weight: 600;
}

.cf-row {
  display: grid;
  grid-template-columns: 96px 1fr;
  gap: 12px;
  align-items: start;
  padding: 10px 24px;
}

.cf-row > label {
  padding-top: 5px;
  color: var(--sc-text-2, hsl(var(--muted-foreground)));
}

.cf-row > label i {
  margin-left: 4px;
  font-size: 12px;
  font-style: normal;
  color: var(--sc-warn, #d46b08);
}

.cf-opts {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.cf-opt {
  min-width: 72px;
  padding: 4px 15px;
  line-height: 22px;
  text-align: center;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
  transition:
    color 0.2s,
    border-color 0.2s;
}

.cf-opt:hover,
.cf-os:hover,
.cf-addon:hover {
  border-color: hsl(var(--primary));
}

.cf-opt.on,
.cf-os.on,
.cf-addon.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.cf-opt.dim {
  color: hsl(var(--muted-foreground));
  border-style: dashed;
}

.cf-opt small {
  margin-left: 4px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

/* 线路：名字 + 副标题，不能买的置灰并写原因 */
.cf-routes {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
  gap: 8px;
  max-width: 860px;
}

.cf-route {
  display: flex;
  flex-direction: column;
  gap: 2px;
  align-items: flex-start;
  padding: 8px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.cf-route:hover {
  border-color: hsl(var(--primary));
}

.cf-route b {
  font-weight: 600;
}

.cf-route small {
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.cf-route em {
  padding: 0 7px;
  font-size: 12px;
  font-style: normal;
  line-height: 20px;
  color: var(--sc-warn, #d46b08);
  background: var(--sc-warn-bg, #fff7e6);
  border: 1px solid var(--sc-warn-bd, #ffd591);
  border-radius: var(--sc-radius, 2px);
}

.cf-route.on {
  color: hsl(var(--primary));
  border-color: hsl(var(--primary));
}

.cf-route.off {
  color: rgb(0 0 0 / 45%);
  cursor: not-allowed;
  background: var(--sc-fill, #fafafa);
}

.cf-route.off:hover {
  border-color: var(--sc-line, hsl(var(--border)));
}

.cf-need {
  padding: 8px 12px;
  margin-top: 8px;
  line-height: 22px;
  color: var(--sc-text, inherit);
  background: #fffbe6;
  border: 1px solid #ffe58f;
  border-radius: var(--sc-radius, 2px);
}

.cf-need a {
  margin-left: 6px;
  color: hsl(var(--primary));
}

.cf-changed,
.cf-off {
  margin: 0 0 16px;
}

.cf-retry {
  padding: 0;
  margin-left: 6px;
  font-size: inherit;
  color: hsl(var(--primary));
  cursor: pointer;
  background: none;
  border: 0;
}

.cf-hint {
  margin-top: 6px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.cf-stepper {
  display: inline-flex;
  overflow: hidden;
  vertical-align: middle;
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.cf-stepper button {
  width: 32px;
  height: 32px;
  cursor: pointer;
  background: var(--sc-fill, #fafafa);
  border: 0;
}

.cf-stepper input {
  width: 72px;
  height: 32px;
  color: inherit;
  text-align: center;
  outline: 0;
  background: hsl(var(--card));
  border: 0;
  border-right: 1px solid var(--sc-line, hsl(var(--border)));
  border-left: 1px solid var(--sc-line, hsl(var(--border)));
}

.cf-unit {
  margin-left: 8px;
  color: hsl(var(--muted-foreground));
}

/* 规格里的操作系统分组：上面一排系统，下面这一族的版本 */
.cf-osgroup {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.cf-oses {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: 8px;
  max-width: 860px;
}

.cf-os {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 8px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.cf-os > span {
  min-width: 0;
}

.cf-os b {
  display: block;
  font-weight: 600;
  line-height: 1.3;
}

.cf-os small {
  display: block;
  overflow: hidden;
  text-overflow: ellipsis;
  font-size: 12px;
  line-height: 1.3;
  color: hsl(var(--muted-foreground));
  white-space: nowrap;
}

.cf-resumed {
  padding: 8px 12px;
  margin-bottom: 16px;
  line-height: 22px;
  color: var(--sc-text, inherit);
  background: hsl(var(--primary) / 6%);
  border: 1px solid hsl(var(--primary) / 30%);
  border-radius: var(--sc-radius, 2px);
}

.cf-field {
  width: 320px;
  max-width: 100%;
  padding: 4px 11px;
  line-height: 22px;
  color: inherit;
  outline: 0;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
  transition:
    border-color 0.2s,
    box-shadow 0.2s;
}

.cf-field:focus {
  border-color: hsl(var(--primary));
  box-shadow: 0 0 0 2px hsl(var(--primary) / 12%);
}

.cf-addons {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(300px, 1fr));
  gap: 8px;
  padding: 8px 24px 16px;
}

.cf-addon {
  display: flex;
  gap: 12px;
  align-items: center;
  justify-content: space-between;
  padding: 10px 12px;
  text-align: left;
  cursor: pointer;
  background: hsl(var(--card));
  border: 1px solid var(--sc-line, hsl(var(--border)));
  border-radius: var(--sc-radius, 2px);
}

.cf-addon.fixed {
  cursor: default;
}

.cf-addon b {
  font-weight: 600;
}

.cf-addon-desc {
  display: block;
}

.cf-addon-price {
  font-weight: 600;
  white-space: nowrap;
}

.cf-addon-price small {
  font-weight: 400;
  color: hsl(var(--muted-foreground));
}

/* 配置概要 */
.cf-sum {
  position: sticky;
  top: 12px;
}

.cf-sum dl {
  padding: 2px 24px 16px;
  margin: 0;
  font-size: 14px;
}

.cf-sum dt {
  margin-top: 10px;
  font-size: 12px;
  color: hsl(var(--muted-foreground));
}

.cf-sum dd {
  display: flex;
  gap: 12px;
  justify-content: space-between;
  padding: 2px 0;
  margin: 0;
}

.cf-sum dd span:first-child {
  flex: none;
  color: hsl(var(--muted-foreground));
}

.cf-sum dd span:last-child {
  text-align: right;
  overflow-wrap: anywhere;
}

.cf-saved span:last-child {
  color: var(--sc-ok, #389e0d);
}

.cf-total {
  padding-top: 6px !important;
  margin-top: 6px !important;
  border-top: 1px solid var(--sc-split, hsl(var(--border)));
}

.cf-total b {
  font-size: 16px;
  font-weight: 600;
}

/*
 * 底部价格条固定在窗口底部。左边界跟着内容区走（侧栏展开、收起时宽度会变），
 * 由脚本量出来写进 --dock-left。试过 sticky：布局里有一层 overflow:hidden 的容器，粘不住。
 */
.cf-dock {
  position: fixed;
  right: 0;
  bottom: 0;
  left: var(--dock-left, 0);
  z-index: 20;
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 10px 24px;
  background: hsl(var(--card));
  border-top: 1px solid var(--sc-split, hsl(var(--border)));
  box-shadow: 0 -2px 8px rgb(0 0 0 / 6%);
}

.cf-price {
  font-size: 24px;
  font-weight: 600;
  line-height: 1.1;
  color: var(--sc-err, #cf1322);
}

.cf-price.dim {
  opacity: 0.5;
}

.cf-sp {
  flex: 1;
}

.cf-big {
  height: 40px;
  padding: 0 24px;
  font-size: 15px;
}

@media (width <= 980px) {
  .cf-body {
    /* minmax(0, …)：单写 1fr 时列宽不会小于内容的最小宽度，窄屏会把卡片撑出屏幕 */
    grid-template-columns: minmax(0, 1fr);
  }

  .cf-sum {
    position: static;
  }

  .cf-row {
    grid-template-columns: 1fr;
    gap: 4px;
  }

  .cf-dock {
    gap: 8px;
  }

  .cf-dock-note {
    display: none;
  }

  .cf-big {
    padding: 0 14px;
  }
}

/* 英文标签比中文长（Availability zone、Operating system） */
html[lang^='en'] .cf-row {
  grid-template-columns: 136px 1fr;
}

@media (width <= 980px) {
  html[lang^='en'] .cf-row {
    grid-template-columns: 1fr;
  }
}

@media (width <= 640px) {
  .cf-head {
    padding: 10px 16px 12px;
  }

  .cf-body {
    gap: 12px;
    padding: 8px;
  }

  .cf-sec {
    margin-bottom: 12px;
  }

  .cf-sec > h2,
  .cf-sum > h2 {
    padding: 14px 16px 4px;
  }

  .cf-row {
    padding: 8px 16px;
  }

  .cf-addons {
    grid-template-columns: minmax(0, 1fr);
    padding: 8px 16px 12px;
  }

  .cf-sum dl {
    padding: 2px 16px 14px;
  }

  .cf-oses,
  .cf-routes {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  /* 价格一行，两个按钮在下面平分一行：手机上都点得到 */
  .cf-dock {
    flex-wrap: wrap;
    gap: 8px;
    padding: 8px 12px;
  }

  .cf-dock > div:first-child {
    display: flex;
    flex-basis: 100%;
    gap: 8px;
    align-items: baseline;
  }

  .cf-sp {
    display: none;
  }

  .cf-big {
    flex: 1 1 0;
    justify-content: center;
    min-width: 0;
    padding: 0 8px;
  }

  .cf {
    padding-bottom: 104px;
  }
}
</style>
