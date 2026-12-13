/**
 * 管理后台页面用的一组基础组件：页面容器、卡片、文字、弹窗、抽屉等。
 * 大多是 Element Plus 组件加上后台页面统一的默认值，样式在 kit.css。
 */
import type { Component, InjectionKey, PropType } from 'vue';

import type { AvatarItem, DropdownItem, TabItem } from './types';

import {
  computed,
  defineComponent,
  h,
  onBeforeUnmount,
  onMounted,
  provide,
  ref,
  resolveDynamicComponent,
  watch,
} from 'vue';
import { useRoute } from 'vue-router';

import {
  ElAlert,
  ElAvatar,
  ElDialog,
  ElDrawer,
  ElDropdown,
  ElDropdownItem,
  ElDropdownMenu,
  ElIcon,
  ElOption,
  ElRadioButton,
  ElRadioGroup,
  ElSelect,
  ElTooltip,
} from 'element-plus';
import QRCode from 'qrcode';

import { adminLookActive } from '#/admin/shell/look';
import { isAdminMode } from '#/console/mode';

import { t } from './i18n';
import { holdAdminLook } from './scope';

/** 字号 / 尺寸档位对应的类名。单独成函数：这里的 size 是档位名（xs、sm…），不是数量 */
const sizeClass = (value?: string) => (value ? `is-${value}` : '');

/** 状态点的直径（如 8px）；没指定就用样式里的默认值 */
const dotStyle = (diameter?: string) =>
  diameter ? { height: diameter, width: diameter } : undefined;

/** 图标可以是组件，也可以是全局注册的组件名 */
function renderIcon(icon: unknown, style?: unknown) {
  if (!icon) return null;
  const comp = typeof icon === 'string' ? resolveDynamicComponent(icon) : icon;
  return h(ElIcon, { class: 'kit-icon', style: style as any }, () =>
    h(comp as Component),
  );
}

/**
 * 页面容器：统一页面四周的留白，顶上是页面标题。
 *
 * 标题默认取菜单里这一页的名字；右边可以用 actions 插槽放这一页的主要按钮（新建、导出）。
 * 子页面（某个商品的计价方案）可以用 crumb 插槽在标题上面放一行面包屑。
 * 自己画页头的页面（工作台、详情页）加 bare，不要这条标题。
 */
/**
 * 经典版样式的后台（src/admin/shell）里，页面右上角的按钮（新建订单之类）挪进表格工具栏，
 * 跟在「查询 / 重置」后面，和原来的经典版一样。KitPage 把按钮交出来，页面里第一张 KitProTable 认领。
 */
export interface KitPageActions {
  /** 认领成功返回 true；一页只有第一张表格能认领 */
  claim: () => boolean;
  render: () => any;
}
export const KIT_PAGE_ACTIONS: InjectionKey<KitPageActions> =
  Symbol('kit-page-actions');

export const KitPage = defineComponent({
  name: 'KitPage',
  props: {
    /** 不画页面标题 */
    bare: Boolean,
    /** 页面里是一张占满高度的表格 */
    flexTable: Boolean,
    /** 页面里是多张卡片（卡片之间留间距） */
    multiCard: { default: true, type: Boolean },
    /** 页面标题；不给就用菜单里的标题 */
    title: String,
  },
  setup(props, { slots }) {
    const route = useRoute();
    let release: (() => void) | undefined;
    onMounted(() => (release = holdAdminLook()));
    onBeforeUnmount(() => release?.());
    // 经典版样式：没有页面大标题（顶栏有面包屑、下面有页签），按钮进表格工具栏
    const classic = adminLookActive();
    const claimed = ref(false);
    provide(KIT_PAGE_ACTIONS, {
      claim: () => {
        if (!classic || !slots.actions || claimed.value) return false;
        claimed.value = true;
        return true;
      },
      render: () => slots.actions?.(),
    });
    const title = computed(() => {
      // 后台在内容区顶上写页面名（列表页画在卡片里最上头）
      if (props.bare || !isAdminMode()) return '';
      return props.title ?? t(String(route.meta.title ?? ''));
    });
    return () => {
      const actions = claimed.value ? null : slots.actions;
      return h(
        'div',
        { class: ['kit-page', { 'is-flex-table': props.flexTable }] },
        [
          slots.crumb ? h('nav', { class: 'kit-crumb' }, slots.crumb()) : null,
          title.value || actions
            ? h('header', { class: 'pg-head kit-page__head' }, [
                title.value ? h('h1', title.value) : null,
                slots.title?.(),
                h('span', { class: 'sp' }),
                actions?.(),
              ])
            : null,
          slots.default?.(),
        ],
      );
    };
  },
});

