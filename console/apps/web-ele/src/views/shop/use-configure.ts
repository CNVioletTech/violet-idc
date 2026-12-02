import type {
  Addon,
  CustomerField,
  OrderDraft,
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
  getProduct,
  listAddons,
  listCustomerFields,
  listImages,
  listRegions,
  quote,
  removeCartLine,
} from '#/api/shop';
import { isGuest, loginLocation } from '#/console/guest';
import {
  compareVersionDesc,
  groupByFamily,
  isOsSpec,
  osFamily,
  OTHER_FAMILY,
  worthGrouping,
} from '#/utils/os-family';
import { useSpecRules } from '#/utils/use-spec-rules';

/**
 * 配置并购买一个商品的全部逻辑。两个版式共用：
 * 登录后控制台里的 configure.vue，和访客看到的官网版式 guest-configure.vue。
 *
 * 页面上有哪些段落完全由商品决定：规格来自规格模板，系统镜像、要客户填的内容、
 * 增值服务、地域各有各的接口，没有就不显示那一段。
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
  specs: Record<string, number | string>;
}

const num = (v: unknown, fallback: number) => {
  const n = Number(v);
  return v === '' || v === null || v === undefined || Number.isNaN(n)
    ? fallback
    : n;
};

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

  const specs = reactive<Record<string, number | string>>({});
  const inputs = reactive<Record<string, string>>({});
  const form = reactive({
    addonIds: [] as number[],
    cycle: 1,
    osFamily: '',
    osId: '',
    quantity: 1,
    regionId: 0,
  });

  /* ---------- 规格 ---------- */
  const minOf = (t: SpecTemplate) => num(t.min_value, 1);
  const stepOf = (t: SpecTemplate) => Math.max(num(t.step, 1), 1);

  /** 显示条件满足的规格才出现，也只有它们参与算价和下单 */
  const visibleSpecs = computed(() =>
    (product.value?.spec_templates ?? []).filter((t) =>
      Object.entries(t.when ?? {}).every(
        ([k, v]) => String(specs[k] ?? '') === String(v),
      ),
    ),
  );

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
    ElMessage.info(`已按这款商品的配置组合规则调整：${list}`),
  );
  /** 规则收窄后的上下限 */
  const lo = (t: SpecTemplate) => numMin(t);
  const hi = (t: SpecTemplate) => numMax(t, 0);

  function initSpecs(list: SpecTemplate[]) {
    for (const k of Object.keys(specs)) Reflect.deleteProperty(specs, k);
    for (const t of list) {
      if (t.options?.length) {
        const d = String(t.default_value ?? '');
        specs[t.code] = t.options.some((o) => String(o.value) === d)
          ? d
          : String(t.options[0]!.value);
      } else {
        specs[t.code] = num(t.default_value, minOf(t));
      }
    }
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
  const cycleText = computed(
    () => cycles.value.find((c) => c.value === form.cycle)?.text ?? '',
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
  /** 附加项一行的金额：一次性的不乘数量，其余按台数算 */
  const addonAmount = (a: { billing_type: number; price: string }) =>
    a.billing_type === 3 ? Number(a.price) : Number(a.price) * form.quantity;
  const addonTotal = computed(() =>
    chosenAddons.value.reduce((sum, a) => sum + (addonAmount(a) || 0), 0),
  );

  /* ---------- 数量 ---------- */
  const MAX_QTY = 20;
  function setQuantity(v: number) {
    form.quantity = Math.min(MAX_QTY, Math.max(1, Math.round(v) || 1));
  }

  /* ---------- 试算 ---------- */
  const price = ref<null | Quote>(null);
  const quoting = ref(false);
  const quoteError = ref('');
  let seq = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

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
      domain_id: form.regionId || undefined,
      product_id: productId.value,
      quantity: form.quantity,
      specs: {
        ...activeSpecs(),
        ...(form.osId ? { os: form.osId } : {}),
        ...filled,
      },
    };
  }

  async function requote() {
    if (!product.value) return;
    const mine = ++seq;
    quoting.value = true;
    try {
      // 试算只看规格、周期和数量：系统和客户填的内容不影响价格
      const d = await quote({ ...draft(), specs: activeSpecs() });
      if (mine !== seq) return;
      price.value = d;
      quoteError.value = '';
    } catch (error: any) {
      if (mine !== seq) return;
      price.value = null;
      quoteError.value = error?.message || '暂时算不出价格';
    } finally {
      if (mine === seq) quoting.value = false;
    }
  }
  watch(
    () => [
      form.cycle,
      form.quantity,
      JSON.stringify(specs),
      visibleSpecs.value.length,
    ],
    () => {
      clearTimeout(timer);
      timer = setTimeout(requote, 300);
    },
  );

  const total = computed(
    () => Number(price.value?.final_price ?? 0) + addonTotal.value,
  );
  const saved = computed(() => Number(price.value?.discount_amount ?? 0));
  /** 没打折之前的总价（含增值服务） */
  const originalTotal = computed(
    () => Number(price.value?.original_price ?? 0) + addonTotal.value,
  );
  /**
   * 费用明细。试算接口的 details 是「一台」的各规格加价，不含基础价、不乘数量；
   * original_price 才是乘过数量的总价。这里补出基础价一行，并把每行都乘上数量，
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
        name: nameOf(d.spec_code) || d.spec_name || d.spec_code || '规格',
      }));
    const perUnit = Number(q.original_price) / qty;
    const extra = rows.reduce((s, l) => s + l.amount / qty, 0);
    const base = Math.round((perUnit - extra) * 100) / 100;
    return base > 0
      ? [{ amount: base * qty, name: '基础配置' }, ...rows]
      : rows;
  });

  /* ---------- 提交 ---------- */
  const busy = ref('');
  /** 现在是不是访客（没登录）。访客能加车，下单要先登录 */
  const guest = computed(() => isGuest());

  function invalid(): string {
    for (const t of visibleSpecs.value) {
      const v = specs[t.code];
      if (t.required && (v === undefined || v === '')) return `请选择${t.name}`;
    }
    if (images.value.length > 0 && !form.osId) return '请选择操作系统';
    for (const f of fields.value) {
      if (f.required && !(inputs[f.key] ?? '').trim())
        return `请填写${f.label}`;
    }
    if (cycles.value.length === 0)
      return '这个商品暂时没有可买的周期，请联系客服';
    if (!price.value) return quoteError.value || '价格还没算出来，请稍等';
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
    setQuantity(d.quantity);
    if (cycles.value.some((c) => c.value === d!.cycle)) form.cycle = d.cycle;
    if (regions.value.some((r) => r.id === d!.regionId))
      form.regionId = d.regionId;
    form.addonIds = (d.addonIds ?? []).filter((id) =>
      addons.value.some((a) => a.id === id),
    );
    return true;
  }

  async function submit(mode: 'buy' | 'cart') {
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
          productName: product.value?.name ?? '',
          secretKeys: secretKeys(),
        });
        if (editingLine.value) {
          // 修改配置 = 加入新的一行，再把原来那行移走（没有「改规格」的接口）。
          // 先加后删：中途失败最多多出一行，不会把客户原来选的弄丢
          await removeCartLine(editingLine.value);
          ElMessage.success('配置已更新');
          router.push('/cart');
          return;
        }
        ElMessage.success('已加入购物车，可以继续选购');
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
    } catch {
      /* 失败原因已由请求层提示 */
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
      setQuantity(line.quantity || 1);
      if (cycles.value.some((c) => c.value === line.billing_cycle))
        form.cycle = line.billing_cycle;
      form.addonIds = (line.addons ?? []).map((a) => a.id);
    } catch {
      /* 取不到就当新选购 */
    }
  }

  /* ---------- 加载 ---------- */
  /** 这次进来是不是把登录前选的配置带回来了（页面上提示一句） */
  const resumed = ref(false);

  async function load() {
    loading.value = true;
    missing.value = false;
    resumed.value = false;
    price.value = null;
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
    const [im, fs, ad, rg] = await Promise.all([
      listImages(productId.value),
      listCustomerFields(productId.value),
      listAddons(productId.value),
      listRegions(),
    ]);
    images.value = im;
    fields.value = fs;
    addons.value = ad;
    regions.value = rg;
    for (const k of Object.keys(inputs)) Reflect.deleteProperty(inputs, k);
    for (const f of fs) inputs[f.key] = f.default ?? '';
    form.addonIds = [];
    form.quantity = 1;
    form.regionId = rg[0]?.id ?? 0;
    form.cycle = cycles.value[0]?.value ?? 1;
    form.osFamily = '';
    form.osId = '';
    if (families.value[0]) pickFamily(families.value[0]);
    if (editingLine.value) await applyCartLine();
    else if (route.query.resume) resumed.value = applyDraft();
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
    optionsOf,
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
