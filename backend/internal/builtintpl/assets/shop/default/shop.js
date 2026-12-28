/* 默认商店模板共享逻辑：API 封装 / 登录态 / 页头 / 主题配置 / 多语言 */
(function () {
  'use strict';
  var TOKEN_KEY = 'smart_shop_token';
  var LANG_KEY = 'smart_shop_lang';

  /* ---------- 多语言 ----------
     商店是海外客户直接看到的页面，语言必须能切。
     文案表内联在这里而不是另拉一个文件：多一次请求就多一次首屏白屏的机会，
     而这套文案总共几十条，体积可以忽略。
     第三方模板可以整体替换本文件，只要保留 SHOP.t / SHOP.lang 这两个出口。 */
  var MESSAGES = {
    zh: {
      'common.loading': '加载中…',
      'common.empty': '暂无数据',
      'common.error': '请求失败',
      'common.login_required': '请先登录',
      'common.confirm': '确定',
      'common.cancel': '取消',
      'common.back': '返回',
      'nav.home': '首页',
      'nav.cart': '购物车',
      'nav.orders': '我的订单',
      'nav.console': '控制台',
      'nav.login': '登录',
      'nav.register': '免费注册',
      'nav.products': '产品',
      'nav.activities': '最新活动',
      'nav.cases': '客户案例',
      'nav.docs': '文档',
      'nav.solutions': '解决方案',
      'nav.infra': '基础设施',
      'nav.support': '服务支持', 'nav.home': '首页',
      '全部产品': '全部产品',
      '共 {n} 款': '共 {n} 款',
      '立即购买': '立即购买',
      '月': '月',
      '季': '季',
      '半年': '半年',
      '年': '年',
      '两年': '两年',
      '三年': '三年',
      '小时': '小时',
      '天': '天',
      '次': '次',

      'nav.logout': '退出',
      'product.buy': '立即购买',
      'product.add_cart': '加入购物车',
      'product.spec': '规格',
      'product.price': '价格',
      'product.cycle': '计费周期',
      'product.detail': '商品详情',
      'cart.title': '购物车',
      'cart.empty': '购物车是空的',
      'cart.total': '合计',
      'cart.checkout': '去结算',
      'cart.remove': '移除',
      'cart.terms': '期数',
      'cart.added': '已加入购物车',
      'order.title': '我的订单',
      'order.empty': '还没有订单',
      'order.no': '订单号',
      'order.amount': '金额',
      'order.status': '状态',
      'order.pay': '去支付',
      'order.created': '下单成功',
      'order.paid': '支付成功',
      'login.title': '登录',
      'login.username': '用户名',
      'login.password': '密码',
      'login.submit': '登录',
      'login.failed': '登录失败',
      'product.config': '配置',
      'product.qty': '数量',
      'product.amount': '金额',
      'order.time': '下单时间',
      'order.action': '操作',
      '云产品': '云产品',
      '价格随配置实时计算': '价格随配置实时计算',
      '删除': '删除',
      '加载中…': '加载中…',
      '加载更多': '加载更多',
      '单价': '单价',
      '去控制台管理': '去控制台管理',
      '去选购': '去选购',
      '取消': '取消',
      '应付': '应付',
      '我的订单': '我的订单',
      '搜索': '搜索',
      '搜索商品名称': '搜索商品名称',
      '操作系统': '操作系统',
      '数量': '数量',
      '时间': '时间',
      '没有账号？注册': '没有账号？注册',
      '登录': '登录',
      '立即选购': '立即选购',
      '至少 3 位': '至少 3 位',
      '至少 6 位': '至少 6 位',
      '计费周期': '计费周期',
      '购物车': '购物车',
      '选购': '选购',
      '取消该订单？': '取消该订单？',
      '合计': '合计',
      '已创建支付，请按指引完成付款': '已创建支付，请按指引完成付款',
      '已有账号？登录': '已有账号？登录',
      '按配置计价': '按配置计价',
      '支付成功': '支付成功',
      '暂无上架商品': '暂无上架商品',
      'guest.hint': '当前为访客价，登录后结合您的账号展示实际可获得的优惠价格',
      '没有匹配的商品': '没有匹配的商品',
      '注册': '注册',
      '注册并登录': '注册并登录',
      '订单已创建，请完成支付': '订单已创建，请完成支付',
      '请检查用户名与密码长度': '请检查用户名与密码长度',
      '购物车是空的，': '购物车是空的，',
      '起': '起',
      '还没有订单，': '还没有订单，'
    },
    en: {
      'common.loading': 'Loading…',
      'common.empty': 'No data',
      'common.error': 'Request failed',
      'common.login_required': 'Please sign in first',
      'common.confirm': 'OK',
      'common.cancel': 'Cancel',
      'common.back': 'Back',
      'nav.home': 'Home',
      'nav.cart': 'Cart',
      'nav.orders': 'Orders',
      'nav.console': 'Console',
      'nav.login': 'Sign in',
      'nav.register': 'Sign up',
      'nav.products': 'Products',
      'nav.activities': 'What\u2019s new',
      'nav.cases': 'Customers',
      'nav.docs': 'Docs',
      'nav.solutions': 'Solutions',
      'nav.infra': 'Infrastructure',
      'nav.support': 'Support', 'nav.home': 'Home',
      '全部产品': 'All products',
      '共 {n} 款': '{n} products',
      '立即购买': 'Buy now',
      '月': 'mo',
      '季': 'quarter',
      '半年': '6 mo',
      '年': 'yr',
      '两年': '2 yr',
      '三年': '3 yr',
      '小时': 'hr',
      '天': 'day',
      '次': 'once',

      'nav.logout': 'Sign out',
      'product.buy': 'Buy now',
      'product.add_cart': 'Add to cart',
      'product.spec': 'Specification',
      'product.price': 'Price',
      'product.cycle': 'Billing cycle',
      'product.detail': 'Product details',
      'cart.title': 'Cart',
      'cart.empty': 'Your cart is empty',
      'cart.total': 'Total',
      'cart.checkout': 'Checkout',
      'cart.remove': 'Remove',
      'cart.terms': 'Terms',
      'cart.added': 'Added to cart',
      'order.title': 'My orders',
      'order.empty': 'No orders yet',
      'order.no': 'Order No.',
      'order.amount': 'Amount',
      'order.status': 'Status',
      'order.pay': 'Pay',
      'order.created': 'Order placed',
      'order.paid': 'Payment successful',
      'login.title': 'Sign in',
      'login.username': 'Username',
      'login.password': 'Password',
      'login.submit': 'Sign in',
      'login.failed': 'Sign-in failed',
      'product.config': 'Configuration',
      'product.qty': 'Quantity',
      'product.amount': 'Amount',
      'order.time': 'Created at',
      'order.action': 'Action',
      '云产品': 'Cloud products',
      '价格随配置实时计算': 'Price updates as you configure',
      '删除': 'Delete',
      '加载中…': 'Loading…',
      '加载更多': 'Load more',
      '单价': 'Unit price',
      '去控制台管理': 'Manage in console',
      '去选购': 'Browse products',
      '取消': 'Cancel',
      '应付': 'Amount due',
      '我的订单': 'My orders',
      '搜索': 'Search',
      '搜索商品名称': 'Search product name',
      '操作系统': 'Operating system',
      '数量': 'Quantity',
      '时间': 'Time',
      '没有账号？注册': 'No account? Sign up',
      '登录': 'Sign in',
      '立即选购': 'Shop now',
      '至少 3 位': 'At least 3 characters',
      '至少 6 位': 'At least 6 characters',
      '计费周期': 'Billing cycle',
      '购物车': 'Cart',
      '选购': 'Buy',
      '取消该订单？': 'Cancel this order?',
      '合计': 'Total',
      '已创建支付，请按指引完成付款': 'Payment created — follow the instructions to complete it',
      '已有账号？登录': 'Have an account? Sign in',
      '按配置计价': 'Priced by configuration',
      '支付成功': 'Payment successful',
      '暂无上架商品': 'No products available',
      'guest.hint': 'Guest pricing. Sign in to see the price for your account',
      '没有匹配的商品': 'No matching products',
      '注册': 'Sign up',
      '注册并登录': 'Sign up and sign in',
      '订单已创建，请完成支付': 'Order created — please complete the payment',
      '请检查用户名与密码长度': 'Check the username and password length',
      '购物车是空的，': 'Your cart is empty — ',
      '起': 'from',
      '还没有订单，': 'No orders yet — '
    }
  };

  /* 语言优先级：用户选过的 > 浏览器语言 > 中文。
     用户选过就一直用他选的，不要每次被浏览器设置覆盖回去。 */
  function detectLang() {
    var saved = localStorage.getItem(LANG_KEY);
    if (saved && MESSAGES[saved]) return saved;
    var nav = (navigator.language || 'zh').toLowerCase();
    return nav.indexOf('zh') === 0 ? 'zh' : 'en';
  }
  var lang = detectLang();

  function t(key) {
    var table = MESSAGES[lang] || MESSAGES.zh;
    /* 缺 key 时回落中文，再缺就露出 key 本身——
       宁可显示一个 key，也不要给客户一片空白。 */
    return table[key] || MESSAGES.zh[key] || key;
  }

  function setLang(next) {
    if (!MESSAGES[next]) return;
    localStorage.setItem(LANG_KEY, next);
    location.reload();
  }

  /* 把 data-i18n="key" 的元素替换成当前语言的文案；
     data-i18n-attr="placeholder:key" 用于属性。 */
  function applyI18n(root) {
    var scope = root || document;
    scope.querySelectorAll('[data-i18n]').forEach(function (el) {
      el.textContent = t(el.getAttribute('data-i18n'));
    });
    scope.querySelectorAll('[data-i18n-attr]').forEach(function (el) {
      el.getAttribute('data-i18n-attr').split(',').forEach(function (pair) {
        var kv = pair.split(':');
        if (kv.length === 2) el.setAttribute(kv[0].trim(), t(kv[1].trim()));
      });
    });
    document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';
  }

  function token() { return localStorage.getItem(TOKEN_KEY) || ''; }
  /* 只记"已登录"标记，不存令牌本身：令牌由服务端写进 HttpOnly Cookie，脚本拿不到 */
  function setToken(t) { t ? localStorage.setItem(TOKEN_KEY, 'cookie-session') : localStorage.removeItem(TOKEN_KEY); }

  /* 需要登录的业务错误码。后端「用户身份缺失」走 HTTP 200 + 业务码，
     不认这几个码就会把"没登录"显示成一条普通报错，用户点不到登录入口。 */
  var AUTH_CODES = { 66790: 1, 60750: 1 };

  /* 统一请求：业务错误抛 Error(message)；401 或身份缺失码清票据引导登录 */
  function api(method, path, body) {
    return fetch('/api/v1' + path, {
      method: method,
      headers: Object.assign(
        /* 带上语言：后端的业务错误消息按 Accept-Language 返回，
           不带的话页面是英文、报错却是中文。 */
        /* 令牌在 HttpOnly Cookie 里由浏览器自动带上；本地只存一个登录标记（见 setToken）。
           X-Requested-With 是靠 Cookie 认证的写请求的 CSRF 防线，服务端强制要求。 */
        { 'Content-Type': 'application/json', 'Accept-Language': lang, 'X-Requested-With': 'XMLHttpRequest' },
        token() && token() !== 'cookie-session' ? { Authorization: 'Bearer ' + token() } : {}
      ),
      credentials: 'same-origin',
      body: body === undefined ? undefined : JSON.stringify(body)
    }).then(function (r) {
      if (r.status === 401) {
        setToken('');
        throw Object.assign(new Error(t('common.login_required')), { needLogin: true });
      }
      return r.json();
    }).then(function (d) {
      if (d && d.success) return d.data;
      if (d && AUTH_CODES[d.code]) {
        setToken('');
        throw Object.assign(new Error(t('common.login_required')), { needLogin: true });
      }
      throw new Error((d && d.message) || t('common.error'));
    });
  }

  var toastEl;
  function toast(msg) {
    if (!toastEl) {
      toastEl = document.createElement('div');
      toastEl.className = 'sc-toast';
      document.body.appendChild(toastEl);
    }
    toastEl.textContent = msg;
    toastEl.classList.add('show');
    clearTimeout(toastEl._t);
    toastEl._t = setTimeout(function () { toastEl.classList.remove('show'); }, 2200);
  }

  function requireLogin(e) {
    if (e && e.needLogin) {
      location.href = loginUrl();
      return true;
    }
    return false;
  }

  function fmtMoney(v) { return Number(v || 0).toFixed(2); }
  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }
  function qs(k) { return new URLSearchParams(location.search).get(k) || ''; }

  /* 模板配置只取一次：品牌名/主色/公告/控制台地址都来自后台「模板管理 → 配置」。
     页面里凡是要用配置渲染的地方都挂在 ready 上，避免"先画默认值、配置回来再闪一下"。 */
  var cfg = {};
  var ready = fetch('/api/v1/site/template?scope=shop')
    .then(function (r) { return r.json(); })
    .then(function (d) {
      cfg = (d && d.data && d.data.config && d.data.config.values) || {};
      return cfg;
    })
    .catch(function () { return cfg; });

  function consoleUrl() { return cfg.console_url || '/'; }

  /* 页头 + 模板配置（品牌名/主色/公告来自后台模板配置） */
  /* 商品目录与详情匿名可看——商店首先得让人看到卖什么，才谈得上注册下单
     （后端只给上架商品的公开投影，渠道参数一律不下发）。
     只有购物车、订单这类跟账号绑定的页面要登录；下单、加购物车等写操作
     由 api() 的 401 分支跳登录。 */
  var PRIVATE_PAGES = ['cart.html', 'orders.html'];
  /* 商店有自己的登录页（login.html）：登录后能回到刚才那件商品，
     跳控制台的登录页会把人留在控制台里出不来（那边的 from 参数只认 SPA 内部路由）。
     商品目录与详情匿名可看，只有购物车、订单要登录；下单、加购物车等写操作
     由 api() 的 401 分支跳登录。 */
  function loginUrl(back) {
    var to = back || (location.pathname.split('/').pop() + location.search);
    return 'login.html?back=' + encodeURIComponent(to);
  }
  function registerUrl() { return 'login.html?tab=reg'; }
  function gate() {
    var page = location.pathname.split('/').pop() || 'index.html';
    if (PRIVATE_PAGES.indexOf(page) < 0 || token()) return false;
    location.replace(loginUrl(page + location.search));
    return true;
  }

  /* 访客提示：告诉未登录的人价格可能更低，顺手给个登录入口 */
  function guestHint() {
    if (token() || document.getElementById('sc-guest-hint')) return;
    var host = document.getElementById('sc-header');
    if (!host) return;
    var bar = document.createElement('div');
    bar.id = 'sc-guest-hint';
    bar.className = 'sc-guest-hint';
    bar.innerHTML =
      '<span>' + esc(t('guest.hint')) + '</span>' +
      '<a href="' + loginUrl() + '">' + esc(t('nav.login')) + '</a>';
    host.insertAdjacentElement('afterend', bar);
  }

  // 品牌：后台「站点信息」的站名 / Logo（公开接口，整页只拉一次）。没配 Logo 就显示文字站名。
  var brandCache = null;
  function applyBrand() {
    var el = document.getElementById('sc-brand');
    if (!el) return;
    var paint = function (site) {
      var name = (site['site.name'] || '').trim(), logo = (site['site.logo'] || '').trim();
      if (logo && /^(https?:\/\/|\/)/i.test(logo)) {
        el.textContent = '';
        var img = document.createElement('img'); img.src = logo; img.alt = name || 'logo';
        img.style.height = '28px'; img.style.width = 'auto'; img.style.verticalAlign = 'middle';
        el.appendChild(img);
      } else if (name) {
        el.textContent = name;
      }
      if (name) document.title = document.title.replace(/紫薇 IDC 业务管理系统/g, name);
      var fav = (site['site.favicon'] || '').trim();
      if (fav) { var l = document.querySelector('link[rel~="icon"]'); if (!l) { l = document.createElement('link'); l.rel = 'icon'; document.head.appendChild(l); } l.href = fav; }
    };
    if (brandCache) { paint(brandCache); return; }
    fetch('/api/v1/site/bootstrap', { headers: { Accept: 'application/json' } })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (p) { if (p && p.data && p.data.site) { brandCache = p.data.site; paint(brandCache); } })
      .catch(function () {});
  }

  function renderHeader(active) {
    if (gate()) return;
    setTimeout(guestHint, 0);
    var el = document.getElementById('sc-header');
    if (!el) return;
    var logged = !!token();
    var nav = function (href, label, on) {
      return '<a class="nav-link' + (on ? ' is-open' : '') + '" href="' + href + '">' + esc(label) + '</a>';
    };
    /* 与官网首页同一条导航栏：品牌图标 + 主导航 + 搜索/文档/控制台/登录/免费注册。
       导航项与首页逐条对齐（首页那几项指回官网锚点），商店自己的购物车、订单
       接在后面，用一条竖线隔开，免得看起来像官网多了两个栏目。
       标记与样式取自 homepage/index.html 与 assets/css/site.css 的 Header 段。 */
    el.innerHTML =
      '<header class="site-header"><div class="header-main">' +
      '<a class="brand" href="/">' +
      '<svg class="brand-mark" viewBox="0 0 42 32" aria-hidden="true">' +
      '<path d="M12.3 25.7H30c5.5 0 9.2-3.3 9.2-8 0-4.2-3-7.2-7.2-7.8C30.3 5.3 26.2 2 21.1 2c-5.3 0-9.9 3.7-11.2 8.8-4.4.5-7.5 3.5-7.5 7.7 0 4.3 3.5 7.2 9.9 7.2Z" fill="none" stroke="currentColor" stroke-width="2.6"/>' +
      '<path d="m13.8 19.6 5.1-7.2 4.3 5.3 5.2-7.3" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="2.6"/>' +
      '</svg><span id="sc-brand">紫薇 IDC 业务管理系统</span></a>' +
      '<nav class="desktop-nav">' +
      nav('/', t('nav.home')) +
      nav('index.html', t('nav.products'), active === 'index') +
      nav('/help/', t('nav.support')) +
      '<span class="nav-sep"></span>' +
      nav('cart.html', t('nav.cart'), active === 'cart') +
      nav('orders.html', t('nav.orders'), active === 'orders') +
      '</nav><div class="header-actions" id="sc-user">' +
      '<a class="header-text-link" href="javascript:;" id="sc-lang" title="Language">' + (lang === 'zh' ? 'EN' : '中文') + '</a>' +
      '<a class="header-text-link" href="/help/">' + esc(t('nav.docs')) + '</a>' +
      '<a class="header-text-link" href="/console/">' + esc(t('nav.console')) + '</a>' +
      (logged
        ? '<a class="header-text-link" href="javascript:;" id="sc-logout">' + esc(t('nav.logout')) + '</a>'
        : '<a class="header-text-link" href="' + loginUrl() + '">' + esc(t('nav.login')) + '</a>' +
          '<a class="register-button" href="' + registerUrl() + '">' + esc(t('nav.register')) + '</a>') +
      '</div></div></header><div id="sc-announce"></div>';
    applyBrand();
    var lo = document.getElementById('sc-logout');
    /* 令牌在 HttpOnly Cookie 里，光清本地标记等于没退出：必须让服务端清 Cookie 并拉黑令牌。
       接口失败（已过期/网络断）也照样清本地、回首页。 */
    if (lo) lo.onclick = function () {
      api('POST', '/auth/logout', {}).catch(function () {}).then(function () { setToken(''); location.href = 'index.html'; });
    };
    /* 语言切换：只在中英之间来回切，两种语言的产品不需要下拉菜单 */
    var lg = document.getElementById('sc-lang');
    if (lg) lg.onclick = function () { setLang(lang === 'zh' ? 'en' : 'zh'); };

    /* 页面上标了 data-i18n 的静态文案 */
    applyI18n();

    /* 模板配置 */
    ready.then(function (cfg) {
      var conEl = document.getElementById('sc-console');
      if (conEl) conEl.href = consoleUrl();
      if (cfg.brand_name) {
        /* 站点设置了 Logo 图时，品牌位显示的是图（applyBrand 画进去的）；
           这里再写 textContent 会把图片冲掉，只剩一行字。有图就只改标题 */
        var brandEl = document.getElementById('sc-brand');
        if (brandEl && !brandEl.querySelector('img')) brandEl.textContent = cfg.brand_name;
        document.title = cfg.brand_name + ' - ' + document.title;
      }
      if (cfg.primary_color) document.documentElement.style.setProperty('--sc-primary', cfg.primary_color);
      if (cfg.announcement) {
        document.getElementById('sc-announce').innerHTML =
          '<div class="sc-announce">' + esc(cfg.announcement) + '</div>';
      }
    }).catch(function () {});
  }

  /* 计费周期与订单状态是枚举文案，按语言取表。
     写成函数而不是常量：常量在模块加载时就定死了，切语言得刷新页面才生效。 */
  var CYCLE_TEXT = {
    zh: { 1: '月付', 2: '季付', 3: '半年付', 4: '年付', 5: '小时计费' },
    en: { 1: 'Monthly', 2: 'Quarterly', 3: 'Semi-annually', 4: 'Annually', 5: 'Hourly' }
  };
  var STATUS_TEXT = {
    zh: { 0: ['待支付', 'warn'], 1: ['已支付', 'ok'], 2: ['已完成', 'ok'], 3: ['已取消', ''], 4: ['已退款', ''] },
    en: { 0: ['Unpaid', 'warn'], 1: ['Paid', 'ok'], 2: ['Completed', 'ok'], 3: ['Cancelled', ''], 4: ['Refunded', ''] }
  };

  window.Shop = {
    api: api, get: function (p) { return api('GET', p); },
    post: function (p, b) { return api('POST', p, b || {}); },
    del: function (p) { return api('DELETE', p); },
    token: token, setToken: setToken,
    toast: toast, requireLogin: requireLogin,
    fmtMoney: fmtMoney, esc: esc, qs: qs, renderHeader: renderHeader,
    ready: ready, consoleUrl: consoleUrl,
    /* 多语言出口。第三方模板整体替换本文件时请保留这四个。 */
    t: t, lang: lang, setLang: setLang, applyI18n: applyI18n,
    CYCLES: CYCLE_TEXT[lang] || CYCLE_TEXT.zh,
    ORDER_STATUS: STATUS_TEXT[lang] || STATUS_TEXT.zh
  };
})();
