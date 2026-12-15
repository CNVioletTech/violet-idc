# 云计费系统架构设计文档

> 版本: v1.0
> 日期: 2026-03-30
> 状态: 设计阶段

---

## 目录

1. [系统概述](#1-系统概述)
2. [领域模型](#2-领域模型)
3. [实体关系](#3-实体关系)
4. [计费模型](#4-计费模型)
5. [核心业务流程](#5-核心业务流程)
6. [API 模块设计](#6-api-模块设计)
7. [参考对比](#7-参考对比)

---

## 1. 系统概述

### 1.1 系统定位

本系统为统一云计费平台，覆盖以下业务形态：

| 业务类型 | 典型产品 | 计费特点 |
|---------|---------|---------|
| **容器云** | K8s 集群、容器实例、Serverless | 按用量（CPU/内存/秒）、弹性伸缩 |
| **CDN** | 加速域名、流量包 | 按带宽峰值/流量计量、预购流量包 |
| **传统服务** | VPS、独立服务器、虚拟主机 | 周期订阅（月/季/年）、固定规格 |

### 1.2 设计目标

- **多业务统一**: 用一套领域模型和计费引擎支撑容器云、CDN、传统托管等不同业务线
- **灵活定价**: 支持阶梯定价、按量计费、固定周期订阅、一次性购买等多种计价策略
- **资源抽象**: 通过「云资源模型 + 资源域 + 资源池」三层架构，统一管理异构资源的分配与回收
- **财务完整**: 覆盖支付、退款、充值、提现、佣金分成、转账、兑换七大交易类型
- **可扩展**: 新增产品线只需配置商品目录和计价规则，无需修改核心引擎

### 1.3 技术栈

- **后端框架**: Go (Hertz + Kitex)
- **数据库**: PostgreSQL（主库）+ Redis（缓存/限流/分布式锁）
- **消息队列**: NATS/Kafka（异步计费、账单生成）
- **定时任务**: 自研调度器或集成 Asynq
- **支付网关**: 对接支付宝、微信支付、Stripe 等

### 1.4 系统边界

```
┌─────────────────────────────────────────────────────────┐
│                      前端 / API 网关                      │
├──────────┬──────────┬──────────┬──────────┬──────────────┤
│  商品目录  │  订购服务  │  计费引擎  │  财务中心  │  资源管理    │
│  模块     │  模块     │  模块     │  模块     │  模块       │
├──────────┴──────────┴──────────┴──────────┴──────────────┤
│                    领域事件总线 (Event Bus)                 │
├──────────┬──────────┬──────────┬──────────┬──────────────┤
│ 容器云适配 │ CDN 适配  │ VPS 适配  │ 裸金属适配 │ 第三方适配    │
│ (Adapter) │(Adapter) │(Adapter) │(Adapter) │ (Adapter)   │
└──────────┴──────────┴──────────┴──────────┴──────────────┘
```

---

## 2. 领域模型

### Domain 1 — 租户 (Tenant)

复用现有用户体系，扩展计费相关属性。

| 实体 | 表名 | 说明 |
|------|------|------|
| 租户 | `tenants` | 扩展自 `users`，增加计费档案（信用等级、账期、税务信息等） |

```
tenants
├── id                  BIGINT PK
├── user_id             BIGINT FK → users.id (关联已有用户)
├── company_name        VARCHAR         -- 企业名称（可选）
├── credit_level        SMALLINT        -- 信用等级
├── billing_cycle_day   SMALLINT        -- 账单日 (1-28)
├── tax_id              VARCHAR         -- 税号
├── currency            VARCHAR(3)      -- 默认币种 (CNY/USD)
├── status              VARCHAR         -- active/suspended/closed
├── metadata            JSONB           -- 扩展字段
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP
```

### Domain 2 — 商品目录 (Product Catalog)

定义可售卖的云资源类型、产品分类、具体商品及其规格选项。

| 实体 | 表名 | 说明 |
|------|------|------|
| 云资源类型 | `cloud_resource_types` | 底层资源抽象（compute/network/storage/cdn 等） |
| 产品分类 | `product_categories` | 商品的树形分类（容器云 > 容器实例 > GPU 实例） |
| 商品 | `products` | 可售卖的产品单元，关联资源类型 |
| 规格模板 | `spec_templates` | 商品可配置的规格维度（CPU型号、内存大小等） |
| 规格选项 | `spec_options` | 规格模板下的具体可选值（2核/4核/8核） |

```
cloud_resource_types
├── id                  BIGINT PK
├── code                VARCHAR UNIQUE  -- compute, network, storage, cdn, ip, domain
├── name                VARCHAR
├── description         TEXT
├── provisioner_type    VARCHAR         -- 资源开通适配器类型
└── metadata            JSONB

product_categories
├── id                  BIGINT PK
├── parent_id           BIGINT FK → self -- 树形结构
├── name                VARCHAR
├── slug                VARCHAR UNIQUE
├── sort_order          INT
└── status              VARCHAR         -- active/hidden

products
├── id                  BIGINT PK
├── category_id         BIGINT FK → product_categories.id
├── resource_type_id    BIGINT FK → cloud_resource_types.id
├── code                VARCHAR UNIQUE  -- 商品编码
├── name                VARCHAR
├── description         TEXT
├── billing_type        VARCHAR         -- prepaid/postpaid/one_time
├── billing_cycle       VARCHAR         -- monthly/quarterly/yearly/hourly/none
├── setup_fee           DECIMAL(16,4)   -- 开通费（可选）
├── trial_days          INT DEFAULT 0   -- 试用天数
├── auto_renew_default  BOOLEAN         -- 默认自动续费
├── status              VARCHAR         -- active/discontinued/hidden
├── metadata            JSONB
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

spec_templates
├── id                  BIGINT PK
├── product_id          BIGINT FK → products.id
├── code                VARCHAR         -- cpu, memory, bandwidth, disk_size, disk_type ...
├── name                VARCHAR         -- 显示名
├── data_type           VARCHAR         -- int/float/enum/bool
├── unit                VARCHAR         -- 核/GB/Mbps/个
├── required            BOOLEAN
├── sort_order          INT
└── metadata            JSONB           -- 校验规则等

spec_options
├── id                  BIGINT PK
├── template_id         BIGINT FK → spec_templates.id
├── value               VARCHAR         -- "2", "4", "8"
├── label               VARCHAR         -- "2核", "4核"
├── sort_order          INT
├── status              VARCHAR
└── metadata            JSONB           -- 额外限制条件
```

### Domain 3 — 计价 (Pricing)

将规格组合映射到价格。支持阶梯计价和多种定价策略。

| 实体 | 表名 | 说明 |
|------|------|------|
| 计价方案 | `pricing_plans` | 计价规则的集合（基础规则），关联商品 |
| 计价项 | `pricing_items` | 方案内的单个计价维度（CPU单价、带宽单价等） |
| 计价阶梯 | `pricing_tiers` | 阶梯定价明细（用量 0-100: X 元，100-500: Y 元） |

```
pricing_plans
├── id                  BIGINT PK
├── product_id          BIGINT FK → products.id
├── name                VARCHAR         -- "标准计价"/"促销计价"
├── pricing_model       VARCHAR         -- fixed/tiered/volume/staircase
├── currency            VARCHAR(3)      -- CNY/USD
├── cycle_unit          VARCHAR         -- hour/day/month/year/one_time
├── priority            INT             -- 优先级（多方案时选择）
├── effective_from      TIMESTAMP
├── effective_to        TIMESTAMP       -- NULL 表示永久
├── status              VARCHAR         -- active/inactive
├── metadata            JSONB
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

pricing_items
├── id                  BIGINT PK
├── plan_id             BIGINT FK → pricing_plans.id
├── spec_template_id    BIGINT FK → spec_templates.id  -- 关联的规格维度
├── price_type          VARCHAR         -- adjustable(可调)/fixed(固定)
├── base_price          DECIMAL(16,6)   -- 基础单价
├── unit                VARCHAR         -- 计价单位: 元/核/月, 元/GB/小时
├── min_quantity        DECIMAL         -- 最小数量
├── max_quantity        DECIMAL         -- 最大数量
├── free_quota          DECIMAL         -- 免费额度
├── sort_order          INT
└── metadata            JSONB

pricing_tiers
├── id                  BIGINT PK
├── pricing_item_id     BIGINT FK → pricing_items.id
├── tier_start          DECIMAL(16,4)   -- 阶梯起始值（含）
├── tier_end            DECIMAL(16,4)   -- 阶梯结束值（不含，NULL=无上限）
├── unit_price          DECIMAL(16,6)   -- 此阶梯的单价
├── flat_fee            DECIMAL(16,4)   -- 固定费用（阶梯固定模式下使用）
└── sort_order          INT
```

### Domain 4 — 资源 (Resource)

管理云资源运行的位置、容量池和具体实例。

| 实体 | 表名 | 说明 |
|------|------|------|
| 资源域 | `resource_domains` | 云资源运行的区域/数据中心 |
| 资源池 | `resource_pools` | 资源域内按类型划分的容量池 |
| 资源实例 | `resource_instances` | 具体的资源个体（预创建或动态分配） |

```
resource_domains
├── id                  BIGINT PK
├── code                VARCHAR UNIQUE  -- cn-east-1, us-west-2
├── name                VARCHAR         -- "华东一区"
├── provider            VARCHAR         -- self/aws/aliyun/custom
├── location            VARCHAR         -- 物理位置描述
├── status              VARCHAR         -- active/maintenance/retired
├── capabilities        JSONB           -- 支持的资源类型列表
├── endpoint            VARCHAR         -- 资源管理 API 地址
└── metadata            JSONB

resource_pools
├── id                  BIGINT PK
├── domain_id           BIGINT FK → resource_domains.id
├── resource_type_id    BIGINT FK → cloud_resource_types.id
├── name                VARCHAR
├── total_capacity      JSONB           -- {"cpu": 1024, "memory_gb": 4096, "ips": 256}
├── used_capacity       JSONB           -- 已使用量（定期同步）
├── allocation_mode     VARCHAR         -- pre_allocated/dynamic/hybrid
├── available_specs     JSONB           -- 此池支持的规格选项
├── over_commit_ratio   DECIMAL(4,2)    -- 超售比（容器云场景）
├── status              VARCHAR
└── metadata            JSONB

resource_instances
├── id                  BIGINT PK
├── pool_id             BIGINT FK → resource_pools.id
├── service_instance_id BIGINT FK → service_instances.id (可为 NULL)
├── resource_type_id    BIGINT FK → cloud_resource_types.id
├── identifier          VARCHAR         -- 资源唯一标识（IP地址/UUID/序列号）
├── specs               JSONB           -- {"cpu": 4, "memory_gb": 8, "disk_gb": 100}
├── allocation_status   VARCHAR         -- available/allocated/reserved/recycling/error
├── allocated_at        TIMESTAMP
├── released_at         TIMESTAMP
├── expires_at          TIMESTAMP
├── provider_ref        VARCHAR         -- 上游资源 ID（对接第三方时）
└── metadata            JSONB
```

### Domain 5 — 产品能力 / 服务实例 (Service Instance)

租户购买后产生的服务实例，是计费的核心载体。

| 实体 | 表名 | 说明 |
|------|------|------|
| 服务实例 | `service_instances` | 租户拥有的产品能力实体 |
| 服务实例配置 | `service_instance_configs` | 实例的当前规格配置快照 |

```
service_instances
├── id                  BIGINT PK
├── tenant_id           BIGINT FK → tenants.id
├── product_id          BIGINT FK → products.id
├── domain_id           BIGINT FK → resource_domains.id
├── name                VARCHAR         -- 用户自定义名称
├── status              VARCHAR         -- pending/active/suspended/expired/terminated
├── billing_status      VARCHAR         -- normal/overdue/grace_period/cancelled
├── billing_type        VARCHAR         -- prepaid/postpaid
├── current_cycle_start TIMESTAMP       -- 当前计费周期起始
├── current_cycle_end   TIMESTAMP       -- 当前计费周期结束
├── next_billing_date   DATE            -- 下次账单日
├── auto_renew          BOOLEAN
├── suspended_at        TIMESTAMP
├── terminated_at       TIMESTAMP
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

service_instance_configs
├── id                  BIGINT PK
├── service_instance_id BIGINT FK → service_instances.id
├── spec_template_id    BIGINT FK → spec_templates.id
├── spec_option_id      BIGINT FK → spec_options.id (可 NULL)
├── current_value       VARCHAR         -- 当前配置值
├── pending_value       VARCHAR         -- 待生效值（降配下周期生效）
├── effective_at        TIMESTAMP       -- 变更生效时间
└── updated_at          TIMESTAMP
```

### Domain 6 — 财务 (Financial)

完整的财务交易体系，覆盖资产账户、订单、账单、支付、退款。

| 实体 | 表名 | 说明 |
|------|------|------|
| 资产账户 | `asset_accounts` | 租户的余额/信用额度/虚拟货币账户 |
| 资产交易流水 | `asset_transactions` | 账户变动明细 |
| 订单 | `orders` | 购买/续费/升配产生的订单 |
| 订单项 | `order_items` | 订单明细行 |
| 账单 | `invoices` | 周期性账单 / 按量账单 |
| 账单项 | `invoice_items` | 账单明细 |
| 支付记录 | `payments` | 支付流水 |
| 退款记录 | `refunds` | 退款流水 |
| 计价快照 | `pricing_snapshots` | 购买时刻的计价规则副本 |

```
asset_accounts
├── id                  BIGINT PK
├── tenant_id           BIGINT FK → tenants.id
├── account_type        VARCHAR         -- cash_balance/credit/points/bandwidth_quota/gift_balance
├── currency            VARCHAR(3)      -- CNY/USD/POINTS
├── balance             DECIMAL(16,4)   -- 当前余额
├── frozen_amount       DECIMAL(16,4)   -- 冻结金额
├── credit_limit        DECIMAL(16,4)   -- 信用额度（信用账户用）
├── priority            INT             -- 扣费优先级（赠送余额 > 充值余额 > 信用）
├── status              VARCHAR
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

asset_transactions
├── id                  BIGINT PK
├── account_id          BIGINT FK → asset_accounts.id
├── transaction_type    VARCHAR         -- recharge/deduction/refund/withdraw/commission/transfer_in/transfer_out/exchange/freeze/unfreeze
├── amount              DECIMAL(16,4)   -- 正数表示入账，负数表示出账
├── balance_before      DECIMAL(16,4)
├── balance_after       DECIMAL(16,4)
├── ref_type            VARCHAR         -- order/invoice/payment/refund/manual
├── ref_id              BIGINT          -- 关联单据 ID
├── description         VARCHAR
├── operator_id         BIGINT          -- 操作人（手动调账时）
├── created_at          TIMESTAMP
└── metadata            JSONB

orders
├── id                  BIGINT PK
├── order_no            VARCHAR UNIQUE  -- 订单编号
├── tenant_id           BIGINT FK → tenants.id
├── order_type          VARCHAR         -- new_purchase/renewal/upgrade/downgrade/addon
├── status              VARCHAR         -- pending_payment/paid/cancelled/expired/refunded
├── currency            VARCHAR(3)
├── subtotal            DECIMAL(16,4)   -- 小计
├── discount_amount     DECIMAL(16,4)   -- 优惠金额
├── tax_amount          DECIMAL(16,4)   -- 税额
├── total_amount        DECIMAL(16,4)   -- 应付总额
├── paid_amount         DECIMAL(16,4)   -- 已付金额
├── coupon_id           BIGINT FK → coupons.id (可 NULL)
├── notes               TEXT
├── expires_at          TIMESTAMP       -- 订单过期时间（未支付自动取消）
├── paid_at             TIMESTAMP
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

order_items
├── id                  BIGINT PK
├── order_id            BIGINT FK → orders.id
├── service_instance_id BIGINT FK → service_instances.id (可 NULL，新购时后填)
├── product_id          BIGINT FK → products.id
├── domain_id           BIGINT FK → resource_domains.id
├── description         VARCHAR
├── specs_snapshot      JSONB           -- 下单时的规格快照
├── quantity            DECIMAL(10,2)
├── unit_price          DECIMAL(16,6)
├── subtotal            DECIMAL(16,4)
├── billing_cycle       VARCHAR         -- 计费周期
├── cycle_count         INT             -- 周期数量
├── pricing_snapshot_id BIGINT FK → pricing_snapshots.id
└── metadata            JSONB

invoices
├── id                  BIGINT PK
├── invoice_no          VARCHAR UNIQUE
├── tenant_id           BIGINT FK → tenants.id
├── invoice_type        VARCHAR         -- subscription/usage/one_time
├── status              VARCHAR         -- draft/pending/paid/overdue/void/write_off
├── currency            VARCHAR(3)
├── subtotal            DECIMAL(16,4)
├── tax_amount          DECIMAL(16,4)
├── total_amount        DECIMAL(16,4)
├── paid_amount         DECIMAL(16,4)
├── billing_period_start DATE
├── billing_period_end   DATE
├── due_date            DATE            -- 应付日期
├── paid_at             TIMESTAMP
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

invoice_items
├── id                  BIGINT PK
├── invoice_id          BIGINT FK → invoices.id
├── service_instance_id BIGINT FK → service_instances.id
├── description         VARCHAR
├── quantity            DECIMAL(16,4)
├── unit_price          DECIMAL(16,6)
├── amount              DECIMAL(16,4)
├── usage_record_id     BIGINT          -- 关联用量记录（按量计费时）
└── metadata            JSONB

payments
├── id                  BIGINT PK
├── payment_no          VARCHAR UNIQUE
├── tenant_id           BIGINT FK → tenants.id
├── ref_type            VARCHAR         -- order/invoice/recharge
├── ref_id              BIGINT          -- 关联的订单或账单 ID
├── payment_method      VARCHAR         -- alipay/wechat/stripe/balance/credit
├── gateway             VARCHAR         -- 支付网关标识
├── gateway_tx_id       VARCHAR         -- 网关交易号
├── currency            VARCHAR(3)
├── amount              DECIMAL(16,4)
├── status              VARCHAR         -- pending/success/failed/cancelled
├── paid_at             TIMESTAMP
├── callback_data       JSONB           -- 支付回调原始数据
├── created_at          TIMESTAMP
└── updated_at          TIMESTAMP

refunds
├── id                  BIGINT PK
├── refund_no           VARCHAR UNIQUE
├── payment_id          BIGINT FK → payments.id  -- 原支付记录
├── tenant_id           BIGINT FK → tenants.id
├── reason              VARCHAR
├── amount              DECIMAL(16,4)
├── status              VARCHAR         -- pending/processing/success/failed
├── gateway_refund_id   VARCHAR
├── refund_to           VARCHAR         -- original_method/balance
├── processed_at        TIMESTAMP
├── created_at          TIMESTAMP
└── metadata            JSONB

pricing_snapshots
├── id                  BIGINT PK
├── service_instance_id BIGINT FK → service_instances.id
├── plan_id             BIGINT FK → pricing_plans.id
├── snapshot_data       JSONB           -- 购买时完整计价规则副本
├── effective_from      TIMESTAMP
├── effective_to        TIMESTAMP       -- 变配/续费时结束
├── created_at          TIMESTAMP
└── version             INT             -- 版本号（变配递增）
```

### Domain 7 — 营销 (Marketing)

| 实体 | 表名 | 说明 |
|------|------|------|
| 优惠券模板 | `coupon_templates` | 优惠券规则定义 |
| 优惠券 | `coupons` | 发放给租户的优惠券实例 |

```
coupon_templates
├── id                  BIGINT PK
├── name                VARCHAR
├── type                VARCHAR         -- percent_off/amount_off/fixed_price
├── value               DECIMAL(16,4)   -- 折扣值
├── min_order_amount    DECIMAL(16,4)   -- 满减门槛
├── applicable_products JSONB           -- 适用商品 ID 列表 (NULL=全部)
├── applicable_categories JSONB         -- 适用分类
├── max_uses            INT             -- 总发放上限
├── max_uses_per_tenant INT             -- 每租户上限
├── valid_days          INT             -- 领取后有效天数
├── effective_from      TIMESTAMP
├── effective_to        TIMESTAMP
├── status              VARCHAR
└── created_at          TIMESTAMP

coupons
├── id                  BIGINT PK
├── template_id         BIGINT FK → coupon_templates.id
├── tenant_id           BIGINT FK → tenants.id
├── code                VARCHAR UNIQUE
├── status              VARCHAR         -- available/used/expired/revoked
├── used_order_id       BIGINT FK → orders.id (可 NULL)
├── expires_at          TIMESTAMP
├── used_at             TIMESTAMP
└── created_at          TIMESTAMP
```

### Domain 8 — 用量 (Usage)

| 实体 | 表名 | 说明 |
|------|------|------|
| 用量记录 | `usage_records` | 按量计费的原始用量数据 |

```
usage_records
├── id                  BIGINT PK
├── service_instance_id BIGINT FK → service_instances.id
├── resource_instance_id BIGINT FK → resource_instances.id (可 NULL)
├── metric_code         VARCHAR         -- cpu_hours, bandwidth_gb, requests, storage_gb_hours
├── quantity            DECIMAL(20,6)
├── unit                VARCHAR
├── period_start        TIMESTAMP       -- 用量统计周期起
├── period_end          TIMESTAMP       -- 用量统计周期止
├── source              VARCHAR         -- metering_api/cron_sync/manual
├── aggregation_type    VARCHAR         -- sum/max/avg/p95
├── raw_data            JSONB           -- 原始采集数据（可选）
├── billed              BOOLEAN DEFAULT FALSE  -- 是否已出账
├── invoice_item_id     BIGINT          -- 出账后关联
├── created_at          TIMESTAMP
└── metadata            JSONB
```

---

## 3. 实体关系

### 3.1 全局关系图

```
                          ┌──────────┐
                          │  tenant  │
                          └────┬─────┘
                               │ owns
            ┌──────────────────┼──────────────────────┐
            │                  │                      │
    ┌───────▼────────┐  ┌─────▼──────┐    ┌──────────▼──────────┐
    │ asset_accounts │  │   orders   │    │ service_instances   │
    └───────┬────────┘  └─────┬──────┘    └──┬────────┬────────┘
            │                 │              │        │
    ┌───────▼──────────┐ ┌───▼──────┐  ┌────▼────┐ ┌─▼──────────────────┐
    │asset_transactions│ │order_items│  │configs  │ │pricing_snapshots   │
    └──────────────────┘ └───┬──────┘  └─────────┘ └────────────────────┘
                             │                          │
                        ┌────▼────┐              ┌──────▼────────┐
                        │products │              │ pricing_plans │
                        └──┬──┬───┘              └──────┬────────┘
                           │  │                         │
              ┌────────────┘  └────────────┐    ┌───────▼────────┐
    ┌─────────▼──────────┐ ┌───────────────▼┐  │ pricing_items  │
    │product_categories  │ │spec_templates  │  └───────┬────────┘
    └────────────────────┘ └───────┬────────┘          │
                                   │           ┌───────▼────────┐
                           ┌───────▼────────┐  │ pricing_tiers  │
                           │ spec_options   │  └────────────────┘
                           └────────────────┘

    ┌─────────────────┐    ┌────────────────┐   ┌──────────────────┐
    │resource_domains │───▶│resource_pools  │──▶│resource_instances│
    └─────────────────┘    └────────────────┘   └──────────────────┘
         ▲                                              │
         │              allocated to                    │
         └──────── service_instances ◄──────────────────┘

    ┌──────────┐      ┌──────────────┐      ┌──────────┐
    │ invoices │─────▶│invoice_items │◄─────│usage_    │
    └────┬─────┘      └──────────────┘      │records   │
         │                                  └──────────┘
    ┌────▼─────┐      ┌──────────────┐
    │ payments │─────▶│   refunds    │
    └──────────┘      └──────────────┘
```

### 3.2 核心关系说明

| 关系 | 说明 |
|------|------|
| tenant → service_instances | 1:N，租户拥有多个服务实例（产品能力） |
| tenant → asset_accounts | 1:N，一个租户可有多种资产账户（现金余额、赠送余额、积分等） |
| tenant → orders | 1:N，租户的所有订单 |
| product → spec_templates → spec_options | 商品定义其可选规格维度和每个维度的可选值 |
| product → pricing_plans → pricing_items → pricing_tiers | 商品通过计价方案定义价格，计价项对应规格维度，阶梯实现梯度定价 |
| service_instance → pricing_snapshot | 1:N（版本化），购买和每次变配都产生新快照 |
| service_instance → resource_instances | 1:N，一个服务实例可绑定多个底层资源 |
| service_instance → usage_records | 1:N，按量计费场景的用量流水 |
| resource_domain → resource_pools → resource_instances | 三层资源管理层级 |
| order → payments | 1:N，一个订单可能有多次支付尝试 |
| payment → refunds | 1:N，一笔支付可部分退款多次 |
| invoice → invoice_items | 1:N，账单由多个明细行组成 |

---

## 4. 计费模型

### 4.1 计费类型总览

| 计费类型 | 英文标识 | 适用场景 | 扣费时机 | 典型产品 |
|---------|---------|---------|---------|---------|
| **预付费-周期** | `prepaid_recurring` | 固定周期订阅 | 购买/续费时预付 | VPS、独立服务器 |
| **预付费-一次性** | `prepaid_one_time` | 一次性购买 | 购买时一次付清 | SSL证书、域名注册、流量包 |
| **后付费-按量** | `postpaid_metered` | 弹性用量 | 出账后扣费 | 容器云 CPU/内存、CDN 流量、对象存储 |
| **后付费-周期** | `postpaid_recurring` | 先用后付 | 账期结算 | 带宽月结、API 调用 |
| **混合模式** | `hybrid` | 基础包 + 超量 | 基础预付 + 超量后付 | CDN (基础带宽包 + 超量按 GB 计费) |

### 4.2 预付费-周期订阅 (Prepaid Recurring)

**适用产品**: VPS、独立服务器、固定规格容器集群

**计费逻辑**:
1. 用户选定商品 + 规格 + 计费周期（月/季/年）
2. 系统按 `pricing_plan` 计算总价
3. 生成订单 → 支付 → 开通服务实例
4. 到期前提醒 → 自动续费（扣余额）或手动续费
5. 逾期进入宽限期 → 暂停 → 终止回收

**价格计算公式**:
```
总价 = Σ(pricing_item.base_price × spec_value × cycle_count) + setup_fee - discount
```

**周期折扣规则**:
```
月付: 1.0x
季付: 0.95x (95折)
半年付: 0.90x
年付: 0.85x
两年付: 0.80x
三年付: 0.75x
```

### 4.3 预付费-一次性 (Prepaid One-Time)

**适用产品**: 域名注册、SSL 证书、CDN 流量包

**计费逻辑**:
1. 选定商品和规格 → 固定价格
2. 支付后交付，不产生后续费用
3. 流量包类：购买后下发虚拟配额到 `asset_accounts`，使用时按量扣减

### 4.4 后付费-按量 (Postpaid Metered)

**适用产品**: 容器实例 CPU/内存时间、CDN 流量、对象存储用量

**计费逻辑**:
1. 服务实例开通，状态 active
2. 云资源适配器定期上报 `usage_records`（通常每小时/每5分钟）
3. 计费引擎按 `pricing_items` + `pricing_tiers` 计算费用
4. 费用有两种处理方式:
   - **实时扣费**: 直接从 `asset_accounts` 扣减（优先扣赠送余额 → 充值余额 → 信用额度）
   - **出账扣费**: 累计到 `invoices`，在账单日统一扣费/收款

**阶梯计价示例 (CDN 流量)**:
```
0 - 10 TB:     0.20 元/GB
10 - 50 TB:    0.18 元/GB
50 - 100 TB:   0.15 元/GB
100 TB+:       0.12 元/GB
```

**虚拟配额场景 (带宽)**:
```
产品能力 → 获取云资源实时配额消耗 → 定价（金额或虚拟配额如带宽）
→ 扣减资产账户（按优先级，将第一个可用账户余额转换为配额）
```

### 4.5 后付费-周期 (Postpaid Recurring)

**适用产品**: 带宽包月结、API 调用月结

**计费逻辑**:
1. 账单日到达
2. 汇总本周期所有 `usage_records`
3. 按计价规则定价
4. 生成 `invoice` → 自动从 `asset_accounts` 扣费
5. 扣费失败 → 记入应付账单 → 通知付款 → 逾期处理

### 4.6 混合模式 (Hybrid)

**适用产品**: CDN 基础带宽包 + 超量计费

**计费逻辑**:
1. 预付费部分：购买基础包（如 100Mbps 带宽），按月/年周期付费
2. 超量部分：实际使用超出基础包的部分，按 `postpaid_metered` 模式计费
3. 通过 `pricing_items.free_quota` 设置基础包免费额度

### 4.7 欠费处理流程

```
正常 → 欠费 → 宽限期(3天) → 服务暂停 → 保留期(7天) → 资源回收 → 终止
  │              │               │               │              │
  │         发送提醒邮件     限制写操作      数据快照保留    永久删除
  │                          保留读操作
  │
  └── 任意阶段充值/付款 → 恢复正常
```

---

## 5. 核心业务流程

### 5.1 新购流程

```
租户 ──► 选择商品 + 资源域 + 规格配置
              │
              ▼
        计价引擎计算价格
        ┌─ 匹配 pricing_plan
        ├─ 遍历 pricing_items
        ├─ 应用 pricing_tiers (阶梯)
        └─ 应用优惠券折扣
              │
              ▼
        创建 service_instance (status=pending)
        创建 pricing_snapshot (快照计价规则)
              │
              ▼
        创建 order + order_items
              │
              ▼
        租户支付 (支付网关/余额)
              │
              ├── 支付失败 → 订单超时取消 → 清理 service_instance
              │
              ▼ 支付成功
        payment 记录入库
        order.status → paid
              │
              ▼
        资源编排引擎:
        ┌─ 从 resource_pool 分配 resource_instance
        ├─ 调用 provisioner 开通资源
        └─ 绑定 resource_instance → service_instance
              │
              ▼
        service_instance.status → active
        设置 next_billing_date (周期计费)
              │
              ▼
        发送开通成功通知
```

### 5.2 续费流程

```
        ┌────────────────────────────┐
        │  定时任务: 扫描即将到期实例    │
        │  (到期前 7/3/1 天发送提醒)    │
        └──────────────┬─────────────┘
                       │
        ┌──────────────▼─────────────┐
        │   到期日 / 手动续费触发       │
        └──────────────┬─────────────┘
                       │
            ┌──────────▼──────────┐
            │   auto_renew=true?  │
            ├── YES ──────────────┤
            │                     │
            ▼                     ▼
    自动续费流程              手动续费流程
    ┌───────────┐          ┌───────────┐
    │按 pricing  │          │租户选择续费│
    │snapshot    │          │周期和支付  │
    │计算续费金额 │          │方式       │
    └─────┬─────┘          └─────┬─────┘
          │                      │
          ▼                      ▼
    按优先级扣减              创建续费订单
    asset_accounts            (order_type=renewal)
          │                      │
    ┌─────▼─────┐                ▼
    │ 余额充足?  │           支付流程
    ├─ YES ─────┤               │
    │      ┌────▼────┐     ┌────▼────┐
    │      │生成扣费  │     │支付成功? │
    │      │流水     │     ├─ YES ───┤
    │      └────┬────┘     │    ┌────▼────┐
    │           │          │    │更新账单  │
    │           ▼          │    └────┬────┘
    │      更新计费周期     │         │
    │      延长到期日       │         ▼
    │                      │    更新计费周期
    │                      │
    ├─ NO ──────┤          ├─ NO ────┤
    │      生成应付账单     │    订单保留
    │      发送欠费通知     │    进入宽限期
    └───────────┘          └─────────┘
```

### 5.3 升配/降配流程

#### 升配 (Upgrade)

```
租户 ──► 选择新规格 (更高配置)
              │
              ▼
        计算价差:
        ┌─ 新规格剩余周期总价 (按 pricing_plan)
        ├─ 减去: 旧规格剩余周期已付金额 (按比例折算)
        └─ 差额 = 需补缴金额
              │
              ▼
        差额 > 0: 创建升配订单 (order_type=upgrade)
              │
              ▼
        支付差额 (立即支付)
              │
              ▼ 支付成功
        ┌─ 立即修改 service_instance_configs.current_value
        ├─ 创建新 pricing_snapshot
        ├─ 更新 resource_instance 规格
        ├─ 调用 provisioner 执行实际扩容
        └─ 更新 next_billing_date 的续费金额为新价格
              │
              ▼
        升配完成，立即生效
```

#### 降配 (Downgrade)

```
租户 ──► 选择新规格 (更低配置)
              │
              ▼
        校验: 当前资源使用量是否允许降配
        (如: 已用磁盘 80GB 不能降到 50GB)
              │
              ▼
        不退差价，变更下周期生效:
        ┌─ service_instance_configs.pending_value = 新值
        ├─ service_instance_configs.effective_at = 下个计费周期起始
        └─ 创建新 pricing_snapshot (effective_from = 下周期)
              │
              ▼
        下个账单日:
        ┌─ 应用 pending_value → current_value
        ├─ 调用 provisioner 执行缩容
        └─ 按新价格计费
```

### 5.4 退款流程

```
租户 ──► 发起退款申请
              │
              ▼
        退款资格校验:
        ┌─ 服务是否在试用期内 (全额退款)
        ├─ 是否在退款保障期内
        ├─ 已使用时长 / 总时长
        └─ 是否存在违规使用
              │
              ▼
        计算退款金额:
        ┌─ 试用期: 全额退款
        ├─ 正常退款: 已付金额 - 已消费金额 - 手续费
        └─ 优惠券抵扣部分不退
              │
              ▼
        创建 refund 记录 (status=pending)
              │
              ▼
        ┌─ 审核 (金额 > 阈值需人工审核)
        └─ 小额自动审核通过
              │
              ▼
        退款执行:
        ├─ refund_to = original_method → 调用支付网关退款
        └─ refund_to = balance → 退到 asset_account
              │
              ▼
        服务实例处理:
        ├─ 全额退款 → service_instance.status = terminated → 回收资源
        └─ 部分退款 → 保持服务 (降低规格场景)
              │
              ▼
        退款通知租户
```

### 5.5 按量计费实时扣费流程

```
┌──────────────────────────────────────────────┐
│            云资源适配器 (Adapter)               │
│  容器云 / CDN / 对象存储 → 用量数据上报          │
└───────────────────────┬──────────────────────┘
                        │ 定时采集 (每5分钟/每小时)
                        ▼
              ┌─────────────────┐
              │  Metering API   │
              │  写入 usage_    │
              │  records        │
              └────────┬────────┘
                       │
                       ▼
              ┌─────────────────┐
              │   计费引擎       │
              │ ┌─ 查询 pricing │
              │ │  snapshot     │
              │ ├─ 匹配 pricing │
              │ │  tiers        │
              │ └─ 计算本次费用  │
              └────────┬────────┘
                       │
            ┌──────────▼──────────┐
            │  扣费策略 (按优先级)   │
            │                     │
            │  1. gift_balance    │
            │     (赠送余额)       │
            │  2. cash_balance    │
            │     (充值余额)       │
            │  3. credit          │
            │     (信用额度)       │
            └──────────┬──────────┘
                       │
          ┌────────────▼────────────┐
          │    扣费成功?             │
          ├── YES                   │
          │   记录 asset_transaction│
          │   usage_record.billed   │
          │   = true                │
          │                         │
          ├── NO (余额不足)          │
          │   进入欠费流程           │
          └─────────────────────────┘
```

### 5.6 充值流程

```
租户 ──► 选择充值金额 + 支付方式
              │
              ▼
        创建充值订单 (ref_type=recharge)
              │
              ▼
        调用支付网关:
        ├─ 支付宝/微信 → 生成支付链接/二维码
        ├─ Stripe → 创建 PaymentIntent
        └─ 银行转账 → 生成付款码
              │
              ▼
        支付回调:
        ├─ 验证签名
        ├─ 校验金额
        └─ 创建 payment 记录
              │
              ▼
        入账 asset_account:
        ├─ account_type = cash_balance
        ├─ balance += amount
        └─ 记录 asset_transaction
              │
              ▼
        充值成功通知
```

### 5.7 七大交易类型汇总

| 交易类型 | 流向 | transaction_type | 说明 |
|---------|------|-----------------|------|
| **支付** | 支付网关 → payment 记录 | `deduction` | 订单/账单付款 |
| **退款** | payment 记录 → 支付网关退款 | `refund` | 原路退回或退到余额 |
| **充值** | 支付方式 → 支付网关 → asset_account | `recharge` | 余额充值 |
| **提现** | asset_account → 支付网关 → 银行卡 | `withdraw` | 余额提现（佣金场景） |
| **佣金** | payment 记录 → 分销者 asset_account | `commission` | 分销/推荐佣金 |
| **转账** | asset_account A → asset_account B | `transfer_in/out` | 账户间转移 |
| **兑换** | asset_account/现金 → 另一种 asset_account | `exchange` | 积分兑换余额等 |

---

## 6. API 模块设计

### 6.1 模块总览

```
/api/v1/
├── tenants/            # 租户管理
├── catalog/            # 商品目录
├── pricing/            # 计价管理
├── resources/          # 资源管理
├── services/           # 服务实例（产品能力）
├── orders/             # 订单管理
├── invoices/           # 账单管理
├── payments/           # 支付管理
├── accounts/           # 资产账户
├── usage/              # 用量管理
├── coupons/            # 优惠券
└── admin/              # 管理后台
```

### 6.2 租户模块 (Tenant Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/tenants/profile` | 获取当前租户计费档案 |
| PUT | `/api/v1/tenants/profile` | 更新计费档案（币种/账期等） |
| GET | `/api/v1/tenants/dashboard` | 计费仪表盘（余额/消费/待付） |
| GET | `/api/v1/tenants/billing-summary` | 费用汇总概览 |

### 6.3 商品目录模块 (Catalog Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/catalog/categories` | 获取产品分类树 |
| GET | `/api/v1/catalog/categories/:id/products` | 获取分类下商品列表 |
| GET | `/api/v1/catalog/products` | 商品列表（支持筛选） |
| GET | `/api/v1/catalog/products/:id` | 商品详情（含规格模板和选项） |
| GET | `/api/v1/catalog/products/:id/specs` | 获取商品可配置规格 |
| GET | `/api/v1/catalog/products/:id/domains` | 获取商品可用资源域 |
| POST | `/api/v1/catalog/products/:id/price-preview` | 规格选配后预览价格 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/admin/catalog/resource-types` | 创建云资源类型 |
| PUT | `/api/v1/admin/catalog/resource-types/:id` | 更新云资源类型 |
| CRUD | `/api/v1/admin/catalog/categories` | 产品分类管理 |
| CRUD | `/api/v1/admin/catalog/products` | 商品管理 |
| CRUD | `/api/v1/admin/catalog/products/:id/spec-templates` | 规格模板管理 |
| CRUD | `/api/v1/admin/catalog/products/:id/spec-options` | 规格选项管理 |

### 6.4 计价模块 (Pricing Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/pricing/calculate` | 计算价格（给定商品+规格+周期） |
| POST | `/api/v1/pricing/upgrade-preview` | 升配价差预览 |
| POST | `/api/v1/pricing/downgrade-preview` | 降配预览（下周期新价格） |
| POST | `/api/v1/pricing/renewal-preview` | 续费价格预览 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| CRUD | `/api/v1/admin/pricing/plans` | 计价方案管理 |
| CRUD | `/api/v1/admin/pricing/plans/:id/items` | 计价项管理 |
| CRUD | `/api/v1/admin/pricing/items/:id/tiers` | 阶梯定价管理 |
| GET | `/api/v1/admin/pricing/plans/:id/simulate` | 计价方案模拟测试 |

### 6.5 资源管理模块 (Resource Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/resources/domains` | 可用资源域列表 |
| GET | `/api/v1/resources/domains/:id/availability` | 资源域可用规格和库存 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| CRUD | `/api/v1/admin/resources/domains` | 资源域管理 |
| CRUD | `/api/v1/admin/resources/pools` | 资源池管理 |
| GET | `/api/v1/admin/resources/pools/:id/capacity` | 资源池容量详情 |
| GET | `/api/v1/admin/resources/pools/:id/instances` | 资源池下实例列表 |
| CRUD | `/api/v1/admin/resources/instances` | 资源实例管理 |
| POST | `/api/v1/admin/resources/instances/batch-import` | 批量导入资源实例（裸金属/IP） |
| POST | `/api/v1/admin/resources/instances/:id/recycle` | 回收资源实例 |

### 6.6 服务实例模块 (Service Instance)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/services` | 我的服务实例列表 |
| GET | `/api/v1/services/:id` | 服务实例详情（含配置、状态） |
| GET | `/api/v1/services/:id/configs` | 当前规格配置 |
| POST | `/api/v1/services/:id/upgrade` | 升配操作 |
| POST | `/api/v1/services/:id/downgrade` | 降配操作 |
| POST | `/api/v1/services/:id/renew` | 手动续费 |
| PUT | `/api/v1/services/:id/auto-renew` | 开启/关闭自动续费 |
| POST | `/api/v1/services/:id/cancel` | 取消服务（申请退款） |
| GET | `/api/v1/services/:id/usage` | 查看用量统计 |
| GET | `/api/v1/services/:id/billing-history` | 计费历史 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/admin/services` | 全部服务实例（支持按租户/状态筛选） |
| POST | `/api/v1/admin/services/:id/suspend` | 手动暂停服务 |
| POST | `/api/v1/admin/services/:id/unsuspend` | 手动恢复服务 |
| POST | `/api/v1/admin/services/:id/terminate` | 强制终止 |
| PUT | `/api/v1/admin/services/:id/configs` | 管理员直接修改配置 |

### 6.7 订单模块 (Order Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/orders` | 创建订单（新购/续费/升配） |
| GET | `/api/v1/orders` | 我的订单列表 |
| GET | `/api/v1/orders/:id` | 订单详情 |
| POST | `/api/v1/orders/:id/cancel` | 取消未付款订单 |
| POST | `/api/v1/orders/:id/pay` | 发起支付 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/admin/orders` | 全部订单列表（筛选/导出） |
| GET | `/api/v1/admin/orders/statistics` | 订单统计 |
| POST | `/api/v1/admin/orders/:id/mark-paid` | 手动标记已付（线下转账） |

### 6.8 账单模块 (Invoice Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/invoices` | 我的账单列表 |
| GET | `/api/v1/invoices/:id` | 账单详情（含明细行） |
| POST | `/api/v1/invoices/:id/pay` | 支付账单 |
| GET | `/api/v1/invoices/:id/pdf` | 下载账单 PDF |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/admin/invoices` | 全部账单 |
| POST | `/api/v1/admin/invoices/generate` | 手动触发生成账单 |
| POST | `/api/v1/admin/invoices/:id/void` | 作废账单 |
| POST | `/api/v1/admin/invoices/:id/write-off` | 核销坏账 |

### 6.9 支付模块 (Payment Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/payments` | 支付记录列表 |
| GET | `/api/v1/payments/:id` | 支付详情 |
| POST | `/api/v1/payments/callback/:gateway` | 支付回调（各网关） |
| POST | `/api/v1/refunds` | 申请退款 |
| GET | `/api/v1/refunds` | 退款记录列表 |
| GET | `/api/v1/refunds/:id` | 退款详情 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/admin/payments` | 全部支付记录 |
| GET | `/api/v1/admin/refunds` | 全部退款记录 |
| POST | `/api/v1/admin/refunds/:id/approve` | 审核通过退款 |
| POST | `/api/v1/admin/refunds/:id/reject` | 驳回退款 |
| POST | `/api/v1/admin/refunds/:id/execute` | 执行退款 |

### 6.10 资产账户模块 (Account Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/accounts` | 我的资产账户列表（余额/积分等） |
| GET | `/api/v1/accounts/:id/transactions` | 账户流水明细 |
| POST | `/api/v1/accounts/recharge` | 充值 |
| POST | `/api/v1/accounts/withdraw` | 提现申请 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/admin/accounts` | 全部账户 |
| POST | `/api/v1/admin/accounts/:id/adjust` | 手动调账（加款/扣款） |
| POST | `/api/v1/admin/accounts/transfer` | 管理员发起转账 |
| GET | `/api/v1/admin/accounts/statistics` | 资金统计 |

### 6.11 用量模块 (Usage Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/usage/summary` | 用量概览（按服务实例聚合） |
| GET | `/api/v1/usage/details` | 用量明细（支持时间范围/指标筛选） |

**内部接口 (供适配器调用):**

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/internal/usage/report` | 上报用量数据（批量） |
| POST | `/api/internal/usage/query` | 查询实时用量（配额计算） |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/admin/usage/records` | 全部用量记录 |
| POST | `/api/v1/admin/usage/recalculate` | 重新计算用量费用 |

### 6.12 优惠券模块 (Coupon Service)

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/coupons` | 我的优惠券列表 |
| POST | `/api/v1/coupons/redeem` | 兑换优惠码 |
| POST | `/api/v1/coupons/validate` | 验证优惠券适用性 |

**管理端:**

| 方法 | 路径 | 说明 |
|------|------|------|
| CRUD | `/api/v1/admin/coupons/templates` | 优惠券模板管理 |
| POST | `/api/v1/admin/coupons/issue` | 发放优惠券（指定租户/批量） |
| POST | `/api/v1/admin/coupons/:id/revoke` | 撤销优惠券 |
| GET | `/api/v1/admin/coupons/statistics` | 优惠券使用统计 |

### 6.13 Webhook / 事件通知

系统内部领域事件和外部 Webhook 通知:

| 事件 | 触发时机 | 用途 |
|------|---------|------|
| `order.created` | 订单创建 | 通知/外部系统同步 |
| `order.paid` | 订单支付成功 | 触发资源开通 |
| `service.activated` | 服务开通完成 | 通知租户 |
| `service.suspended` | 服务暂停 | 通知租户 |
| `service.expiring` | 服务即将到期 | 续费提醒 |
| `invoice.generated` | 账单生成 | 通知租户 |
| `invoice.overdue` | 账单逾期 | 催缴通知 |
| `payment.success` | 支付成功 | 入账处理 |
| `payment.failed` | 支付失败 | 告警 |
| `refund.completed` | 退款完成 | 通知租户 |
| `usage.threshold` | 用量达到阈值 | 预警通知 |
| `account.low_balance` | 余额不足 | 充值提醒 |

---

## 7. 参考对比

### 7.1 WHMCS 借鉴

[WHMCS](https://www.whmcs.com/) 是传统主机/IDC 行业的标杆计费系统，本系统在以下方面参考了其设计:

| WHMCS 概念 | 本系统对应 | 借鉴点 | 改进点 |
|-----------|-----------|--------|--------|
| **Product/Services** | `products` + `service_instances` | 商品与服务实例分离的双层设计 | 增加了「云资源类型」抽象层，不与具体产品硬绑 |
| **Product Groups** | `product_categories` | 树形分类 | 支持无限级嵌套，WHMCS 仅一级 |
| **Configurable Options** | `spec_templates` + `spec_options` | 规格可配置化，不硬编码 | 增加数据类型约束和校验规则 |
| **Pricing** | `pricing_plans` + `pricing_items` | 多币种定价，周期折扣 | 增加阶梯定价(tiers)，WHMCS 仅固定单价 |
| **Invoices** | `invoices` | 周期性自动出账 | 增加按量计费出账，WHMCS 仅周期订阅 |
| **Module (Provisioning)** | 资源适配器 (Adapter) | 模块化对接后端 | 从同步调用改为事件驱动+异步编排 |
| **Credit Balance** | `asset_accounts` | 预充值余额 | 支持多类型账户、优先级扣费、兑换/转账 |
| **Promotions** | `coupon_templates` + `coupons` | 优惠码机制 | 增加使用范围限制（商品/分类级别） |
| **Auto Recalculate** | 升配价差计算 | 变配补差 | 增加降配下周期生效逻辑 |

**WHMCS 的局限性 (本系统解决的问题)**:
- WHMCS 不支持按量计费（metered billing），只有固定周期订阅
- WHMCS 无资源域/资源池概念，无法做多区域容量管理
- WHMCS 的模块系统是同步 PHP 调用，扩展性差
- WHMCS 无阶梯定价，大客户无法享受阶梯优惠
- WHMCS 的财务模型简单，不支持多账户类型和优先级扣费

### 7.2 公有云借鉴

参考了阿里云、AWS、腾讯云等公有云的计费体系:

| 公有云实践 | 本系统对应 | 借鉴点 |
|-----------|-----------|--------|
| **阿里云 - 资源包** | `asset_accounts` (bandwidth_quota等) | 预购资源包抵扣按量费用 |
| **阿里云 - 计费项** | `pricing_items` | 将规格维度拆分为独立计价项 |
| **AWS - Pay-as-you-go** | `postpaid_metered` 模型 | 按秒/小时计费，用多少付多少 |
| **AWS - Reserved Instances** | `prepaid_recurring` + 长周期折扣 | 预留实例降低单价 |
| **AWS - Savings Plans** | 混合模式 (hybrid) | 承诺消费量享受折扣 |
| **腾讯云 - 账户体系** | `asset_accounts` 多类型 | 现金账户/赠送账户/代金券分开管理，扣费有优先级 |
| **腾讯云 - 欠费策略** | 欠费处理流程 | 宽限期 → 暂停 → 保留期 → 回收的分级策略 |
| **通用 - 阶梯定价** | `pricing_tiers` | 用量越大单价越低 |
| **通用 - 计价快照** | `pricing_snapshots` | 购买时锁定价格，后续调价不影响已购实例 |
| **通用 - 多资源域** | `resource_domains` | 多区域/多数据中心统一管理 |

### 7.3 设计取舍

| 决策 | 选择 | 理由 |
|------|------|------|
| 计价规则存储 | 数据库 + 快照 | 灵活调整，购买时快照保证价格一致性 |
| 按量扣费方式 | 支持实时扣费和出账扣费两种 | 小额实时扣（体验好），大额出账扣（财务对账方便） |
| 降配不退费 | 下周期生效，不退差价 | 避免频繁退款套利，与主流云厂商一致 |
| 多账户优先级扣费 | gift → cash → credit | 赠送余额优先消耗，防止过期浪费，保护用户现金 |
| 资源分配方式 | 预分配 + 动态分配 混合 | 传统服务器预分配，容器云动态分配 |
| 订单 vs 账单 | 分离设计 | 订单是购买意向，账单是应收确认，职责不同 |

---

## 附录 A: 数据库索引建议

```sql
-- 高频查询索引
CREATE INDEX idx_service_instances_tenant_status ON service_instances(tenant_id, status);
CREATE INDEX idx_service_instances_next_billing ON service_instances(next_billing_date) WHERE status = 'active';
CREATE INDEX idx_orders_tenant_status ON orders(tenant_id, status);
CREATE INDEX idx_orders_created ON orders(created_at DESC);
CREATE INDEX idx_invoices_tenant_status ON invoices(tenant_id, status);
CREATE INDEX idx_invoices_due_date ON invoices(due_date) WHERE status IN ('pending', 'overdue');
CREATE INDEX idx_payments_ref ON payments(ref_type, ref_id);
CREATE INDEX idx_payments_gateway_tx ON payments(gateway_tx_id);
CREATE INDEX idx_asset_transactions_account ON asset_transactions(account_id, created_at DESC);
CREATE INDEX idx_usage_records_service ON usage_records(service_instance_id, period_start, billed);
CREATE INDEX idx_resource_instances_pool_status ON resource_instances(pool_id, allocation_status);
CREATE INDEX idx_coupons_tenant_status ON coupons(tenant_id, status);
```

## 附录 B: 定时任务清单

| 任务 | 调度周期 | 说明 |
|------|---------|------|
| `billing_cycle_check` | 每分钟 | 自动续费提前 24 小时扣费续期；没开自动续费的到期即置过期并停机 |
| `invoice_generation` | 每日 01:00 | 为按量/后付费服务生成周期账单 |
| `invoice_auto_pay` | 每日 02:00 | 自动扣费支付待付账单 |
| `overdue_check` | 每日 06:00 | 检查逾期账单，执行欠费处理 |
| `expiry_reminder` | 每日 09:00 | 发送服务到期提醒（7/3/1天） |
| `usage_aggregation` | 每小时 | 汇总小粒度用量记录为小时/天粒度 |
| `metered_billing` | 每小时 | 按量实时扣费（实时扣费模式） |
| `resource_sync` | 每5分钟 | 同步资源池容量和实例状态 |
| `order_timeout` | 每10分钟 | 超时未付款订单自动取消 |
| `coupon_expiry` | 每日 00:00 | 过期优惠券状态更新 |
| `low_balance_alert` | 每小时 | 余额不足预警通知 |
| `resource_recycle` | 每日 03:00 | 回收保留期已过的资源 |
