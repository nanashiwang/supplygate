# 星池运营与对账手册

星池的普通用户提供自己有权授权的服务账号或 API，管理员审核后创建独立的网关 Key。请求调度、订阅与计费沿用 Sub2API。

## 共享供给从第一位用户到首次结算

1. 管理员在「用户管理」创建普通用户，或按运营需要开放注册。首次进入供给工作台会建立个人供给资料。普通用户不需要管理员权限。
2. 用户点击「录入账号 / API」，通过 OAuth 授权 Gemini API 项目，或用专用密钥连接 API。填写支持的模型、报价、并发和授权截止时间。每个模型的接入验证可能消耗额度。
3. 管理员打开「资源审核」，核对提供者、模型验证结果、报价、有效期与倍率。信息有误时退回并写明原因。批准时自动按供给方和平台绑定订阅分组，初始报价同时生效。待审核队列也包含申请修改和申请调价的账号。
4. 在批准结果中点「创建调用 Key」，核对分组，设置额度与有效期。客户端使用网关地址与该 Key。一个分组可以包含同一供给方的多项资源。用户撤回授权后，网关停止为该资源分配新请求，历史记录仍归原供给方。
5. 在「用户跑量」按用户名、邮箱或用户 ID 查找，点击「明细」核对命中的资源、模型、Key 编号、请求 ID 和用量。账号与模型按预估结算金额分别列前 10 名，请求记录可翻页。导出只含当前页。导出的用户资料和内部金额应按权限保管。
6. 选择上月或完整自然月，点击对应用户的「对账」。系统带入该用户和统计结束日期所属月。生成草稿后核对请求数、Token 和金额。草稿可以重新计算，已确认或已付款的账单不能重新生成。确认时可以填写调整金额和原因。确认后用户可以在「结算单」核对结果。
7. 线下完成付款后再点「登记付款」，录入实付金额、付款时间与流水号。登记不会发起转账。应付和实付不一致时需先核对，登记后整张账单视为已付款。未付款的错误账单可作废后重新生成，历史记录保留。

## 账号授权与 API 接入

### 普通用户

点击「录入任务 → 录入账号 / API → 账号授权」。每个平台独立显示配置状态。请在同一标签页完成服务商确认。站点未启用某个平台时，可照常选择「API 接入」。普通用户无需输入网站客户端密钥、会话 Cookie 或 OAuth 令牌。

- OpenAI 使用「使用 ChatGPT 继续」。仅验证身份时会显示「身份已验证」，星池只保留与此身份关联的摘要。若站点和账号都有套餐调用资格，用户可以单独同意使用套餐，授权后进入待审核状态。
- Claude 的「使用 Claude 继续」只验证个人身份，无需组织。若站点启用了「连接 Claude 组织」，有 API 计费资格的组织须由管理员或账单角色批准。个人订阅不能用于组织计费。
- 这两种连接在「我的连接」管理。管理员通过后，本人可选取服务商返回的模型、输入消息并逐次确认发送。星池记录成功请求次数和输入、输出 Token 数，不保存对话内容。个人连接不加入共享分组，不参与供给报价和结算。
- 选择「断开连接」会清除星池保存的凭据并保留历史统计。对已保存的模型授权，星池同时请求服务商撤销。如果未能确认，请到服务商的连接设置核对。已发出的请求仍可能计费。

### 共享供给

