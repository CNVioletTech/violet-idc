import { createApp, h, nextTick } from 'vue';

import ElementPlus from 'element-plus';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

/**
 * 后台「插件管理」的配置弹窗渲染支付宝、微信新加的配置项（需求表 #4：后台按渠道勾选已签约的支付产品）。
 * 后端说这一页不用改，新开关能自动渲染；这里拿后端声明的配置项原样核对一遍渲染出来的东西：
 *  - 「已签约：xxx」开关：老站的配置里没有这些键，按插件声明的默认值显示（电脑网站支付、Native 是开的，其余是关的），
 *    不动直接保存也按默认值存，升级后行为不变；
 *  - 开关的文案很长（「已签约：JSAPI 支付（微信里打开的网页）」），左边 150px 的标签栏放不下，
 *    要写在开关旁边，不能在标签栏里折成几行；
 *  - 下拉「扫码收款签的是」默认是当面付，两项都能选；
 *  - 公众号 AppSecret 是密码框。
 * 页面、弹窗、Element Plus 都用真的，接口用假数据（配置项照后端分支 CNVioletTech/pay-products 的 5c6bdafe 抄的，
 * 和 reports/pay-products-2026-12/前端证据/tools/plugins-fixture.json 是同一份）。
 */
vi.mock('vue-router', () => ({
  useRoute: () => ({
    fullPath: '/platform/plugins',
    meta: {},
    path: '/platform/plugins',
    query: {},
  }),
  useRouter: () => ({ push: vi.fn(), replace: vi.fn() }),
}));
vi.mock('@vben/stores', () => ({
  getTabKey: () => '/platform/plugins',
  useAccessStore: () => ({}),
  useUserStore: () => ({ userInfo: { roles: [] } }),
}));
vi.mock('#/admin/registrar-consent', () => ({
  setPluginEnabledWithConsent: vi.fn(async () => true),
}));
vi.mock('@/api/smart/admin-ops', () => ({
  createProvEndpoint: vi.fn(),
  deleteProvEndpoint: vi.fn(),
  listProvEndpoints: vi.fn(async () => []),
  sendTestNotify: vi.fn(),
  updateProvEndpoint: vi.fn(),
}));

