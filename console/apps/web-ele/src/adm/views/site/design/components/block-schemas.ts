/**
 * 首页装修 →「更多栏目」里各栏目的字段定义（2.5.0.0）。
 *
 * 与后端 biz/handler/sitecms/storefront_blocks.go 一一对应：key 是 block_key，
 * 字段名是 payload 里的键，条数与字数上限两边保持一致（后端是准绳，这里只是提前拦）。
 * 加一个栏目：后端加一个 case + 这里加一段定义，界面不用动。
 *
 * 这里的栏目名、位置、提示、字段名、分组名都是界面文字，编辑器显示时过一遍 $t；
 * placeholder 不翻——它们是给官网内容举的例子，或者就是官网的出厂文字。
 * 2.6.0.0 新加的「官网固定文案」英文词条是齐的（block-schemas.test.ts 盯着）。
 */

export type FieldType =
  | 'text'
  | 'textarea'
  | 'switch'
  | 'color'
  | 'tags'
  | 'icon'
  | 'image'
  | 'links'
  | 'map';

export interface BlockField {
  key: string;
  label: string;
  type: FieldType;
  required?: boolean;
  max?: number;
  placeholder?: string;
  help?: string;
  /** 占满一整行 */
  wide?: boolean;
  /** 分组小标题：和上一个字段的不一样时，在这个字段前面画一行小标题（字段多的栏目用） */
  group?: string;
  /** textarea 的行数，不写是 3 行 */
  rows?: number;
  /** textarea「一行一条」的上限：最多几行、每行最多几个字（空行不算，保存前提前拦） */
  lines?: LineLimit;
}

export interface LineLimit {
  count: number;
  length: number;
}

export interface BlockSchema {
  key: string;
  name: string;
  /** 显示在哪里，一句话 */
  where: string;
  tip?: string;
  max: number;
  /** 存的是单个对象而不是数组（如顶部公告条） */
  single?: boolean;
  /**
   * 留空不是「官网上不显示」，而是「官网按出厂的样子显示」（官网固定文案）。只对 single 的栏目有意义：
   * 表单一直摆着，不用先点「添加」；「删除内容」换成「全部恢复出厂文字」（清空所有格子）。
   */
  factory?: boolean;
  sort: number;
  fields: BlockField[];
  blank?: () => Record<string, any>;
}

/** 官网内置的立体图标（internal/storefront/assets/img）。不选时官网按位置用默认图标。 */
export const BUILTIN_ICONS = [
  { value: 'icons-feature-1', label: '火箭（快速开通）' },
  { value: 'icons-feature-2', label: '控制面板（灵活配置）' },
  { value: 'icons-feature-3', label: '监控图表' },
  { value: 'icons-feature-4', label: '耳机（客服）' },
  { value: 'icons-feature-5', label: '数据库备份' },
  { value: 'icons-feature-6', label: '指纹（账号安全）' },
  { value: 'icons-product-1', label: '云服务器' },
  { value: 'icons-product-2', label: '物理服务器' },
  { value: 'icons-product-3', label: '盾牌（高防）' },
  { value: 'icons-product-4', label: '地球（网络）' },
  { value: 'icons-product-5', label: '存储' },
  { value: 'icons-product-6', label: '锁（证书）' },
  { value: 'icons-promo-1', label: '礼盒' },
  { value: 'icons-promo-2', label: '优惠券' },
  { value: 'icons-promo-3', label: '金币' },
  { value: 'icons-promo-4', label: '喇叭' },
  { value: 'icons-promo-5', label: '奖杯' },
  { value: 'icons-promo-6', label: '日历' }
];

/**
 * 「一行一条」的多行文本超没超限。空行、行首尾空白不算（后端保存时也会去掉）。
 * 没超返回 null；行数超了返回 { over: 'count' }；某一行太长返回 { over: 'length', line }（line 从 1 数，不数空行）。
 * 字数按字符数，和后端一样（一个汉字、一个表情都算 1 个）。
 */
