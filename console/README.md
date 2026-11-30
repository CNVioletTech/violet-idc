# 紫薇 IDC 业务管理系统控制台

紫薇 IDC 业务管理系统社区版的前端控制台（客户端 + 管理后台），基于 [Vue Vben Admin 5](https://github.com/vbenjs/vue-vben-admin)
的 Element Plus 版本构建。Vben Admin 采用 MIT 许可，原始许可见本目录的 [LICENSE](./LICENSE)。

只用到一个应用：`apps/web-ele`。

```bash
pnpm install
pnpm run build:ele          # 产物在 apps/web-ele/dist（部署路径 /console/）
pnpm -F @vben/web-ele dev   # 本地开发，接口转给本机 3002 端口的后端
```

构建产物要放进后端的内嵌目录 `../backend/internal/webassets/console/` 再编译后端，
仓库根目录的 `make` 会一次做完，见根目录 README.md「从源码构建」。

控制台不向任何外部服务发请求：没有统计脚本、不走 CDN、图标与字体都打包在产物里。