const PLUGINS = [
  {
    config: {
      alipay_public_key: '******',
      app_id: '2021000000000000',
      gateway_url: 'https://openapi.alipay.com/gateway.do',
      private_key: '******',
    },
    config_schema: [
      {
        key: 'app_id',
        label: 'AppID',
        required: true,
        type: 'text',
      },
      {
        key: 'private_key',
        label: '应用私钥',
        required: true,
        secret: true,
        type: 'textarea',
      },
      {
        key: 'alipay_public_key',
        label: '支付宝公钥',
        required: true,
        secret: true,
        type: 'textarea',
      },
      {
        default: 'https://openapi.alipay.com/gateway.do',
        key: 'gateway_url',
        label: '网关地址',
        required: false,
        type: 'text',
      },
      {
        help: '须公网可达，如 https://域名/api/v1/payments/alipay/notify',
        key: 'notify_url',
        label: '异步回调地址',
        required: false,
        type: 'text',
      },
      {
        key: 'return_url',
        label: '同步跳转地址',
        required: false,
        type: 'text',
      },
      {
        default: '1',
        help: '支付宝开放平台 › 应用 › 产品绑定里「电脑网站支付」已生效才勾。整页跳到支付宝收银台；手机上打开也能付',
        key: 'product_page',
        label: '已签约：电脑网站支付',
        required: false,
        type: 'switch',
      },
      {
        default: '0',
        help: '签了能扫码收款的「当面付」或「订单码支付」才勾（不要求网站，个体户也能签）。本站页面里出支付宝付款码，用支付宝扫一扫付款；签不下电脑网站支付时用它收款。还要在下面「扫码收款签的是」选对产品码',
        key: 'product_precreate',
        label: '已签约：当面付 / 订单码支付（扫码）',
        required: false,
        type: 'switch',
      },
      {
        default: '0',
        help: '支付宝开放平台 › 应用 › 产品绑定里「手机网站支付」已生效才勾（要求网站能访问、与签约登记的网站一致）。手机浏览器里整页跳到支付宝，能直接拉起支付宝 App 付款。不用另填配置项',
        key: 'product_wap',
        label: '已签约：手机网站支付',
        required: false,
        type: 'switch',
      },
      {
        default: 'FACE_TO_FACE_PAYMENT',
        help: '只在勾了「当面付 / 订单码支付」时有用，到支付宝商家平台 › 产品中心看签的是哪个：2024 年以前签的、能扫码收款的当面付选「当面付」（产品码 FACE_TO_FACE_PAYMENT）；2024 年起支付宝把扫码收款单列成「订单码支付」，新签的选它（产品码 QR_CODE_OFFLINE）。选错了下单会被支付宝拒绝，报错里有原话',
        key: 'precreate_product_code',
        label: '扫码收款签的是',
        options: [
          {
            label: '当面付',
            value: 'FACE_TO_FACE_PAYMENT',
          },
          {
            label: '订单码支付',
            value: 'QR_CODE_OFFLINE',
          },
        ],
        required: false,
        type: 'select',
      },
    ],
    description:
      '支付宝电脑网站支付（page.pay）、手机网站支付（wap.pay）、当面付 / 订单码扫码（precreate）+ 回调验签 + 退款 + 查单；按已签约的产品勾选，前台按设备自动挑',
    enabled: true,
    external: false,
    name: 'alipay',
    title: '支付宝',
    type: 'payment',
    version: '1.1.0',
  },
  {
    config: {
      api_v3_key: '******',
      app_id: 'wx1234567890abcdef',
      mch_id: '1600000000',
      private_key: '******',
      serial_no: '5157F09EFDC096DE15EBE81A47057A7232F1B8E1',
    },
    config_schema: [
      {
        key: 'mch_id',
        label: '商户号',
        required: true,
        type: 'text',
      },
      {
        key: 'app_id',
        label: 'AppID',
        required: true,
        type: 'text',
      },
      {
        key: 'api_v3_key',
        label: 'APIv3 密钥',
        required: true,
        secret: true,
        type: 'password',
      },
      {
        key: 'serial_no',
        label: '证书序列号',
        required: true,
        type: 'text',
      },
      {
        key: 'private_key',
        label: '商户私钥',
        required: true,
        secret: true,
        type: 'textarea',
      },
      {
        key: 'notify_url',
        label: '异步回调地址',
        required: false,
        type: 'text',
      },
      {
        default: '1',
        help: '商户平台 › 产品中心「Native 支付」已开通才勾。页面里出二维码，用微信扫一扫付款；电脑上只能用这种',
        key: 'product_native',
        label: '已签约：Native 扫码支付',
        required: false,
        type: 'switch',
      },
      {
        default: '0',
        help: '商户平台 › 产品中心申请开通「H5 支付」，并在 开发配置 › H5 支付域名 填本站域名（审核 3–5 个工作日，要 ICP 备案）后才勾。手机浏览器里跳到微信付款；微信里打不开 H5 支付，那里用 JSAPI 或扫码',
        key: 'product_h5',
        label: '已签约：H5 支付（手机浏览器）',
        required: false,
        type: 'switch',
      },
      {
        default: '0',
        help: '要同时满足才勾：上面的 AppID 是「已认证服务号」并已在商户平台关联；商户平台 › 开发配置 › JSAPI 支付授权目录 填 https://本站域名/；公众号后台 › 设置与开发 › 账号设置 › 功能设置 › 网页授权域名 填本站域名（校验文件名填到下面）；下面填公众号 AppSecret。客户在微信里打开本站付款时直接弹出微信收银台',
        key: 'product_jsapi',
        label: '已签约：JSAPI 支付（微信里打开的网页）',
        required: false,
        type: 'switch',
      },
      {
        help: '只在勾了 JSAPI 支付时要填：上面 AppID 那个服务号的 AppSecret（公众号后台 › 设置与开发 › 基本配置），用来做网页授权拿付款人 openid',
        key: 'mp_app_secret',
        label: '公众号 AppSecret',
        required: false,
        secret: true,
        type: 'password',
      },
      {
        help: '配置网页授权域名时公众号后台让下载的 MP_verify_xxxx.txt，把文件名原样填进来，本站根目录就能访问到它，不用另外上传',
        key: 'mp_verify_file',
        label: '公众号校验文件名',
        required: false,
        type: 'text',
      },
    ],
    description:
      '微信支付 APIv3：Native 扫码、H5（手机浏览器）、JSAPI（微信里，公众号网页授权拿 openid）下单 + 回调验签 + 查单 + 退款；按已开通的产品勾选，前台按设备自动挑',
    enabled: true,
    external: false,
    name: 'wechat',
    requires_license: true,
    title: '微信支付',
    type: 'payment',
    version: '1.1.0',
  },
];

