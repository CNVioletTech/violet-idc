//! 紫薇 IDC 业务管理系统 WASM 插件 Rust SDK。
//!
//! ```toml
//! [lib]
//! crate-type = ["cdylib"]
//! [dependencies]
//! smartplugin = { path = "../sdk/wasm/rust/smartplugin" }   # 复制本目录进你的仓库
//! ```
//!
//! 在你的 `lib.rs` 里：
//! ```ignore
//! smartplugin::manifest!(serde_json::json!({ "contract": 1, "name": "stripe", "type": "payment", ... }));
//! smartplugin::handlers! {
//!     "payment/create" => |env| { ... Ok(serde_json::json!({"pay_url": "..."})) },
//! }
//! ```
//! 编译：`cargo build --release --target wasm32-wasip1`，产物 `target/wasm32-wasip1/release/<crate>.wasm`。
//! 契约见 docs/external-plugin-contract.md 第 8 节。

use serde::Deserialize;
use serde_json::{json, Value};
use std::cell::RefCell;
use std::collections::HashMap;

// ---- 宿主导入 ----
#[link(wasm_import_module = "smart")]
extern "C" {
    fn host_http(ptr: u32, len: u32) -> u64;
    fn host_log(level: u32, ptr: u32, len: u32);
    fn host_kv_get(ptr: u32, len: u32) -> u64;
    fn host_kv_set(ptr: u32, len: u32) -> i32;
    fn host_now() -> i64;
    fn host_random(ptr: u32, len: u32);
}

// ---- 内存 ABI ----
extern "C" {
    // 由 `smartplugin::init!` 在使用方 crate 里定义并导出；首次 smart_call 前调一次
    fn smart_plugin_init();
}

thread_local! {
    static INITED: RefCell<bool> = RefCell::new(false);
    static KEEP: RefCell<Vec<Vec<u8>>> = RefCell::new(Vec::new());
    static MANIFEST: RefCell<Value> = RefCell::new(Value::Null);
    static HANDLERS: RefCell<HashMap<&'static str, Handler>> = RefCell::new(HashMap::new());
}

/// 一个动词的处理函数：返回 data（JSON）或错误文案（原话给运营看）。
pub type Handler = fn(Envelope) -> Result<Value, String>;

/// 宿主传来的信封：后台配置 + 动词入参。
#[derive(Deserialize, Default, Clone)]
pub struct Envelope {
    #[serde(default)]
    pub config: HashMap<String, String>,
    #[serde(default)]
    pub args: Value,
    #[serde(default)]
    pub ctx: Value,
}

impl Envelope {
    /// 把 args 解进结构体。
    pub fn bind<T: for<'de> Deserialize<'de>>(&self) -> Result<T, String> {
        serde_json::from_value(self.args.clone()).map_err(|e| format!("参数不合法: {e}"))
    }
    /// 取字符串型参数（缺省空串）。
    pub fn arg(&self, key: &str) -> String {
        self.args.get(key).and_then(|v| v.as_str()).unwrap_or("").to_string()
    }
    pub fn cfg(&self, key: &str) -> String {
        self.config.get(key).cloned().unwrap_or_default()
    }
}

fn keep(buf: Vec<u8>) -> u64 {
    let ptr = buf.as_ptr() as u32;
    let len = buf.len() as u32;
    KEEP.with(|k| k.borrow_mut().push(buf));
    ((ptr as u64) << 32) | len as u64
}

fn unpack(v: u64) -> Vec<u8> {
    let ptr = (v >> 32) as u32;
    let len = v as u32;
    if len == 0 {
        return Vec::new();
    }
    unsafe { std::slice::from_raw_parts(ptr as *const u8, len as usize).to_vec() }
}

/// 宿主让插件分配内存（写入参用）。
#[no_mangle]
pub extern "C" fn smart_alloc(size: u32) -> u32 {
    let mut buf = vec![0u8; size.max(1) as usize];
    let ptr = buf.as_mut_ptr() as u32;
    KEEP.with(|k| k.borrow_mut().push(buf));
    ptr
}

/// 动词分发入口。
#[no_mangle]
pub extern "C" fn smart_call(name_ptr: u32, name_len: u32, in_ptr: u32, in_len: u32) -> u64 {
    // 上一轮交给宿主的缓冲区它已经读完；但入参缓冲区（本轮 smart_alloc 分配的）还要用，先拷出来
    let name = unsafe { std::str::from_utf8_unchecked(std::slice::from_raw_parts(name_ptr as *const u8, name_len as usize)) }.to_string();
    let input = if in_len > 0 { unsafe { std::slice::from_raw_parts(in_ptr as *const u8, in_len as usize).to_vec() } } else { Vec::new() };
    KEEP.with(|k| k.borrow_mut().clear());
    let out = dispatch(&name, &input);
    keep(serde_json::to_vec(&out).unwrap_or_else(|_| b"{\"ok\":false,\"message\":\"serialize\"}".to_vec()))
}

fn ensure_init() {
    let done = INITED.with(|i| *i.borrow());
    if !done {
        INITED.with(|i| *i.borrow_mut() = true);
        unsafe { smart_plugin_init() };
    }
}

