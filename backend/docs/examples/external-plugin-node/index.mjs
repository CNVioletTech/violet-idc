// 进程外支付插件参考实现（Node.js 18+，无依赖）。
//
//   PLUGIN_SECRET=change-me PLUGIN_PORT=9000 node index.mjs
//   smart plugin-check http://127.0.0.1:9000 change-me --smoke --config merchant_id=m1
//
// 契约见 docs/external-plugin-contract.md。假网关：/payment/create 返回假的付款链接，
// /payment/verify-callback 认自己签过的回调。换真网关只改 paymentCreate / verifyCallback。
import http from 'node:http';
import crypto from 'node:crypto';

const secret = process.env.PLUGIN_SECRET || '';
if (!secret) { console.error('PLUGIN_SECRET 未设置'); process.exit(1); }
const port = Number(process.env.PLUGIN_PORT || 9000);

const manifest = {
  contract: 1, name: 'fakepay_node', type: 'payment', title: '示例支付网关（Node.js）', version: '1.0.0',
  author: 'your-company', description: '进程外插件 Node.js 参考实现',
  config_schema: [
    { key: 'merchant_id', label: '商户号', type: 'text', required: true },
    { key: 'api_key', label: 'API Key', type: 'password', required: true, secret: true },
  ],
  capabilities: ['refund', 'query'], timeouts: { 'payment/create': 20 },
};

// ---- 签名校验：ts.method.path.nonce.body 的 HMAC-SHA256，±300s，nonce 去重 ----
const nonces = new Map();
function verify(req, body) {
  if (req.headers['x-smart-contract'] !== '1') return [400, 'unsupported contract'];
  const ts = req.headers['x-smart-timestamp'] || '', nonce = req.headers['x-smart-nonce'] || '', sig = req.headers['x-smart-signature'] || '';
  const now = Math.floor(Date.now() / 1000);
  if (!/^\d+$/.test(ts) || Math.abs(now - Number(ts)) > 300) return [401, 'timestamp out of window'];
  const path = new URL(req.url, 'http://x').pathname;
  const want = crypto.createHmac('sha256', secret).update(`${ts}.${req.method}.${path}.${nonce}.`).update(body).digest('hex');
  if (want.length !== sig.length || !crypto.timingSafeEqual(Buffer.from(want), Buffer.from(sig))) return [401, 'bad signature'];
  for (const [n, t] of nonces) if (now - t > 600) nonces.delete(n);
  if (!nonce || nonces.has(nonce)) return [401, 'nonce replayed'];
  nonces.set(nonce, now);
  return [0, ''];
}

const orders = new Map();
const ok = (res, data) => reply(res, 200, { code: 0, message: '', data });
const fail = (res, code, message) => reply(res, 200, { code, message });
function reply(res, status, v) { res.writeHead(status, { 'Content-Type': 'application/json' }); res.end(JSON.stringify(v)); }

function paymentCreate(res, { config = {}, args = {} }) {
  const no = String(args.out_trade_no || ''), amt = String(args.amount || '');
  if (!no || !amt) return fail(res, 1, 'out_trade_no / amount 必填');
  if (!config.merchant_id) return fail(res, 2, '商户号未配置'); // 这句话会原样显示给运营
  orders.set(no, { amount: amt, paid: false });
  // 真网关：用 config 里的商户号/密钥调网关下单，把返回的支付链接填进 pay_url
  ok(res, { pay_url: `https://fakepay.invalid/pay/${no}`, qr_content: `fakepay:${no}`, charged_amount: amt, charged_currency: args.currency || '', instructions: '', manual: false });
}
function verifyCallback(res, { args = {} }) {
  const raw = Buffer.from(String(args.body_base64 || ''), 'base64').toString('utf8');
  let cb = {}; try { cb = JSON.parse(raw); } catch {}
  // 真网关：换成网关的验签。假网关用 sha256(out_trade_no + secret)。
  const want = crypto.createHash('sha256').update(String(cb.out_trade_no || '') + secret).digest('hex');
  if (want !== cb.sign) return fail(res, 3, '回调验签失败');
  const o = orders.get(cb.out_trade_no); if (o) o.paid = !!cb.paid;
  ok(res, { paid: !!cb.paid, out_trade_no: cb.out_trade_no, gateway_trade_no: 'FK' + cb.out_trade_no, total_amount: String(cb.total_amount || '') });
}

http.createServer((req, res) => {
  const chunks = []; req.on('data', (c) => chunks.push(c)); req.on('end', () => {
    const body = Buffer.concat(chunks);
    const [st, msg] = verify(req, body);
    if (st) return reply(res, st, { code: st, message: msg });
    let env = {}; if (body.length) { try { env = JSON.parse(body.toString('utf8')); } catch {} }
    const path = new URL(req.url, 'http://x').pathname;
    switch (path) {
      case '/manifest': return ok(res, manifest);
      case '/health': return reply(res, 200, { ok: true });
      case '/payment/create': return paymentCreate(res, env);
      case '/payment/verify-callback': return verifyCallback(res, env);
      case '/payment/query': { const o = orders.get(String(env.args?.out_trade_no || '')); return ok(res, o ? { paid: o.paid, gateway_trade_no: 'FK' + env.args.out_trade_no, total_amount: o.amount } : { paid: false }); }
      case '/payment/refund': return ok(res, { gateway_refund_no: 'RF' + String(env.args?.refund_no || '') });
      default: return reply(res, 404, { code: 404, message: 'unknown verb ' + path });
    }
  });
}).listen(port, () => console.log(`外部插件示例监听 :${port}`));