const api = vi.hoisted(() => ({
  listPlugins: vi.fn(),
  savePluginConfig: vi.fn(async (..._a: any[]) => 'ok'),
}));
vi.mock('@/api/smart/admin-system', () => ({
  addExternalPlugin: vi.fn(),
  checkExternalPluginHealth: vi.fn(),
  checkExternalPluginUpdates: vi.fn(),
  checkWasmPluginUpdates: vi.fn(),
  deleteExternalPlugin: vi.fn(),
  deleteWasmPlugin: vi.fn(),
  inspectWasmPlugin: vi.fn(),
  installWasmPluginFromMarket: vi.fn(),
  listExternalPlugins: vi.fn(async () => []),
  listPlugins: api.listPlugins,
  listWasmPlugins: vi.fn(async () => []),
  probeExternalPlugin: vi.fn(),
  refreshExternalPlugin: vi.fn(),
  savePluginConfig: api.savePluginConfig,
  setExternalPluginEnabled: vi.fn(),
  setWasmPluginEnabled: vi.fn(),
  upgradeWasmPlugin: vi.fn(),
  uploadWasmPlugin: vi.fn(),
}));

const { installKit, t } = await import('#/admin/kit');
const { default: PluginsPage } = await import('./index.vue');

async function settle() {
  for (let i = 0; i < 10; i++) {
    await new Promise((r) => setTimeout(r, 0));
    await nextTick();
  }
}

let unmount: (() => void) | undefined;
async function open() {
  const el = document.createElement('div');
  document.body.append(el);
  const app = createApp({ render: () => h(PluginsPage as any) });
  app.use(ElementPlus);
  installKit(app);
  app.config.globalProperties.$t = ((key: string, params?: any) =>
    t(key, params)) as any;
  app.mount(el);
  unmount = () => {
    app.unmount();
    el.remove();
  };
  await settle();
  return el;
}

/** 点某个插件卡片上的「配置」，返回弹窗里那张表单 */
async function openConfig(el: HTMLElement, name: string) {
  const card = [...el.querySelectorAll('.pg-card')].find((c) =>
    (c.textContent || '').includes(`${name} · v`),
  )!;
  const btn = [...card.querySelectorAll('button')].find((b) =>
    /配置/.test(b.textContent || ''),
  )!;
  btn.click();
  await settle();
  return document.querySelector('.pc-form') as HTMLElement;
}

/** 表单里某个配置项那一行：按标签栏的字找，找不到再按整行的字找（文案写在开关旁边的） */
function row(form: HTMLElement, label: string) {
  const items = [...form.querySelectorAll('.el-form-item')];
  return (
    items.find(
      (i) =>
        (i.querySelector('.el-form-item__label')?.textContent || '').trim() ===
        label,
    ) ?? items.find((i) => (i.textContent || '').includes(label))
  );
}
const switchOn = (item: Element) =>
  item.querySelector('.el-switch')!.classList.contains('is-checked');

