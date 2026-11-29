# 进程外插件参考实现合集（通知 / 验证码 / 实名 / 开通）

```bash
PLUGIN_TYPE=notification PLUGIN_SECRET=change-me go run .   # captcha / realname / provisioner 同理
smart plugin-check http://127.0.0.1:9000 change-me --smoke --config app_id=x --config api_key=k
```

支付类见 `../external-plugin-go`（Go）、`../external-plugin-php`、`../external-plugin-node`。
开通类的动词契约见 `docs/provisioner-http-driver.md`；作为外部插件登记后，商品的资源类型直接选它的标识即可。
