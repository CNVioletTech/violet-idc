<?php
/**
 * 进程外支付插件参考实现（PHP 7.4+，无框架无依赖）。
 *
 *   PLUGIN_SECRET=change-me php -S 0.0.0.0:9000 index.php
 *   smart plugin-check http://127.0.0.1:9000 change-me --smoke --config merchant_id=m1
 *
 * 契约见 docs/external-plugin-contract.md。这是一个"假网关"：/payment/create 返回假的付款链接；
 * /payment/verify-callback 认自己签过的回调。换真网关只改 paymentCreate / verifyCallback 两处。
 * 生产部署放到 nginx + php-fpm 后面即可（所有路径都指向本文件）。
 */
declare(strict_types=1);

$secret = getenv('PLUGIN_SECRET') ?: '';
if ($secret === '') {
    http_response_code(500);
    exit('PLUGIN_SECRET 未设置');
}

// ---- 清单：name 要与门户插件市场里的 slug 一致 ----
$manifest = [
    'contract' => 1,
    'name' => 'fakepay_php',
    'type' => 'payment',
    'title' => '示例支付网关（PHP）',
    'version' => '1.0.0',
    'author' => 'your-company',
    'description' => '进程外插件 PHP 参考实现',
    'config_schema' => [
        ['key' => 'merchant_id', 'label' => '商户号', 'type' => 'text', 'required' => true],
        ['key' => 'api_key', 'label' => 'API Key', 'type' => 'password', 'required' => true, 'secret' => true],
    ],
    'capabilities' => ['refund', 'query'],
    'timeouts' => ['payment/create' => 20],
];

// ---- 签名校验：ts.method.path.nonce.body 的 HMAC-SHA256，±300s，nonce 去重 ----
$nonceDir = sys_get_temp_dir() . '/smart-plugin-nonce';
@mkdir($nonceDir, 0700, true);

function reply(int $status, array $v): void
{
    http_response_code($status);
    header('Content-Type: application/json');
    echo json_encode($v, JSON_UNESCAPED_UNICODE);
    exit;
}
function ok(array $data): void { reply(200, ['code' => 0, 'message' => '', 'data' => $data]); }
function fail(int $code, string $msg): void { reply(200, ['code' => $code, 'message' => $msg]); }

$body = file_get_contents('php://input') ?: '';
$method = $_SERVER['REQUEST_METHOD'];
$path = parse_url($_SERVER['REQUEST_URI'], PHP_URL_PATH);
$h = function (string $name): string {
    $k = 'HTTP_' . strtoupper(str_replace('-', '_', $name));
    return $_SERVER[$k] ?? '';
};
if ($h('X-Smart-Contract') !== '1') {
    reply(400, ['code' => 400, 'message' => 'unsupported contract']);
}
$ts = $h('X-Smart-Timestamp');
$nonce = $h('X-Smart-Nonce');
$sig = $h('X-Smart-Signature');
if (!ctype_digit($ts) || abs(time() - (int)$ts) > 300) {
    reply(401, ['code' => 401, 'message' => 'timestamp out of window']);
}
$want = hash_hmac('sha256', $ts . '.' . $method . '.' . $path . '.' . $nonce . '.' . $body, $secret);
if (!hash_equals($want, $sig)) {
    reply(401, ['code' => 401, 'message' => 'bad signature']);
}
// nonce 去重：一个 nonce 一个文件，600 秒后清理
if ($nonce === '' || !preg_match('/^[0-9a-f]{32}$/', $nonce)) {
    reply(401, ['code' => 401, 'message' => 'bad nonce']);
}
$nf = $nonceDir . '/' . $nonce;
if (file_exists($nf)) {
    reply(401, ['code' => 401, 'message' => 'nonce replayed']);
}
touch($nf);
foreach (glob($nonceDir . '/*') ?: [] as $f) {
    if (filemtime($f) < time() - 600) { @unlink($f); }
}

// ---- 信封 ----
$env = $body !== '' ? (json_decode($body, true) ?: []) : [];
$config = $env['config'] ?? [];
$args = $env['args'] ?? [];

// ---- 假网关状态（演示用文件存储；真网关不需要） ----
$store = sys_get_temp_dir() . '/smart-plugin-orders.json';
$orders = file_exists($store) ? (json_decode(file_get_contents($store), true) ?: []) : [];
$save = function () use (&$orders, $store) { file_put_contents($store, json_encode($orders)); };

function paymentCreate(array $config, array $args, array &$orders, callable $save): void
{
    $no = (string)($args['out_trade_no'] ?? '');
    $amt = (string)($args['amount'] ?? '');
    if ($no === '' || $amt === '') { fail(1, 'out_trade_no / amount 必填'); }
    if (($config['merchant_id'] ?? '') === '') { fail(2, '商户号未配置'); } // 这句会原样显示给运营
    $orders[$no] = ['amount' => $amt, 'paid' => false];
    $save();
    // 真网关：用 $config 里的商户号/密钥调网关下单，把返回的支付链接填进 pay_url
    ok([
        'pay_url' => 'https://fakepay.invalid/pay/' . $no, 'qr_content' => 'fakepay:' . $no,
        'charged_amount' => $amt, 'charged_currency' => $args['currency'] ?? '',
        'instructions' => '', 'manual' => false,
    ]);
}

function verifyCallback(array $config, array $args, array &$orders, callable $save, string $secret): void
{
    // 主程序把网关回调原样转过来：form / header / body_base64。这里只用 body。
    $raw = base64_decode((string)($args['body_base64'] ?? ''), true) ?: '';
    $cb = json_decode($raw, true) ?: [];
    // 真网关：换成网关的验签。假网关用 sha256(out_trade_no + secret)。
    $want = hash('sha256', ($cb['out_trade_no'] ?? '') . $secret);
    if (!hash_equals($want, (string)($cb['sign'] ?? ''))) { fail(3, '回调验签失败'); }
    $no = (string)$cb['out_trade_no'];
    if (isset($orders[$no])) { $orders[$no]['paid'] = (bool)($cb['paid'] ?? false); $save(); }
    ok(['paid' => (bool)($cb['paid'] ?? false), 'out_trade_no' => $no, 'gateway_trade_no' => 'FK' . $no,
        'total_amount' => (string)($cb['total_amount'] ?? '')]);
}

switch ($path) {
    case '/manifest':
        ok($manifest);
    case '/health':
        reply(200, ['ok' => true]);
    case '/payment/create':
        paymentCreate($config, $args, $orders, $save);
    case '/payment/verify-callback':
        verifyCallback($config, $args, $orders, $save, $secret);
    case '/payment/query':
        $no = (string)($args['out_trade_no'] ?? '');
        if (!isset($orders[$no])) { ok(['paid' => false]); }
        ok(['paid' => $orders[$no]['paid'], 'gateway_trade_no' => 'FK' . $no, 'total_amount' => $orders[$no]['amount']]);
    case '/payment/refund':
        ok(['gateway_refund_no' => 'RF' . (string)($args['refund_no'] ?? '')]);
    default:
        reply(404, ['code' => 404, 'message' => 'unknown verb ' . $path]);
}
