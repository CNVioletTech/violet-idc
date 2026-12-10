<script lang="ts" setup>
import type { CatalogCategory, CatalogItem } from '#/api/shop';
import type { StoreBlocks } from '#/api/storefront';

import { computed, onMounted, ref, watch } from 'vue';
import { useRoute } from 'vue-router';

import { cycleUnit, getCatalog, money } from '#/api/shop';
import { getStoreBlocks, parseDesc, parseTagline } from '#/api/storefront';
import { editionHas } from '#/console/edition';
import { loginLocation } from '#/console/guest';
import { guestCartCount } from '#/console/guest-cart';
import { iconUrl } from '#/console/lines';
import { htmlToLines } from '#/utils/html-lines';
import OsIcon from '#/views/instance/parts/os-icon.vue';

import { heroArt, productIcon } from './parts/art';
import { OFF_SALE_TEXT, useConfigure } from './use-configure';

/**
 * 访客看到的选购页（官网版式）。对应原型 reports/storefront-2026-11.prototype.html?page=buy：
 * 头图、商品切换栏、配置面板、吸顶的配置清单、产品优势、规格与价格、常见问题、手机底部购买条。
 *
 * 选配、组合规则联动、试算、加车的逻辑和控制台里的配置页是同一份（use-configure.ts）。
 *
 * 原型里那几块介绍内容，接口有数据才显示，没有就整块不出现：
 *  - 头图上的标签：商品简介里的「名称：值」行（官网商品卡用的同一套写法），没有就用分类的卖点
 *  - 商品切换栏、规格与价格表：同一个分类下的在售商品
 *  - 产品优势、常见问题、清单底下的保障：官网装修里的「特性卡」「常见问题」「服务保障」
 */
const route = useRoute();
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
  originalTotal,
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
  pickedImage,
  pickFamily,
  price,
  product,
  productId,
  quoteError,
  quoting,
  regions,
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

/* ---------- 目录：同分类的商品、分类的标语 ---------- */
const categories = ref<CatalogCategory[]>([]);
const catalog = ref<CatalogItem[]>([]);
const blocks = ref<StoreBlocks>({
  faqs: [],
  features: [],
  guarantees: [],
  taglines: {},
});
const art = ref('');

const me = computed(() => catalog.value.find((p) => p.id === productId.value));
const category = computed(() =>
  categories.value.find((c) => c.id === me.value?.category_id),
);
const categoryName = computed(
  () => product.value?.category_name || me.value?.category_name || '',
);
/** 同一个分类下的在售商品（含自己） */
const siblings = computed(() =>
  me.value
    ? catalog.value.filter((p) => p.category_id === me.value!.category_id)
    : [],
);

const desc = computed(() =>
  parseDesc(product.value?.description ?? me.value?.desc),
);
/**
 * 分类说明。目录接口只回第一行，头图标签要的要点（第 2 行起）在官网引导接口的完整说明里，
 * 先用那一份；官网商品里没配这个分类时用目录接口给的（老后端回的是原样多行）。
 */
const tagline = computed(() =>
  parseTagline(
    blocks.value.taglines[category.value?.id ?? 0] || category.value?.tagline,
  ),
);
const intro = computed(
  () =>
    desc.value.intro ||
    tagline.value.tagline ||
    htmlToLines(category.value?.description)[0] ||
    '',
);
/** 头图上的标签：先用这款商品自己的规格行，没有再用分类的卖点 */
const chips = computed(() => {
  const own = [
    ...(desc.value.region ? [desc.value.region] : []),
    ...desc.value.specs.map((s) => `${s.name} ${s.value}`),
  ];
  return (own.length > 0 ? own : tagline.value.points).slice(0, 5);
});

/* ---------- 规格与价格表：同分类商品的规格行并排比 ---------- */
const table = computed(() => {
  const rows = siblings.value.map((p) => ({ ...parseDesc(p.desc), item: p }));
  const cols: string[] = [];
  for (const r of rows)
    for (const s of r.specs)
      if (!cols.includes(s.name) && cols.length < 5) cols.push(s.name);
  const region = rows.some((r) => r.region);
  // 只有自己一款、又没写规格行的，这张表没有东西可比
  const show = rows.length > 1 || cols.length > 0;
  return { cols, region, rows, show };
});
const cell = (
  r: { specs: Array<{ name: string; value: string }> },
  c: string,
) => r.specs.find((s) => s.name === c)?.value ?? '';

const FEATURE_ICONS = [1, 2, 3, 4, 5, 6].map((n) =>
  iconUrl(`icons-feature-${n}`),
);

async function loadExtras() {
  getStoreBlocks().then((b) => (blocks.value = b));
  try {
    const d = await getCatalog();
    categories.value = d.categories;
    catalog.value = d.products;
  } catch {
    /* 目录取不到：切换栏和规格表不显示，不影响购买 */
  }
}

watch(
  () => `${categoryName.value} ${product.value?.name ?? ''}`,
  async (text) => {
    if (product.value) art.value = await heroArt(text);
  },
);

const loginTo = computed(() => loginLocation(route.fullPath));

onMounted(() => {
  load();
  loadExtras();
});
</script>

