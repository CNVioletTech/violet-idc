# 工作台「业务版图」的地图数据

## world.json：世界地图

- 来源：Natural Earth 1:10m Cultural Vectors，「Admin 0 – Countries」的中国视角版（point of view: China），
  文件 `ne_10m_admin_0_countries_chn`，版本 5.1.2。
  - 取自 Natural Earth 官方仓库 GitHub `nvkelso/natural-earth-vector`，标签 `v5.1.2` 的 `geojson/ne_10m_admin_0_countries_chn.geojson`。
  - 原文件 SHA-256：`a13bf5f310fde87bc0a5f994f8ce9bd706cc198d8ee37d221e61c2546b945372`。
- 许可：公有领域（public domain）。Natural Earth 的使用条款原文是：
  「All versions of Natural Earth raster + vector map data found on this website are in the public domain.」
  可以个人、教育和商业使用，可以修改，不需要授权，也不要求署名。
  见 Natural Earth 官网的「Terms of Use」页面（About → Terms of Use），以及数据仓库里的 `LICENSE.md`。
- 为什么用中国视角版：Natural Earth 默认按实际控制线画边界（台湾单列、藏南和阿克赛钦按实控线画）；
  中国视角版按中国的立场画，台湾是中国的一部分。这里另外把香港、澳门并进了中国。
- 加工（用 mapshaper，只是开发时用的工具，不随产品分发）：
  1. 去掉南极洲。
  2. 香港、澳门并进中国（按 `ADM0_A3` 合并）。
  3. 简化到 3%（`-simplify 3% keep-shapes`），坐标保留两位小数。
  4. 每个国家 / 地区只留四个属性：`name`（中文名，几个常用国家用简称，如「中国」「美国」「韩国」）、`en`、`iso3`、`iso2`。

## cn-dash-lines.json：南海断续线

- 来源：同上的 Natural Earth 5.1.2，`ne_10m_admin_0_boundary_lines_maritime_indicator_chn`（中国视角的海上界线示意），
  原文件 SHA-256：`6d8649e20b41a944937cbca983052c99c74662e681e7551c3936aff40cbfc17b`。
- 许可同上（公有领域）。
- 加工：只留几何，坐标保留两位小数。

## 注意

这两份数据都没有送审，没有审图号。工作台的地图是示意图，只用来看资源域分布，不是标准地图。
在中国境内**公开展示**带国界的地图，按《地图管理条例》要用标准地图或者送审。
要把这张图用在对外公开的页面上（官网、宣传材料），先换成标准地图服务的底图，或者送审。
