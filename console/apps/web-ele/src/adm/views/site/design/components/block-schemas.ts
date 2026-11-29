/**
 * 首页装修 →「更多栏目」里各栏目的字段定义（2.5.0.0）。
 *
 * 与后端 biz/handler/sitecms/storefront_blocks.go 一一对应：key 是 block_key，
 * 字段名是 payload 里的键，条数与字数上限两边保持一致（后端是准绳，这里只是提前拦）。
 * 加一个栏目：后端加一个 case + 这里加一段定义，界面不用动。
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
  }
];
