-- 官网内容示例数据
--
-- 用法：psql "$DSN" -f docs/seed_site_content.sql
-- 幂等：可重复执行，已存在的内容不会被覆盖（ON CONFLICT DO NOTHING / NOT EXISTS）。
--
-- ⚠️ 这份数据是**示例**，不是可以直接对外的文案。
--    公司名、备案号、联系方式、数据指标、合作伙伴全是占位值，
--    上线前必须在后台「官网管理 → 首页装修 / 内容管理」里改成你自己的真实信息。
--    尤其是 stats（可用性、节点数、客户数）和 partners（合作方名单）——
--    这两块是对外的经营性声明，填错等于替公司做了不实宣传，所以官网默认不显示它们，
--    只有这里灌了数据（或后台配了）才会出现在页面上。
--
-- 键名说明：config_key 必须与 homepage/index.html 里 data-site / data-site-line 的取值
--          一一对应，改名会导致官网读不到（历史上的 site.name 这种带点的键就是读不到的）。
BEGIN;

/* ==================== 站点信息 ==================== */

INSERT INTO site_configs (config_key,config_value,value_type,config_group,label,sort) VALUES
  ('site_name',        'Smart Cloud',                    'text','basic','站点名称',0),
  ('site_description', '一站式云资源计费与运营平台。',      'text','basic','站点简介',1),
  ('copyright',        '© 2026 Smart Cloud',             'text','footer','版权信息',2),
  ('icp',              '',                               'text','footer','ICP 备案号',3),
  ('police_beian',     '',                               'text','footer','公安备案号',4),
  ('contact_email',    '',                               'text','contact','客服邮箱',5),
  ('contact_phone',    '',                               'text','contact','客服电话',6),
  ('contact_address',  '',                               'text','contact','公司地址',7)
ON CONFLICT (config_key) DO NOTHING;

/* ==================== 首屏轮播 ====================
   theme 列存的是内置插画的 key（console / billing / network / shield），
   见 homepage/assets/site.js 的 ART。想换成自己的配图就在后台上传，
   传了图片之后插画自动让位给整屏背景图。
   btn_link 只允许站内路径或 #锚点，站外链接会被官网丢弃。 */

INSERT INTO site_banners (label,title,"describe",btn_text,btn_link,theme,sort,status)
SELECT '云业务全链路','一站式云资源计费与运营平台',
       '从商品定价、下单开通，到计量计费、账单发票与对账结算，一套系统跑通云业务全链路。',
       '立即开始','/console/register','console',0,1
WHERE NOT EXISTS (SELECT 1 FROM site_banners WHERE title='一站式云资源计费与运营平台');

INSERT INTO site_banners (label,title,"describe",btn_text,btn_link,theme,sort,status)
SELECT '事件驱动','支付与开通解耦，失败可重放',
       '支付成功后以事件驱动开通，开通失败的订单保留认领状态等待重试，不会静默丢单，也不会重复扣款。',
       '看计费主链路','#why','network',1,1
WHERE NOT EXISTS (SELECT 1 FROM site_banners WHERE title='支付与开通解耦，失败可重放');

INSERT INTO site_banners (label,title,"describe",btn_text,btn_link,theme,sort,status)
SELECT '金额零误差','全链路十进制，不经过浮点',
       '计价、出账、结算统一使用十进制定点数，长期按量计费也不会累积分位偏差。',
       '看计费模式','#pricing','billing',2,1
WHERE NOT EXISTS (SELECT 1 FROM site_banners WHERE title='全链路十进制，不经过浮点');

INSERT INTO site_banners (label,title,"describe",btn_text,btn_link,theme,sort,status)
SELECT '身份隔离','用户端与管理端独立密钥',
       '权限走 RBAC，越权访问在接口层被拦住；登录记录、操作日志与资金流水独立留痕。',
       '了解平台能力','#capabilities','shield',3,1
WHERE NOT EXISTS (SELECT 1 FROM site_banners WHERE title='用户端与管理端独立密钥');

/* ==================== 解决方案 ====================
   配了才会在官网出现「解决方案」那一节；没配则顶栏的入口自动退到「典型应用场景」。 */

INSERT INTO site_solutions (solution_key,name,title,description,points,sort,status) VALUES
  ('ecommerce','电商','电商与大促解决方案',
   '大促期间用量陡增，按量计费与阶梯定价自动跟上；下单、支付、开通三段解耦，峰值下不丢单。',
   '["阶梯计价按用量自动分档","支付与开通事件驱动，失败可重放","变配按剩余时长折算差价"]'::jsonb,0,1),
  ('saas','SaaS','SaaS 多租户分账',
   '每个租户独立计量、独立出账、独立余额，身份与数据在接口层隔离，账单互不可见。',
   '["租户身份由 JWT 解析注入，不靠前端传参","现金与赠送余额分账核算","账单、流水、报表口径一致"]'::jsonb,1,1),
  ('idc','IDC','存量资源商业化',
   '把机柜、带宽、IP 这类存量资源建成可售商品，配好规格与计价方案即可上架售卖。',
   '["商品/分类/规格模板/计价方案分层建模","改价不影响存量订单","支持线下转账后人工确认到账"]'::jsonb,2,1),
  ('agent','分销','代理分销与返佣',
   '邀请关系、成交归属与佣金结算全程留痕，返佣按实际成交自动入账，不用再对表。',
   '["邀请关系与成交归属独立留痕","佣金按实际成交自动结算","提现走冻结与审批流"]'::jsonb,3,1)