<template>
  <div v-loading="loading" class="gb">
    <div v-if="missing" class="gb-in gb-missing">
      <p>这个商品不存在或已下架</p>
      <RouterLink class="gb-btn gb-btn--line" to="/buy"
        >看看其它商品</RouterLink
      >
    </div>

    <template v-else-if="product">
      <section class="gb-top">
        <div class="gb-in">
          <div>
            <div class="gb-crumb">
              <a href="/">首页</a> /
              <RouterLink to="/buy">{{
                categoryName || '全部商品'
              }}</RouterLink>
              / {{ product.name }}
            </div>
            <h1>{{ product.name }}</h1>
            <p v-if="intro">{{ intro }}</p>
            <div v-if="chips.length > 0" class="gb-chips">
              <span v-for="c in chips" :key="c">{{ c }}</span>
            </div>
          </div>
          <img v-if="art" alt="" :src="art" />
        </div>
      </section>

      <nav class="gb-nav">
        <div class="gb-in">
          <RouterLink class="gb-nav-all" to="/buy">全部商品</RouterLink>
          <RouterLink
            v-for="p in siblings"
            :key="p.id"
            :aria-current="p.id === productId ? 'page' : undefined"
            :to="`/buy/${p.id}`"
          >
            {{ p.name }}
          </RouterLink>
          <span class="gb-sp"></span>
          <RouterLink class="gb-nav-cart" to="/cart">
            购物车<b v-if="guestCartCount > 0">{{ guestCartCount }}</b>
          </RouterLink>
        </div>
      </nav>

      <div class="gb-in gb-grid">
        <div class="gb-panel">
          <!-- 分类停用 / 删掉了：目录里已经看不到这个商品，知道地址还能打开这一页。先说清楚不能买 -->
          <p v-if="offSale" class="gb-off" role="alert">
            {{ OFF_SALE_TEXT }}，不能加入购物车或下单。
            <RouterLink to="/buy">看看其它商品</RouterLink>
          </p>
          <p class="gb-guest">
            现在显示的是访客价，<RouterLink :to="loginTo">登录</RouterLink
            >后按{{
              editionHas('membership') ? '你的会员等级' : '你的账号'
            }}计价，还能用优惠券。
          </p>

          <!-- 线路没取到：不知道商品勾没勾线路，不当成老商品——说清楚、给重试，取到之前不让提交 -->
          <div v-if="placementsFailed" class="gb-opt" role="alert">
            <span class="k">线路</span>
            <p class="gb-hint gb-need">
              线路信息没有取到，暂时不能加入购物车或下单。
              <button class="gb-retry" type="button" @click="load()">
                重试
              </button>
            </p>
          </div>
          <!-- 商品勾了线路（第三步一期）：地域 → 可用区 → 线路依次选，不能买的置灰写原因 -->
          <template v-else-if="routeMode">
            <p v-if="routeChanged" class="gb-hint gb-need" role="alert">
              {{ routeChanged }}
            </p>
            <div v-if="placeRegions.length === 0" class="gb-opt">
              <span class="k">线路</span>
              <p class="gb-hint">这个商品暂时没有可选的线路，请联系客服。</p>
            </div>
            <template v-else>
              <div class="gb-opt">
                <span class="k">地域</span>
                <div class="gb-seg">
                  <button
                    v-for="r in placeRegions"
                    :key="r.id"
                    :aria-pressed="form.regionId === r.id"
                    :class="{ dim: !regionBuyable(r) }"
                    type="button"
                    @click="pickRegion(r.id)"
                  >
                    {{ r.name }}
                    <small v-if="!regionBuyable(r)">暂无可售</small>
                  </button>
                </div>
              </div>
              <div class="gb-opt">
                <span class="k">可用区</span>
                <div class="gb-seg">
                  <button
                    v-for="z in placeZones"
                    :key="z.id"
                    :aria-pressed="form.zoneId === z.id"
                    :class="{ dim: !zoneBuyable(z) }"
                    type="button"
                    @click="pickZone(z.id)"
                  >
                    {{ z.name }}
                    <small v-if="z.sold_out">售罄</small>
                    <small v-else-if="!zoneBuyable(z)">暂无可售</small>
                  </button>
                </div>
              </div>
              <div class="gb-opt">
                <span class="k">线路</span>
                <div>
                  <div class="gb-seg">
                    <button
                      v-for="r in placeZone?.routes ?? []"
                      :key="r.id"
                      :aria-disabled="!r.purchasable"
                      :aria-pressed="form.routeId === r.id"
                      :class="{ off: !r.purchasable }"
                      type="button"
                      @click="pickRoute(r)"
                    >
                      {{ r.name }}
                      <small v-if="r.subtitle">{{ r.subtitle }}</small>
                      <em v-if="!r.purchasable" class="gb-why">{{
                        routeReason(r)
                      }}</em>
                    </button>
                  </div>
                  <p class="gb-hint">
                    购买后不能更换地域和线路，选离你的用户近的。
                  </p>
                  <!-- 实名要求可能来自商品、可用区或全站开关（后端按「商品 → 可用区 → 全站」算好了，2.6.0.0 起商品也能单独设） -->
                  <p v-if="needRealname" class="gb-hint gb-need">
                    这个商品或所选可用区要求先完成实名认证，登录后付款前要先认证。
                  </p>
                </div>
              </div>
            </template>
          </template>

          <div v-if="regions.length > 0" class="gb-opt">
            <span class="k">地域</span>
            <div>
              <div class="gb-seg">
                <button
                  v-for="r in regions"
                  :key="r.id"
                  :aria-pressed="form.regionId === r.id"
                  type="button"
                  @click="form.regionId = r.id"
                >
                  {{ r.name }}
                </button>
              </div>
              <p class="gb-hint">购买后不能更换地域，选离你的用户近的。</p>
            </div>
          </div>

          <div v-for="t in visibleSpecs" :key="t.code" class="gb-opt">
            <span class="k">{{ t.name }}</span>
            <div>
              <!-- 系统选项多（老财务上游的系统是一项规格，几十个）：先选系统，再选版本 -->
              <div v-if="isGroupedOs(t)" class="gb-osgroup">
                <div class="gb-oses">
                  <button
                    v-for="g in osGroupsOf(t)"
                    :key="g.family"
                    :aria-pressed="specFamily(t) === g.family"
                    type="button"
                    @click="pickSpecFamily(t, g.family)"
                  >
                    <OsIcon bare :name="g.family" :size="30" />
                    <span>
                      <b>{{ g.family }}</b>
                      <small>{{
                        specFamily(t) === g.family
                          ? specText(t)
                          : `${g.items.length} 个版本`
                      }}</small>
                    </span>
                  </button>
                </div>
                <div class="gb-seg">
                  <button
                    v-for="v in specVersions(t)"
                    :key="v.item.id"
                    :aria-pressed="
                      String(specs[t.code]) === String(v.item.value)
                    "
                    type="button"
                    @click="specs[t.code] = String(v.item.value)"
                  >
                    {{ v.version }}
                  </button>
                </div>
              </div>
              <div v-else-if="t.options?.length" class="gb-seg">
                <button
                  v-for="o in optionsOf(t)"
                  :key="o.id"
                  :aria-pressed="String(specs[t.code]) === String(o.value)"
                  type="button"
                  @click="specs[t.code] = String(o.value)"
                >
                  {{ o.label }}
                </button>
              </div>
              <template v-else>
                <!-- 有上限的数值用滑杆加数字框，没有上限的只给加减 -->
                <div v-if="hi(t) > 0" class="gb-slider">
                  <input
                    :aria-label="t.name"
                    :max="hi(t)"
                    :min="lo(t)"
                    :step="stepOf(t)"
                    type="range"
                    :value="specs[t.code]"
                    @input="
                      setSpec(
                        t,
                        Number(($event.target as HTMLInputElement).value),
                      )
                    "
                  />
                  <label>
                    <input
                      :aria-label="`${t.name}，直接输入`"
                      inputmode="numeric"
                      :value="specs[t.code]"
                      @change="
                        setSpec(
                          t,
                          Number(($event.target as HTMLInputElement).value),
                        )
                      "
                    />
                    <span v-if="t.unit">{{ t.unit }}</span>
                  </label>
                </div>
                <template v-else>
                  <span class="gb-qty">
                    <button
                      :aria-label="`减少${t.name}`"
                      type="button"
                      @click="stepSpec(t, -1)"
                    >
                      −
                    </button>
                    <input
                      :aria-label="t.name"
                      inputmode="numeric"
                      :value="specs[t.code]"
                      @change="
                        setSpec(
                          t,
                          Number(($event.target as HTMLInputElement).value),
                        )
                      "
                    />
                    <button
                      :aria-label="`增加${t.name}`"
                      type="button"
                      @click="stepSpec(t, 1)"
                    >
                      +
                    </button>
                  </span>
                  <span v-if="t.unit" class="gb-unit">{{ t.unit }}</span>
                </template>
                <p class="gb-hint">
                  可选 {{ lo(t)
                  }}<template v-if="hi(t) > 0"> 到 {{ hi(t) }}</template>
                  {{ t.unit
                  }}<template v-if="stepOf(t) > 1"
                    >，每次 {{ stepOf(t) }}</template
                  >
                </p>
              </template>
            </div>
          </div>

          <template v-if="images.length > 0">
            <div class="gb-opt">
              <span class="k">操作系统</span>
              <div class="gb-oses">
                <button
                  v-for="f in families"
                  :key="f"
                  :aria-pressed="form.osFamily === f"
                  type="button"
                  @click="pickFamily(f)"
                >
                  <OsIcon bare :name="f" :size="30" />
                  <span>
                    <b>{{ f }}</b>
                    <small>{{
                      form.osFamily === f && pickedImage
                        ? imageVersion(pickedImage)
                        : `${versionCount(f)} 个版本`
                    }}</small>
                  </span>
                </button>
              </div>
            </div>
            <div class="gb-opt">
              <span class="k">版本</span>
              <div class="gb-seg">
                <button
                  v-for="v in versions"
                  :key="v.os_id"
                  :aria-pressed="form.osId === v.os_id"
                  type="button"
                  @click="form.osId = v.os_id"
                >
                  {{ imageVersion(v) }}
                </button>
              </div>
            </div>
          </template>

          <div v-for="f in fields" :key="f.key" class="gb-opt">
            <label class="k" :for="`gf-${f.key}`"
              >{{ f.label }}<i v-if="f.required">必填</i></label
            >
            <div>
              <div v-if="f.type === 'select'" class="gb-seg">
                <button
                  v-for="o in f.options ?? []"
                  :key="o.value"
                  :aria-pressed="inputs[f.key] === o.value"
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
                :id="`gf-${f.key}`"
                v-model="inputs[f.key]"
                class="gb-field"
                rows="3"
              ></textarea>
              <input
                v-else
                :id="`gf-${f.key}`"
                v-model="inputs[f.key]"
                autocomplete="off"
                class="gb-field"
                :placeholder="f.required ? '' : '留空自动生成'"
                :type="f.type === 'password' ? 'password' : 'text'"
              />
              <p v-if="f.help" class="gb-hint">{{ f.help }}</p>
            </div>
          </div>

          <div v-if="addons.length > 0" class="gb-opt">
            <span class="k">增值服务</span>
            <div class="gb-seg gb-seg--wide">
              <button
                v-for="a in addons"
                :key="a.id"
                :aria-pressed="addonOn(a)"
                :class="{ fixed: a.required }"
                type="button"
                @click="toggleAddon(a)"
              >
                {{ a.name }}<template v-if="a.required">（必选）</template>
                <small>
                  ¥{{ money(a.price) }}
                  {{ a.billing_type === 3 ? '一次' : '每周期' }}
                  <template v-if="a.description"
                    >· {{ a.description }}</template
                  >
                </small>
              </button>
            </div>
          </div>

          <div class="gb-opt">
            <span class="k">购买时长</span>
            <div>
              <div v-if="cycles.length > 0" class="gb-seg">
                <button
                  v-for="c in cycles"
                  :key="c.value"
                  :aria-pressed="form.cycle === c.value"
                  type="button"
                  @click="form.cycle = c.value"
                >
                  {{ c.text }}
                </button>
              </div>
              <p v-else class="gb-hint">
                这个商品暂时没有可买的周期，请联系客服。
              </p>
            </div>
          </div>

          <div class="gb-opt">
            <span class="k">数量</span>
            <div>
              <span class="gb-qty">
                <button
                  aria-label="减少数量"
                  type="button"
                  @click="setQuantity(form.quantity - 1)"
                >
                  −
                </button>
                <input
                  aria-label="数量"
                  inputmode="numeric"
                  :value="form.quantity"
                  @change="
                    setQuantity(
                      Number(($event.target as HTMLInputElement).value),
                    )
                  "
                />
                <button
                  aria-label="增加数量"
                  type="button"
                  @click="setQuantity(form.quantity + 1)"
                >
                  +
                </button>
              </span>
              <span class="gb-unit">最多 {{ MAX_QTY }}</span>
            </div>
          </div>
        </div>

        <aside class="gb-sum">
          <div class="gb-sum-top">
            <h3>{{ product.name }}</h3>
            <p>
              <template v-if="categoryName">{{ categoryName }} · </template
              >配置清单
            </p>
            <img alt="" :src="productIcon(`${categoryName} ${product.name}`)" />
          </div>
          <div class="gb-sum-mid">
            <dl class="gb-lines">
              <template v-if="routeMode">
                <dt>地域</dt>
                <dd>{{ placeRegion?.name || '未选' }}</dd>
                <dt>可用区</dt>
                <dd>{{ placeZone?.name || '未选' }}</dd>
                <dt>线路</dt>
                <dd>{{ placeRoute?.name || '未选' }}</dd>
              </template>
              <template v-if="regions.length > 0">
                <dt>地域</dt>
                <dd>{{ regions.find((r) => r.id === form.regionId)?.name }}</dd>
              </template>
              <template v-for="t in visibleSpecs" :key="t.code">
                <dt>{{ t.name }}</dt>
                <dd>{{ specText(t) }}</dd>
              </template>
              <template v-if="pickedImage">
                <dt>系统</dt>
                <dd>{{ imageVersion(pickedImage) }}</dd>
              </template>
              <dt>时长与数量</dt>
              <dd>{{ cycleText || '未选' }} × {{ form.quantity }}</dd>
            </dl>
            <dl v-if="price" class="gb-lines gb-fees">
              <template v-for="l in lines" :key="l.name">
                <dt>{{ l.name }}</dt>
                <dd>¥{{ money(l.amount) }}</dd>
              </template>
              <template v-for="a in chosenAddons" :key="a.id">
                <dt>{{ a.name }}</dt>
                <dd>¥{{ money(addonAmount(a)) }}</dd>
              </template>
              <template v-if="saved > 0">
                <dt>优惠</dt>
                <dd class="off">−¥{{ money(saved) }}</dd>
              </template>
            </dl>
            <div class="gb-total">
              <span>
                <s v-if="saved > 0">¥{{ money(originalTotal) }}</s
                >合计
              </span>
              <span class="gb-price" :class="{ dim: quoting }">
                <template v-if="price"><i>¥</i>{{ money(total) }}</template>
                <template v-else>—</template>
              </span>
            </div>
            <p v-if="quoteError" class="gb-err">{{ quoteError }}</p>
            <div class="gb-acts">
              <button
                class="gb-btn gb-btn--pri"
                :disabled="busy !== '' || offSale"
                type="button"
                @click="submit('buy')"
              >
                立即购买
              </button>
              <button
                class="gb-btn gb-btn--line"
                :disabled="busy !== '' || offSale"
                type="button"
                @click="submit('cart')"
              >
                {{ editingLine ? '保存到购物车' : '加入购物车' }}
              </button>
            </div>
            <p v-if="offSale" class="gb-after gb-need">{{ OFF_SALE_TEXT }}</p>
            <p v-else class="gb-after">
              下一步需要登录或注册，选好的配置会保留
            </p>
            <div v-if="blocks.guarantees.length > 0" class="gb-safe">
              <span v-for="g in blocks.guarantees.slice(0, 3)" :key="g"
                >✓ {{ g }}</span
              >
            </div>
          </div>
        </aside>
      </div>

      <div
        v-if="
          blocks.features.length > 0 || table.show || blocks.faqs.length > 0
        "
        class="gb-in gb-detail"
      >
        <template v-if="blocks.features.length > 0">
          <h3>产品优势</h3>
          <div class="gb-adv">
            <div v-for="(f, i) in blocks.features" :key="f.title">
              <img
                alt=""
                loading="lazy"
                :src="f.icon || FEATURE_ICONS[i % FEATURE_ICONS.length]"
              />
              <b>{{ f.title }}</b>
              <span>{{ f.desc }}</span>
            </div>
          </div>
        </template>

        <template v-if="table.show">
          <h3>规格与价格</h3>
          <div class="gb-table">
            <table>
              <thead>
                <tr>
                  <th>商品</th>
                  <th v-if="table.region">地区</th>
                  <th v-for="c in table.cols" :key="c">{{ c }}</th>
                  <th>价格</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="r in table.rows"
                  :key="r.item.id"
                  :class="{ on: r.item.id === productId }"
                >
                  <td>
                    <RouterLink :to="`/buy/${r.item.id}`">{{
                      r.item.name
                    }}</RouterLink>
                  </td>
                  <td v-if="table.region">{{ r.region }}</td>
                  <td v-for="c in table.cols" :key="c">{{ cell(r, c) }}</td>
                  <td class="p">
                    <template v-if="r.item.price">
                      ¥{{ money(r.item.price)
                      }}<template v-if="cycleUnit(r.item.cycle)"
                        >/{{ cycleUnit(r.item.cycle) }}</template
                      >
                      起
                    </template>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>

        <template v-if="blocks.faqs.length > 0">
          <h3>常见问题</h3>
          <div class="gb-faq">
            <details v-for="(f, i) in blocks.faqs" :key="f.q" :open="i === 0">
              <summary>{{ f.q }}</summary>
              <p>{{ f.a }}</p>
            </details>
          </div>
        </template>
      </div>

      <!-- 手机上清单排到配置下面去了，底部固定一条，随时能下单 -->
      <div class="gb-mbar">
        <div>
          <small>合计</small>
          <span class="gb-price" :class="{ dim: quoting }">
            <template v-if="price"><i>¥</i>{{ money(total) }}</template>
            <template v-else>—</template>
          </span>
        </div>
        <button
          class="gb-btn gb-btn--line"
          :disabled="busy !== '' || offSale"
          type="button"
          @click="submit('cart')"
        >
          {{ editingLine ? '保存' : '加入购物车' }}
        </button>
        <button
          class="gb-btn gb-btn--pri"
          :disabled="busy !== '' || offSale"
          type="button"
          @click="submit('buy')"
        >
          {{ offSale ? '暂不可购买' : '立即购买' }}
        </button>
      </div>
    </template>
  </div>
