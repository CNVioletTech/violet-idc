# Violet IDC Community Edition

[中文](./README.md)

Violet IDC (Violet IDC Business Management System; Chinese: 紫薇 IDC 业务管理系统, formerly known as Smart Cloud) is a self-hosted cloud business and billing system built for IDC operators and cloud service providers selling cloud servers, bare-metal servers, SSL certificates, and related services. It covers product catalogs, pricing, orders, invoicing, renewals, support tickets, and automated provisioning, delivered as a single self-contained executable (with the web console, storefront website, built-in shop templates, and i18n assets embedded via `go:embed`).

> **Important Notices**
>
> 1. **Brand Name & Logo Exclusion**: The names "紫薇", "紫薇科技", "VioletTech", "紫薇 IDC 业务管理系统", "Violet IDC", and their official logos belong to 临沂市紫薇网络科技有限公司 (these names are currently unregistered trademarks; the project owner reserves all rights to them as trade names and brand names) and are **not** licensed under AGPL-3.0 with the source code. Modified builds or redistributed derivatives must not use these names or official logos to pass off as official releases. See [TRADEMARK.md](./TRADEMARK.md) (Chinese).
> 2. **Commercial Plugins Excluded**: Official paid plugins, closed-source modules, and official commercial themes are **not** part of this open-source repository and are not licensed under AGPL-3.0.

## Live Demo

| Entry | URL |
| --- | --- |
| Storefront & customer console | https://smart.niandongyun.com/ |
| Admin console | https://smart.niandongyun.com/console/e/basyza |
| Admin username / password | `admin` / `admin123456` |

- Demo data is reset every day at 04:00 (UTC+8).
- The admin account's password and profile cannot be changed.
- The demo runs the **Commercial Edition**; some features are not available in the Community Edition. See [EDITIONS.md](./EDITIONS.md) (Chinese) for the authoritative list.

## Screenshots

Taken from the live demo above (Commercial Edition 2.5.0.1; the UI is in Chinese).

| Storefront home | Product configurator (guests can configure and add to cart) |
| --- | --- |
| ![Storefront home](./screenshots/storefront-home.png) | ![Product configurator](./screenshots/storefront-shop.png) |
| **Customer console overview** | **Customer billing center** |
| ![Customer console overview](./screenshots/client-dashboard.png) | ![Customer billing center](./screenshots/client-billing.png) |
| **Admin dashboard** | **Customer management** |
| ![Admin dashboard](./screenshots/admin-dashboard.png) | ![Customer management](./screenshots/admin-tenants.png) |
| **Plugin management** | **Site settings** |
| ![Plugin management](./screenshots/admin-plugins.png) | ![Site settings](./screenshots/admin-site-settings.png) |

## Repository & Release Model

- **Primary Repository (GitHub)**: https://github.com/CNVioletTech/violet-idc
- **Mirror Repository (Gitee)**: https://gitee.com/CNVioletTech/violet-idc
- **Official Website**: https://www.violettech.cn/
- **Prebuilt Releases**: https://github.com/CNVioletTech/violet-idc/releases (also available on the official product page: https://www.violettech.cn/products/smart)
- **Developer Documentation**:
  - User Manual: https://www.violettech.cn/docs/smart-community-manual/
  - Installation Guide: https://www.violettech.cn/docs/smart-community-install/
  - Open API Documentation: https://www.violettech.cn/docs/smart-community-api/

This repository is published as periodic snapshots exported from the internal repository without internal commit history. Feature releases in the Community Edition trail the Commercial Edition by **2 feature versions**, while Commercial-only modules are never backported. Critical security vulnerabilities are an exception and receive direct security patch releases for the Community Edition. See [EDITIONS.md](./EDITIONS.md) (Chinese) for details.

## Community Edition Scope