ON CONFLICT (solution_key) DO NOTHING;

/* ==================== 内容板块 ====================
   block_key 与官网的区块 id 对齐时，title / subtitle 会覆盖该区块的标题与副标题。 */

-- 首屏下方的快捷入口。icon 只能取 site.js 里 ENTRY_ICONS 的键
-- （cart / coin / share / ticket / gift / chart / server / doc），
-- 填别的会回落成购物车图标；后台不接受直接填 SVG——那等于开放 XSS。
INSERT INTO site_blocks (block_key,name,title,subtitle,payload,scope,sort,status) VALUES
  ('hero_cards','首屏快捷入口',NULL,NULL,
   '[{"icon":"cart","title":"商品目录","desc":"按需选购，下单即自动开通","link":"/console/market/catalog"},
     {"icon":"coin","title":"费用中心","desc":"余额、账单与发票一处结清","link":"/console/finance/assets"},
     {"icon":"share","title":"推广返佣","desc":"邀请客户，按成交自动结算","link":"/console/finance/referral"},
     {"icon":"ticket","title":"工单支持","desc":"提交工单，进度全程可见","link":"/console/support/tickets"}]'::jsonb,
   'home',0,1)
ON CONFLICT (block_key) DO NOTHING;

-- 数据指标。⚠️ 下面全是占位数字，上线前务必换成你能对外承诺的真实口径，
-- 或者把这条的 status 改成 0 让这一栏不显示。
INSERT INTO site_blocks (block_key,name,title,subtitle,payload,scope,sort,status) VALUES
  ('stats','数据指标（示例值，需替换）',NULL,NULL,
   '[{"value":"99.9","suffix":"%","label":"服务可用性","desc":"示例值，请替换"},
     {"value":"0","suffix":"","label":"金额计算误差","desc":"全链路十进制，不经过浮点"},
     {"value":"3","suffix":"种","label":"计价模式","desc":"包周期 / 按量 / 阶梯"},
     {"value":"7×24","suffix":"","label":"工单受理","desc":"示例值，请替换"}]'::jsonb,
   'home',1,0)
ON CONFLICT (block_key) DO NOTHING;

-- 合作伙伴。⚠️ 默认 status=0（不显示）。这一栏声明的是真实的商业合作关系，
-- 填之前请确认合作属实、且对方允许使用其名称或 logo。
-- 支持两种写法：["名称", ...] 或 [{"name":"名称","logo":"/uploads/xxx.png"}, ...]，
-- logo 必须是站内路径（后台「首页装修」上传后自动填好）。
INSERT INTO site_blocks (block_key,name,title,subtitle,payload,scope,sort,status) VALUES
  ('partners','合作伙伴（需确认后启用）','合作伙伴','与我们一起交付云服务的伙伴。',
   '[]'::jsonb,'home',2,0)
ON CONFLICT (block_key) DO NOTHING;

-- 以下几条只覆盖标题/副标题，内容仍由官网内置，方便运营改文案而不用改代码。
INSERT INTO site_blocks (block_key,name,title,subtitle,payload,scope,sort,status) VALUES
  ('capabilities','平台能力','平台能力','计费与运营所需的能力已经内置，不用再拼装一堆系统。','{}'::jsonb,'home',3,1),
  ('scenes','典型应用场景','典型应用场景','同一套计费内核，换个商品模型就是另一门生意。','{}'::jsonb,'home',4,1),
  ('pricing','计费模式','计费模式','同一个商品可以同时挂多种计价方案，客户按需选择，改价不影响存量订单。','{}'::jsonb,'home',5,1),
  ('steps','三步上线','三步上线','注册到收到第一笔账单，不需要开发介入。','{}'::jsonb,'home',6,1)
ON CONFLICT (block_key) DO NOTHING;

/* ==================== 新闻 ====================
   一条示例公告，方便确认新闻列表与详情页通了；正式内容在后台「内容管理 → 新闻资讯」里发。 */

INSERT INTO site_articles (category,title,summary,content,published_at,views,status)
SELECT '产品发布','官网上线：内容与模板均可在后台维护',
       '首屏轮播、快捷入口、数据指标与合作伙伴都从后台读取，改完保存官网刷新即生效。',
       E'首屏轮播、快捷入口、数据指标与合作伙伴都从后台读取，改完保存官网刷新即生效。\n\n轮播支持上传自己的配图；不传图时使用内置的自研插画，页面不打任何外部请求。',
       NOW(),0,1
WHERE NOT EXISTS (SELECT 1 FROM site_articles WHERE title='官网上线：内容与模板均可在后台维护');

COMMIT;
