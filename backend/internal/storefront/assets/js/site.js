/* 官网页面脚本（internal/storefront）。页面内容全部由服务端渲染好，这里只管交互：
   轮播、页签、倒计时、测速、滚动入场、手机菜单、页头登录态。脚本失败页面内容照常可读。 */
(function () {
  'use strict';
  var $ = function (s, r) { return (r || document).querySelector(s); };
  var $$ = function (s, r) { return Array.prototype.slice.call((r || document).querySelectorAll(s)); };
  var reduce = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;

  /* ---------- 调后端接口：本文件所有请求都走这里，不要直接写 fetch ----------
     同源、带 Cookie，并且一律带 X-Requested-With。服务端的 CookieCSRFGuard（biz/middleware/auth_cookie.go）
     对"浏览器里带着登录 Cookie（客户或管理员任一个）的写请求"要求这个头，缺了直接 403 + 10022，
     不管接口本身要不要登录 —— 匿名也能提交的留言，访客浏览器里只要有个登录 Cookie 照样被拦。
     GET 不校验，带上也无妨；统一都带，新加请求就不用再记这条规矩。
     opt.body 传对象，这里转 JSON。
     opt.login：这个操作要客户登录。为 true 时 401 直接去登录页（toLogin），Promise 交出 null，调用方见 null 什么都不用做；
     不为 true 时原样交出响应（页头查登录态的 /user/me 就靠 401 判断"没登录"，不能跳）。 */
  function api(url, opt) {
    opt = opt || {};
    var init = { method: opt.method || 'GET', credentials: 'same-origin',
      headers: { Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' } };
    if (opt.cache) init.cache = opt.cache;
    if (opt.body !== undefined) { init.headers['Content-Type'] = 'application/json'; init.body = JSON.stringify(opt.body); }
    return fetch(url, init).then(function (r) {
      if (opt.login && r.status === 401) { toLogin(); return null; }
      return r;
    });
  }

  /* ---------- 去登录，登录完回到当前页 ----------
     和控制台的约定：/console/login?back=<站内路径>，路径 = pathname + search，只 encodeURIComponent 一次
     （控制台读 vue-router 已经解码过的 query.back，不再解码；只认以单个 / 开头的同源路径，登录成功后整页跳回来）。
     旧的 from 参数控制台不认，而且以前编了两次码，登录后回不到原页面。官网所有"要先登录"的跳转都走这里。 */
  function toLogin() {
    location.href = '/console/login?back=' + encodeURIComponent(location.pathname + location.search);
  }

  /* ---------- 公告条：关掉后本次会话不再出现 ---------- */
  var notice = $('#notice');
  if (notice) {
    var nkey = String(notice.textContent.length);
    try { if (sessionStorage.getItem('sf-notice') === nkey) notice.remove(); } catch (e) {}
    var x = $('[data-close-notice]', notice);
    if (x) x.addEventListener('click', function () {
      try { sessionStorage.setItem('sf-notice', nkey); } catch (e) {}
      notice.remove();
    });
  }

  /* ---------- 手机菜单 ---------- */
  var nav = $('#nav');
  var mbtn = $('[data-mnav]');
  if (nav && mbtn) mbtn.addEventListener('click', function () {
    var open = nav.classList.toggle('mopen');
    mbtn.setAttribute('aria-expanded', open ? 'true' : 'false');
  });

  /* ---------- 页头登录态 ----------
     每次进页面问一次 /api/v1/user/me。客户令牌在 HttpOnly Cookie（smart_user_token）里，同源请求自动带上；
     管理员令牌是另一个 Cookie、另一把密钥，这个接口不认 —— 只登了后台的人在这里就是访客，官网只管客户登录。
     确认已登录 → <html> 打 sf-authed，样式表据此藏起 [data-auth]（登录 / 注册）、露出 [data-authed]（进入控制台）。
     其余一律按访客显示：401（没登录、令牌失效、账号被删 / 禁用）、HTTP 200 但 success=false
     （查不到用户 40001 等）、5xx、网络失败。
     结论记进 localStorage，下一页 <head> 里的内联脚本先按它画（见 layout.gohtml）。只有拿到确定答复才改记录：
     服务端出错、网络失败只说明这次不知道，不该把"已登录"抹掉，害下一页又闪一次「登录」。 */
  var root = document.documentElement;
  function setAuthed(on, remember) {
    root.classList.toggle('sf-authed', on);
    root.setAttribute('data-auth-state', on ? 'in' : 'out');   // 告诉 <head> 里的兜底计时器：已经有结论了
    if (remember) try { if (on) localStorage.setItem('sf-authed', '1'); else localStorage.removeItem('sf-authed'); } catch (e) {}
  }
  function checkAuth() {
    if (!window.fetch) { setAuthed(false, false); return; }
    api('/api/v1/user/me', { cache: 'no-store' })
      .then(function (r) {
        if (r.status >= 500) return null;   // 不知道
        if (!r.ok) return false;            // 401 等：没登录
        return r.json().then(function (j) { return !!(j && j.success === true && j.data && j.data.user_id > 0); }, function () { return null; });
      })
      .then(function (v) { setAuthed(v === true, v !== null); }, function () { setAuthed(false, false); });
  }
  checkAuth();
  // 在控制台登录 / 退出后按浏览器「返回」，页面是从往返缓存里原样取出来的，脚本不会重跑：只在这时再问一次
  window.addEventListener('pageshow', function (e) { if (e.persisted) checkAuth(); });

  /* ---------- 产品大菜单：左侧分类悬停切换右侧商品 ---------- */
  $$('[data-mega]').forEach(function (a) {
    a.addEventListener('mouseenter', function () {
      var i = a.getAttribute('data-mega'), root = a.closest('.mega');
      $$('[data-mega]', root).forEach(function (e) { e.classList.toggle('on', e === a); });
      $$('[data-mega-panel]', root).forEach(function (e) { e.classList.toggle('on', e.getAttribute('data-mega-panel') === i); });
    });
  });

  /* ---------- 首屏轮播 ---------- */
  var slides = $$('.slide'), tabs = $$('.htabs button'), cur = 0, tick = 0, hover = false;
  function setSlide(i) {
    cur = i; tick = 0;
    slides.forEach(function (e, k) { e.classList.toggle('on', k === i); });
    tabs.forEach(function (b, k) { b.classList.remove('on'); void b.offsetWidth; b.classList.toggle('on', k === i); });
  }
  tabs.forEach(function (b, k) { b.addEventListener('click', function () { setSlide(k); }); });
  var box = $('#slides');
  if (box) {
    box.addEventListener('mouseenter', function () { hover = true; });
    box.addEventListener('mouseleave', function () { hover = false; });
  }

  /* ---------- 倒计时 ---------- */
  var cds = $$('[data-countdown]');
  function p2(n) { return (n < 10 ? '0' : '') + n; }
  function paintCountdown() {
    cds.forEach(function (el) {
      var t = Math.max(0, Math.floor((+el.getAttribute('data-countdown') - Date.now()) / 1000));
      if (!t) { el.textContent = '活动已结束'; return; }
      el.innerHTML = '距结束 <span class="u">' + p2(Math.floor(t / 86400)) + '</span>天<span class="u">' + p2(Math.floor(t % 86400 / 3600)) +
        '</span>:<span class="u">' + p2(Math.floor(t % 3600 / 60)) + '</span>:<span class="u">' + p2(t % 60) + '</span>';
    });
  }
  paintCountdown();
  if (cds.length || slides.length > 1) setInterval(function () {
    paintCountdown();
    if (slides.length > 1 && !hover && !document.hidden && ++tick >= 6) setSlide((cur + 1) % slides.length);
  }, 1000);

  /* ---------- 页签（商品分类 / 解决方案） ---------- */
  function bindTabs(btnAttr, panelAttr) {
    $$('[' + btnAttr + ']').forEach(function (b) {
      b.addEventListener('click', function () {
        var i = b.getAttribute(btnAttr), root = b.closest('section') || document;
        $$('[' + btnAttr + ']', root).forEach(function (e) { e.setAttribute('aria-selected', e === b ? 'true' : 'false'); });
        $$('[' + panelAttr + ']', root).forEach(function (e) { e.classList.toggle('on', e.getAttribute(panelAttr) === i); });
      });
    });
  }
  bindTabs('data-ptab', 'data-ppanel');
  bindTabs('data-stab', 'data-spanel');

  /* ---------- 机房测速 ----------
     向机房的测速地址发请求、量往返时间。跨域拿不到响应内容没关系，只要知道它回来了。
     第一次含建连，取第二次。 */
  function ping(url) {
    return new Promise(function (resolve) {
      var t0 = performance.now(), img = new Image(), done = false;
      function fin(ok) { if (!done) { done = true; resolve(ok ? Math.round(performance.now() - t0) : -1); } }
      img.onload = function () { fin(true); };
      img.onerror = function () { fin(true); };   // 不是图片也算回来了
      setTimeout(function () { fin(false); }, 5000);
      img.src = url + (url.indexOf('?') < 0 ? '?' : '&') + '_t=' + Date.now() + Math.random();
    });
  }
  $$('[data-ping]').forEach(function (b) {
    b.addEventListener('click', function () {
      var out = $('[data-ms="' + b.getAttribute('data-ping-out') + '"]'), url = b.getAttribute('data-ping');
      if (!out || b.disabled) return;
      b.disabled = true; out.textContent = '…';
      ping(url).then(function () { return ping(url); }).then(function (ms) {
        out.textContent = ms < 0 ? '超时' : ms + ' ms';
        out.classList.toggle('slow', ms < 0 || ms > 200);
        b.disabled = false;
      });
    });
  });

  /* ---------- 活动页领券 ----------
     登录状态在 Cookie 里，同站请求会自动带上；没登录（401）由 api() 带着 back 去登录页，登录后回到活动页。 */
  var claimTip = $('#claim-tip');
  function tip(el, text, cls) { if (!el) return; el.hidden = false; el.textContent = text; el.className = el.className.replace(/ (ok|err)$/, '') + (cls ? ' ' + cls : ''); }
  $$('[data-claim]').forEach(function (b) {
    b.addEventListener('click', function () {
      if (b.disabled) return;
      b.disabled = true; var old = b.textContent; b.textContent = '领取中…';
      api('/api/v1/site/coupons/claim', { method: 'POST', body: { template_id: +b.getAttribute('data-claim') }, login: true })
        .then(function (r) { return r && r.json(); })
        .then(function (j) {
          if (!j) return;
          var res = j.data && j.data.result;
          if (res === 'ok') { b.textContent = '已领取'; tip(claimTip, '领取成功，优惠券已放进你的账户，结算时可以直接使用。', 'ok'); return; }
          if (res === 'claimed') { b.textContent = '已领取'; tip(claimTip, '这张券你已经领过了，在控制台的「我的优惠券」里可以看到。', ''); return; }
          if (res === 'soldout') { b.textContent = '已领完'; tip(claimTip, '这张券已经被领完了。', 'err'); return; }
          b.disabled = false; b.textContent = old;
          tip(claimTip, (j.msg || j.message) || '这张券现在领不了，请稍后再试。', 'err');
        })
        .catch(function () { b.disabled = false; b.textContent = old; tip(claimTip, '网络不太顺，请稍后再试。', 'err'); });
    });
  });

  /* ---------- 关于我们：留言 ---------- */
  var lead = $('#lead-form'), leadTip = $('#lead-tip');
  if (lead) lead.addEventListener('submit', function (e) {
    e.preventDefault();
    var f = lead.elements, data = { name: f.name.value.trim(), contact: f.contact.value.trim(), message: f.message.value.trim(), website: f.website.value };
    if (!data.name || !data.contact || !data.message) { tip(leadTip, '称呼、联系方式和需求描述都要填。', 'err'); return; }
    var btn = $('button[type=submit]', lead); btn.disabled = true;
    api('/api/v1/site/leads', { method: 'POST', body: data })
      .then(function (r) { return r.json().then(function (j) { return { ok: r.ok, j: j }; }); })
      .then(function (x) {
        if (x.ok && x.j && (x.j.code === 0 || x.j.code === 200 || x.j.success)) { lead.reset(); tip(leadTip, '已收到，我们会尽快联系你。', 'ok'); }
        else tip(leadTip, (x.j && (x.j.msg || x.j.message)) || '提交失败，请稍后再试，或直接打电话给我们。', 'err');
      })
      .catch(function () { tip(leadTip, '网络不太顺，请稍后再试。', 'err'); })
      .then(function () { btn.disabled = false; });
  });

  /* ---------- 回到顶部 ---------- */
  $$('[data-top]').forEach(function (a) {
    a.addEventListener('click', function (e) { e.preventDefault(); window.scrollTo({ top: 0, behavior: reduce ? 'auto' : 'smooth' }); });
  });

  /* ---------- 滚动入场 + 数字滚动 ----------
     只做淡入和轻微上移，不改尺寸。动画播完把类去掉，免得挡住卡片自己的悬停效果。 */
  function countUp(el) {
    var raw = el.getAttribute('data-count'), to = parseFloat(raw.replace(/,/g, ''));
    if (isNaN(to) || reduce || raw.indexOf(',') >= 0) return;
    var dec = (raw.split('.')[1] || '').length, t0 = performance.now();
    (function f(t) {
      var k = Math.min(1, (t - t0) / 1200), v = to * (1 - Math.pow(1 - k, 3));
      el.textContent = k < 1 ? v.toFixed(dec) : raw;
      if (k < 1) requestAnimationFrame(f);
    })(t0);
  }
  var pending = [];
  if (!reduce) {
    $$('.sec-head,.deal-main,.deal,.pwrap.on .pintro,.pwrap.on .pcard,.eco,.spanel.on,.fcard,.console,.step,.map,.node,.case,.cert,.nfeat,.ncol,.hcard,.help .faq,.rvx').forEach(function (el) {
      var i = Array.prototype.indexOf.call(el.parentElement.children, el);
      el.classList.add('rv'); el.style.animationDelay = Math.min(i, 5) * 70 + 'ms'; pending.push(el);
    });
  }
  var counts = $$('[data-count]');
  function check() {
    var limit = window.innerHeight - 40;
    pending = pending.filter(function (el) {
      if (el.getBoundingClientRect().top > limit) return true;
      el.classList.add('rv-on');
      setTimeout(function () { el.classList.remove('rv', 'rv-on'); el.style.animationDelay = ''; }, 1500);
      return false;
    });
    counts = counts.filter(function (el) {
      if (el.getBoundingClientRect().top > limit) return true;
      countUp(el); return false;
    });
  }
  check();
  window.addEventListener('scroll', check, { passive: true });
  window.addEventListener('resize', check);
})();
