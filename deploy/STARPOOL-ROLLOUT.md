# 星池生产升级与回退

适用于星池单机生产环境。Nginx 为 `starpool.vip` 和 `ai.starpool.vip` 提供 HTTPS，Docker Compose 只在本机开放应用端口。两个版本共用 PostgreSQL、Redis 和应用数据目录。主机故障、客户端或上游超时、数据库停机仍会影响请求。

## 升级

1. 在发布前比对线上提交和目标标签，核对 `backend/migrations` 和共享数据格式。候选容器启动就可能执行迁移。删除列、重命名或不兼容的写入要分版本完成，先扩展结构并保持兼容，等旧版退出且不再需要回退后再清理。
2. 确认 GitHub Release 工作流成功，五个安装包、校验文件和 GHCR 的 amd64、arm64 镜像齐全。在本地项目目录执行 `deploy/starpool-release.sh vX.Y.Z`，将版本换成实际标签。脚本读取该标签中的部署程序，通过 `starpool-ssh` 在生产机启动独立的 systemd 任务，SSH 断开后仍会继续。日志单元名会在本地打印。
3. 脚本核对运行版本、两个站点的上游、镜像摘要和提交，备份到 `/opt/supplygate/backups/`。备份包含 Compose、环境文件、站点配置、应用数据（不含日志）、PostgreSQL 和 Redis 快照。备份含敏感信息，只留在受限目录。
4. 脚本只启动空闲容器，连续三次检查健康状态和公开设置版本，通过后再平滑重载 Nginx。两个 HTTPS 入口都通过检查才开始收尾。旧 Nginx 工作进程和原端口的连接全部退出后，脚本复查入口并停止原容器。共享的 Nginx 上有其他长连接也可能延后收尾。不要为赶下一次发布强停旧容器。
5. 核对生产入口并验证本次功能。单独查看 `/health` 无法区分版本。

```bash
starpool-ssh 'cd /opt/supplygate && docker compose --profile "*" ps -a && cat .rollout/active && grep proxy_pass /etc/nginx/sites-enabled/starpool.vip'
starpool-ssh 'cd /opt/supplygate && docker compose exec -T "$(docker compose config --services | grep "^supplygate")" /app/sub2api -version'
for host in starpool.vip ai.starpool.vip; do
  curl -fsS "https://$host/health"
  curl -fsS "https://$host/api/v1/settings/public" | jq -r .data.version
done
```

| 本机端口 | Compose 服务与容器 |
| --- | --- |
| 8080 | `supplygate` |
| 8081 | `supplygate-green` |

两个服务复用原有覆盖文件中的环境变量。只在 `supplygate.environment` 下维护共享变量。`STARPOOL_DEPLOY_SLOT` 标识实例，`.rollout/active` 是定时任务归属标记。首次接入时旧版不识别标记，旧容器退出后才移交定时任务。蓝绿模式保留其他进程的 Redis 并发位和排队计数，异常退出的占用由原有过期机制回收。单实例安装不设置该变量，沿用原启动清理逻辑。

## 异常与回退

- 候选容器未通过检查时，原入口继续接流。切换后验证失败，脚本恢复原配置、重载并核实原入口，等候选版本的连接结束后再停它。若回切也无法验证，保留两个容器，检查 `journalctl -u <部署单元>`、`nginx -t`、两个本机端口和两个域名的实际版本。不要执行 `docker compose down`。
- 若端口仍被占用或已有发布锁，先核实上一轮部署。查看 `ps -C nginx -o pid,args` 和 `ss -Htn state established dst 127.0.0.1:旧端口`。排空期间旧工作进程仍可能处理尚未上传完的请求，即使短时看不到上游连接也不能直接停容器。
- 发布完成后若业务验收发现问题，优先把上一版代码作为更高补丁版本按相同流程发布，保留本版的蓝绿支持。旧镜像和容器留存至下一次复用该端口。首次迁移前的旧程序启动会清空并发记录，避免有流量时直接拉起。回退应用不会反向执行数据库迁移，勿覆盖上线后的业务数据。
