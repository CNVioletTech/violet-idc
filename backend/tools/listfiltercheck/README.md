# listfiltercheck

三个方向的字段丢失检查：

- **请求方向**：HTTP 请求里声明了的筛选字段，服务层到底有没有用上。
- **响应方向**：DTO 字段能不能真的从源结构（entity / repo view）拿到值。
- **写入方向**：HTTP 写请求 DTO 的字段，落库时会不会因为 entity 没有同名列、
  service 也没显式处理而被静默丢弃（运营填了看到「操作成功」，值却不存在）。

## 为什么需要它

`utils.Copy` 系列按**字段名**做泛型拷贝（`copy:"别名"` 标签可改名），配不上的字段
**静默留零值**，没有任何编译期或运行期信号。两个方向都被咬过：

- 请求方向：登录日志的 `userId` 筛选被忽略、`/admin/users` 的 `username/phone/email` 筛选失效
  —— 接口声明了筛选参数，实际返回全量数据。
- 响应方向：登录日志的 `ip/createTime/userId` 全空、优惠券 `coupon_type` 恒 0、
  组织列表整行零值、交易流水 `transaction_type` 恒 0 —— 接口返回了字段，值永远是零。

两类都只能靠人肉 curl 发现。这个工具把它们降级回可在 CI 拦截的错误。

## 判定规则

### 请求方向（`check.go`，纯 AST）

对 `biz/service/**`、`services/**` 里每个「参数类型来自 `biz/model/hertz/**`，且函数体内
构造了 `repo.XxxReq` 或调用了 `utils.Copy` 系列」的函数，逐个检查请求结构体的导出字段：

| 情况 | 结论 |
|------|------|
| 函数体里出现 `req.Field` 或 `req.GetField()` | 已消费 |
| `req` 被转交给同包函数，在那里被读到 | 已消费（递归跟进，最多 5 层） |
| 走 `utils.Copy[T](req)` 且 `T` 有同名字段（认 `copy:"别名"` 标签） | 已消费 |
| 以上都不满足 | **报错** |

### 响应方向（`resp.go`，`go/types` + `go/packages`）

找出所有「目标类型落在 `biz/model/hertz/**`」的 `utils.Copy/CopyInto/ArrCopy/ArrCopyPtr`
调用点。源类型基本都是推导出来的（代码里只写了目标类型），所以必须靠类型信息拿到 ——
这也是为什么这一半用 `go/packages` 而不是纯 AST。对目标 DTO 的每个参与拷贝的字段：

| 情况 | 结论 |
|------|------|
| 未导出，或打了 `copy:"-"` | 不参与拷贝，跳过 |
| 源结构里有同名字段（认双方的 `copy:"别名"` 标签） | 有来源 |
| 调用点所在函数、或它在同包里递归调用到的函数里出现了对该字段的赋值 | 已手工补齐 |
| 以上都不满足 | **报错**：该字段在接口返回里恒为零值 |

「手工补齐」认三种写法：`x.F = v`、复合字面量 `T{F: v}`、`&x.F`。所以显式 mapper
（`coupon_service/mapper.go`）和补齐 helper（`payment_service.fillTransactionTypes`、
`asset_service.fillAssetAccountInfos`）都不会被误报。

> 注意：**同名字段类型不兼容不属于这里的覆盖范围**，因为默认 copier 没开 `Skip`，
> 类型接不上会直接 panic（Hertz recovery 兜成 500），是响的信号而不是哑的。
> 这里只管「哑的那一半」：名字配不上 → 恒为零值。

### 写入方向（`write.go`，`go/types` + `go/packages`）

响应方向的镜像：找出所有「**目标类型落在 `biz/model/entity`、源类型落在 `biz/model/hertz/**`**」
的 `utils.Copy/CopyInto/ArrCopy/ArrCopyPtr` 调用点（即「把写请求拷进实体」）。
`CopyInto(existing, req)` 的实体类型是 `existing` 变量推导出来的，AST 看不到，
所以同样必须用类型信息。对写请求 DTO 的每个参与拷贝的字段：