/** 卡片：标题栏（可带右侧操作）加内容 */
export const KitCard = defineComponent({
  name: 'KitCard',
  props: {
    bodyStyle: [Object, String] as PropType<Record<string, any> | string>,
    bordered: Boolean,
    flexTable: Boolean,
    header: String,
    headerStyle: [Object, String] as PropType<Record<string, any> | string>,
    shadow: String,
  },
  setup(props, { slots }) {
    return () => {
      const hasHead = props.header || slots.header || slots.extra;
      return h(
        'div',
        {
          class: [
            'kit-card',
            {
              // 带标题栏的卡片：简洁皮肤里「整页一张卡片」时页面标题要不要并进卡片，看的就是这个
              'has-header': !!hasHead,
              'is-bordered': props.bordered,
              'is-flex-table': props.flexTable,
            },
            props.shadow ? `is-shadow-${props.shadow}` : '',
          ],
        },
        [
          hasHead
            ? h(
                'div',
                { class: 'kit-card__header', style: props.headerStyle as any },
                [
                  h(
                    'div',
                    { class: 'kit-card__title' },
                    slots.header?.() ?? props.header,
                  ),
                  slots.extra
                    ? h('div', { class: 'kit-card__extra' }, slots.extra())
                    : null,
                ],
              )
            : null,
          h(
            'div',
            { class: 'kit-card__body', style: props.bodyStyle as any },
            slots.default?.(),
          ),
          slots.footer
            ? h('div', { class: 'kit-card__footer' }, slots.footer())
            : null,
        ],
      );
    };
  },
});

/** 文字：按类型上色、按档位定字号 */
export const KitText = defineComponent({
  name: 'KitText',
  props: {
    deleted: Boolean,
    icon: [String, Object, Function] as PropType<unknown>,
    iconStyle: Object,
    italic: Boolean,
    size: String,
    strong: Boolean,
    tag: { default: 'div', type: String },
    type: String,
    underline: Boolean,
  },
  setup(props, { slots }) {
    return () =>
      h(
        props.tag,
        {
          class: [
            'kit-text',
            props.type ? `is-${props.type}` : '',
            sizeClass(props.size),
            {
              'is-delete': props.deleted,
              'is-italic': props.italic,
              'is-strong': props.strong,
              'is-underline': props.underline,
            },
          ],
        },
        [renderIcon(props.icon, props.iconStyle), slots.default?.()],
      );
  },
});

/** 弹窗：可拖动，挂到 body，点遮罩不关（表单填到一半误点会丢内容） */
export const KitModal = defineComponent({
  name: 'KitModal',
  inheritAttrs: false,
  props: {
    bodyStyle: [Object, String] as PropType<Record<string, any> | string>,
    modelValue: Boolean,
    title: String,
    width: { default: '520px', type: [String, Number] },
  },
  emits: ['update:modelValue'],
  setup(props, { attrs, emit, slots }) {
    return () =>
      h(
        ElDialog,
        {
          alignCenter: true,
          appendToBody: true,
          closeOnClickModal: false,
          destroyOnClose: false,
          draggable: true,
          ...attrs,
          class: ['kit-modal', attrs.class],
          modelValue: props.modelValue,
          'onUpdate:modelValue': (v: boolean) => emit('update:modelValue', v),
          title: props.title,
          width: props.width,
        },
        {
          ...slots,
          default: () =>
            props.bodyStyle
              ? h('div', { style: props.bodyStyle as any }, slots.default?.())
              : slots.default?.(),
        },
      );
  },
});

