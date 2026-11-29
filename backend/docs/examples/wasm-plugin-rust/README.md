# WASM 支付插件参考实现（Rust）

```bash
rustup target add wasm32-wasip1
cargo build --release --target wasm32-wasip1
smart plugin-check target/wasm32-wasip1/release/fakepay_rust.wasm --smoke --config merchant_id=m1 --config api_key=k
```

SDK 在仓库 `sdk/wasm/rust/smartplugin`（复制进你的仓库，`Cargo.toml` 里 `path` 指向它）。
产物通常只有一两百 KB。上传/发布方式同 Go 版，见 `docs/external-plugin-contract.md` 第 8 节。