- 选择「账号授权 → Gemini」，填写资源名称、并发数和自己有权授权的 Google Cloud 项目 ID。确认使用范围后点击「前往 Google 授权」。请在原标签页完成确认。返回后核对项目和可用模型，填写报价并点击「验证并提交审核」。登录星池和授权项目是两个独立步骤，单纯登录不会授权调用模型。
- 选择「API 接入」，选择平台与官方或已核准的接口地址，填写有预算限制且可独立撤销的专用 API Key。OpenAI、Claude 和 Gemini 均可走这一入口。历史「服务账号」继续按原密钥工作，退回后重新录入会使用新入口。
- 可在账号池和录入任务中撤回，星池会删除已保存的授权、停止分配新请求并保留历史账单。若要同时移除 Google 端的连接，在[管理 Google 连接](https://myaccount.google.com/connections)中核对应用并撤销。退出录入或超时会使临时凭据失效，不会替你移除服务商端的连接。

### 运营方

打开 [资源审核 → OAuth 连接](https://starpool.vip/admin/suppliers?tab=oauth)。平台卡片显示网站回调地址，复制后在对应应用登记。「已配置」表示本地具备发起授权的条件，是否获准仍以服务商确认和真实回调为准。审核列表只显示用户编号、授权类型、时间、状态和累计用量。审核通过不会为管理员授予个人连接的使用权。驳回会清除授权，用户可以重新申请。

回调地址由站点前端地址生成。请设置持久化的 `TOTP_ENCRYPTION_KEY`，使用支持 `GETDEL` 的 Redis。仅在站点服务器的私有环境中提供客户端信息，变更后重建应用容器。生产站点使用 HTTPS。日志只记录回调路径，避免记录查询参数。三个平台的授权不互相依赖。

| 平台 | 星池回调地址 | 站点所需配置 |
| --- | --- | --- |
| OpenAI | `https://starpool.vip/supplier/oauth/callback/openai` | `STARPOOL_OPENAI_CLIENT_ID`，机密网页客户端另需 `STARPOOL_OPENAI_CLIENT_SECRET` |
| Claude | `https://starpool.vip/supplier/oauth/callback/anthropic` | `STARPOOL_CLAUDE_CLIENT_ID`，机密客户端另需 `STARPOOL_CLAUDE_CLIENT_SECRET`。组织计费还需 `STARPOOL_CLAUDE_OPERATOR_TOKEN_FILE` |
| Gemini | `https://starpool.vip/supplier/oauth/callback` | `GEMINI_OAUTH_CLIENT_ID`、`GEMINI_OAUTH_CLIENT_SECRET` |

#### OpenAI

1. 按 [OpenAI 网站登录指南](https://developers.openai.com/siwc/website)申请网站客户端并登记回调。机密客户端使用 `client_secret_post`，公开客户端使用 PKCE。客户端必须属于本站。
2. [OpenAI 接入说明](https://developers.openai.com/siwc/quickstart)区分身份权限和套餐调用权限。只有站点获准在托管应用中使用套餐、且适用官方 Responses API 调用协议时，才设置 `STARPOOL_OPENAI_PLAN_USAGE=true`。默认关闭。平台仅批准身份权限或用户拒绝套餐用量时，连接只用于验证身份。
3. 获准后通过官方 [模型及推理端点](https://developers.openai.com/siwc/token-sharing-open-source/models-and-inference)读取当前用户可选模型并发送请求。星池不会把桌面客户端或动态注册工具的凭据转换成站点授权。

#### Claude

普通个人账号只需[身份验证](https://platform.claude.com/docs/en/manage-claude/oauth-apps/sign-in-with-claude-flow)。登记网站回调，开启 `openid`，使用默认的 ES256 签名。公开客户端填写网站应用 ID，机密客户端另填客户端密钥。留空 `STARPOOL_CLAUDE_OPERATOR_TOKEN_FILE` 即使用此模式。星池不申请姓名、邮箱、长期访问或组织计费权限，只保存身份关联摘要。

若要启用组织计费，请使用另一种模式。请先确认已获准使用计费功能。配置了运营文件后，入口会切换为「连接 Claude 组织」。文件无效时不启用，避免把计费请求当成身份验证。

1. 按 [Claude Platform OAuth](https://platform.claude.com/docs/en/manage-claude/oauth-apps/overview) 登记支持 [Linked billing](https://platform.claude.com/docs/en/manage-claude/oauth-apps/linked-billing) 的机密网页客户端，配置运营服务账号及默认工作区。使用[客户端密钥方式](https://platform.claude.com/docs/en/manage-claude/oauth-apps/endpoints-and-parameters)，按 Anthropic 要求完成测试及发布。个人 Claude.ai 订阅不在此范围内。
2. 按官方工作负载身份流程提供可创建客户资料的短期运营服务账号令牌。由部署环境负责轮换，以只读方式将文件所在目录挂入应用容器，把 `STARPOOL_CLAUDE_OPERATOR_TOKEN_FILE` 设为容器内绝对文件路径。星池只在登记该用户的客户资料时读取它，不能用个人订阅令牌代替。
3. 星池为每个用户与网站客户端创建并复用一份客户资料，审批请求通过 PAR 提交。调用模型使用[该客户的独立凭据](https://platform.claude.com/docs/en/manage-claude/oauth-apps/linked-billing/credential-for-each-customer)。授权过期、用户断开或客户计费被拒时，请求会失败，不会改用运营账号付费。

#### Gemini

1. 使用允许网站委托调用的 Google Web 应用，确认用途、授权范围、用户告知和项目权限，按需完成 Google 要求的应用审核。参考 [Gemini API OAuth](https://ai.google.dev/gemini-api/docs/oauth) 和 [Google Web OAuth](https://developers.google.com/identity/protocols/oauth2/web-server)。
2. 在 Google Cloud 为该应用登记站点根地址加 `/supplier/oauth/callback`。线上示例为 `https://starpool.vip/supplier/oauth/callback`。站点地址取管理后台的前端地址，未填写时取 `SERVER_FRONTEND_URL`。生产使用 HTTPS，开发环境允许 HTTP 回环地址。代理日志应只记录路径，不记录回调参数。
3. 应用复用 Sub2API 的 `GEMINI_OAUTH_CLIENT_ID` 和 `GEMINI_OAUTH_CLIENT_SECRET`，无需另建一套星池配置。使用持久化的 `TOTP_ENCRYPTION_KEY` 和支持 `GETDEL` 的 Redis。修改站点地址或客户端后重建应用容器即可。普通用户无需提供应用客户端密钥。站点登录、桌面客户端和 CLI 的授权不能代替已登记的 Web 应用。
4. 每位提供者选择自己有权使用的[计费项目](https://docs.cloud.google.com/docs/quotas/set-quota-project)，项目需启用 Gemini API。星池只请求 `generative-language.retriever` 范围的离线访问，仅向 Google 官方 Gemini API 发送这些请求。若项目或模型不支持该授权，验证会失败，可改用专用 API Key。这里不接入个人订阅或 CLI 登录会话。
5. 发起授权后有 5 分钟完成跳转，返回后最多有 15 分钟提交。系统按用户保存加密的临时授权并使用 PKCE。审核通过前只测试所选模型。审批后仅按已批准的项目、模型和期限调用。密钥与 OAuth 令牌均不会显示在账号列表、审批详情或常规导出中。

## 跑量按谁计算

管理员的调用 Key 标识调用方。供给方取自每条用量记录发生时保存的 `supplier_id`，通过供给资料关联普通用户。统计不按当前账号持有人反推。平台自营请求进入「平台统计」，不会进入供给用户跑量。

| 指标 | 计算方式 |
| --- | --- |
| 请求、Tokens | 记录条数。Tokens 包括输入、输出、缓存写入与读取 |
| 标准金额 | `total_cost` 合计 |
| 调用计费 | `actual_cost` 合计，包含订阅用量，不能当作平台现金收入 |
| 预估结算 | 每条记录的 `account_stats_cost` 乘当时的 `account_rate_multiplier`。前者缺失时取 `total_cost`，后者缺失按 1 计算 |
| 应付 | 生成草稿时的整月跑量金额加确认时的调整额 |
| 实付 | 已登记的付款金额 |

按服务端结算时区划分自然日，起止日期都包含在内。一次可查 366 天。单日按小时展示，多日按天展示。今天尚未发生的小时不显示。活跃用户指区间内有调用记录的供给用户。资源可用性和待审核数是当前状态。

「运营概览」的用量卡片按所选日期统计，月度账单区单独统计结束日期所在月的全部非作废账单。对账列表金额是当前页小计。暂未出账、草稿和已确认账单均不计入实付。确认本月账单前需留意后续请求，建议自然月结束后再定稿。账单不会自动吸收生成后的新增用量，请在确认前按需更新草稿。

## 部署检查

- 站点地址和客户端 API 地址使用 HTTPS 根地址。反向代理覆盖来访者的转发头。只信任应用实际收到的代理地址，后台应用端口绑定回环地址。不要把整个公网设为可信代理。
- 升级前备份 PostgreSQL、应用配置与持久化的加密配置。切换版本不应更换既有加密密钥。默认不启用注册或支付。
- 上线后检查首页和 `/health`，再用普通用户验证供给工作台与管理员权限隔离。只在经过授权的安全连接下使用真实服务密钥做小额验收。

## 品牌

「星池」取意于“星星之火，可以燎原”。橙色星火表现每份供给，金色小星呼应火种，靛蓝涟漪构成汇聚资源的池。品牌图文件为 `frontend/public/logo.png`，小尺寸图标为 `frontend/public/mark.svg`。站点已有自定义 Logo 时保留原设置。仓库及镜像名称继续沿用 SupplyGate。