/** 抽屉 */
export const KitDrawer = defineComponent({
  name: 'KitDrawer',
  inheritAttrs: false,
  props: {
    modelValue: Boolean,
    size: { default: '480px', type: [String, Number] },
    title: String,
  },
  emits: ['update:modelValue'],
  setup(props, { attrs, emit, slots }) {
    return () =>
      h(
        ElDrawer,
        {
          appendToBody: true,
          ...attrs,
          class: ['kit-drawer', attrs.class],
          modelValue: props.modelValue,
          'onUpdate:modelValue': (v: boolean) => emit('update:modelValue', v),
          size: props.size,
          title: props.title,
        },
        slots,
      );
  },
});

/** 文字提示 */
export const KitTooltip = defineComponent({
  name: 'KitTooltip',
  inheritAttrs: false,
  setup(_, { attrs, slots }) {
    return () => h(ElTooltip, { ...attrs }, slots);
  },
});

/** 提示条 */
export const KitAlert = defineComponent({
  name: 'KitAlert',
  inheritAttrs: false,
  setup(_, { attrs, slots }) {
    return () =>
      h(ElAlert, { ...attrs, class: ['kit-alert', attrs.class] }, slots);
  },
});

/** 状态点：一个带颜色的圆点加文字 */
export const KitDot = defineComponent({
  name: 'KitDot',
  props: {
    /** 圆点外圈是否有扩散的动画（表示「正在进行」） */
    ripple: { default: true, type: Boolean },
    size: String,
    text: [String, Number],
    type: String,
  },
  setup(props, { slots }) {
    return () =>
      h(
        'span',
        {
          class: [
            'kit-dot',
            props.type ? `is-${props.type}` : '',
            { 'is-ripple': props.ripple },
          ],
        },
        [
          h('span', {
            class: 'kit-dot__dot',
            style: dotStyle(props.size),
          }),
          slots.default || props.text !== undefined
            ? h(
                'span',
                { class: 'kit-dot__text' },
                slots.default?.() ?? props.text,
              )
            : null,
        ],
      );
  },
});

/** 超出省略：默认单行，maxLine 大于 1 时多行 */
export const KitEllipsis = defineComponent({
  name: 'KitEllipsis',
  props: {
    maxLine: { default: 1, type: Number },
    size: String,
    type: String,
  },
  setup(props, { slots }) {
    return () =>
      h(
        'div',
        {
          class: [
            'kit-ellipsis',
            'kit-text',
            props.type ? `is-${props.type}` : '',
            sizeClass(props.size),
            { 'is-multi': props.maxLine > 1 },
          ],
          style:
            props.maxLine > 1 ? { WebkitLineClamp: props.maxLine } : undefined,
        },
        slots.default?.(),
      );
  },
});

/** 页签条：只有页签本身，内容由使用的页面按当前值自己切换 */
export const KitTabs = defineComponent({
  name: 'KitTabs',
  props: {
    items: { default: () => [], type: Array as PropType<TabItem[]> },
    modelValue: [String, Number],
    size: String,
    type: String,
  },
  emits: ['update:modelValue', 'tabChange'],
  setup(props, { emit }) {
    return () =>
      h(
        'div',
        {
          class: [
            'kit-tabs',
            props.type ? `is-${props.type}` : '',
            sizeClass(props.size),
          ],
          role: 'tablist',
        },
        props.items.map((it) =>
          h(
            'button',
            {
              'aria-selected': props.modelValue === it.name,
              class: [
                'kit-tabs__item',
                { 'is-active': props.modelValue === it.name },
              ],
              onClick: () => {
                if (props.modelValue === it.name) return;
                emit('update:modelValue', it.name);
                emit('tabChange', it.name);
              },
              role: 'tab',
              type: 'button',
            },
            it.label ?? String(it.name),
          ),
        ),
      );
  },
});

/**
 * 状态页签：列表页卡片顶上那一排「全部 / 待支付 / 已支付…」，点一下按状态筛。
 * options 直接给页面里现成的状态对照表（值 → { text }），第一项固定是「全部」（值为 undefined）。
 */