fn dispatch(name: &str, input: &[u8]) -> Value {
    ensure_init();
    if name == "manifest" {
        return json!({"ok": true, "data": MANIFEST.with(|m| m.borrow().clone())});
    }
    let handler = HANDLERS.with(|h| h.borrow().get(name).copied());
    let Some(handler) = handler else {
        return json!({"ok": false, "message": format!("插件未实现动词 {name}")});
    };
    let env: Envelope = if input.is_empty() {
        Envelope::default()
    } else {
        match serde_json::from_slice(input) {
            Ok(e) => e,
            Err(e) => return json!({"ok": false, "message": format!("信封不是合法 JSON: {e}")}),
        }
    };
    match std::panic::catch_unwind(|| handler(env)) {
        Ok(Ok(data)) => json!({"ok": true, "data": data}),
        Ok(Err(msg)) => json!({"ok": false, "message": msg}),
        Err(_) => json!({"ok": false, "message": "插件 panic"}),
    }
}

/// 声明清单。
pub fn set_manifest(m: Value) {
    MANIFEST.with(|x| *x.borrow_mut() = m);
}

/// 注册动词。
pub fn handle(name: &'static str, h: Handler) {
    HANDLERS.with(|x| x.borrow_mut().insert(name, h));
}

/// 注册清单与动词。cdylib 没有 main：SDK 在第一次 `smart_call` 前调用你在这里定义的初始化函数。
/// 用法：`smartplugin::init!(|| { set_manifest(...); handle("payment/create", f); });`
#[macro_export]
macro_rules! init {
    ($body:expr) => {
        #[no_mangle]
        pub extern "C" fn smart_plugin_init() {
            ($body)();
        }
    };
}

// ---- 宿主能力封装 ----

/// 发 HTTP 请求（域名须在清单 host_allow 里）。
pub struct HttpRequest {
    pub method: String,
    pub url: String,
    pub headers: HashMap<String, String>,
    pub body: Vec<u8>,
    pub timeout_seconds: u32,
}

impl HttpRequest {
    pub fn new(method: &str, url: &str) -> Self {
        Self { method: method.into(), url: url.into(), headers: HashMap::new(), body: Vec::new(), timeout_seconds: 0 }
    }
    pub fn header(mut self, k: &str, v: &str) -> Self {
        self.headers.insert(k.into(), v.into());
        self
    }
    pub fn body(mut self, b: Vec<u8>) -> Self {
        self.body = b;
        self
    }
}

pub struct HttpResponse {
    pub status: u16,
    pub headers: HashMap<String, String>,
    pub body: Vec<u8>,
}

pub fn http(req: HttpRequest) -> Result<HttpResponse, String> {
    use base64::Engine;
    let b64 = base64::engine::general_purpose::STANDARD;
    let payload = json!({
        "method": req.method, "url": req.url, "headers": req.headers,
        "body_base64": if req.body.is_empty() { String::new() } else { b64.encode(&req.body) },
        "timeout_seconds": req.timeout_seconds,
    });
    let buf = serde_json::to_vec(&payload).map_err(|e| e.to_string())?;
    let ptr = buf.as_ptr() as u32;
    let len = buf.len() as u32;
    let out = unsafe { host_http(ptr, len) };
    drop(buf);
    #[derive(Deserialize)]
    struct R { #[serde(default)] status: u16, #[serde(default)] headers: HashMap<String, String>, #[serde(default)] body_base64: String, #[serde(default)] error: String }
    let r: R = serde_json::from_slice(&unpack(out)).map_err(|_| "host_http 返回无法解析".to_string())?;
    if !r.error.is_empty() {
        return Err(r.error);
    }
    Ok(HttpResponse { status: r.status, headers: r.headers, body: b64.decode(r.body_base64).unwrap_or_default() })
}

/// 写宿主日志。level: debug / info / warn / error
pub fn log(level: &str, msg: &str) {
    let lv = match level { "debug" => 0, "warn" => 2, "error" => 3, _ => 1 };
    let b = msg.as_bytes();
    if b.is_empty() { return; }
    unsafe { host_log(lv, b.as_ptr() as u32, b.len() as u32) };
}

/// 读插件自己的 kv。
pub fn kv_get(key: &str) -> Option<String> {
    let b = key.as_bytes();
    if b.is_empty() { return None; }
    let out = unsafe { host_kv_get(b.as_ptr() as u32, b.len() as u32) };
    #[derive(Deserialize)]
    struct R { #[serde(default)] found: bool, #[serde(default)] value: String }
    let r: R = serde_json::from_slice(&unpack(out)).ok()?;
    if r.found { Some(r.value) } else { None }
}

/// 写插件自己的 kv；ttl_seconds 0 = 不过期。
pub fn kv_set(key: &str, value: &str, ttl_seconds: u32) -> Result<(), String> {
    let buf = serde_json::to_vec(&json!({"key": key, "value": value, "ttl": ttl_seconds})).map_err(|e| e.to_string())?;
    match unsafe { host_kv_set(buf.as_ptr() as u32, buf.len() as u32) } {
        0 => Ok(()),
        2 => Err("宿主未提供 kv".into()),
        _ => Err("kv 写入失败（键 ≤ 256 字节、值 ≤ 64KB）".into()),
    }
}

/// 宿主时间（毫秒）。
pub fn now_millis() -> i64 { unsafe { host_now() } }

/// n 个随机字节。
pub fn random(n: usize) -> Vec<u8> {
    let mut b = vec![0u8; n.min(4096)];
    if !b.is_empty() { unsafe { host_random(b.as_mut_ptr() as u32, b.len() as u32) }; }
    b
}
