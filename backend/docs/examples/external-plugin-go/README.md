# 进程外支付插件参考实现（Go，仅标准库）

```bash
PLUGIN_SECRET=change-me go run .                         # 本地起服务，默认 :9000
smart plugin-check http://127.0.0.1:9000 change-me --smoke --config merchant_id=m1
```

Docker：

```bash
docker build -t fakepay .
docker run -d -p 9000:9000 -e PLUGIN_SECRET=change-me fakepay
```

在紫薇 IDC 业务管理系统后台「插件管理 → 添加外部插件」填地址与密钥，登记后在插件列表里启用并填商户号。
契约全文见 `docs/external-plugin-contract.md`（门户文档中心「开发者文档 → 进程外插件」同内容）。
