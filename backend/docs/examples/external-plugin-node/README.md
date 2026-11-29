# 进程外支付插件参考实现（Node.js，无依赖）

```bash
PLUGIN_SECRET=change-me node index.mjs            # 默认 :9000
smart plugin-check http://127.0.0.1:9000 change-me --smoke --config merchant_id=m1
```

生产用 pm2 / systemd 常驻，前面放 nginx 做 HTTPS。后台「插件管理 → 添加外部插件」填地址与密钥登记。
