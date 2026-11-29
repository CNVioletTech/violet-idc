//! WASM 支付插件参考实现（Rust）。
//!
//!     rustup target add wasm32-wasip1
//!     cargo build --release --target wasm32-wasip1
//!     smart plugin-check target/wasm32-wasip1/release/fakepay_rust.wasm --smoke --config merchant_id=m1 --config api_key=k
//!
//! 假网关：/payment/create 不出网直接返回假的付款链接；填了 gateway_url 时通过宿主 HTTP 去调它。
use base64::Engine;
use serde::Deserialize;
use serde_json::json;
use sha2::{Digest, Sha256};
use smartplugin::{handle, http, kv_get, kv_set, log, set_manifest, Envelope, HttpRequest};

smartplugin::init!(|| {
    set_manifest(json!({
        "contract": 1,
        "name": "fakepay_rust",
        "type": "payment",
        "title": "示例支付网关（Rust）",
        "version": "1.0.0",
        "author": "your-company",
        "description": "WASM 插件 Rust 参考实现",
        "config_schema": [
            {"key": "merchant_id", "label": "商户号", "type": "text", "required": true},
            {"key": "api_key", "label": "API Key", "type": "password", "required": true, "secret": true},
            {"key": "gateway_url", "label": "网关地址（可选）", "type": "text", "help": "填了就真的去调；域名须在 host_allow 里"}
        ],
        "capabilities": ["refund", "query"],
        "host_allow": ["gateway.example.com", ".fakepay.invalid"]
    }));
    handle("payment/create", payment_create);
    handle("payment/verify-callback", verify_callback);
    handle("payment/query", query);
    handle("payment/refund", refund);
});

fn payment_create(env: Envelope) -> Result<serde_json::Value, String> {
    let no = env.arg("out_trade_no");
    let amount = env.arg("amount");
    if no.is_empty() || amount.is_empty() {
        return Err("out_trade_no / amount 必填".into());
    }
    if env.cfg("merchant_id").is_empty() {
        return Err("商户号未配置".into()); // 这句话会原样显示给运营
    }
    let gw = env.cfg("gateway_url");
    if !gw.is_empty() {
        let body = serde_json::to_vec(&json!({"merchant": env.cfg("merchant_id"), "order": no, "amount": amount})).unwrap();
        let resp = http(HttpRequest::new("POST", &format!("{}/create", gw.trim_end_matches('/')))
            .header("Content-Type", "application/json")
            .header("X-Api-Key", &env.cfg("api_key"))
            .body(body))?;
        if resp.status != 200 {
            return Err(format!("网关返回 HTTP {}", resp.status));
        }
        #[derive(Deserialize, Default)]
        struct R { #[serde(default)] pay_url: String }
        let r: R = serde_json::from_slice(&resp.body).unwrap_or_default();
        kv_set(&format!("order:{no}"), &json!({"amount": amount, "paid": false}).to_string(), 86400)?;
        return Ok(json!({"pay_url": r.pay_url, "charged_amount": amount, "charged_currency": env.arg("currency")}));
    }
    kv_set(&format!("order:{no}"), &json!({"amount": amount, "paid": false}).to_string(), 86400)?;
    log("info", &format!("create payment {no}"));
    Ok(json!({
        "pay_url": format!("https://pay.fakepay.invalid/{no}"), "qr_content": format!("fakepay:{no}"),
        "charged_amount": amount, "charged_currency": env.arg("currency"), "manual": false
    }))
}

fn verify_callback(env: Envelope) -> Result<serde_json::Value, String> {
    let raw = base64::engine::general_purpose::STANDARD.decode(env.arg("body_base64")).unwrap_or_default();
    #[derive(Deserialize, Default)]
    struct Cb { #[serde(default)] out_trade_no: String, #[serde(default)] total_amount: String, #[serde(default)] paid: bool, #[serde(default)] sign: String }
    let cb: Cb = serde_json::from_slice(&raw).unwrap_or_default();
    // 假网关的验签：sha256(out_trade_no + api_key)。真网关换成它的验签方式。
    let want = hex::encode(Sha256::digest(format!("{}{}", cb.out_trade_no, env.cfg("api_key")).as_bytes()));
    if cb.sign != want {
        return Err("回调验签失败".into());
    }
    if cb.paid {
        kv_set(&format!("order:{}", cb.out_trade_no), &json!({"amount": cb.total_amount, "paid": true}).to_string(), 86400)?;
    }
    Ok(json!({"paid": cb.paid, "out_trade_no": cb.out_trade_no, "gateway_trade_no": format!("FK{}", cb.out_trade_no), "total_amount": cb.total_amount}))
}

fn query(env: Envelope) -> Result<serde_json::Value, String> {
    let no = env.arg("out_trade_no");
    let Some(v) = kv_get(&format!("order:{no}")) else { return Ok(json!({"paid": false})); };
    #[derive(Deserialize, Default)]
    struct O { #[serde(default)] amount: String, #[serde(default)] paid: bool }
    let o: O = serde_json::from_str(&v).unwrap_or_default();
    Ok(json!({"paid": o.paid, "gateway_trade_no": format!("FK{no}"), "total_amount": o.amount}))
}

fn refund(env: Envelope) -> Result<serde_json::Value, String> {
    Ok(json!({"gateway_refund_no": format!("RF{}", env.arg("refund_no"))}))
}
