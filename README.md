# 星池 · StarPool

[运营与对账手册](deploy/STARPOOL.md) · [星池](https://starpool.vip/)

> 基于 [Sub2API](https://github.com/Wei-Shaw/sub2api) 的服务授权、调度与用量结算平台。

<div align="center">

[![Go](https://img.shields.io/badge/Go-1.26.2+-00ADD8.svg)](https://golang.org/)
[![Vue](https://img.shields.io/badge/Vue-3.4+-4FC08D.svg)](https://vuejs.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-336791.svg)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7+-DC382D.svg)](https://redis.io/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED.svg)](https://www.docker.com/)
[![License](https://img.shields.io/badge/License-LGPL_v3-blue.svg)](LICENSE)

**普通用户提供服务账号或自有 API，管理员审核资源并创建调用 Key。**

</div>

## 项目定位

普通用户登录后进入供给工作台，可授权自己有权提供的服务，查看运行状态、用量与结算，也可以随时撤回授权。管理员负责资源审核、分组、调用密钥和调度。网关沿用 Sub2API 的订阅、并发、鉴权、用量记录和计费机制。

二进制、模块名和 systemd 路径沿用 `sub2api`，发布镜像和 Docker Compose 使用 SupplyGate。

## 账号授权入口

普通用户登录后进入「录入任务 → 录入账号 / API → 账号授权」。管理员在「资源审核 → OAuth 连接」核对各平台配置、回调地址、个人连接审核和用量。

| 平台 | 授权内容 | 调用范围 |
| --- | --- | --- |
| OpenAI | ChatGPT 身份，符合资格时可另行授权套餐用量 | 仅验证身份不会获得调用权限。套餐请求由本人发起 |
| Claude | 个人身份验证，或 Claude Platform 组织 API 计费 | 身份验证不授予调用权限。组织计费经授权和审核后仅供本人发起请求 |
| Gemini | 有权授权的 Google Cloud 项目 | 项目按所选模型、报价和期限提交供给审核 |

OpenAI 和 Claude 个人连接使用独立记录，无法绑定公共调用 Key，也不会产生供给结算。用户在「我的连接」查看审核结果、使用模型或断开。站点需在对应服务商登记网页应用，只有配置完成的入口才会发起授权。详见[运营说明](deploy/STARPOOL.md#账号授权与-api-接入)。

## 共享供给从录入到调用

1. 普通用户登录。第一次进入工作台时系统自动建立个人供给资料。注册关闭时，管理员可以先在用户管理中创建普通用户。
2. 在「录入任务」点击「录入账号 / API」。选择「账号授权」后在 Google 授权自己的 Gemini API 项目，或选择「API 接入」并填写专用 API Key。选择可调用模型、并发数、截止时间和结算报价。每个模型会发起一次验证请求，可能产生费用。
3. 管理员进入 `/admin/suppliers`，查看提供者、验证结果和价格。批准时，资源、分组和初始报价一起生效。管理员可以退回申请，由用户修改后重新提交。
4. 点击「创建调用 Key」，核对自动选中的用户和平台分组，设置密钥名称、额度和有效期。分组中的已批准资源共享调度。客户端只使用管理员生成的网关 Key。
5. 用户在账号池中撤回授权后，该资源停止接收新请求。历史用量和结算记录保留。同一分组有其他可用资源时，网关仍能调度它们。

| 普通用户入口 | 用途 |
| --- | --- |
| `/supplier/dashboard` | 实时监控和平台负载 |
| `/supplier/accounts` | 账号池、调价、撤回授权 |
| `/supplier/tasks` | 录入任务、审核状态与退回修改 |
| `/supplier/usage` | 跑量结算与明细 |
| `/supplier/settlements` | 结算单 |
| `/tickets` | 工单 |

## 管理员入口

| 路径 | 用途 |
| --- | --- |
| `/admin/dashboard` | 运营概览、接入流程、待审核资源和月度账单 |
| `/admin/provider-usage` | 按资源归属查询用户跑量，展开账号、模型和请求明细 |
| `/admin/suppliers` | 核对用户授权和报价，批准后进入订阅分组 |
| `/keys` | 为分组创建管理员调用密钥，配置额度和有效期 |
| `/admin/supplier-settlements` | 按用户和月份生成草稿、确认账单、登记线下付款 |
| `/admin/platform-stats` | 原有平台统计，包含平台自营资源 |

## 上线配置

- 公网必须使用 HTTPS。反向代理应覆盖客户端传入的 `X-Forwarded-Proto`，向应用传递实际协议，并限制后端只接受可信代理连接。在 `server.trusted_proxies` 或 `SERVER_TRUSTED_PROXIES` 配置应用实际看到的代理 IP 或 CIDR。直连回环地址可用于本机开发。
- 设置并备份固定的 `TOTP_ENCRYPTION_KEY`。新安装可用 `openssl rand -hex 32` 生成。已有部署应沿用原值。新授权使用独立派生的密钥加密。没有持久化加密配置时，服务拒绝保存新授权。不要把配置、密钥或数据库备份提交到 Git。
- Gemini 项目授权复用 Sub2API 的 AI Studio Web 客户端。应用启动时从已有站点地址生成 `/supplier/oauth/callback`。若已有可用 Web 客户端，沿用 `GEMINI_OAUTH_CLIENT_ID` 和 `GEMINI_OAUTH_CLIENT_SECRET`。在 Google 登记完整的回调地址，例如 `https://starpool.vip/supplier/oauth/callback`。未配置时页面标记未启用，用户仍可选择 API 接入。详见[授权范围与启用条件](deploy/STARPOOL.md#账号授权与-api-接入)。
- 「API 接入」支持 OpenAI、Anthropic 和 Gemini。请在服务商处签发可撤销、限制模型和预算的专用密钥。普通用户入口不接收个人登录密码、Cookie、会话或手动粘贴的 OAuth 令牌。
- API 接入可选择官方地址或运营方核准的兼容 HTTPS 地址。使用 `SUPPLYGATE_API_ENDPOINTS` 增加地址，多项用英文逗号隔开，例如 `openai=https://api.example.com/v1,anthropic=https://claude.example.com`。如已启用全局上游地址白名单，也要将核准域名列入其中。变更后重建应用容器。
- 升级前备份数据库和配置。旧版普通用户的调用 Key 会被网关拒绝，现有客户端需迁移到管理员创建的 Key。历史账号保留原有存储格式，需要迁移时由提供者撤回并重新授权。管理员的常规资源导出不包含用户提交的资源。

## 网关入口

客户端 API Key 推荐放在 `Authorization: Bearer <key>`，也兼容 `x-api-key`；Gemini 原生入口兼容 `x-goog-api-key`。

| 入口 | 说明 |
|------|------|
| `POST /v1/messages` | Claude Messages 兼容入口；OpenAI 分组会走 OpenAI 消息兼容链路 |
| `POST /v1/messages/count_tokens` | Claude token 计数 |
| `GET /v1/models` | 模型列表 |
| `GET /v1/usage` | 当前 API Key 用量 |
| `POST /v1/responses`、`POST /responses` | OpenAI Responses / Codex 兼容入口 |
| `GET /v1/responses`、`GET /responses` | OpenAI Responses WebSocket 入口 |
| `POST /backend-api/codex/responses` | Codex 客户端直连兼容入口 |
| `POST /v1/chat/completions`、`POST /chat/completions` | OpenAI Chat Completions 兼容入口 |
| `POST /v1/images/generations`、`POST /v1/images/edits` | OpenAI Images 兼容入口 |
| `/v1beta/models...` | Gemini 原生 API 兼容入口 |
| `/antigravity/v1/...`、`/antigravity/v1beta/...` | Antigravity 专用入口 |

通过 Nginx 反向代理并搭配 Codex CLI / 多账号粘性会话时，需要在 Nginx `http` 块中开启：

```nginx
underscores_in_headers on;
```

否则 Nginx 会丢弃 `session_id` 等带下划线的请求头，影响粘性会话。

## 技术栈

| 组件 | 技术 |
|------|------|
| 后端 | Go 1.26.2、Gin、Ent、Wire |
| 前端 | Vue 3.4、Vite 5、TypeScript、Pinia、TailwindCSS |
| 数据库 | PostgreSQL 15+（Docker Compose 默认 PostgreSQL 18） |
| 缓存/队列 | Redis 7+（Docker Compose 默认 Redis 8） |
| 部署 | Docker、Docker Compose、systemd、内嵌前端静态资源 |

## 快速启动

### 方式一：一键 Docker 部署

用于直接安装已发布的 SupplyGate 镜像和部署模板。

```bash
curl -sSL https://raw.githubusercontent.com/hlaym129-stack/supplygate/main/deploy/docker-deploy.sh | bash
docker compose up -d
docker compose logs -f supplygate
```

访问：`http://localhost:8080`

### 方式二：从本地源码 Docker 启动

这是运行当前改造版本最直接的方式。`docker-compose.dev.yml` 会从本仓库源码构建镜像，并自动启动 PostgreSQL、Redis 和应用。

```bash
cd deploy
cp .env.example .env

# 至少修改 POSTGRES_PASSWORD；生产环境还应固定 JWT_SECRET、TOTP_ENCRYPTION_KEY、ADMIN_PASSWORD
$EDITOR .env

docker compose -f docker-compose.dev.yml up --build -d
docker compose -f docker-compose.dev.yml logs -f supplygate
```

访问：`http://localhost:8080`

如果 `ADMIN_PASSWORD` 留空，首次自动初始化时会在容器日志中输出生成的管理员密码。

### 方式三：本地开发运行

先准备 PostgreSQL 和 Redis。可以使用本机服务，也可以只启动开发 Compose 里的数据库和缓存：

```bash
cd deploy
cp .env.example .env
$EDITOR .env
docker compose -f docker-compose.dev.yml up -d postgres redis
```

后端：

```bash
cd backend

# 可选：手动配置。也可以不创建 config.yaml，让首次启动进入 Web Setup。
cp ../deploy/config.example.yaml config.yaml
$EDITOR config.yaml

go run ./cmd/server
```

前端：

```bash
cd frontend
corepack enable
pnpm install
pnpm dev
```

开发访问：`http://localhost:3000`，Vite 默认代理到 `http://localhost:8080`。如需修改后端地址，可设置 `VITE_DEV_PROXY_TARGET`。

## 常用命令

```bash
# 构建后端与前端
make build

# 后端测试
cd backend && go test ./...

# 前端检查与测试
cd frontend
pnpm run lint:check
pnpm run typecheck
pnpm run test:run

# 构建内嵌前端的单二进制
pnpm --dir frontend run build
cd backend && CGO_ENABLED=0 go build -tags embed -trimpath -o bin/server ./cmd/server
```

## 目录结构

```text
backend/        Go 后端、Ent schema、迁移、网关与业务服务
frontend/       Vue 管理后台、普通用户供给工作台
deploy/         Docker Compose、systemd、示例配置和部署脚本
docs/           支付和后台集成相关文档
assets/         README 与合作方展示素材
tools/          辅助检查脚本
```

## 配置说明

配置文件默认查找顺序为：

1. `DATA_DIR/config.yaml`
2. `/app/data/config.yaml`
3. 当前工作目录下的 `config.yaml`
4. `./config/config.yaml`
5. `/etc/sub2api/config.yaml`

首次启动时，如果数据目录下没有 `config.yaml` 和 `.installed`，服务会进入安装向导；Docker 自动部署则通过 `AUTO_SETUP=true` 和环境变量生成配置。

关键配置项：

- `server`：监听地址、端口、CORS、h2c、请求体限制。
- `database` / `redis`：PostgreSQL 和 Redis 连接信息。
- `jwt.secret`：生产环境必须固定，避免重启后登录态失效。
- `totp.encryption_key`：生产环境必须固定，避免 2FA 密钥失效。
- `run_mode`：`standard` 启用完整 SaaS 计费与余额校验；`simple` 隐藏部分 SaaS 功能并跳过余额校验。
- `gateway`：上游超时、请求体限制、连接池隔离、Codex / Sora / WebSocket 等网关行为。
- `security.url_allowlist`：限制可访问的上游、定价和 CRS 同步地址。
- `pricing`：模型价格数据来源与本地兜底文件。

完整配置示例见 [`deploy/config.example.yaml`](deploy/config.example.yaml)，Docker 环境变量示例见 [`deploy/.env.example`](deploy/.env.example)。

## 从 Sub2API 的主要改造

- 增加 `supplier_profiles`、供应商账号归属、账号审核状态和供应商结算报价修订。
- 普通用户可以直接维护自己的授权、报价和结算记录。原有供给资料的审核限制继续有效。
- 管理员可集中审核资源与调价申请。网关只接受管理员拥有的调用密钥，按用户和平台隔离供给分组。
- 网关记录供应方归属、平台计费和供给结算金额。

## 贡献

欢迎提交 Issue 和 PR。提交前请确认：

- 不提交真实密钥、数据库配置、运行日志和本地数据。
- 后端改动至少运行相关 `go test`。
- 前端改动至少运行 `pnpm run lint:check`、`pnpm run typecheck` 和相关 Vitest。
- 涉及账号调度、计费、供应商审核、支付、权限的改动需要补充测试。

提交 PR 前请阅读并签署 [贡献者许可协议](CLA.md)。

## 联系

- 邮箱：hlaym129@gmail.com
- 微信群：扫码加入，或邮件联系拉你进群

<img src="assets/wechat-group-qr.jpeg" alt="微信群二维码" width="200">

## 致谢

本项目基于 [Wei-Shaw/sub2api](https://github.com/Wei-Shaw/sub2api) 改造，感谢原作者及所有贡献者。

## 许可证

[LGPL v3](LICENSE)