describe('插件管理：配置弹窗渲染支付产品的开关、下拉、密码框', () => {
  beforeEach(() => {
    api.listPlugins.mockReset();
    api.listPlugins.mockImplementation(async () => structuredClone(PLUGINS));
    api.savePluginConfig.mockClear();
    document.body.innerHTML = '';
  });
  afterEach(() => {
    unmount?.();
    unmount = undefined;
  });

  it('支付宝：三个「已签约」开关按默认值显示——电脑网站支付开着，当面付、手机网站支付关着；开关下面是开通说明', async () => {
    const form = await openConfig(await open(), 'alipay');

    expect(switchOn(row(form, '已签约：电脑网站支付')!)).toBe(true);
    expect(switchOn(row(form, '已签约：当面付 / 订单码支付（扫码）')!)).toBe(
      false,
    );
    expect(switchOn(row(form, '已签约：手机网站支付')!)).toBe(false);
    expect(row(form, '已签约：电脑网站支付')!.textContent).toContain(
      '「电脑网站支付」已生效才勾',
    );
    expect(
      row(form, '已签约：当面付 / 订单码支付（扫码）')!.textContent,
    ).toContain('还要在下面「扫码收款签的是」选对产品码');
  });

  it('微信：Native 开着，H5、JSAPI 关着；公众号 AppSecret 是密码框，校验文件名是普通输入框', async () => {
    const form = await openConfig(await open(), 'wechat');

    expect(switchOn(row(form, '已签约：Native 扫码支付')!)).toBe(true);
    expect(switchOn(row(form, '已签约：H5 支付（手机浏览器）')!)).toBe(false);
    expect(switchOn(row(form, '已签约：JSAPI 支付（微信里打开的网页）')!)).toBe(
      false,
    );

    const secret = row(form, '公众号 AppSecret')!;
    expect(secret.querySelector('input')!.getAttribute('type')).toBe(
      'password',
    );
    expect(secret.textContent).toContain('只在勾了 JSAPI 支付时要填');
    const file = row(form, '公众号校验文件名')!;
    expect(file.querySelector('input')!.getAttribute('type')).toBe('text');
    expect(file.textContent).toContain('MP_verify_xxxx.txt');
  });

  it('开关的文案太长、标签栏放不下：写在开关旁边，不放进左边的标签栏', async () => {
    const el = await open();
    for (const [name, labels] of [
      [
        'alipay',
        [
          '已签约：电脑网站支付',
          '已签约：当面付 / 订单码支付（扫码）',
          '已签约：手机网站支付',
        ],
      ],
      [
        'wechat',
        [
          '已签约：Native 扫码支付',
          '已签约：H5 支付（手机浏览器）',
          '已签约：JSAPI 支付（微信里打开的网页）',
        ],
      ],
    ] as const) {
      const form = await openConfig(el, name);
      for (const label of labels) {
        const item = row(form, label)!;
        // 标签栏里没有这段字
        expect(
          item.querySelector('.el-form-item__label')?.textContent ?? '',
        ).not.toContain(label);
        // 字在开关那一格里，紧跟着开关
        const beside = item.querySelector(
          '.el-form-item__content .pc-switch-label',
        );
        expect(beside?.textContent?.trim()).toBe(label);
        expect(
          item.querySelector('.el-switch')!.getAttribute('aria-label') ??
            item.querySelector('.el-switch input')!.getAttribute('aria-label'),
        ).toBe(label);
      }
      // 别的配置项照旧在标签栏里
      expect(
        row(form, 'AppID')!
          .querySelector('.el-form-item__label')!
          .textContent!.trim(),
      ).toBe('AppID');
      (
        [...document.querySelectorAll('.el-dialog button')].find((b) =>
          /取消/.test(b.textContent || ''),
        ) as HTMLElement
      ).click();
      await settle();
    }
  });

  it('点开关旁边的文案也能开关', async () => {
    const form = await openConfig(await open(), 'alipay');
    const item = row(form, '已签约：手机网站支付')!;
    expect(switchOn(item)).toBe(false);
    (item.querySelector('.pc-switch-label') as HTMLElement).click();
    await settle();
    expect(switchOn(item)).toBe(true);
  });

  it('下拉「扫码收款签的是」：默认是当面付，另一项是订单码支付；两个产品码和怎么选写在下面的说明里', async () => {
    const form = await openConfig(await open(), 'alipay');
    const item = row(form, '扫码收款签的是')!;
    expect(item.querySelector('.el-select')).not.toBeNull();
    // 选中以后框里显示的就是选项的字（后端缩短以后是三个字，放得下）
    expect(
      item.querySelector('.el-select__placeholder')!.textContent!.trim(),
    ).toBe('当面付');
    expect(item.textContent).toContain('只在勾了「当面付 / 订单码支付」时有用');
    expect(item.textContent).toContain('产品码 FACE_TO_FACE_PAYMENT');
    expect(item.textContent).toContain('产品码 QR_CODE_OFFLINE');
  });

  it('老站（配置里没有产品开关的键）不动直接保存：按默认值存，电脑网站支付还是开的；密钥保持 ****** 不动', async () => {
    const form = await openConfig(await open(), 'alipay');
    expect(form).toBeTruthy();
    (
      [...document.querySelectorAll('.el-dialog button')].find((b) =>
        /保存/.test(b.textContent || ''),
      ) as HTMLElement
    ).click();
    await settle();

    expect(api.savePluginConfig).toHaveBeenCalledTimes(1);
    const [name, config] = api.savePluginConfig.mock.calls[0]!;
    expect(name).toBe('alipay');
    expect(config).toMatchObject({
      alipay_public_key: '******',
      app_id: '2021000000000000',
      precreate_product_code: 'FACE_TO_FACE_PAYMENT',
      private_key: '******',
      product_page: '1',
      product_precreate: '0',
      product_wap: '0',
    });
  });

  it('勾上当面付、选订单码支付再保存：存的是 "1" 和 QR_CODE_OFFLINE', async () => {
    const form = await openConfig(await open(), 'alipay');
    (
      row(form, '已签约：当面付 / 订单码支付（扫码）')!.querySelector(
        '.el-switch',
      ) as HTMLElement
    ).click();
    await settle();
    // 打开下拉，选第二项
    (
      row(form, '扫码收款签的是')!.querySelector(
        '.el-select__wrapper',
      ) as HTMLElement
    ).click();
    await settle();
    const option = [
      ...document.querySelectorAll('.el-select-dropdown__item'),
    ].find((o) => (o.textContent || '').trim() === '订单码支付');
    expect(option).toBeTruthy();
    (option as HTMLElement).click();
    await settle();
    (
      [...document.querySelectorAll('.el-dialog button')].find((b) =>
        /保存/.test(b.textContent || ''),
      ) as HTMLElement
    ).click();
    await settle();

    expect(api.savePluginConfig.mock.calls[0]![1]).toMatchObject({
      precreate_product_code: 'QR_CODE_OFFLINE',
      product_page: '1',
      product_precreate: '1',
      product_wap: '0',
    });
  });
});