- **Catalog & Billing**: Products, specifications, pricing plans, orders, invoices, renewals, and coupons
- **Accounts & Operations**: Tenants, users, role-based access control (RBAC), support tickets, and announcements
- **Storefront & Console**: Server-rendered storefront website, new web console rewritten on Vue Vben Admin 5, guest ordering flow, and built-in shop templates
- **Payments & Notifications**: Alipay, Epay, and offline payments; email, SMS, and webhook notifications; built-in platform captcha
- **Provisioning & Remote Console**: Proxmox VE (direct), PVE Cloud, HTTP provisioning driver, manual provisioning, and proxied noVNC remote console
- **Extensibility**: Plugin marketplace, third-party WASM plugins (powered by wazero), and out-of-process external plugins via signed HTTP contract

Commercial-only capabilities (upstream reselling integrations, data migration, affiliate/reseller distribution, channel codes, memberships, referrals, KYC real-name verification, e-invoicing, contracts, risk control, analytics, OEM webhooks, commercial multi-tenant limits) and the feature backport schedule are documented in [EDITIONS.md](./EDITIONS.md).

## Licensing & Online Updates

- **No Activation Required for Open-Source Features**: All open-source capabilities in the Community Edition work without license activation.
- **Free Community Key for Online Updates**: The Community Edition retains a license verification mechanism strictly for online updates and unlocking purchased official plugins. A free community license key can be requested on the official website (bound to 1 domain, unlimited hosts, self-service domain rebinding at https://www.violettech.cn/console/store/me/community).
- **Official Paid Plugins**: Official prebuilt Community Edition binaries include pre-bundled proprietary plugins that can be unlocked individually via signed licenses purchased on the plugin marketplace. Self-compiled binaries built from this repository contain only open-source code.

## Versioning & Packaging

Versions follow a four-segment scheme: `Generation.Feature.Minor.Patch`. The initial open-source Community Edition release is `2.5.0.0`.

- UI version badge: `<version> 社区版` (for example, `2.5.0.0 社区版`)
- Package naming: `smart-community-<version>` for Community Edition (for example, `smart-community-2.5.0.0`); `smart-pro-<version>` for Commercial Edition (for example, `smart-pro-2.5.0.0`)

## Technology Stack

| Layer | Technologies |
| --- | --- |
| Backend | Go 1.25+, CloudWeGo Hertz (HTTP), custom ORM on `pgx/v5` |
| Database | PostgreSQL 14+ (PostgreSQL 16 recommended; PostgreSQL only, MySQL is not supported) |
| Cache & Queue | In-memory cache by default (no external queue required); Redis 7 and NATS 2.10 optional |
| Plugin Runtime | wazero (WASM plugins), signed HTTP contract (external plugins) |
| Web Console | Vue 3, TypeScript, Vue Vben Admin 5 (5.7.0), Element Plus, Vite, Pinia, Tailwind CSS, Apache ECharts, noVNC |
| Packaging | Single Go binary embedding the web console, storefront, shop templates, and i18n bundles via `go:embed` |

## Quick Start

> Note: The internal codename and executable binary name remain `smart`. Release packages are still named `smart-community-<version>` / `smart-pro-<version>`, and CLI commands use `smart` (for example, `./smart migrate`).

### Option 1: Official Single-Binary Deployment (Recommended)

Requirements: Linux x86_64 server, PostgreSQL 14+, and Nginx for reverse proxy and TLS termination.

1. Download and extract `smart-community-<version>` from https://github.com/CNVioletTech/violet-idc/releases (also available on the official product page: https://www.violettech.cn/products/smart). The archive contains the `smart` executable and a `smart.conf` template.
2. Edit `smart.conf` to configure `APP_DATABASE_URL`, `APP_SERVER_PORT` (e.g. `8848`), and optionally `APP_LICENSE_DOMAIN` if you intend to use online updates. Validate the configuration file:

```bash
./smart envcheck smart.conf
```

3. Start the server:

```bash
./smart -c ./smart.conf
```

On first start against an empty database, the binary automatically runs migrations, seeds permissions and the initial super-admin account, and writes the generated credentials and admin entry code to both stdout and `install-info.txt`.

4. Place Nginx in front with HTTPS and WebSocket upgrade headers (required for live notifications and the noVNC console). Using `https://cloud.example.com` as an example domain:

| Entrypoint | Example URL | Audience |
| --- | --- | --- |
| Storefront | `https://cloud.example.com/` | Public website, catalog, and help center |
| Customer Console | `https://cloud.example.com/console/` | Customer ordering, billing, tickets, and instances |
| Admin Console | `https://cloud.example.com/console/e/<entry-code>` | Operators and administrators (requests without the entry code return 404) |

Useful CLI subcommands:

```bash
./smart --version             # Print build version
./smart initdb                # Prepare PostgreSQL database, user, and schema permissions
./smart migrate               # Run database schema migrations
./smart backup --keep 30      # Back up PostgreSQL database (keep latest 30)
./smart admin reset-password  # Reset administrator password
```

### Option 2: Build from Source

Build requirements: Go 1.25+, Node.js 22.18+ (or 24), pnpm 10+, and PostgreSQL 14+.

Repository layout:

| Directory | Contents |
| --- | --- |
| `backend/` | Go backend (source of the single executable) |
| `console/` | Web console (Vue Vben Admin 5 workspace; the app lives in `console/apps/web-ele`) |
| repository root | This README, licenses, `Makefile` |

```bash
# One command: build the console, copy it into the Go embed directory, build backend/smart
make

# Or step by step:
cd console && pnpm install && pnpm run build:ele && cd ..
cp -r console/apps/web-ele/dist/. backend/internal/webassets/console/
cd backend && go build -o smart . && ./smart --version   # prints "社区版" (Community Edition)

# Configure the local environment and start (inside backend/)
cp .env.example .env
# Optional: start local PostgreSQL / Redis / NATS via Docker Compose
docker compose up -d
./smart
```

Source from this repository always builds the Community Edition (the internal codename and executable name remain `smart`); no extra build flags are needed. Official paid plugins are not included.

## Documentation

Project policies and reference documents are maintained primarily in Chinese:

- [EDITIONS.md](./EDITIONS.md) — Community vs. Commercial edition matrix, backport rules, and versioning
- [CONTRIBUTING.md](./CONTRIBUTING.md) — Contribution guidelines and development workflow
- [CLA.md](./CLA.md) — Individual Contributor License Agreement (required for PRs)
- [SECURITY.md](./SECURITY.md) — Vulnerability disclosure and security patch policy
- [TRADEMARK.md](./TRADEMARK.md) — Rules for Violet IDC brand names and logos
- [NOTICE](./NOTICE) — Copyright notices and third-party open-source attributions
- [LICENSE](./LICENSE) — Full text of GNU AGPL-3.0

## License & Commercial Licensing

The source code in this repository is licensed under the **GNU Affero General Public License v3.0 (AGPL-3.0)**. See [LICENSE](./LICENSE) for the full terms.

Under AGPL-3.0, if you modify this software and make it available to users over a network, you must make the complete corresponding source code of your modified version available to those users under AGPL-3.0. You must also preserve third-party attributions listed in [NOTICE](./NOTICE) and respect the branding restrictions in [TRADEMARK.md](./TRADEMARK.md).

If you require a commercial license (without AGPL-3.0 copyleft obligations), Commercial Edition features, or official paid plugins, see the Plugin Marketplace (https://www.violettech.cn/plugins) and Commercial Edition overview (https://www.violettech.cn/products/smart), or contact contact@violettech.cn.

## Community & Security

- Issues & Feature Requests: https://github.com/CNVioletTech/violet-idc/issues
- Community Discussion: QQ Group `801338965` (please use GitHub Issues for bug reports and feature requests)
- Security Reports: Do **not** file public issues. Follow [SECURITY.md](./SECURITY.md) and email `contact@violettech.cn`.

---

Copyright © 2025–2026 临沂市紫薇网络科技有限公司.
