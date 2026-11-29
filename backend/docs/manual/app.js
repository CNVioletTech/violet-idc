// 手册页面的交互：代码高亮与复制、侧栏搜索、滚动定位、移动端目录。
// 独立文件而不是内联：门户的 CSP 只允许同源脚本。
// 与 docs/install/app.js 是同一份，改一处两处都要改。
(function () {
  var esc = function (s) { return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); };
  // 极轻量的着色：注释与字符串。文档里的代码块基本是 shell 与配置文件。
  document.querySelectorAll('pre[data-lang]').forEach(function (pre) {
    var lang = pre.getAttribute('data-lang'), src = pre.textContent, out;
    if (lang === 'json') {
      out = esc(src).replace(/("(?:[^"\\]|\\.)*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?)/g, function (m, str, colon, kw, num) {
        if (str) return colon ? '<span class="k">' + str + '</span>' + colon : '<span class="s">' + str + '</span>';
        if (kw || num) return '<span class="n">' + (kw || num) + '</span>';
        return m;
      });
    } else {
      // 注释与字符串一遍扫完：以前先包注释、再给字符串着色，第二遍会把刚插进去的
      // <span class="c"> 里的 "c" 当字符串再包一层，标签被拆坏，页面上每行注释前露出 "c">，
      // 「复制」出来的配置贴进宝塔直接 nginx -t 失败（2026-10-26 客户）。
      out = esc(src).replace(/(#.*$)|("(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*')/mg, function (m, c, s) {
        return c ? '<span class="c">' + c + '</span>' : '<span class="s">' + s + '</span>';
      });
    }
    pre.setAttribute('data-src', src); // 复制按钮复制原文，不受着色影响
    pre.innerHTML = out;
  });
  // 复制按钮：命令是用来照着敲的，手抄容易漏字符
  document.querySelectorAll('.code').forEach(function (box) {
    var pre = box.querySelector('pre'); if (!pre) return;
    var b = document.createElement('button'); b.className = 'copy'; b.type = 'button'; b.textContent = '复制';
    b.addEventListener('click', function () {
      var t = pre.getAttribute('data-src') || pre.textContent;
      var done = function () { b.textContent = '已复制'; setTimeout(function () { b.textContent = '复制'; }, 1200); };
      if (navigator.clipboard && navigator.clipboard.writeText) { navigator.clipboard.writeText(t).then(done, done); }
      else { var ta = document.createElement('textarea'); ta.value = t; document.body.appendChild(ta); ta.select(); try { document.execCommand('copy'); } catch (e) { } ta.remove(); done(); }
    });
    box.appendChild(b);
  });
  var nav = document.getElementById('nav');
  if (!nav) return;
  var links = Array.prototype.slice.call(nav.querySelectorAll('a'));
  // 侧栏过滤：把小标题也算进匹配范围，搜「备份」能找到「备份与恢复」下的段落
  var hayOf = {};
  links.forEach(function (a) {
    var href = a.getAttribute('href') || '';
    if (href.charAt(0) !== '#') { hayOf[href] = a.textContent; return; }
    var el = document.getElementById(href.slice(1));
    hayOf[href] = a.textContent + ' ' + (el ? el.textContent.slice(0, 400) : '');
  });
  var q = document.getElementById('nav-search');
  if (q) {
    q.addEventListener('input', function () {
      var v = q.value.trim().toLowerCase();
      links.forEach(function (a) {
        var hay = (hayOf[a.getAttribute('href')] || '').toLowerCase();
        a.classList.toggle('hidden', !!v && hay.indexOf(v) < 0);
      });
      nav.querySelectorAll('.nav-group').forEach(function (g) {
        g.classList.toggle('hidden', !!v && !g.querySelector('a:not(.hidden)'));
      });
    });
  }
  // 当前位置高亮
  var targets = links.map(function (a) {
    var href = a.getAttribute('href') || '';
    return href.charAt(0) === '#' ? document.getElementById(href.slice(1)) : null;
  }).filter(Boolean);
  var setActive = function (id) {
    links.forEach(function (a) { a.classList.toggle('active', a.getAttribute('href') === '#' + id); });
  };
  if ('IntersectionObserver' in window) {
    var visible = {};
    var io = new IntersectionObserver(function (entries) {
      entries.forEach(function (e) { visible[e.target.id] = e.isIntersecting; });
      for (var i = 0; i < targets.length; i++) { if (visible[targets[i].id]) { setActive(targets[i].id); break; } }
    }, { rootMargin: '-10% 0px -70% 0px', threshold: 0 });
    targets.forEach(function (t) { io.observe(t); });
  }
  // 移动端目录
  var mb = document.getElementById('menu-btn'), sb = document.getElementById('sidebar');
  if (mb) {
    mb.addEventListener('click', function () {
      var open = sb.classList.toggle('open');
      mb.setAttribute('aria-expanded', open ? 'true' : 'false');
    });
    sb.addEventListener('click', function (e) {
      if (e.target.tagName === 'A') { sb.classList.remove('open'); mb.setAttribute('aria-expanded', 'false'); }
    });
  }
})();

// ---- 紫薇门户顶栏：与官网首页同一套导航入口，让手册看起来是官网的一部分 ----
(function () {
  if (document.querySelector('.topbar')) return;
  var brand = document.querySelector('.brand-name'), sub = document.querySelector('.brand-sub');
  var bar = document.createElement('div');
  bar.className = 'topbar';
  bar.innerHTML =
    '<a class="tb-brand" href="/"><svg width="22" height="22" viewBox="0 0 32 32" aria-hidden="true"><defs><linearGradient id="zwd" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#8FC2FF"/><stop offset="1" stop-color="#A88CFF"/></linearGradient></defs><circle cx="16" cy="16" r="12.6" fill="none" stroke="currentColor" stroke-width="1" opacity=".3"/><path d="M16 3.2 18.5 12.3 27.6 15.4 18.5 18.5 16 27.6 13.5 18.5 4.4 15.4 13.5 12.3Z" fill="url(#zwd)"/></svg>紫薇网络 <small>ZIWEI</small></a>' +
    '<span class="tb-sep">/</span><a href="/docs/">文档中心</a>' +
    '<span class="tb-sep">/</span><span class="tb-doc"></span>' +
    '<span class="tb-right"><a href="/">官网</a><a href="/console/store">插件市场</a><a href="/contact">联系我们</a><a class="tb-btn" href="/console/store/me">控制台</a></span>';
  var doc = bar.querySelector('.tb-doc');
  doc.textContent = (brand ? brand.textContent : '') + (sub ? ' · ' + sub.textContent : '');
  document.body.insertBefore(bar, document.body.firstChild);
})();