export function checkLines(
  text: unknown,
  limit: LineLimit
): null | { over: 'count' } | { over: 'length'; line: number } {
  const lines = String(text ?? '')
    .split(/\r\n|\r|\n/)
    .map((l) => l.trim())
    .filter(Boolean);
  if (lines.length > limit.count) return { over: 'count' };
  const i = lines.findIndex((l) => [...l].length > limit.length);
  return i < 0 ? null : { over: 'length', line: i + 1 };
}

/** 官网固定文案里四个步骤的出厂文字（后端 internal/storefront/data.go 的 defaultSteps） */
const STEP_DEFAULTS = [
  ['注册账号', '手机号或邮箱注册，几十秒完成'],
  ['选择配置', '选好规格和时长，价格实时计算'],
  ['在线支付', '在线付款或用账户余额支付'],
  ['自动开通', '系统自动开通，在控制台里管理']
] as const;
/** 四个步骤的字段名是固定的几句话，写全了英文词表才对得上（不用模板字符串拼） */
const STEP_LABELS = [
  ['第 1 步标题', '第 1 步说明'],
  ['第 2 步标题', '第 2 步说明'],
  ['第 3 步标题', '第 3 步说明'],
  ['第 4 步标题', '第 4 步说明']
] as const;
const GROUP_PRODUCTS = '首页「热门产品」和产品列表页';
const GROUP_CONSOLE = '首页「控制台能力」区';
const GROUP_STEPS = '首页「上云步骤」区';
const GROUP_ABOUT = '「关于我们」页';

