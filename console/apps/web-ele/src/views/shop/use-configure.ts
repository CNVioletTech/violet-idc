import type {
  Addon,
  CustomerField,
  OrderDraft,
  PlacementRoute,
  Placements,
  PlacementZone,
  ProductDetail,
  ProductImage,
  Quote,
  Region,
  SpecTemplate,
} from '#/api/shop';

import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue';
import { useRoute, useRouter } from 'vue-router';

import { ElMessage } from 'element-plus';

import {
  addToCart,
  createOrder,
  CYCLES,
  getCart,
  getPlacements,
  getProduct,
  listAddons,
  listCustomerFields,
  listImages,
  listRegions,
  PLACEMENT_REASON,
  quote,
  removeCartLine,
} from '#/api/shop';
import { isGuest, loginLocation } from '#/console/guest';
import { t } from '#/console/i18n';
import { isRouteBlock } from '#/console/route-text';
import {
  compareVersionDesc,
  groupByFamily,
  isOsSpec,
  osFamily,
  OTHER_FAMILY,
  worthGrouping,
} from '#/utils/os-family';
import { selectionOf, toRuleSpecs, visibleMap } from '#/utils/spec-rules';
import { useSpecRules } from '#/utils/use-spec-rules';

/**
 * 配置并购买一个商品的全部逻辑。两个版式共用：
 * 登录后控制台里的 configure.vue，和访客看到的官网版式 guest-configure.vue。
 *
 * 页面上有哪些段落完全由商品决定：规格来自规格模板，系统镜像、要客户填的内容、
 * 增值服务、地域各有各的接口，没有就不显示那一段。
 *
 * 商品勾了线路时（后台改造第三步一期，GET /v1/products/:id/placements 的 enabled=true），
 * 原来的「地域」换成「地域 → 可用区 → 线路」依次选：停售、售罄、不能买的列出但置灰写原因；
 * 由线路决定的规格（hidden_specs，魔方 V10 的 line_id 等）不再让客户选、也不提交，但所选线路的 spec_values
 * 当成这些规格已选的值，用来算显示条件和组合规则（V10 按线路拆开的带宽档）；试算、下单、加车都带 route_id，
 * 可用区由线路推出来，不再传 domain_id。商品没勾线路时，页面和请求和改造前完全一样。
 */

/** 访客点「立即购买」时把选好的配置暂存在这里，登录回来再填回去 */
const DRAFT_KEY = 'smart_buy_draft';

interface SavedDraft {
  addonIds: number[];
  cycle: number;
  inputs: Record<string, string>;
  osId: string;
  productId: number;
  quantity: number;
  regionId: number;
  /** 商品勾了线路时选的线路 */
  routeId?: number;
  specs: Record<string, number | string>;
}

const num = (v: unknown, fallback: number) => {
  const n = Number(v);
  return v === '' || v === null || v === undefined || Number.isNaN(n)
    ? fallback
    : n;
};

/** 后端的「商品不可购买」：商品下架，或者它所在的分类买家看不见（下单、加购、结算都回这个码） */
const PRODUCT_NOT_AVAILABLE = 60_723;

/** 商品所在分类看不见时选购页上的那句话（和按钮提示、点了以后的提示是同一句） */
export const OFF_SALE_TEXT = '这个商品暂不可购买';

