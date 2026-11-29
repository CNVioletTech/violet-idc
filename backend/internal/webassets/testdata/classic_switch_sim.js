// 在 node 里模拟浏览器跑经典版注入脚本（TestSwitchBackScriptInNode 调用）。
// 用法：node classic_switch_sim.js <脚本文件>；全部场景通过时输出 ok，否则非零退出。
'use strict';
const fs = require('fs');
const vm = require('vm');

const html = fs.readFileSync(process.argv[2], 'utf8');
const m = /<script>([\s\S]*?)<\/script>/.exec(html);
if (!m) throw new Error('没找到注入的 <script>');
const src = m[1];
const cookieFlag = /var cookie=(true|false),/.exec(src)[1];

function storage(init) {
  const d = Object.assign({}, init || {});
  return {
    getItem: (k) => (Object.prototype.hasOwnProperty.call(d, k) ? d[k] : null),
    setItem: (k, v) => { d[k] = String(v); },
    removeItem: (k) => { delete d[k]; },
    dump: () => d,
  };
}

// 起一个"标签页"：path 是首次打开的地址
function tab({ path, session, local, cookie }) {
  const nodes = {};
  const body = {
    children: [],
    appendChild(el) { this.children.push(el); nodes[el.id] = el; },
  };
  const listeners = {};
  const location = { pathname: path };
  const history = {
    pushState(_s, _t, url) { location.pathname = url; },
    replaceState(_s, _t, url) { location.pathname = url; },
  };
  const ctx = {
    sessionStorage: storage(session),
    localStorage: storage(local),
    location,
    history,
    document: {
      readyState: 'complete',
      body,
      getElementById: (id) => nodes[id] || null,
      createElement: () => {
        const attrs = {};
        return {
          id: '', style: {}, textContent: '',
          setAttribute(k, v) { attrs[k] = v; },
          removeAttribute(k) { delete attrs[k]; },
          getAttribute(k) { return Object.prototype.hasOwnProperty.call(attrs, k) ? attrs[k] : null; },
        };
      },
      addEventListener() {},
    },
    window: { addEventListener: (ev, f) => { (listeners[ev] = listeners[ev] || []).push(f); } },
    setTimeout: (f) => f(),
    encodeURIComponent,
    RegExp,
  };
  ctx.window.location = location;
  const code = cookie === undefined ? src : src.replace('var cookie=' + cookieFlag + ',', 'var cookie=' + cookie + ',');
  vm.runInNewContext(code, ctx);
  return {
    ctx,
    el: () => body.children.filter((e) => e.id === 'smart-ui-switch'),
    nav(url) { ctx.history.pushState(null, '', url); },
    // 模拟经典版管理员登录成功：本标签页记身份、记登录标记
    adminLogin() {
      ctx.sessionStorage.setItem('smart_login_mode', 'admin');
      ctx.localStorage.setItem('smart_login_mode', 'admin');
      ctx.localStorage.setItem('token:admin', '1');
    },
  };
}

const failures = [];
function expect(name, cond, detail) {
  if (!cond) failures.push(name + (detail ? '：' + detail : ''));
}
const ENTRY_LINK = '/console/e/abcd1234?ui=new&redirect=%2Fsys%2Fconsole-ui';
const PAGE_LINK = '/console/sys/console-ui?ui=new';
const HINT = '请从新版后台入口登录：/console/e/<你的入口码>';

