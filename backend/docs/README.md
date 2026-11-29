# docs/ 里有什么

三份**对外**文档，各自是一个独立的文档包，发版时上传到门户的文档中心
（`scripts/publish-docs.sh`，或 `make publish-docs`）：

| 目录 | 门户地址 | 分类 | 读者 |
| --- | --- | --- | --- |
| `install/` | `/docs/smart-install/` | 安装部署 | 装这套系统的人：安装、配置、HTTPS、授权、备份、升级、排错 |
| `manual/` | `/docs/smart-manual/` | 使用手册 | 用这套系统做生意的人：商品定价、开通、账务、客户、官网、权限 |
| `developer/` | `/docs/smart/` | 开发接口 | 在这套系统上做二次开发的第三方 |

每个包的根目录必须有 `index.html`，`docs.json` 写清楚 `name` / `description` /
`version` / `kind`（分类）/ `product`（归属产品，让门户把三份文档归到一起）。
`kind` 只作为默认值：运营在门户后台改过分类之后，发布脚本不会再把它冲掉。

`install/` 与 `manual/` 的 `docs.css`、`app.js` 是彼此的副本——文档包必须自带全部
静态资源，不能跨包引用，所以改一处两处都要改。样式基线来自 `developer/index.html`
里的内联样式。

其余 `.md` 文件是**对内**的工程文档（架构、财务口径、插件对接规范等），不进文档包。
