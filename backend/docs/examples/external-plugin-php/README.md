# 进程外支付插件参考实现（PHP）

```bash
PLUGIN_SECRET=change-me php -S 0.0.0.0:9000 index.php
smart plugin-check http://127.0.0.1:9000 change-me --smoke --config merchant_id=m1
```

生产部署放到 nginx + php-fpm 后面，所有路径都指向 `index.php`（`try_files $uri /index.php;`）。
在 Smart Cloud 后台「插件管理 → 添加外部插件」填地址与密钥登记。契约见 `docs/external-plugin-contract.md`。