</template>

<style scoped>
/*
 * 数值来自官网样式表「选购页」一节（smart 仓库 internal/storefront/assets/css/site.css），
 * 和原型 reports/storefront-2026-11.prototype.html?page=buy 是同一套。
 * --g-* 变量由外壳 layouts/guest.vue 提供。
 */
.gb {
  min-height: 320px;
  line-height: 1.6;
  color: var(--g-ink);
}

.gb-in {
  box-sizing: border-box;
  width: 100%;
  max-width: 1280px;
  padding: 0 clamp(16px, 4vw, 48px);
  margin: 0 auto;
}

.gb-missing {
  padding-top: 96px;
  padding-bottom: 96px;
  color: var(--g-ink-2);
  text-align: center;
}

.gb-missing .gb-btn {
  margin-top: 16px;
}

/* ---------- 头图 ---------- */
.gb-top {
  position: relative;
  overflow: hidden;
  background: linear-gradient(
    180deg,
    color-mix(in oklab, var(--g-brand) 10%, #fff),
    color-mix(in oklab, var(--g-brand) 4%, #fff)
  );
  border-bottom: 1px solid var(--g-line);
}

.gb-top .gb-in {
  display: grid;
  grid-template-columns: 1fr 420px;
  gap: 24px;
  align-items: center;
  min-height: 250px;
}

.gb-crumb {
  margin-bottom: 12px;
  font-size: 13px;
  color: var(--g-ink-3);
}

.gb-crumb a:hover {
  color: var(--g-brand);
}

.gb-top h1 {
  margin: 0 0 10px;
  font-size: 34px;
  font-weight: 700;
  line-height: 1.3;
}

.gb-top p {
  margin: 0 0 18px;
  font-size: 16px;
  line-height: 1.7;
  color: var(--g-ink-2);
}

.gb-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.gb-chips span {
  display: inline-flex;
  align-items: center;
  padding: 0 9px;
  font-size: 12px;
  font-weight: 500;
  line-height: 22px;
  color: var(--g-brand-ink);
  white-space: nowrap;
  background: var(--g-brand-soft);
  border-radius: 5px;
}

.gb-top img {
  width: 100%;
  max-height: 250px;
  margin-bottom: -20px;
  object-fit: contain;
}

/* ---------- 商品切换栏 ---------- */
.gb-nav {
  position: sticky;
  top: var(--g-head);
  z-index: 30;
  background: #fff;
  border-bottom: 1px solid var(--g-line);
}

.gb-nav .gb-in {
  display: flex;
  gap: 4px;
  align-items: center;
  overflow: auto;
}

.gb-nav a {
  padding: 14px 16px;
  color: var(--g-ink-2);
  white-space: nowrap;
  border-bottom: 2px solid transparent;
}

.gb-nav a:hover {
  color: var(--g-brand);
}

.gb-nav a[aria-current] {
  font-weight: 600;
  color: var(--g-brand);
  border-color: var(--g-brand);
}

.gb-nav-all {
  padding-left: 0 !important;
  color: var(--g-ink-3) !important;
}

.gb-nav-all::before {
  content: '‹ ';
}

.gb-sp {
  flex: 1;
}

.gb-nav-cart b {
  display: inline-block;
  min-width: 18px;
  padding: 0 5px;
  margin-left: 6px;
  font-size: 12px;
  font-weight: 600;
  line-height: 18px;
  color: #fff;
  text-align: center;
  background: var(--g-hot);
  border-radius: 9px;
}

/* ---------- 配置面板 ---------- */
.gb-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 360px;
  gap: 24px;
  align-items: start;
  padding-top: 28px;
  padding-bottom: 40px;
}

.gb-panel {
  padding: 8px 28px 18px;
  background: #fff;
  border: 1px solid var(--g-line);
  border-radius: 16px;
}

.gb-guest {
  padding: 12px 14px;
  margin: 18px 0 6px;
  font-size: 13px;
  color: var(--g-ink-2);
  background: var(--g-brand-soft);
  border-radius: 10px;
}

.gb-guest a {
  font-weight: 600;
  color: var(--g-brand);
}

.gb-off {
  padding: 12px 14px;
  margin: 18px 0 0;
  font-size: 13px;
  color: #b4540a;
  background: #fdf0e1;
  border-radius: 10px;
}

.gb-off a {
  margin-left: 6px;
  font-weight: 600;
  color: var(--g-brand);
}

.gb-opt {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  gap: 16px;
  padding: 20px 0;
  border-bottom: 1px solid var(--g-line);
}

.gb-opt:last-child {
  border-bottom: 0;
}

.gb-opt .k {
  padding-top: 10px;
  color: var(--g-ink-2);
}

.gb-opt .k i {
  display: block;
  font-size: 11px;
  font-style: normal;
  color: #b4540a;
}

.gb-seg {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.gb-seg button,
.gb-oses button {
  position: relative;
  color: inherit;
  text-align: left;
  cursor: pointer;
  background: #fff;
  border: 1px solid var(--g-line-2);
  border-radius: 10px;
  transition:
    border-color 0.15s,
    background 0.15s;
}

.gb-seg button {
  min-width: 118px;
  padding: 10px 14px;
}

.gb-seg--wide button {
  flex: 1 1 260px;
}

.gb-seg button.fixed {
  cursor: default;
}

.gb-seg button small,
.gb-oses button small {
  display: block;
  margin-top: 2px;
  font-size: 12px;
  font-weight: 400;
  color: var(--g-ink-3);
}

.gb-seg button:hover,
.gb-oses button:hover {
  border-color: var(--g-brand);
}

.gb-seg button[aria-pressed='true'],
.gb-oses button[aria-pressed='true'] {
  font-weight: 600;
  color: var(--g-brand-ink);
  background: var(--g-brand-soft);
  border-color: var(--g-brand);
  box-shadow: 0 0 0 1px var(--g-brand) inset;
}

.gb-seg button[aria-pressed='true']::after,
.gb-oses button[aria-pressed='true']::after {
  position: absolute;
  right: -1px;
  bottom: -1px;
  display: grid;
  place-items: center;
  width: 18px;
  height: 16px;
  font-size: 10px;
  color: #fff;
  content: '✓';
  background: var(--g-brand);
  border-radius: 8px 0 9px;
}

/* 规格里的操作系统分组：上面一排系统，下面这一族的版本 */
.gb-osgroup {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.gb-oses {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(170px, 1fr));
  gap: 10px;
}

.gb-oses button {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 10px 14px;
}

.gb-oses button > span {
  min-width: 0;
}

.gb-oses button b {
  display: block;
  font-weight: 600;
  line-height: 1.3;
}

.gb-oses button small {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.gb-hint {
  margin-top: 8px;
  font-size: 12px;
  color: var(--g-ink-3);
}

/* 勾了线路的商品：没有能买的线路的地域 / 可用区虚线框，不能买的线路置灰写原因 */
.gb-seg button.dim {
  border-style: dashed;
}

.gb-seg button.off {
  cursor: not-allowed;
  background: #f4f5f7;
  opacity: 0.65;
}

.gb-seg button.off:hover {
  border-color: var(--g-line-2);
}

.gb-why {
  display: inline-block;
  padding: 0 6px;
  margin-top: 4px;
  font-size: 11px;
  font-style: normal;
  line-height: 18px;
  color: #b4540a;
  background: #fdf0e1;
  border-radius: 3px;
}

.gb-need {
  color: #b4540a;
}

.gb-retry {
  padding: 0;
  margin-left: 6px;
  font-size: inherit;
  color: hsl(var(--primary));
  cursor: pointer;
  background: none;
  border: 0;
}

.gb-slider {
  display: flex;
  gap: 14px;
  align-items: center;
  max-width: 560px;
  padding-top: 4px;
}

.gb-slider > input {
  flex: 1;
  min-width: 0;
  accent-color: var(--g-brand);
}

.gb-slider label {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  padding: 0 10px;
  color: var(--g-ink-3);
  background: #fff;
  border: 1px solid var(--g-line-2);
  border-radius: 8px;
}

.gb-slider label input {
  width: 56px;
  height: 34px;
  font-variant-numeric: tabular-nums;
  color: var(--g-ink);
  text-align: center;
  outline: 0;
  background: none;
  border: 0;
}

.gb-qty {
  display: inline-flex;
  overflow: hidden;
  vertical-align: middle;
  border: 1px solid var(--g-line-2);
  border-radius: 8px;
}

.gb-qty button {
  width: 38px;
  height: 38px;
  font-size: 16px;
  cursor: pointer;
  background: var(--g-surface);
  border: 0;
}

.gb-qty input {
  width: 52px;
  color: inherit;
  text-align: center;
  outline: 0;
  background: #fff;
  border: 0;
}

.gb-unit {
  margin-left: 10px;
  color: var(--g-ink-3);
}

.gb-field {
  width: 360px;
  max-width: 100%;
  padding: 9px 12px;
  color: inherit;
  outline: 0;
  background: #fff;
  border: 1px solid var(--g-line-2);
  border-radius: 8px;
}

.gb-field:focus {
  border-color: var(--g-brand);
}

/* ---------- 配置清单 ---------- */
.gb-sum {
  position: sticky;
  top: calc(var(--g-head) + 58px);
  overflow: hidden;
  background: #fff;
  border: 1px solid var(--g-line);
  border-radius: 16px;
  box-shadow: var(--g-shadow);
}

.gb-sum-top {
  position: relative;
  padding: 20px 22px;
  overflow: hidden;
  color: #fff;
  background: linear-gradient(
    140deg,
    color-mix(in oklab, var(--g-brand) 78%, #fff),
    var(--g-brand) 60%,
    color-mix(in oklab, var(--g-brand) 62%, #000)
  );
}

.gb-sum-top h3 {
  padding-right: 96px;
  margin: 0 0 4px;
  font-size: 18px;
  font-weight: 700;
}

.gb-sum-top p {
  margin: 0;
  font-size: 13px;
  opacity: 0.8;
}

.gb-sum-top img {
  position: absolute;
  right: -16px;
  bottom: -24px;
  width: 120px;
  opacity: 0.95;
}

.gb-sum-mid {
  padding: 18px 22px 22px;
}

.gb-lines {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 10px 12px;
  margin: 0 0 16px;
  font-size: 13px;
}

.gb-lines dt {
  color: var(--g-ink-2);
}

.gb-lines dd {
  margin: 0;
  font-variant-numeric: tabular-nums;
  text-align: right;
  overflow-wrap: anywhere;
}

.gb-fees {
  padding-top: 14px;
  border-top: 1px solid var(--g-line);
}

.gb-lines dd.off {
  color: #18794e;
}

.gb-total {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  padding-top: 14px;
  border-top: 1px dashed var(--g-line-2);
}

.gb-total > span:first-child {
  color: var(--g-ink-2);
}

.gb-total s {
  margin-right: 8px;
  font-size: 13px;
  color: var(--g-ink-3);
}

.gb-price {
  display: inline-flex;
  align-items: baseline;
  font-size: 34px;
  font-weight: 800;
  font-variant-numeric: tabular-nums;
  line-height: 1.2;
  color: var(--g-hot);
  letter-spacing: -0.02em;
  white-space: nowrap;
}

.gb-price i {
  margin-right: 2px;
  font-size: 0.55em;
  font-style: normal;
  font-weight: 700;
}

.gb-price.dim {
  opacity: 0.5;
}

.gb-err {
  margin-top: 8px;
  font-size: 12px;
  color: #c62f2f;
}

.gb-acts {
  display: grid;
  gap: 10px;
  margin-top: 18px;
}

.gb-btn {
  display: inline-flex;
  gap: 8px;
  align-items: center;
  justify-content: center;
  height: 46px;
  padding: 0 26px;
  font-size: 15px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
  border: 1px solid transparent;
  border-radius: 8px;
  transition:
    transform 0.15s,
    box-shadow 0.15s,
    border-color 0.15s,
    color 0.15s;
}

.gb-btn:disabled {
  cursor: not-allowed;
  opacity: 0.6;
}

.gb-btn--pri {
  color: #fff;
  background: linear-gradient(
    135deg,
    color-mix(in oklab, var(--g-brand) 78%, #fff),
    var(--g-brand) 60%
  );
  box-shadow: 0 10px 24px -12px var(--g-brand);
}

.gb-btn--pri:hover:not(:disabled) {
  box-shadow: 0 14px 28px -12px var(--g-brand);
  transform: translateY(-1px);
}

.gb-btn--line {
  color: var(--g-ink);
  background: #fff;
  border-color: var(--g-line-2);
}

.gb-btn--line:hover:not(:disabled) {
  color: var(--g-brand);
  border-color: var(--g-brand);
}

.gb-after {
  margin-top: 12px;
  font-size: 12px;
  color: var(--g-ink-3);
  text-align: center;
}

.gb-after.gb-need {
  color: #b4540a;
}

.gb-safe {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  justify-content: center;
  padding-top: 14px;
  margin-top: 14px;
  font-size: 12px;
  color: var(--g-ink-3);
  border-top: 1px solid var(--g-line);
}

/* ---------- 下面的介绍 ---------- */
.gb-detail {
  padding-bottom: 64px;
}

.gb-detail h3 {
  margin: 48px 0 20px;
  font-size: 24px;
  font-weight: 700;
}

.gb-detail h3:first-child {
  margin-top: 8px;
}

.gb-adv {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 16px;
}

.gb-adv > div {
  padding: 22px;
  background: #fff;
  border: 1px solid var(--g-line);
  border-radius: 14px;
}

.gb-adv img {
  width: 56px;
  height: 56px;
  margin-bottom: 8px;
  object-fit: contain;
}

.gb-adv b {
  display: block;
  margin-bottom: 6px;
  font-size: 15px;
}

.gb-adv span {
  font-size: 13px;
  line-height: 1.7;
  color: var(--g-ink-2);
}

.gb-table {
  overflow: auto;
  background: #fff;
  border: 1px solid var(--g-line);
  border-radius: 12px;
}

.gb-table table {
  width: 100%;
  border-collapse: collapse;
}

.gb-table th,
.gb-table td {
  padding: 13px 16px;
  text-align: left;
  white-space: nowrap;
  border-bottom: 1px solid var(--g-line);
}

.gb-table tbody tr:last-child td {
  border-bottom: 0;
}

.gb-table thead th {
  font-weight: 600;
  color: var(--g-ink-2);
  background: var(--g-surface);
}

.gb-table td a:hover {
  color: var(--g-brand);
}

.gb-table td.p {
  font-weight: 700;
  color: var(--g-hot);
}

.gb-table tr.on td {
  background: var(--g-brand-soft);
}

.gb-faq details {
  padding: 0 20px;
  margin-bottom: 10px;
  background: #fff;
  border: 1px solid var(--g-line);
  border-radius: 12px;
}

.gb-faq summary {
  display: flex;
  justify-content: space-between;
  padding: 16px 0;
  font-weight: 600;
  cursor: pointer;
  list-style: none;
}

.gb-faq summary::-webkit-details-marker {
  display: none;
}

.gb-faq summary::after {
  font-size: 18px;
  font-weight: 400;
  color: var(--g-ink-3);
  content: '+';
}

.gb-faq details[open] summary::after {
  content: '−';
}

.gb-faq p {
  margin: 0 0 16px;
  line-height: 1.8;
  color: var(--g-ink-2);
  white-space: pre-line;
}

.gb-mbar {
  display: none;
}

@media (width <= 960px) {
  .gb-top .gb-in {
    grid-template-columns: 1fr;
    min-height: 0;
    padding-top: 20px;
    padding-bottom: 20px;
  }

  .gb-top img {
    display: none;
  }

  /* 商品多了这一条要横着滑，购物车入口钉在右边，不跟着滑出去 */
  .gb-nav-cart {
    position: sticky;
    right: 0;
    padding-right: 0 !important;
    background: linear-gradient(90deg, transparent, #fff 14px);
  }

  .gb-top h1 {
    font-size: 26px;
  }

  .gb-top p {
    font-size: 14px;
  }

  .gb-grid {
    grid-template-columns: minmax(0, 1fr);
    gap: 16px;
    padding-top: 16px;
    padding-bottom: 24px;
  }

  .gb-panel {
    padding: 4px 16px 12px;
  }

  .gb-opt {
    grid-template-columns: minmax(0, 1fr);
    gap: 10px;
    padding: 16px 0;
  }

  .gb-opt .k {
    padding-top: 0;
  }

  .gb-opt .k i {
    display: inline;
    margin-left: 6px;
  }

  .gb-seg button {
    flex: 1 1 40%;
    min-width: 0;
  }

  .gb-oses {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .gb-sum {
    position: static;
  }

  /* 清单里的两个按钮手机上不要了，用底部那一条 */
  .gb-acts {
    display: none;
  }

  .gb-detail h3 {
    margin: 32px 0 14px;
    font-size: 20px;
  }

  .gb-mbar {
    position: sticky;
    bottom: 0;
    z-index: 50;
    display: flex;
    gap: 8px;
    align-items: center;
    padding: 10px 16px;
    background: rgb(255 255 255 / 96%);
    border-top: 1px solid var(--g-line);
    box-shadow: 0 -8px 20px -12px rgb(15 26 51 / 20%);
    backdrop-filter: blur(10px);
  }

  .gb-mbar > div {
    flex: 1;
    min-width: 0;
  }

  .gb-mbar small {
    display: block;
    font-size: 11px;
    color: var(--g-ink-3);
  }

  .gb-mbar .gb-price {
    font-size: 22px;
  }

  .gb-mbar .gb-btn {
    height: 42px;
    padding: 0 14px;
    font-size: 14px;
  }
}
</style>
