# 星池 · StarPool

[运营与对账手册](deploy/STARPOOL.md) · [星池](https://starpool.vip/)

> 本仓库从 [SupplyGate](https://github.com/hlaym129-stack/supplygate) 分支开发，基于 [Sub2API](https://github.com/Wei-Shaw/sub2api) 的服务授权、调度与用量结算平台。

<div align="center">

[![Go](https://img.shields.io/badge/Go-1.26.2+-00ADD8.svg)](https://golang.org/)
[![Vue](https://img.shields.io/badge/Vue-3.4+-4FC08D.svg)](https://vuejs.org/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-15+-336791.svg)](https://www.postgresql.org/)
[![Redis](https://img.shields.io/badge/Redis-7+-DC382D.svg)](https://redis.io/)
[![Docker](https://img.shields.io/badge/Docker-Ready-2496ED.svg)](https://www.docker.com/)
[![License](https://img.shields.io/badge/License-LGPL_v3-blue.svg)](LICENSE)

**星池支持个人身份绑定、专用 API 接入、统一定价和按月对账。**

</div>

## 从接入到结算

1. 用户可在「录入账号 / API」绑定本人身份。OAuth 通过网站应用和 HTTPS 回调完成。个人身份连接只用于验证，支持重新验证和断开。
2. 用户在「API 接入」选择已核准的地址并授权专用服务密钥，可声明 1 至 50 个模型。系统只检测第一个，单独记录实际检测的模型。
3. 通过检测的 API 默认进入候选池。管理员可以设置直接入调度池，或在「供号池管理」选择一批资源统一切换。分组无效或账号状态发生冲突时整批回滚。
4. 管理员在「统一结算单价」设置规则，用户在账号列表查看当前价格。月结采用用量产生时记录的金额与倍率。配置读取失败时用量进入待核算状态，需要管理员核对价格后再补算。
5. 更新 API 授权保留原有调度状态和分组，设置过截止时间的资源必须明确新的期限。用户可撤回授权，历史用量仍保留。

| 普通用户入口 | 用途 |
| --- | --- |
| `/supplier/dashboard` | 实时监控和平台负载 |
| `/supplier/accounts` | 候选池、调度池、续期和撤回授权 |
| `/supplier/tasks` | 录入任务、审核状态与退回修改 |
| `/supplier/usage` | 跑量结算与明细 |
| `/supplier/settlements` | 结算单 |
| `/tickets` | 工单 |

## 管理员入口

| 路径 | 用途 |
| --- | --- |
| `/admin/dashboard` | 运营概览、接入流程、待审核资源和月度账单 |
| `/admin/provider-usage` | 按资源归属查询用户跑量，展开账号、模型和请求明细 |
| `/admin/suppliers` | 管理供号池、统一单价与网站身份连接 |
| `/keys` | 为分组创建管理员调用密钥，配置额度和有效期 |
| `/admin/supplier-settlements` | 按用户和月份生成草稿、确认账单、登记线下付款 |
| `/admin/platform-stats` | 原有平台统计，包含平台自营资源 |

## 上线配置

- 公网必须使用 HTTPS。反向代理应覆盖客户端传入的 `X-Forwarded-Proto`，向应用传递实际协议，并限制后端只接受可信代理连接。在 `server.trusted_proxies` 或 `SERVER_TRUSTED_PROXIES` 配置应用实际看到的代理 IP 或 CIDR。直连回环地址可用于本机开发。
- 设置并备份固定的 `TOTP_ENCRYPTION_KEY`。新安装可用 `openssl rand -hex 32` 生成。已有部署应沿用原值。新授权使用独立派生的密钥加密。没有持久化加密配置时，服务拒绝保存新授权。不要把配置、密钥或数据库备份提交到 Git。
- 每个服务商单独登记网站应用及完整的 HTTPS 回调地址。在「OAuth 连接」保存配置可即时生效。使用服务器环境变量时，重建应用容器后生效。未开通的平台会显示「未启用」。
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
curl -sSL https://raw.githubusercontent.com/nanashiwang/supplygate/main/deploy/docker-deploy.sh | bash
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
- 普通用户可以维护自己的授权并查询结算记录。原有供给资料的审核限制继续有效。
- 管理员统一管理分组和供给单价。网关只接受管理员拥有的调用密钥，按用户和平台隔离供给分组。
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