export const BLOCK_SCHEMAS: BlockSchema[] = [
  {
    key: 'notice',
    name: '顶部公告条',
    where: '首页最顶上的一行通栏公告',
    tip: '适合放正在进行的活动或重要通知。访客点了关闭，本次访问不再出现。不需要时点「删除内容」后保存。',
    max: 1,
    single: true,
    sort: 20,
    fields: [
      {
        key: 'text',
        label: '公告文案',
        type: 'text',
        required: true,
        max: 80,
        wide: true
      },
      {
        key: 'link_text',
        label: '链接文字',
        type: 'text',
        max: 12,
        placeholder: '立即查看'
      },
      {
        key: 'link',
        label: '链接地址',
        type: 'text',
        placeholder: '/act/ 或 https://…'
      }
    ]
  },
  {
    key: 'features',
    name: '为什么选择我们',
    where: '首页中部的特性卡片，一行三张',
    tip: '写你的服务真正能做到的事。建议 3 张或 6 张，排出来最整齐。',
    max: 6,
    sort: 21,
    fields: [
      { key: 'title', label: '标题', type: 'text', required: true, max: 20 },
      { key: 'icon', label: '图标', type: 'icon' },
      { key: 'desc', label: '说明', type: 'textarea', max: 120, wide: true },
      { key: 'tags', label: '标签', type: 'tags' }
    ]
  },
  {
    key: 'nodes',
    name: '机房节点',
    where: '首页「全球基础设施」：世界地图上的点和下面的机房卡片',
    tip: '填了测速地址的机房，访客可以点「测速」看自己到这个机房的延迟。测速地址填一个放在该机房服务器上、能公开访问的小文件地址即可（比如一张 1 像素的图片）。',
    max: 12,
    sort: 22,
    fields: [
      {
        key: 'name',
        label: '机房名称',
        type: 'text',
        required: true,
        max: 20,
        placeholder: '香港 将军澳'
      },
      {
        key: 'abbr',
        label: '缩写',
        type: 'text',
        max: 3,
        placeholder: 'HK',
        help: '显示在机房卡片左侧的小方块里，最多 3 个字母'
      },
      {
        key: 'line',
        label: '线路',
        type: 'text',
        max: 20,
        placeholder: 'CN2 GIA'
      },
      {
        key: 'ping_url',
        label: '测速地址',
        type: 'text',
        placeholder: 'https://hk.example.com/ping.gif',
        help: '留空则不显示测速按钮'
      },
      {
        key: 'hub',
        label: '核心机房',
        type: 'switch',
        help: '地图上用橙色标出，并画出到其它机房的连线；只能设一个'
      },
      {
        key: 'label_left',
        label: '名称标在点的左边',
        type: 'switch',
        help: '两个机房靠得近、名称互相挡住时打开'
      },
      { key: 'pos', label: '地图位置', type: 'map' }
    ],
    blank: () => ({ x: 50, y: 40 })
  },
  {
    key: 'testimonials',
    name: '客户评价',
    where: '首页「客户怎么说」',
    tip: '请填真实客户的评价，并确认对方同意公开。',
    max: 6,
    sort: 23,
    fields: [
      {
        key: 'who',
        label: '客户',
        type: 'text',
        required: true,
        max: 20,
        placeholder: '公司或个人名称'
      },
      {
        key: 'role',
        label: '身份',
        type: 'text',
        max: 20,
        placeholder: '运维负责人'
      },
      {
        key: 'quote',
        label: '评价内容',
        type: 'textarea',
        required: true,
        max: 200,
        wide: true
      },
      {
        key: 'product',
        label: '使用的产品',
        type: 'text',
        max: 12,
        placeholder: '云服务器'
      }
    ]
  },
  {
    key: 'certs',
    name: '资质证书',
    where: '首页「资质与认证」，关于我们页面也会用',
    tip: '上传了证书图片就显示图片；没上传则显示一张带简称的证书样式卡片。',
    max: 8,
    sort: 24,
    fields: [
      {
        key: 'name',
        label: '证书名称',
        type: 'text',
        required: true,
        max: 30,
        placeholder: '增值电信业务经营许可证'
      },
      {
        key: 'short',
        label: '简称',
        type: 'text',
        max: 8,
        placeholder: '经营许可证',
        help: '没上传图片时显示在卡片上'
      },
      {
        key: 'desc',
        label: '说明',
        type: 'text',
        max: 30,
        placeholder: 'IDC / ISP 业务'
      },
      { key: 'image', label: '证书图片', type: 'image' }
    ]
  },
  {
    key: 'os_images',
    name: '系统与应用',
    where: '首页商品区下方滚动的一条「支持的系统与应用」',
    max: 16,
    sort: 25,
    fields: [
      {
        key: 'name',
        label: '名称',
        type: 'text',
        required: true,
        max: 20,
        placeholder: 'Debian'
      },
      {
        key: 'versions',
        label: '版本',
        type: 'text',
        max: 20,
        placeholder: '12 / 11'
      },
      {
        key: 'color',
        label: '色块颜色',
        type: 'color',
        help: '不选时常见系统用它自己的品牌色'
      },
      {
        key: 'icon',
        label: '图标',
        type: 'image',
        placeholder: '可不传',
        help: 'Debian、Ubuntu、CentOS、Rocky、AlmaLinux、Windows、Docker、WordPress 等常见名称自带图标，不用传；其它的可以传一张白色或浅色的小图标，没有图标时显示名称首字'
      }
    ]
  },
  {
    key: 'guarantees',
    name: '服务保障',
    where: '每个页面页脚上方的一排承诺',
    max: 4,
    sort: 26,
    fields: [
      {
        key: 'title',
        label: '标题',
        type: 'text',
        required: true,
        max: 12,
        placeholder: '7×24 小时服务'
      },
      { key: 'icon', label: '图标', type: 'icon' },
      {
        key: 'desc',
        label: '说明',
        type: 'text',
        max: 20,
        placeholder: '工程师全天值守',
        wide: true
      }
    ]
  },
  {
    key: 'help_cards',
    name: '帮助入口',
    where: '首页「帮助与支持」左侧的入口卡片，帮助中心页面顶部也会用',
    max: 3,
    sort: 27,
    fields: [
      {
        key: 'title',
        label: '标题',
        type: 'text',
        required: true,
        max: 12,
        placeholder: '帮助文档'
      },
      { key: 'icon', label: '图标', type: 'icon' },
      { key: 'desc', label: '说明', type: 'text', max: 40, wide: true },
      { key: 'link', label: '链接地址', type: 'text', placeholder: '/help/' },
      {
        key: 'link_text',
        label: '链接文字',
        type: 'text',
        max: 8,
        placeholder: '查看文档'
      }
    ]
  },
  {
    key: 'faqs',
    name: '常见问题',
    where: '首页「帮助与支持」右侧放前 5 条，帮助中心页面放全部',
    max: 12,
    sort: 28,
    fields: [
      {
        key: 'q',
        label: '问题',
        type: 'text',
        required: true,
        max: 60,
        wide: true
      },
      {
        key: 'a',
        label: '回答',
        type: 'textarea',
        required: true,
        max: 400,
        wide: true
      }
    ]
  },
  {
    key: 'footer_columns',
    name: '页脚分栏',
    where: '每个页面页脚的链接分栏',
    tip: '不配的话，页脚会按现有的商品分类、解决方案自动生成分栏。配了就完全按这里的来。',
    max: 4,
    sort: 29,
    fields: [
      {
        key: 'title',
        label: '栏目标题',
        type: 'text',
        required: true,
        max: 12,
        placeholder: '产品'
      },
      { key: 'links', label: '链接', type: 'links', required: true }
    ]
  },
  {
    key: 'friend_links',
    name: '友情链接',
    where: '每个页面页脚底部的一行',
    max: 20,
    sort: 30,
    fields: [
      { key: 'title', label: '名称', type: 'text', required: true, max: 20 },
      {
        key: 'url',
        label: '地址',
        type: 'text',
        required: true,
        placeholder: 'https://…'
      }
    ]
  },
  {
    key: 'qrcodes',
    name: '页脚二维码',
    where: '每个页面页脚「联系我们」下面',
    max: 2,
    sort: 31,
    fields: [
      {
        key: 'title',
        label: '说明文字',
        type: 'text',
        required: true,
        max: 10,
        placeholder: '微信客服'
      },
      { key: 'image', label: '二维码图片', type: 'image', required: true }
    ]
  },
  {
    key: 'about_values',
    name: '关于我们 · 理念',
    where:
      '「关于我们」页面的「我们坚持的事」。公司简介在 内容管理 → 站点信息 → 公司简介 里填',
    max: 6,
    sort: 32,
    fields: [
      {
        key: 'title',
        label: '标题',
        type: 'text',
        required: true,
        max: 16,
        placeholder: '价格透明'
      },
      { key: 'desc', label: '说明', type: 'textarea', max: 120, wide: true }
    ]
  },
  {
    key: 'about_timeline',
    name: '关于我们 · 发展历程',
    where: '「关于我们」页面的时间线',
    max: 6,
    sort: 33,
    fields: [
      {
        key: 'year',
        label: '时间',
        type: 'text',
        required: true,
        max: 8,
        placeholder: '2024'
      },
      {
        key: 'title',
        label: '事件',
        type: 'text',
        required: true,
        max: 16,
        placeholder: '公司成立'
      },
      { key: 'desc', label: '说明', type: 'text', max: 60, wide: true }
    ]
  },
  /*
   * 官网固定文案（2.6.0.0，block_key = home_copy，单个对象）：官网上原来写死的几处文字。
   * 字段、字数上限和后端 homeCopyBlock / normalizeHomeCopy 一致；placeholder 就是出厂文字
   * （internal/storefront/data.go 的 default*），哪一格留空官网上那一处就显示它。
   */
  {
    key: 'home_copy',
    name: '官网固定文案',
    where:
      '首页「热门产品」标题下的一句、「控制台能力」区、「上云步骤」区，产品列表页页头的一句，「关于我们」留言框里的提示文字',
    tip: '这几处是官网自带的文字，说的是「下单后系统自动开通」。卖托管、代办这类要人工开通的业务，可以在这里改成自己的说法，或者把整块关掉。哪一格留空，官网上那一处就用出厂文字（格子里灰色的字）；全部留空，官网和以前一模一样。',
    max: 1,
    single: true,
    factory: true,
    sort: 34,
    fields: [
      {
        key: 'products_sub',
        label: '「热门产品」标题下的一句',
        type: 'text',
        max: 60,
        wide: true,
        group: GROUP_PRODUCTS,
        placeholder: '分类名、分类名……，下单后系统自动开通',
        help: '留空时列出前 4 个分类的名字，后面跟一句「下单后系统自动开通」'
      },
      {
        key: 'products_hero',
        label: '产品列表页页头的一句',
        type: 'text',
        max: 60,
        wide: true,
        group: GROUP_PRODUCTS,
        placeholder: '共 {n} 款在售，在线下单，系统自动开通。',
        help: '可以写 {n}，代表在售商品的数量。访客点了某个分类时，这里照旧显示那个分类的说明'
      },
      {
        key: 'console_hidden',
        label: '不显示「控制台能力」区',
        type: 'switch',
        group: GROUP_CONSOLE,
        help: '打开后，首页不再出现开关机、重装系统、远程控制台那一块'
      },
      {
        key: 'console_title',
        label: '标题',
        type: 'text',
        max: 30,
        group: GROUP_CONSOLE,
        placeholder: '买完之后，在控制台里全都自己来'
      },
      {
        key: 'console_desc',
        label: '说明',
        type: 'text',
        max: 60,
        wide: true,
        group: GROUP_CONSOLE,
        placeholder: '不用发工单等人处理，常用操作在控制台点一下就完成。'
      },
      {
        key: 'console_points',
        label: '打勾的要点',
        type: 'textarea',
        wide: true,
        rows: 8,
        lines: { count: 8, length: 20 },
        group: GROUP_CONSOLE,
        placeholder:
          '开机、关机、重启\n重装系统\n网页远程控制台\n修改密码\n用量监控图表\n续费、升级配置\n工单与发票\n余额与账单',
        help: '一行一条，最多 8 条，每条最多 20 个字'
      },
      {
        key: 'steps_hidden',
        label: '不显示「上云步骤」区',
        type: 'switch',
        group: GROUP_STEPS,
        help: '打开后，首页不再出现「四步上云」那一块'
      },
      {
        key: 'steps_title',
        label: '标题',
        type: 'text',
        max: 20,
        group: GROUP_STEPS,
        placeholder: '四步上云'
      },
      {
        key: 'steps_desc',
        label: '说明',
        type: 'text',
        max: 60,
        wide: true,
        group: GROUP_STEPS,
        placeholder: '不用联系销售，也不用等人工，全程自己在线完成'
      },
      ...STEP_DEFAULTS.flatMap(([title, desc], i): BlockField[] => [
        {
          key: `step${i + 1}_title`,
          label: STEP_LABELS[i]![0],
          type: 'text',
          max: 10,
          group: GROUP_STEPS,
          placeholder: title
        },
        {
          key: `step${i + 1}_desc`,
          label: STEP_LABELS[i]![1],
          type: 'text',
          max: 30,
          group: GROUP_STEPS,
          placeholder: desc
        }
      ]),
      {
        key: 'lead_placeholder',
        label: '留言框里的提示文字',
        type: 'text',
        max: 60,
        wide: true,
        group: GROUP_ABOUT,
        placeholder: '简单说说你的需求，比如产品类型、数量、配置要求和预算'
      }
    ]
  }
];