export const KitStatusTabs = defineComponent({
  name: 'KitStatusTabs',
  props: {
    /** 「全部」这一项显示的字 */
    allText: { default: '全部', type: String },
    /**
     * 经典版样式下画成一排按钮（插件管理的「全部 / 支付 / 资源开通…」），不画成下拉框。
     * 经典版里只有这种分类筛选是按钮，状态筛选都是下拉框
     */
    chips: Boolean,
    /** 选「全部」时交回去的值：筛选条件是字符串的页面给空串 */
    emptyValue: { default: undefined, type: String },
    modelValue: {
      default: undefined,
      type: [String, Number] as PropType<any>,
    },
    /** 对照表的键是不是数字（接口的状态值多数是数字） */
    numeric: { default: true, type: Boolean },
    options: {
      default: () => ({}),
      type: Object as PropType<
        Record<number | string, string | { text: string }>
      >,
    },
  },
  emits: ['update:modelValue', 'change'],
  setup(props, { emit }) {
    const pick = (v: number | string | undefined) => {
      if (props.modelValue === v) return;
      emit('update:modelValue', v);
      emit('change', v);
    };
    // 筛选条件被清空时页面里可能是 undefined、null 或空串，都算「全部」
    const isAll = () =>
      props.modelValue === undefined ||
      props.modelValue === null ||
      props.modelValue === '';
    const tab = (v: number | string, text: string) => {
      const on = props.modelValue === v;
      return h(
        'button',
        {
          'aria-selected': on,
          class: { on },
          key: String(v),
          onClick: () => pick(v),
          role: 'tab',
          type: 'button',
        },
        text,
      );
    };
    // 经典版样式的后台：分类筛选是一排按钮
    if (adminLookActive() && props.chips) {
      return () =>
        h(
          ElRadioGroup,
          {
            class: 'kit-status-chips',
            modelValue: isAll() ? '__all' : props.modelValue,
            'onUpdate:modelValue': (v: any) =>
              pick(v === '__all' ? props.emptyValue : v),
          },
          () => [
            h(ElRadioButton, { key: '__all', value: '__all' }, () =>
              t(props.allText),
            ),
            ...Object.entries(props.options).map(([k, o]) =>
              h(
                ElRadioButton,
                { key: k, value: props.numeric ? Number(k) : k },
                () => t(typeof o === 'string' ? o : o.text),
              ),
            ),
          ],
        );
    }
    // 经典版样式的后台：状态是筛选栏里的一个下拉框（「状态」，清空就是全部），不是一排页签
    if (adminLookActive()) {
      return () =>
        h(
          ElSelect,
          {
            class: 'kit-status-select',
            clearable: true,
            modelValue: isAll() ? undefined : props.modelValue,
            placeholder:
              props.allText === '全部' ? t('状态') : t(props.allText),
            style: { width: '120px' },
            'onUpdate:modelValue': (v: any) =>
              pick(
                v === undefined || v === null || v === ''
                  ? props.emptyValue
                  : v,
              ),
          },
          () =>
            Object.entries(props.options).map(([k, o]) =>
              h(ElOption, {
                key: k,
                label: t(typeof o === 'string' ? o : o.text),
                value: props.numeric ? Number(k) : k,
              }),
            ),
        );
    }
    return () =>
      h('div', { class: 'pg-tabs kit-status-tabs', role: 'tablist' }, [
        h(
          'button',
          {
            'aria-selected': isAll(),
            class: { on: isAll() },
            key: '__all',
            onClick: () => pick(props.emptyValue),
            role: 'tab',
            type: 'button',
          },
          t(props.allText),
        ),
        ...Object.entries(props.options).map(([k, o]) =>
          tab(
            props.numeric ? Number(k) : k,
            // 对照表里是中文原文；出英文版时词条里有就用词条的
            t(typeof o === 'string' ? o : o.text),
          ),
        ),
      ]);
  },
});

/** 下拉菜单：按 items 渲染菜单项 */
export const KitDropdown = defineComponent({
  name: 'KitDropdown',
  inheritAttrs: false,
  props: {
    iconProps: Object,
    items: { default: () => [], type: Array as PropType<DropdownItem[]> },
    menuStyle: [Object, String] as PropType<Record<string, any> | string>,
    modelValue: [String, Number],
  },
  emits: ['command', 'update:modelValue'],
  setup(props, { attrs, emit, slots }) {
    return () =>
      h(
        ElDropdown,
        {
          ...attrs,
          onCommand: (c: number | string) => {
            emit('update:modelValue', c);
            emit('command', c);
          },
        },
        {
          default: () => slots.default?.(),
          dropdown: () =>
            h(ElDropdownMenu, { style: props.menuStyle as any }, () =>
              props.items.map((it) =>
                h(
                  ElDropdownItem,
                  {
                    class: {
                      'is-active':
                        props.modelValue !== undefined &&
                        props.modelValue === it.command,
                      'kit-dropdown__danger': it.danger,
                    },
                    command: it.command,
                    disabled: it.disabled,
                    divided: it.divided,
                  },
                  () => [renderIcon(it.icon, props.iconProps?.style), it.title],
                ),
              ),
            ),
        },
      );
  },
});