// 1. 匿名访客：不显示
{
  const t = tab({ path: '/classic/' });
  expect('匿名访客不显示', t.el().length === 0);
}
// 2. 从入口页登录，新控制台没登过管理员：经入口登录，登录后回控制台版本页
{
  const t = tab({ path: '/classic/e/abcd1234' });
  expect('入口页登录前不显示', t.el().length === 0);
  expect('入口码只记本标签页', t.ctx.sessionStorage.getItem('smart_classic_entry') === 'abcd1234' &&
    t.ctx.localStorage.getItem('smart_classic_entry') === null);
  t.adminLogin();
  t.nav('/classic/dashboard');
  const el = t.el();
  expect('登录后出现一个按钮', el.length === 1, String(el.length));
  expect('去新控制台入口页并带回跳', el[0] && el[0].getAttribute('href') === ENTRY_LINK, el[0] && el[0].getAttribute('href'));
  expect('按钮文案', el[0] && el[0].textContent === '切换到新版控制台');
  t.nav('/classic/finance');
  expect('路由切换不重复添加', t.el().length === 1);
}
// 3. 新控制台用同一个入口码登过：直接去控制台版本页（没会话时新控制台自己带 redirect 去入口页）
{
  const t = tab({ path: '/classic/e/abcd1234', local: { smart_admin_entry: 'abcd1234' } });
  t.adminLogin();
  t.nav('/classic/dashboard');
  const el = t.el()[0];
  expect('新控制台记的入口码一致时直接去版本页', el && el.getAttribute('href') === PAGE_LINK, el && el.getAttribute('href'));
}
// 4. 新控制台记的是旧入口码：以本标签页刚用过的为准
{
  const t = tab({ path: '/classic/e/abcd1234', local: { smart_admin_entry: 'oldcode1' } });
  t.adminLogin();
  t.nav('/classic/dashboard');
  const el = t.el()[0];
  expect('入口码改过时用本标签页的', el && el.getAttribute('href') === ENTRY_LINK, el && el.getAttribute('href'));
}
// 5. 经典版登录页自己记的 smart_admin_entry（sessionStorage）也认
{
  const t = tab({ path: '/classic/dashboard', session: { smart_admin_entry: 'abcd1234', smart_login_mode: 'admin' }, local: { 'token:admin': '1' } });
  const el = t.el()[0];
  expect('认经典版自己记的入口码', el && el.getAttribute('href') === ENTRY_LINK, el && el.getAttribute('href'));
}
// 6. 书签直接进工作台、哪里都没有入口码：改成提示文字，不给链接
{
  const t = tab({ path: '/classic/dashboard', session: { smart_login_mode: 'admin' }, local: { 'token:admin': '1' } });
  const el = t.el()[0];
  expect('取不到入口码时是提示', el && el.getAttribute('href') === null && el.textContent === HINT, el && el.textContent);
  // 之后在本标签页走到了入口页（比如登出后经典版跳回入口页）：提示换成链接
  t.nav('/classic/e/abcd1234');
  expect('拿到入口码后换成链接', el.getAttribute('href') === ENTRY_LINK && el.textContent === '切换到新版控制台', el.getAttribute('href'));
}
// 7. 书签进来，但新控制台登过：去版本页
{
  const t = tab({ path: '/classic/dashboard', session: { smart_login_mode: 'admin' }, local: { 'token:admin': '1', smart_admin_entry: 'abcd1234' } });
  const el = t.el()[0];
  expect('书签进来但新控制台登过', el && el.getAttribute('href') === PAGE_LINK, el && el.getAttribute('href'));
}
// 8. 客户登录：不显示，也不因为地址里像入口码就显示
{
  const t = tab({ path: '/classic/dashboard', session: { smart_login_mode: 'user' }, local: { 'token:user': '1' } });
  expect('客户不显示', t.el().length === 0);
}
// 9. 带管理员 Cookie 打开、没有入口码：一进页面就显示提示
{
  const t = tab({ path: '/classic/dashboard', cookie: 'true' });
  const el = t.el()[0];
  expect('带 Cookie 时一进页面就显示', el && el.textContent === HINT, el && el.textContent);
}
// 10. 存储里的值不合入口码格式：不拼进链接
{
  const bad = '"><img src=x onerror=alert(1)>';
  const t = tab({ path: '/classic/dashboard', session: { smart_login_mode: 'admin', smart_admin_entry: bad }, local: { 'token:admin': '1', smart_admin_entry: bad } });
  const el = t.el()[0];
  expect('不合格式的值忽略', el && el.getAttribute('href') === null && el.textContent === HINT, el && el.getAttribute('href'));
}
// 11. 入口页的地址不合格式（大写 / 太短）：不记
{
  const t = tab({ path: '/classic/e/AB' });
  expect('不合格式的入口页地址不记', t.ctx.sessionStorage.getItem('smart_classic_entry') === null);
}

if (failures.length) {
  console.error(failures.join('\n'));
  process.exit(1);
}
console.log('ok');