| 情况 | 结论 |
|------|------|
| 未导出，或打了 `copy:"-"` | 不参与拷贝，跳过 |
| 目标 entity 有同名字段（认 `copy:"别名"` 标签） | 拷得进去，安全 |
| 调用点所在函数、或它在同包里递归调用到的函数里出现了 `req.X` / `req.GetX()` | 被显式读取，安全 |
| 整个 `req` 被传给追不进去的函数（跨包等） | 无法判定，保守跳过整个函数 |
| 以上都不满足 | **报错**：该字段填了会被静默丢弃 |

「被塞进 extra jsonb」的场景（如租户联系人、券的 code/description）天然被
「显式读取」这条覆盖 —— 要把字段写进 extra，必先 `req.GetX()` 读它，所以
`submit_real_name`（`extra["contact_name"]=req.ContactName`）、
`coupon_service`（`PatchExtra{Description: req.Description}`）都不会误报。
显式逐字段赋值的写入路径（`create_role`、`create_organization`）读了字段，也不报。

> 注意：只覆盖走 `utils.Copy` 系列的写入。整段用复合字面量 `entity.X{...}` 手写的
> （`usage_service`、`pricing_service` 就是），漏字段是「代码里看得见的空缺」而不是
> 「名字差一个字母就静默归零」，不在这里管。

## 用法

```bash
make lint-fields                    # 三个方向都跑；等价于 go run ./tools/listfiltercheck -v
go run ./tools/listfiltercheck -only resp    # 只跑响应方向（-only req / -only write 同理）
go test ./tools/listfiltercheck/    # CI 里的落地点：出现新问题就红
```

三张登记表，格式相同（`<key> | <理由>`）：

| 文件 | 方向 | key 格式 |
|------|------|----------|
| `allow.txt` | 请求 | `<pkg>.<ReqType>.<Field>` |
| `resp_allow.txt` | 响应 | `<dstpkg>.<DtoType>.<Field> <- <srcpkg>.<SrcType>` |
| `write_allow.txt` | 写入 | `<reqpkg>.<ReqType>.<Field> -> <entitypkg>.<Entity>` |

- 理由以 `TODO:` 开头 = 已知存量缺口，只提示不阻塞
  （请求方向首次接入记录了 43 条，响应方向 92 条，写入方向 3 条）
- 理由不以 `TODO:` 开头 = 判断过确认无需处理的永久豁免
- 条目不再命中（问题修好了）会报 stale，**必须删掉那一行**，防止登记表烂掉

`-baseline` 可以把当前所有新问题一次性写进对应登记表，只在首次接入时用。

## 局限（别高估它）

1. **只查「有没有被读 / 有没有来源」，不查「对不对」**。请求字段被读了但比较写反了、
   响应字段被赋值了但赋的是错的值，这类语义错误抓不到。
2. **响应方向只覆盖走泛型拷贝的调用点**（当前 61 个）。整个接口手写 mapper 的，
   漏掉一个字段不会被发现 —— 那种情况下漏字段至少是"代码里看得见的空缺"，
   而不是"名字差一个字母就静默归零"。
3. **响应方向的「已手工补齐」判定按调用链、不按字段实例**。同一个 DTO 类型的某个字段
   只要在调用链上任何地方被赋过值就算补齐，不区分补的是不是这一批数据。
   代价是漏报，好处是几乎不误报。
4. **请求对象被整体传给追不到的函数就放弃判定**。转交给同包函数会递归跟进去（最多 5 层），
   跨包调用、同名函数有歧义时才放弃，此时该函数整体不参与检查（当前仓库有 0 个这样的函数）。
5. **repo 请求在 helper 里构造**、或者筛选走了自定义 SQL 方法的，同样落在覆盖范围外。
6. **拷贝目标是嵌套结构体时只查顶层**。`DtoA{ Inner DtoB }` 里 `DtoB` 的字段配不上，
   这里不报（`pkg/copy` 会给 `DtoB` 单独建一个 copier，同样按名字配对）。
   运行期可以靠 `APP_DEBUG_COPY_DROP_WARN=1` 的 drop 告警补一层。
7. 往登记表加一行就能让检查通过 —— 这道防线依赖 code review 看那两个文件的 diff。

## 夹具

- `testdata/fakeroot/` —— 请求方向，纯 AST，不需要能编译。
- `testdata/respfixture/` —— 响应方向，是一个**独立的、能编译的 Go module**
  （`go/packages` 需要真实类型信息）。`testdata` 目录被 go 工具链忽略，
  不影响 `go build ./...`。