export function useConfigure() {
  const route = useRoute();
  const router = useRouter();
  const productId = computed(() => Number(route.params.id));
  /** 从购物车点「修改配置」进来时带的那一行的 id；0 表示新选购 */
  const editingLine = computed(() => Number(route.query.cart) || 0);

  const loading = ref(true);
  const missing = ref(false);
  const product = ref<null | ProductDetail>(null);
  const images = ref<ProductImage[]>([]);
  const fields = ref<CustomerField[]>([]);
  const addons = ref<Addon[]>([]);
  const regions = ref<Region[]>([]);
  /** 选购页的地域 → 可用区 → 线路；商品没勾线路时 enabled=false */
  const placements = ref<null | Placements>(null);
  /**
   * 进页面时线路没取到（网络问题、5xx 等；老后端没有这个接口不算）：不知道商品勾没勾线路，
   * 不能悄悄当成老商品——页面上明确提示并给「重试」，取到之前不让加车、下单。
   */
  const placementsFailed = ref(false);
  /**
   * 这个商品现在不能新购（2.6.0.0）：它所在的分类被删了、停用了，或者上级分类停用了。
   * 选购目录里不再列它（api/shop.ts 的 getCatalog），但知道地址的人还能打开这一页；后端下单、加购、结算都会拦（60723），
   * 这里提前说清楚、把两个按钮禁用，别让客户选了半天配置才被拒。
   * 老后端不回这个字段，当能买；线路没取到时不知道能不能买，走上面 placementsFailed 那一套。
   */
  const offSale = computed(() => placements.value?.purchasable === false);

  const specs = reactive<Record<string, number | string>>({});
  const inputs = reactive<Record<string, string>>({});
  const form = reactive({
    addonIds: [] as number[],
    cycle: 1,
    osFamily: '',
    osId: '',
    quantity: 1,
    regionId: 0,
    /** 勾了线路的商品：选的线路（可用区由它推出来） */
    routeId: 0,
    /** 勾了线路的商品：选的可用区 */
    zoneId: 0,
  });

  /* ---------- 地域 → 可用区 → 线路（商品勾了线路时） ---------- */
  /** 商品勾了线路：按「地域 → 可用区 → 线路 → 配置」依次选 */
  const routeMode = computed(() => !!placements.value?.enabled);
  /** 由线路决定、不再让客户选的规格 */
  const hiddenSpecs = computed(
    () =>
      new Set(routeMode.value ? (placements.value?.hidden_specs ?? []) : []),
  );
  const placeRegions = computed(() => placements.value?.regions ?? []);
  const placeRegion = computed(() =>
    placeRegions.value.find((r) => r.id === form.regionId),
  );
  const placeZones = computed(() => placeRegion.value?.zones ?? []);
  const placeZone = computed(() =>
    placeZones.value.find((z) => z.id === form.zoneId),
  );
  const placeRoutes = computed(() => placeZone.value?.routes ?? []);
  const placeRoute = computed(() =>
    placeRoutes.value.find((r) => r.id === form.routeId),
  );
  const zoneBuyable = (z: PlacementZone) =>
    !z.sold_out && z.routes.some((r) => r.purchasable);
  const regionBuyable = (r: { zones: PlacementZone[] }) =>
    r.zones.some((z) => zoneBuyable(z));
  /** 线路不能买时给客户看的原因：停售 / 售罄 / 暂不可售 */
  const routeReason = (r: PlacementRoute) =>
    r.purchasable ? '' : t(PLACEMENT_REASON[r.reason] ?? '暂不可售');

  /**
   * 所选线路决定的规格值（spec_values）写进 specs：规格的显示条件（when）、组合规则都按它算，
   * 魔方 V10 按线路拆开的带宽档（bw_l58 只在 line_id=58 时出现）靠它显示对。
   * 这些规格不在页面上出现、也不提交（visibleSpecs 去掉了 hidden_specs），由后端按线路注入。
   * 换了线路，组合规则不允许的档位由 useSpecRules 切到最近的合法值并提示一句，试算跟着重算。
   *
   * hidden_specs 是这个商品所有线路决定的规格的并集：所选线路没给值的（线路 A 给了 data_center_id、线路 B 没给），
   * 回到规格模板的默认值，不沿用上一条线路的——同一条线路不管先前选过哪条，显示和提交的规格都一样。
   * 没选线路时全部回到默认值。
   */
  function applyRouteSpecs() {
    const sv = placeRoute.value?.spec_values ?? {};
    for (const k of hiddenSpecs.value) {
      const tpl = product.value?.spec_templates.find((x) => x.code === k);
      const raw = sv[k];
      let v: number | string;
      if (raw === undefined || raw === null || raw === '') {
        // 模板里没有的键不用管：不参与显示，也不提交
        if (!tpl) continue;
        v = defaultSpec(tpl);
      } else {
        v =
          tpl && !tpl.options?.length && !Number.isNaN(Number(raw))
            ? Number(raw)
            : String(raw);
      }
      if (String(specs[k] ?? '') !== String(v)) specs[k] = v;
    }
  }
  /**
   * 登录回来 / 从购物车回来时，原来选的线路选不回去了（停售、停用、登录后不对这个客户开放）：
   * 页面停在默认选中的另一条线路上，这里写明换成了哪条，客户自己再点过地域、可用区或线路就收起。
   */
  const routeChanged = ref('');
  /** 原来选的线路选不回去：记下一句说明并提示（name 是原来那条的名字，可能不知道） */
  function noteRouteChanged(routeId: number, name?: string) {
    const old =
      name ||
      placeRegions.value
        .flatMap((r) => r.zones.flatMap((z) => z.routes))
        .find((x) => x.id === routeId)?.name;
    const now = placeRoute.value
      ? [placeRegion.value?.name, placeZone.value?.name, placeRoute.value.name]
          .filter(Boolean)
          .join(' › ')
      : '';
    // 四种情况各写一整句（知不知道原来那条的名字 × 有没有换到另一条），英文才好调语序
    if (now) {
      routeChanged.value = old
        ? t(
            '原来选的线路「{old}」现在不能买了，已换成「{now}」，价格和配置可能不一样，请确认后再提交。',
            { now, old },
          )
        : t(
            '原来选的线路现在不能买了，已换成「{now}」，价格和配置可能不一样，请确认后再提交。',
            { now },
          );
    } else {
      routeChanged.value = old
        ? t('原来选的线路「{old}」现在不能买了，请重新选一条线路。', { old })
        : t('原来选的线路现在不能买了，请重新选一条线路。');
    }
    ElMessage.warning(routeChanged.value);
  }
  function pickZone(id: number) {
    routeChanged.value = '';
    form.zoneId = id;
    form.routeId = placeRoutes.value.find((r) => r.purchasable)?.id ?? 0;
    applyRouteSpecs();
  }
  function pickRegion(id: number) {
    form.regionId = id;
    const z =
      placeZones.value.find((x) => zoneBuyable(x)) ?? placeZones.value[0];
    pickZone(z?.id ?? 0);
  }
  function pickRoute(r: PlacementRoute) {
    if (!r.purchasable) return;
    routeChanged.value = '';
    form.routeId = r.id;
    applyRouteSpecs();
  }
  /** 选中某条线路（从购物车「修改配置」、登录回来时用）；找不到或不能买时返回 false */
  function selectRoute(routeId: number) {
    for (const r of placeRegions.value) {
      for (const z of r.zones) {
        const hit = z.routes.find((x) => x.id === routeId);
        if (hit?.purchasable) {
          form.regionId = r.id;
          form.zoneId = z.id;
          form.routeId = hit.id;
          applyRouteSpecs();
          return true;
        }
      }
    }
    return false;
  }
  /**
   * 清掉所选线路让客户重选。原来的地域 / 可用区已经不在了的话，挪到第一个有能买的线路的地域 / 可用区上，
   * 让线路那一行有东西可点；线路不替客户选（被拦下以后换哪一条由客户自己定）。
   */
  function clearRoute() {
    form.routeId = 0;
    if (!placeRegion.value) {
      form.regionId =
        (
          placeRegions.value.find((x) => regionBuyable(x)) ??
          placeRegions.value[0]
        )?.id ?? 0;
    }
    if (!placeZone.value) {
      form.zoneId =
        (placeZones.value.find((x) => zoneBuyable(x)) ?? placeZones.value[0])
          ?.id ?? 0;
    }
    applyRouteSpecs();
  }
  /**
   * 下单 / 加车被线路拦下后重新取线路：选的那条还能买就留着，不能买了就清掉让客户重选。
   * 以响应回来时客户选着的线路为准——重取途中客户可能已经改选了别的，不能按发请求前记下的那条恢复。
   * 重取失败时原来的线路数据不动（不掉回老商品模式），提示一句；客户再提交时后端照样会拦，届时再重取。
   */
  async function refreshPlacements() {
    const pid = productId.value;
    let next: Placements;
    try {
      next = await getPlacements(pid);
    } catch {
      ElMessage.warning(
        t('线路信息没能刷新，请稍后再试，或刷新页面后重新选择'),
      );
      return;
    }
    // 途中换了商品：这份线路不是现在这个商品的
    if (pid !== productId.value) return;
    if (!next.enabled) {
      // 商品的可售范围被清空了（回到老模式）：整页按老商品重新来，不能留着线路的地域 id 当资源域用
      await load();
      return;
    }
    placements.value = next;
    if (!selectRoute(form.routeId)) clearRoute();
  }
  /**
   * 下单 / 加车被后端以「商品不可购买」拦下后，再问一次还能不能买：页面开着时分类被停用或删掉的，
   * 把页面换成「暂不可购买」的样子（提示 + 按钮禁用），客户不用再点一次才知道。
   * 只更新能不能买这一项，线路和已选的配置不动；问不到就算了——后端那句话已经提示过，再点还是会被拦。
   */
  async function recheckOffSale() {
    const pid = productId.value;
    try {
      const next = await getPlacements(pid);
      if (pid !== productId.value || !placements.value) return;
      if (next.purchasable === false) {
        placements.value = {
          ...placements.value,
          purchasable: false,
          purchase_block: next.purchase_block ?? '',
        };
      }
    } catch {
      /* 见上 */
    }
  }
  /** 默认选第一个有能买的线路的地域、可用区里的第一条能买的线路 */
  function initPlacement() {
    const r =
      placeRegions.value.find((x) => regionBuyable(x)) ?? placeRegions.value[0];
    pickRegion(r?.id ?? 0);
  }
  /**
   * 在选中的可用区买这个商品要先实名、而客户还没实名。
   * requirements.realname 后端已经按「商品 → 可用区 → 全站」算好（2.6.0.0 起商品可以单独设实名要求）
   */
  const needRealname = computed(
    () =>
      !!placeZone.value?.requirements?.realname &&
      !placeZone.value.realname_satisfied,
  );
  /** 选中的地域 › 可用区 › 线路（概要和购物车里显示） */
  const placeSummary = computed(() => ({
    region: placeRegion.value?.name ?? '',
    route: placeRoute.value?.name ?? '',
    zone: placeZone.value?.name ?? '',
  }));

  /* ---------- 规格 ---------- */
  const minOf = (t: SpecTemplate) => num(t.min_value, 1);
  const stepOf = (t: SpecTemplate) => Math.max(num(t.step, 1), 1);

  /**
   * 显示条件满足的规格才出现，也只有它们参与算价和下单。条件引用的规格自己也藏着时，跟着一起藏（visibleMap）。
   * 勾了线路的商品：由线路决定的规格（hidden_specs）不出现、也不提交，后端按所选线路注入。
   */
  const visibleSpecs = computed(() => {
    const list = product.value?.spec_templates ?? [];
    const shown = visibleMap(toRuleSpecs(list), selectionOf(specs));
    return list.filter((t) => !hiddenSpecs.value.has(t.code) && shown[t.code]);
  });

  /**
   * 组合规则（后台给商品配的「CPU 为 4 核时内存只能选 4 GB、8 GB」这类限制）：
   * 规则不允许的档位不出现；改了一项让别的项不合法时，自动切到最近的合法档并提示一句。
   * 后端下单时还会按同一套规则再校验一遍。
   */
  const specTemplates = computed(() => product.value?.spec_templates ?? []);
  const {
    load: loadRules,
    numMax,
    numMin,
    optionsOf,
  } = useSpecRules(specTemplates, specs, minOf, (list) =>
    ElMessage.info(t('已按这款商品的配置组合规则调整：{list}', { list })),
  );
  /**
   * 由线路决定的规格以线路为准：组合规则自动切档、购物车 / 草稿填回来的旧值改了它们时，改回所选线路的值
   * （V10 的上游规则只拿 line_id 当条件，不会去改它；这里兜一下，免得显示条件和下单时注入的值对不上）。
   */
  watch(
    () => [...hiddenSpecs.value].map((k) => String(specs[k] ?? '')).join('|'),
    () => {
      if (routeMode.value) applyRouteSpecs();
    },
  );
  /** 规则收窄后的上下限 */
  const lo = (t: SpecTemplate) => numMin(t);
  const hi = (t: SpecTemplate) => numMax(t, 0);

  /** 一项规格的默认值：模板的默认值；选项里没有它就取第一个选项，数值型没配就取下限 */
  function defaultSpec(t: SpecTemplate): number | string {
    if (t.options?.length) {
      const d = String(t.default_value ?? '');
      return t.options.some((o) => String(o.value) === d)
        ? d
        : String(t.options[0]!.value);
    }
    return num(t.default_value, minOf(t));
  }
  function initSpecs(list: SpecTemplate[]) {
    for (const k of Object.keys(specs)) Reflect.deleteProperty(specs, k);
    for (const t of list) specs[t.code] = defaultSpec(t);
  }

  function setSpec(t: SpecTemplate, raw: number) {
    const min = lo(t);
    const max = hi(t);
    const step = stepOf(t);
    // 步进从模板自己的下限算起，规则收窄的范围只用来夹住结果
    const base = minOf(t);
    let v = Math.round((raw - base) / step) * step + base;
    if (Number.isNaN(v) || v < min) v = min;
    if (max > 0 && v > max) v = max;
    specs[t.code] = v;
  }
  function stepSpec(t: SpecTemplate, dir: number) {
    setSpec(t, num(specs[t.code], lo(t)) + dir * stepOf(t));
  }

  const activeSpecs = () =>
    Object.fromEntries(visibleSpecs.value.map((t) => [t.code, specs[t.code]]));

  const optionLabel = (t: SpecTemplate) =>
    t.options?.find((o) => String(o.value) === String(specs[t.code]))?.label ??
    '';

  /**
   * 一项规格现在的取值，写成给人看的样子（「4 核 8 GB」「50 GB」）。
   * 操作系统类的规格去掉选项名里重复的族名（「AlmaLinux AlmaLinux-8.8-x64」→「AlmaLinux-8.8-x64」）
   */
  const specText = (t: SpecTemplate) => {
    const label = optionLabel(t);
    if (label && isOsSpec(t)) return osFamily(label).version;
    return label || `${specs[t.code]}${t.unit ? ` ${t.unit}` : ''}`;
  };

  /* ---------- 规格里的操作系统：选项多时先选系统、再选版本 ---------- */
  /**
   * 老财务上游的系统不是镜像列表，而是商品的一项下拉规格，几十个选项平铺很难找。
   * 规格名是「操作系统 / 系统 / 镜像 / OS」（或编码是 os / image_id），选项不少于 8 个、分得出 2 族时分组显示。
   * 下单提交的值不变（还是上游的系统 id），组合规则隐藏的选项照旧不出现（用 optionsOf 过滤后再分组）。
   */
  const isGroupedOs = (t: SpecTemplate) =>
    isOsSpec(t) &&
    worthGrouping((t.options ?? []).map((o) => o.label || String(o.value)));
  const osGroupsOf = (t: SpecTemplate) =>
    groupByFamily(optionsOf(t), (o) => o.label || String(o.value));
  /** 这项系统规格现在选的是哪一族 */
  const specFamily = (t: SpecTemplate) => osFamily(optionLabel(t)).family;
  /** 现在这一族下可选的版本（从新到旧） */
  const specVersions = (t: SpecTemplate) =>
    osGroupsOf(t).find((g) => g.family === specFamily(t))?.items ?? [];
  /** 点了一族：现在选的版本就在这一族里就不动，否则选这一族最新的版本 */
  function pickSpecFamily(t: SpecTemplate, family: string) {
    const g = osGroupsOf(t).find((x) => x.family === family);
    if (!g || g.items.length === 0) return;
    if (g.items.some((i) => String(i.item.value) === String(specs[t.code])))
      return;
    specs[t.code] = String(g.items[0]!.item.value);
  }

  /* ---------- 系统镜像：先选系统，再选版本 ---------- */
  const familyOf = (img: ProductImage) =>
    osFamily(img.os_name, img.group_name).family;
  /** 版本按钮上的名字：「组 / 名」只留名，「族 族-版本」去掉重复的族名 */
  const imageVersion = (img?: ProductImage) =>
    img ? osFamily(img.os_name, img.group_name).version : '';
  const families = computed(() => {
    const list = [...new Set(images.value.map((i) => familyOf(i)))];
    // 「其他」放最后
    return [
      ...list.filter((f) => f !== OTHER_FAMILY),
      ...list.filter((f) => f === OTHER_FAMILY),
    ];
  });
  const versions = computed(() =>
    images.value
      .filter((i) => familyOf(i) === form.osFamily)
      .toSorted((a, b) => compareVersionDesc(imageVersion(a), imageVersion(b))),
  );
  const pickedImage = computed(() =>
    images.value.find((i) => i.os_id === form.osId),
  );
  /** 某个系统下有几个版本可选 */
  const versionCount = (family: string) =>
    images.value.filter((i) => familyOf(i) === family).length;

  function pickFamily(f: string) {
    form.osFamily = f;
    form.osId = versions.value[0]?.os_id ?? '';
  }

  /* ---------- 周期 ---------- */
  const cycles = computed(() => {
    const plans = (product.value?.pricing_plans ?? []).filter(
      (p) => Number(p.billing_type) === 1 || Number(p.billing_type) === 3,
    );
    const codes = new Set(
      plans.map((p) => (p.billing_cycle || '').toLowerCase() || 'monthly'),
    );
    return CYCLES.filter((c) => codes.has(c.code));
  });
  const cycleText = computed(() =>
    t(cycles.value.find((c) => c.value === form.cycle)?.text ?? ''),
  );

  /* ---------- 增值服务 ---------- */
  function toggleAddon(a: Addon) {
    if (a.required) return;
    form.addonIds = form.addonIds.includes(a.id)
      ? form.addonIds.filter((x) => x !== a.id)
      : [...form.addonIds, a.id];
  }
  const addonOn = (a: Addon) => a.required || form.addonIds.includes(a.id);
  const chosenAddons = computed(() => addons.value.filter((a) => addonOn(a)));
  /** 附加项一行的金额：一次性的不乘期数，其余按购买期数算 */
  const addonAmount = (a: { billing_type: number; price: string }) =>
    a.billing_type === 3 ? Number(a.price) : Number(a.price) * form.quantity;
  const addonTotal = computed(() =>
    chosenAddons.value.reduce((sum, a) => sum + (addonAmount(a) || 0), 0),
  );

  /* ---------- 数量（固定 1 台；旧购物车行 / 草稿带回的 >1 只许往下减） ---------- */
  const MAX_QTY = 20;
  /** 从旧购物车行或登录前暂存的配置带回原有的期数（可能 > 1） */
  function restoreQuantity(v: number) {
    form.quantity = Math.min(MAX_QTY, Math.max(1, Math.round(v) || 1));
  }
  /** 页面上只能把旧的 >1 往下减，不能往上加 */
  function setQuantity(v: number) {
    form.quantity = Math.min(form.quantity, Math.max(1, Math.round(v) || 1));
  }

  /* ---------- 试算 ---------- */
  const price = ref<null | Quote>(null);
  /** 当前 price 是按哪份规格 / 周期 / 线路算出来的，提交前比对（webc1-02） */
  const quotedKey = ref('');
  /** 正在算价的那份 key：load() 里 watch 晚一拍触发时，看出来已经在算这份就不重复排防抖 */
  let quotingKey = '';
  const quoting = ref(false);
  const quoteError = ref('');
  let seq = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  /** 防抖里还有一次试算没发出去 */
  let quotePending = false;
  /** 最近一次试算（不会 reject） */
  let lastQuote: Promise<void> | undefined;

  function quoteInput() {
    // 试算只看规格、周期、期数和线路：系统和客户填的内容不影响价格
    return { ...draft(), specs: activeSpecs() };
  }
  function quoteKeyOf(d: OrderDraft) {
    // 严格只包含 api/shop.ts::quote() 实际参与算价的字段（非线路模式的 domain_id 不进试算请求，切地域不该判为报价过期）
    return JSON.stringify({
      billing_cycle: d.billing_cycle,
      billing_type: d.billing_type,
      product_id: d.product_id,
      quantity: d.quantity,
      route_id: d.route_id ?? 0,
      specs: d.specs,
    });
  }

  function draft(): OrderDraft {
    const filled = Object.fromEntries(
      fields.value
        .map((f) => [f.key, (inputs[f.key] ?? '').trim()] as const)
        .filter(([, v]) => v !== ''),
    );
    return {
      addon_ids: chosenAddons.value.map((a) => a.id),
      billing_cycle: form.cycle,
      billing_type: 1,
      // 勾了线路的商品：可用区由线路推出来，只传 route_id；没勾的照旧传地域
      ...(routeMode.value
        ? { route_id: form.routeId || undefined }
        : { domain_id: form.regionId || undefined }),
      product_id: productId.value,
      quantity: form.quantity,
      specs: {
        ...activeSpecs(),
        ...(form.osId ? { os: form.osId } : {}),
        ...filled,
      },
    };
  }

  function requote() {
    lastQuote = runQuote();
    return lastQuote;
  }
  async function runQuote() {
    if (!product.value) return;
    clearTimeout(timer);
    quotePending = false;
    const input = quoteInput();
    const key = quoteKeyOf(input);
    const mine = ++seq;
    quotingKey = key;
    quoting.value = true;
    try {
      const d = await quote(input);
      if (mine !== seq) return;
      price.value = d;
      quotedKey.value = key;
      quoteError.value = '';
    } catch (error: any) {
      if (mine !== seq) return;
      price.value = null;
      quotedKey.value = '';
      quoteError.value = error?.message || t('暂时算不出价格');
    } finally {
      if (mine === seq) {
        quoting.value = false;
        quotingKey = '';
      }
    }
  }
  watch(
    () => [
      form.cycle,
      form.quantity,
      JSON.stringify(specs),
      visibleSpecs.value.length,
      // 魔方 V10 的线路会改注入的规格，价格可能跟着变
      form.routeId,
    ],
    () => {
      if (loading.value || !product.value) return;
      clearTimeout(timer);
      const want = quoteKeyOf(quoteInput());
      if (price.value && quotedKey.value === want) {
        // 改回手里已报价的那份配置：作废在途试算、停掉转圈
        ++seq;
        quoting.value = false;
        quotingKey = '';
        quotePending = false;
        return;
      }
      if (quoting.value && quotingKey === want) {
        quotePending = false;
        return;
      }
      quotePending = true;
      timer = setTimeout(() => {
        quotePending = false;
        requote();
      }, 300);
    },
  );
  /**
   * 等价格跟上现在的选择：防抖里的试算马上发，发出去的等它回来。
   */
  async function settleQuote() {
    while (quotePending || quoting.value) {
      if (quotePending) {
        clearTimeout(timer);
        quotePending = false;
        await requote();
      } else {
        await lastQuote;
      }
    }
  }

  const total = computed(
    () => Number(price.value?.final_price ?? 0) + addonTotal.value,
  );
  const saved = computed(() => Number(price.value?.discount_amount ?? 0));
  /** 没打折之前的总价（含增值服务） */
  const originalTotal = computed(
    () => Number(price.value?.original_price ?? 0) + addonTotal.value,
  );
  /**
   * 费用明细。试算接口的 details 是单期的各规格加价，不含基础价、不乘期数；
   * original_price 才是乘过期数的总价。这里补出基础价一行，并把每行都乘上期数，
   * 让明细加起来等于原价。规格名优先用左侧配置区的名字，和用户看到的一致。
   */
  const lines = computed(() => {
    const q = price.value;
    if (!q) return [];
    const qty = Math.max(1, form.quantity);
    const nameOf = (code?: string) =>
      specTemplates.value.find((t) => t.code === code)?.name;
    const rows = (q.details ?? [])
      .filter((d) => Number(d.subtotal) > 0)
      .map((d) => ({
        amount: Number(d.subtotal) * qty,
        name: nameOf(d.spec_code) || d.spec_name || d.spec_code || t('规格'),
      }));
    const perUnit = Number(q.original_price) / qty;
    const extra = rows.reduce((s, l) => s + l.amount / qty, 0);
    const base = Math.round((perUnit - extra) * 100) / 100;
    return base > 0
      ? [{ amount: base * qty, name: t('基础配置') }, ...rows]
      : rows;
  });

  /* ---------- 提交 ---------- */
  const busy = ref('');
  /** 现在是不是访客（没登录）。访客能加车，下单要先登录 */
  const guest = computed(() => isGuest());

  /** 和价格无关的前置检查：没取到线路、不可购买、没选线路/必填项等，先于试算拦截 */
  function invalidBeforeQuote(): string {
    if (placementsFailed.value)
      return t('线路信息没有取到，暂时不能提交。请点「重试」，取到后再继续');
    if (offSale.value) return t(OFF_SALE_TEXT);
    if (routeMode.value) {
      if (placeRegions.value.length === 0)
        return t('这个商品暂时没有可买的线路，请联系客服');
      if (!form.routeId) return t('请选择线路');
      if (placeRoute.value && !placeRoute.value.purchasable)
        return t('这条线路{reason}，请换一条', {
          reason: routeReason(placeRoute.value),
        });
    }
    for (const tpl of visibleSpecs.value) {
      const v = specs[tpl.code];
      if (tpl.required && (v === undefined || v === ''))
        return t('请选择{name}', { name: tpl.name });
    }
    if (images.value.length > 0 && !form.osId) return t('请选择操作系统');
    for (const f of fields.value) {
      if (f.required && !(inputs[f.key] ?? '').trim())
        return t('请填写{name}', { name: f.label });
    }
    if (cycles.value.length === 0)
      return t('这个商品暂时没有可买的周期，请联系客服');
    return '';
  }

  function invalid(): string {
    const pre = invalidBeforeQuote();
    if (pre) return pre;
    if (!price.value) return quoteError.value || t('价格还没算出来，请稍等');
    return '';
  }

  /** 密码类的客户自填字段：不进本地购物车的长期存储，也不进暂存的配置 */
  const secretKeys = () =>
    fields.value.filter((f) => f.type === 'password').map((f) => f.key);

  function saveDraft() {
    const secret = new Set(secretKeys());
    const d: SavedDraft = {
      addonIds: [...form.addonIds],
      cycle: form.cycle,
      inputs: Object.fromEntries(
        Object.entries(inputs).filter(([k]) => !secret.has(k)),
      ),
      osId: form.osId,
      productId: productId.value,
      quantity: form.quantity,
      regionId: form.regionId,
      routeId: form.routeId,
      specs: { ...specs },
    };
    try {
      sessionStorage.setItem(DRAFT_KEY, JSON.stringify(d));
    } catch {
      /* 存不下就算了：登录回来按默认配置开始 */
    }
  }

  /** 把一组「规格代码 → 值」填回表单，只认模板里有、取值合法的 */
  function fillSpecs(old: Record<string, unknown>) {
    for (const t of product.value?.spec_templates ?? []) {
      const v = old[t.code];
      if (v === undefined || v === null || v === '') continue;
      if (t.options?.length) {
        if (t.options.some((o) => String(o.value) === String(v)))
          specs[t.code] = String(v);
      } else if (!Number.isNaN(Number(v))) {
        specs[t.code] = Number(v);
      }
    }
  }
  function fillImage(osId: string) {
    const img = images.value.find((i) => i.os_id === osId);
    if (img) {
      form.osFamily = familyOf(img);
      form.osId = img.os_id;
    }
  }

  /** 登录回来：把登录前选好的配置填回去。只用一次 */
  function applyDraft() {
    let d: null | SavedDraft = null;
    try {
      d = JSON.parse(sessionStorage.getItem(DRAFT_KEY) || 'null');
      sessionStorage.removeItem(DRAFT_KEY);
    } catch {
      /* 当作没有 */
    }
    if (!d || d.productId !== productId.value) return false;
    fillSpecs(d.specs ?? {});
    fillImage(d.osId);
    for (const f of fields.value) {
      const v = d.inputs?.[f.key];
      if (f.type !== 'password' && typeof v === 'string') inputs[f.key] = v;
    }
    restoreQuantity(d.quantity);
    if (cycles.value.some((c) => c.value === d!.cycle)) form.cycle = d.cycle;
    if (routeMode.value) {
      // 登录后看得到的线路可能不一样（可见范围按客户身份）：选不回来就留着默认的
      // 选不回来就留着默认的那条，并写明换成了哪条——不能让客户没注意线路换了就付款
      if (d.routeId && !selectRoute(d.routeId)) noteRouteChanged(d.routeId);
      // 草稿里由线路决定的规格是旧值：以现在选中的线路为准
      applyRouteSpecs();
    } else if (regions.value.some((r) => r.id === d!.regionId)) {
      form.regionId = d.regionId;
    }
    form.addonIds = (d.addonIds ?? []).filter((id) =>
      addons.value.some((a) => a.id === id),
    );
    return true;
  }

  async function submit(mode: 'buy' | 'cart') {
    const pre = invalidBeforeQuote();
    if (pre) {
      ElMessage.warning(pre);
      return;
    }
    // 报价对应的规格和当前要提交的不一致（比如刚改完规格 / 线路、防抖或试算还没回来）：
    // 先把新价格算出来，不自动提交，让客户看清最新价格后再点一次（webc1-02）。
    const wantKey = quoteKeyOf(quoteInput());
    const stale =
      quotePending ||
      quoting.value ||
      (price.value !== null && quotedKey.value !== wantKey);
    if (stale) {
      busy.value = mode;
      try {
        if (
          quotedKey.value !== wantKey &&
          !(quoting.value && quotingKey === wantKey)
        ) {
          clearTimeout(timer);
          quotePending = false;
          await requote();
        }
        await settleQuote();
      } finally {
        busy.value = '';
      }
      if (price.value)
        ElMessage.info(t('配置刚改动，价格已更新，请确认后再点一次'));
      else if (quoteError.value) ElMessage.warning(quoteError.value);
      return;
    }
    const why = invalid();
    if (why) {
      ElMessage.warning(why);
      return;
    }
    busy.value = mode;
    try {
      if (mode === 'cart') {
        await addToCart(draft(), {
          addons: chosenAddons.value.map((a) => ({
            id: a.id,
            name: a.name,
            price: a.price,
          })),
          amount: total.value,
          ...(routeMode.value ? { place: placeSummary.value } : {}),
          productName: product.value?.name ?? '',
          secretKeys: secretKeys(),
        });
        if (editingLine.value) {
          // 修改配置 = 加入新的一行，再把原来那行移走（没有「改规格」的接口）。
          // 先加后删：中途失败最多多出一行，不会把客户原来选的弄丢
          await removeCartLine(editingLine.value);
          ElMessage.success(t('配置已更新'));
          router.push('/cart');
          return;
        }
        ElMessage.success(t('已加入购物车，可以继续选购'));
        return;
      }
      if (guest.value) {
        // 下单要登录。选好的配置先存着，登录后回到这一页接着买
        saveDraft();
        router.push(loginLocation(`/buy/${productId.value}?resume=1`));
        return;
      }
      const order = await createOrder(draft());
      if (order?.order_no) router.push(`/pay/${order.order_no}`);
      else router.push('/billing/orders');
    } catch (error) {
      // 失败原因已由请求层提示（后端的话，如「所选线路已停止新购」）。
      // 页面开着时线路停了新购、停用等：重新取一遍线路，那一条就置灰了，客户换一条再买
      const code = (error as { code?: number })?.code;
      if (routeMode.value && isRouteBlock(code)) await refreshPlacements();
      // 页面开着时商品的分类被停用 / 删掉了：换成「暂不可购买」的样子
      else if (code === PRODUCT_NOT_AVAILABLE) await recheckOffSale();
    } finally {
      busy.value = '';
    }
  }

  /** 把购物车里那一行原来的选择填回表单 */
  async function applyCartLine() {
    try {
      const cart = await getCart();
      const line = cart.list.find(
        (l) => l.id === editingLine.value && l.product_id === productId.value,
      );
      if (!line) return;
      const old = line.specs ?? {};
      fillSpecs(old);
      fillImage(String(old.os ?? ''));
      // 密码不回填：购物车接口不应该、也不一定会把它还回来
      for (const f of fields.value) {
        if (f.type !== 'password' && typeof old[f.key] === 'string')
          inputs[f.key] = old[f.key] as string;
      }
      restoreQuantity(line.quantity || 1);
      if (cycles.value.some((c) => c.value === line.billing_cycle))
        form.cycle = line.billing_cycle;
      // 这一行原来选的线路；后来不能买了（停售等）就留着默认的，并写明换成了哪条
      if (routeMode.value) {
        if (line.route_id && !selectRoute(line.route_id))
          noteRouteChanged(line.route_id, line.route_name);
        // 车行里由线路决定的规格是旧值：以现在选中的线路为准
        applyRouteSpecs();
      }
      form.addonIds = (line.addons ?? []).map((a) => a.id);
    } catch {
      /* 取不到就当新选购 */
    }
  }

  /* ---------- 加载 ---------- */
  /** 这次进来是不是把登录前选的配置带回来了（页面上提示一句） */
  const resumed = ref(false);

  async function load() {
    clearTimeout(timer);
    quotePending = false;
    quotingKey = '';
    loading.value = true;
    missing.value = false;
    resumed.value = false;
    routeChanged.value = '';
    price.value = null;
    quotedKey.value = '';
    try {
      product.value = await getProduct(productId.value);
    } catch {
      product.value = null;
      missing.value = true;
      loading.value = false;
      return;
    }
    initSpecs(product.value.spec_templates);
    loadRules(product.value.spec_rules);
    const [im, fs, ad, rg, got] = await Promise.all([
      listImages(productId.value),
      listCustomerFields(productId.value),
      listAddons(productId.value),
      listRegions(),
      // 取不到（不是「接口不存在」）：不当成老商品，页面提示并不让提交，见 placementsFailed
      getPlacements(productId.value).catch(() => null),
    ]);
    placementsFailed.value = !got;
    const pl: Placements = got ?? {
      enabled: false,
      hidden_specs: [],
      product_id: productId.value,
      regions: [],
    };
    images.value = im;
    fields.value = fs;
    addons.value = ad;
    placements.value = pl;
    // 勾了线路的商品不再显示原来的「地域」（全部资源域），换成地域 → 可用区 → 线路；
    // 线路没取到时两种都不显示（不知道该是哪一种），只出提示和「重试」
    regions.value = pl.enabled || !got ? [] : rg;
    for (const k of Object.keys(inputs)) Reflect.deleteProperty(inputs, k);
    for (const f of fs) inputs[f.key] = f.default ?? '';
    form.addonIds = [];
    form.quantity = 1;
    form.regionId = pl.enabled || !got ? 0 : (rg[0]?.id ?? 0);
    form.zoneId = 0;
    form.routeId = 0;
    if (pl.enabled) {
      initPlacement();
      // 默认线路的 spec_values 已写进规格：按它静默再修一遍组合规则（不弹「已调整」）
      loadRules(product.value.spec_rules);
    }
    form.cycle = cycles.value[0]?.value ?? 1;
    form.osFamily = '';
    form.osId = '';
    if (families.value[0]) pickFamily(families.value[0]);
    if (editingLine.value) await applyCartLine();
    // 线路没取到时先不动登录前的草稿（只能用一次）：重试取到后再填回去，线路才选得回来
    else if (route.query.resume && got) resumed.value = applyDraft();
    loading.value = false;
    requote();
  }

  onBeforeUnmount(() => clearTimeout(timer));
  watch(productId, (v, old) => {
    if (v && v !== old) load();
  });

  return {
    addonAmount,
    addonOn,
    addons,
    addonTotal,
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
    guest,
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
    placeRegion,
    placementsFailed,
    placeRegions,
    placeRoute,
    placeRoutes,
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
    productId,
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
  };
}