/** 数字从 0 滚动到目标值 */
export const KitCountUp = defineComponent({
  name: 'KitCountUp',
  props: {
    decimals: { default: 0, type: Number },
    duration: { default: 800, type: Number },
    endVal: { default: 0, type: Number },
    prefix: { default: '', type: String },
    suffix: { default: '', type: String },
  },
  setup(props) {
    const shown = ref(0);
    let frame = 0;
    const run = () => {
      cancelAnimationFrame(frame);
      const from = shown.value;
      const to = Number(props.endVal) || 0;
      // 用户要求减少动效时直接到位
      if (
        window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ||
        props.duration <= 0
      ) {
        shown.value = to;
        return;
      }
      const start = performance.now();
      const step = (now: number) => {
        const p = Math.min(1, (now - start) / props.duration);
        shown.value = from + (to - from) * (1 - (1 - p) ** 3);
        if (p < 1) frame = requestAnimationFrame(step);
      };
      frame = requestAnimationFrame(step);
    };
    onMounted(run);
    watch(() => props.endVal, run);
    onBeforeUnmount(() => cancelAnimationFrame(frame));
    const text = computed(() =>
      shown.value.toLocaleString('zh-CN', {
        maximumFractionDigits: props.decimals,
        minimumFractionDigits: props.decimals,
      }),
    );
    return () =>
      h(
        'span',
        { class: 'kit-count-up' },
        `${props.prefix}${text.value}${props.suffix}`,
      );
  },
});

/** 一排叠在一起的头像，超出的显示「+N」 */
export const KitAvatarGroup = defineComponent({
  name: 'KitAvatarGroup',
  props: {
    data: { default: () => [], type: Array as PropType<AvatarItem[]> },
    maxCount: Number,
    size: { default: 'default', type: [String, Number] as PropType<any> },
  },
  setup(props) {
    return () => {
      const max =
        props.maxCount && props.maxCount > 0
          ? props.maxCount
          : props.data.length;
      const rest = props.data.length - max;
      return h('span', { class: 'kit-avatar-group' }, [
        ...props.data
          .slice(0, max)
          .map((d) =>
            h(
              ElTooltip,
              { content: d.label ?? '', disabled: !d.label, placement: 'top' },
              () =>
                h(ElAvatar, { size: props.size, src: d.avatar }, () =>
                  (d.label ?? '').slice(0, 1),
                ),
            ),
          ),
        rest > 0 ? h(ElAvatar, { size: props.size }, () => `+${rest}`) : null,
      ]);
    };
  },
});

/** 朴素表格：只是给原生 table 套上后台统一的表格样式 */
export const KitTable = defineComponent({
  name: 'KitTable',
  props: { size: String },
  setup(props, { slots }) {
    return () =>
      h(
        'table',
        { class: ['kit-table', sizeClass(props.size)] },
        slots.default?.(),
      );
  },
});

/** 二维码（矢量图） */
export const KitQrCodeSvg = defineComponent({
  name: 'KitQrCodeSvg',
  props: {
    margin: { default: 0, type: Number },
    size: { default: 120, type: Number },
    value: { default: '', type: String },
  },
  setup(props) {
    const svg = ref('');
    const draw = async () => {
      if (!props.value) {
        svg.value = '';
        return;
      }
      try {
        svg.value = await QRCode.toString(props.value, {
          margin: props.margin,
          type: 'svg',
          width: props.size,
        });
      } catch {
        svg.value = '';
      }
    };
    watch(() => [props.value, props.size, props.margin], draw, {
      immediate: true,
    });
    // 内容是二维码库生成的矢量图，不含外部输入的标签
    return () =>
      h('span', {
        class: 'kit-qr',
        innerHTML: svg.value,
        style: { height: `${props.size}px`, width: `${props.size}px` },
      });
  },
});
