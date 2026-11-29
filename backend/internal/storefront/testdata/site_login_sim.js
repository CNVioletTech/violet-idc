// 在 node 里把官网 site.js 整个跑一遍，核对"要先登录"时的跳转（TestLoginRedirectInNode 调用）。
// 用法：node site_login_sim.js <site.js 路径>；全部场景通过时输出 ok，否则非零退出。
//
// 与控制台的约定：/console/login?back=<pathname+search>，只 encodeURIComponent 一次；
// 控制台读 vue-router 解码过一次的 query.back，所以"解码一次"必须正好还原出原路径。
'use strict';
const fs = require('fs');
const vm = require('vm');
const assert = require('assert');

const src = fs.readFileSync(process.argv[2], 'utf8');

function el(extra) {
  const attrs = {};
  const handlers = {};
  return Object.assign({
    hidden: true, disabled: false, textContent: '', className: '',
    getAttribute: (k) => (k in attrs ? attrs[k] : null),
    setAttribute: (k, v) => { attrs[k] = String(v); },
    hasAttribute: (k) => k in attrs,
    addEventListener: (ev, fn) => { handlers[ev] = fn; },
    fire: (ev) => handlers[ev] && handlers[ev]({ preventDefault() {} }),
    attrs,
  }, extra);
}

function classList() {
  const s = new Set();
  return {
    add: (c) => s.add(c), remove: (c) => s.delete(c), contains: (c) => s.has(c),
    toggle: (c, on) => { if (on === undefined) on = !s.has(c); on ? s.add(c) : s.delete(c); return on; },
  };
}

function storage() {
  const d = {};
  return { getItem: (k) => (k in d ? d[k] : null), setItem: (k, v) => { d[k] = String(v); }, removeItem: (k) => { delete d[k]; } };
}

// 打开一个页面：pathname/search 是当前地址，routes 是各接口的响应 { status, body }
function page({ pathname, search, routes }) {
  const calls = [];
  const nav = [];
  const btn = el({ textContent: '立即领取' });
  btn.attrs['data-claim'] = '900001';
  const tipEl = el({ className: 'claim-tip' });
  const root = el({ classList: classList() });
  const location = {
    pathname, search,
    get href() { return pathname + search; },
    set href(v) { nav.push(v); },
    assign: (v) => nav.push(v),
  };
  const document = {
    documentElement: root,
    querySelector: (s) => (s === '#claim-tip' ? tipEl : null),
    querySelectorAll: (s) => (s === '[data-claim]' ? [btn] : []),
  };
  const fetch = (url, init) => {
    calls.push({ url, init });
    const r = routes[url] || { status: 404, body: {} };
    return Promise.resolve({ status: r.status, ok: r.status >= 200 && r.status < 300, json: () => Promise.resolve(r.body) });
  };
  const ctx = {
    document, location, fetch, localStorage: storage(), sessionStorage: storage(),
    matchMedia: () => ({ matches: false }), setTimeout, setInterval: () => 0, innerHeight: 800,
    addEventListener() {}, scrollTo() {}, requestAnimationFrame() {}, performance: { now: () => 0 },
    Image: function () {}, Promise, JSON, Array, Math, Date, Object, String, parseFloat, isNaN, encodeURIComponent,
  };
  ctx.window = ctx;
  vm.createContext(ctx);
  vm.runInContext(src, ctx);
  return { btn, tipEl, root, calls, nav };
}

const settle = () => new Promise((r) => setTimeout(r, 20));
const ME_401 = { status: 401, body: { code: 30001, success: false } };

function backOf(href) {
  assert.ok(href.startsWith('/console/login?back='), '登录跳转地址不对: ' + href);
  assert.ok(!/[?&]from=/.test(href), '不该再带 from 参数: ' + href);
  // vue-router 解析 query 就是解码一次；URLSearchParams 同理（back 里没有 + 号时两者一致）
  return new URL(href, 'http://h').searchParams.get('back');
}

(async () => {
  // 1. 未登录领券：401 → 带 back 去登录，解码一次正好是 pathname + search
  {
    const p = page({ pathname: '/act/', search: '?tab=2', routes: { '/api/v1/user/me': ME_401, '/api/v1/site/coupons/claim': { status: 401, body: {} } } });
    await settle();
    assert.deepStrictEqual(p.nav, [], '打开页面时不该跳转（/user/me 的 401 只是"没登录"）');
    p.btn.fire('click');
    await settle();
    assert.strictEqual(p.nav.length, 1, '领券 401 应跳一次登录页');
    assert.strictEqual(p.nav[0], '/console/login?back=%2Fact%2F%3Ftab%3D2');
    assert.strictEqual(backOf(p.nav[0]), '/act/?tab=2');
    const claim = p.calls.find((c) => c.url === '/api/v1/site/coupons/claim');
    assert.strictEqual(claim.init.headers['X-Requested-With'], 'XMLHttpRequest');
  }
  // 2. 路径和查询串里本来就有转义字符（浏览器给的 location.search 是已编码的）：解码一次原样还原，不多也不少
  {
    const search = '?key=t1-1&q=%E4%B8%AD%20x&r=a%2Fb';
    const p = page({ pathname: '/act/detail.html', search, routes: { '/api/v1/user/me': ME_401, '/api/v1/site/coupons/claim': { status: 401, body: {} } } });
    await settle();
    p.btn.fire('click');
    await settle();
    assert.strictEqual(backOf(p.nav[0]), '/act/detail.html' + search);
    assert.strictEqual(decodeURIComponent(p.nav[0].slice('/console/login?back='.length)), '/act/detail.html' + search);
  }
  // 3. 已登录领券成功：不跳转
  {
    const p = page({ pathname: '/act/', search: '', routes: {
      '/api/v1/user/me': { status: 200, body: { success: true, data: { user_id: 1 } } },
      '/api/v1/site/coupons/claim': { status: 200, body: { code: 10000, success: true, data: { result: 'ok' } } } } });
    await settle();
    assert.ok(p.root.classList.contains('sf-authed'), '已登录时 <html> 应带 sf-authed');
    p.btn.fire('click');
    await settle();
    assert.deepStrictEqual(p.nav, []);
    assert.strictEqual(p.btn.textContent, '已领取');
  }
  console.log('ok');
})().catch((e) => { console.error(e && e.stack || e); process.exit(1); });
