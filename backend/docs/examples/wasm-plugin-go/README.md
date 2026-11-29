# WASM 支付插件参考实现（Go）

```bash
# 在 smart 仓库内直接编（示例 import 了 sdk/wasm/go/smartplugin）：
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o fakepay.wasm ./docs/examples/wasm-plugin-go
smart plugin-check fakepay.wasm --smoke --config merchant_id=m1 --config api_key=k
```

在自己的模块里：把 `sdk/wasm/go/smartplugin` 目录复制进去，改 import 路径，同样的命令编译。
产物是一个 `.wasm` 文件，在 Smart Cloud 后台「插件管理 → 上传 WASM 插件」上传即可；
或提交到门户插件市场，审核签名后客户可一键安装。契约见 `docs/external-plugin-contract.md`。
