#!/usr/bin/env python3
"""StarPool single-host blue/green rollout. Run from /opt/supplygate under systemd."""
import argparse
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time

SITE = Path("/etc/nginx/sites-enabled/starpool.vip")
OVERRIDE = Path("docker-compose.override.yml")
MARKER = Path(".rollout/active")
SLOTS = {8080: "supplygate", 8081: "supplygate-green"}
HOSTS = ("starpool.vip", "ai.starpool.vip")
REPO = "ghcr.io/nanashiwang/supplygate"
PROXY = re.compile(r"(?m)^([ \t]*proxy_pass[ \t]+http://127\.0\.0\.1:)(808[01]);[ \t]*$")
COMPOSE = ("docker", "compose", "--profile", "*")


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


def run(*args, **kwargs):
    # Never print resolved Compose config, application settings, or environment.
    return subprocess.check_output(args, **kwargs).decode().strip()


def atomic(path, content, mode=0o600):
    path = path.resolve()  # preserve sites-enabled symlinks
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False, mode="w") as f:
        f.write(content)
        os.fchmod(f.fileno(), mode)
    os.replace(f.name, path)


def active_port(site):
    ports = [int(m[1]) for m in PROXY.findall(site)]
    require(len(ports) == 2 and ports[0] == ports[1], "两个域名的上游配置不一致")
    return ports[0]


def compose_override(original, images, active):
    # Retain the existing env expressions verbatim, including quoting and $.
    # Refuse unknown customizations instead of silently discarding settings.
    env = re.search(r"(?m)^    environment:\n((?:      [A-Z0-9_]+:.*\n)+)", original)
    require(env, "无法识别 Compose 覆盖文件")
    if not original.startswith("# Managed by starpool_rollout.py"):
        require(re.fullmatch(r"(?:#.*\n)*services:\n  supplygate:\n    image: \S+\n"
                             r"    pull_policy: never\n    environment:\n" +
                             re.escape(env[1]) + r"\s*", original), "请核对首次迁移的覆盖文件")
    shared = "".join(line for line in env[1].splitlines(True)
                     if not line.startswith("      STARPOOL_DEPLOY_SLOT:"))
    return f"""# Managed by starpool_rollout.py. Keep shared settings under supplygate.environment.
services:
  supplygate:
    extends: {{file: docker-compose.yml, service: supplygate}}
    profiles: {('[]' if active == 8080 else '[standby]')}
    image: {images[8080]}
    pull_policy: never
    stop_grace_period: 6m
    volumes:
      - ./.rollout:/app/rollout:ro
    environment:
{shared}      STARPOOL_DEPLOY_SLOT: "8080"
  supplygate-green:
    extends: {{service: supplygate}}
    profiles: !override {('[]' if active == 8081 else '[standby]')}
    container_name: supplygate-green
    image: {images[8081]}
    ports: !override
      - 127.0.0.1:8081:8080
    environment:
      STARPOOL_DEPLOY_SLOT: "8081"
"""


def check_config(images, active, previous_env):
    services = json.loads(run(*COMPOSE, "config", "--format", "json"))["services"]
    for port, name in SLOTS.items():
        svc = services[name]
        env = svc["environment"].copy()
        require(env.pop("STARPOOL_DEPLOY_SLOT", "") == str(port) and env == previous_env,
                f"{name} 环境变量与原配置不一致")
        ports = svc["ports"]
        require(len(ports) == 1 and ports[0]["host_ip"] == "127.0.0.1"
                and int(ports[0]["published"]) == port and ports[0]["target"] == 8080
                and svc["container_name"] == name and svc["image"] == images[port]
                and bool(svc.get("profiles")) == (port != active), f"{name} 配置不匹配")
        require(svc["volumes"] == services["supplygate"]["volumes"]
                and svc["networks"] == services["supplygate"]["networks"], "挂载或网络不一致")


def backup(version, image):
    folder = Path("backups") / time.strftime(f"before-v{version}-%Y%m%dT%H%M%SZ", time.gmtime())
    folder.mkdir(mode=0o700)
    print(f"备份 {folder}")
    for path in (Path(".env"), Path("docker-compose.yml"), OVERRIDE, SITE, MARKER):
        if path.exists():
            shutil.copy2(path, folder)
    (folder / "previous_image.txt").write_text(image + "\n")
    run("tar", "-czf", folder / "data.tar.gz", "--exclude=data/logs", "data")
    run("tar", "-tzf", folder / "data.tar.gz")
    with (folder / "postgres.dump").open("wb") as dump:
        subprocess.run(["docker", "exec", "supplygate-postgres", "sh", "-ec",
                        'exec pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"'],
                       stdout=dump, check=True)
    with (folder / "postgres.dump").open("rb") as dump:
        run("docker", "exec", "-i", "supplygate-postgres", "pg_restore", "-l", stdin=dump)
    # Redis takes a consistent snapshot without pausing writes for a synchronous SAVE.
    run("docker", "exec", "supplygate-redis", "sh", "-ec",
        'if [ "$(env -u REDISCLI_AUTH redis-cli ping)" = PONG ]; then unset REDISCLI_AUTH; fi; '
        'redis-cli --rdb /tmp/starpool-rollout.rdb && redis-check-rdb /tmp/starpool-rollout.rdb')
    run("docker", "cp", "supplygate-redis:/tmp/starpool-rollout.rdb", folder / "redis.rdb")
    run("docker", "exec", "supplygate-redis", "rm", "/tmp/starpool-rollout.rdb")
    sums = run("sha256sum", *sorted(p.name for p in folder.iterdir()), cwd=folder)
    (folder / "SHA256SUMS").write_text(sums + "\n")
    run("sha256sum", "-c", "SHA256SUMS", cwd=folder)


def image_for(version, sha):
    manifest = json.loads(run("docker", "manifest", "inspect", f"{REPO}:{version}"))
    digest, = [m["digest"] for m in manifest["manifests"]
               if m["platform"]["os"] == "linux" and m["platform"]["architecture"] == "amd64"]
    ref = f"{REPO}@{digest}"
    run("docker", "pull", ref)
    labels = json.loads(run("docker", "image", "inspect", "-f", "{{json .Config.Labels}}", ref))
    require(labels["org.opencontainers.image.revision"] == sha and
            labels["org.opencontainers.image.version"] == version, "镜像与提交不符")
    local = f"supplygate-local:{version}-{sha[:8]}"
    run("docker", "tag", ref, local)
    print(f"已核实镜像 {ref} {sha}")
    return local


def build(port):
    output = run("docker", "exec", SLOTS[port], "/app/sub2api", "-version", stderr=subprocess.STDOUT)
    match = re.search(r"Sub2API (\d+\.\d+\.\d+) \(commit: ([0-9a-f]{40}),", output)
    require(match, "无法核实容器版本和提交")
    return match.groups()


def probe(port, version, via_nginx=False):
    for host in HOSTS if via_nginx else (None,):
        url = f"https://{host}" if host else f"http://127.0.0.1:{port}"
        args = ["curl", "-fs", "--noproxy", "*", "--max-time", "4"]
        if host:
            args += ["--resolve", f"{host}:443:127.0.0.1"]
        health = json.loads(run(*args, url + "/health"))
        settings = json.loads(run(*args, url + "/api/v1/settings/public"))
        require(health["status"] == "ok" and settings["code"] == 0
                and settings["data"]["version"] == version, f"{url} 未就绪或版本不匹配")


def wait_ready(port, version, via_nginx=False):
    deadline = time.monotonic() + (25 if via_nginx else 120)
    consecutive = 0
    while True:
        try:
            probe(port, version, via_nginx)
            if not via_nginx:
                for container in (SLOTS[port], "supplygate-postgres", "supplygate-redis"):
                    status = run("docker", "inspect", "-f", "{{.State.Health.Status}}", container)
                    require(status == "healthy", f"{container} 尚未通过 Docker 健康检查")
            consecutive += 1
            if consecutive == 3:
                return
        except (RuntimeError, subprocess.CalledProcessError, ValueError, KeyError, TypeError):
            consecutive = 0
        require(time.monotonic() < deadline, f"{version} 就绪检查超时")
        time.sleep(1)


def workers():
    lines = run("ps", "-C", "nginx", "-o", "pid=,args=").splitlines()
    pids = {line.split()[0] for line in lines if "nginx: worker process" in line}
    require(pids, "没有检测到 Nginx 工作进程")
    return pids


def reload_site(content):
    old_workers = workers()
    atomic(SITE, content, 0o644)
    run("nginx", "-t")
    run("nginx", "-s", "reload")
    return old_workers


def drain(old, active, version, previous_workers):
    # A slow upload may not even have an upstream socket yet. Wait for the
    # pre-reload workers themselves as well as any direct loopback clients.
    print(f"等待旧连接自然结束 {SLOTS[old]}，不设强制下线时间")
    while previous_workers & workers() or run("ss", "-Htn", "state", "established",
                                              "dst", f"127.0.0.1:{old}"):
        time.sleep(2)
    require(active_port(SITE.read_text()) == active, "等待期间入口发生变更，保留两个容器")
    probe(active, version, True)
    run("docker", "stop", "--time", "-1", SLOTS[old])
    print(f"{SLOTS[old]} 已停止，保留容器和镜像供回退")


def deploy(version, sha):
    site = SITE.read_text()
    old = active_port(site)
    new = next(p for p in SLOTS if p != old)
    before = build(old)
    probe(old, before[0], True)
    running = run("docker", "ps", "--format", "{{.Names}}").splitlines()
    if before == (version, sha):
        require(SLOTS[new] not in running and MARKER.read_text().strip() == str(old),
                "目标已接流，但上次部署尚未完成，请检查旧容器和定时任务标记")
        print("目标版本已在线")
        return
    require(tuple(map(int, version.split("."))) > tuple(map(int, before[0].split("."))),
            "拒绝覆盖线上同版本或更新版本")
    require(SLOTS[new] not in running,
            "备用容器仍在运行，请先核查上次切换及旧连接")
    require(not re.search(r"(?m)^\s*worker_shutdown_timeout\s+", run("nginx", "-T")),
            "Nginx 设置了强制关停时限")
    original = OVERRIDE.read_text()
    services = json.loads(run(*COMPOSE, "config", "--format", "json"))["services"]
    previous_env = services[SLOTS[old]]["environment"]
    managed = previous_env.pop("STARPOOL_DEPLOY_SLOT", None)
    if managed:
        require(managed == MARKER.read_text().strip() == str(old), "定时任务标记与入口不符")
        configured = {port: services[name]["image"] for port, name in SLOTS.items()}
        require(compose_override(original, configured, old) == original,
                "覆盖文件有未识别的自定义项，停止以防覆盖")
    previous = run("docker", "inspect", "-f", "{{.Config.Image}}", SLOTS[old])
    require(previous == services[SLOTS[old]]["image"], "运行镜像与 Compose 不一致")
    images = {old: previous, new: image_for(version, sha)}
    override = compose_override(original, images, new)
    backup(version, previous)
    MARKER.parent.mkdir(mode=0o755, exist_ok=True)
    MARKER.parent.chmod(0o755)
    atomic(MARKER, f"{old}\n", 0o644)
    switched = False
    started = False
    try:
        atomic(OVERRIDE, override)
        check_config(images, new, previous_env)
        run(*COMPOSE, "up", "-d", "--no-deps", "--pull", "never", SLOTS[new])
        started = True
        wait_ready(new, version)
        require(build(new) == (version, sha), "实际运行提交不符")
        require(run("docker", "exec", "-u", "1000", SLOTS[new], "cat", "/app/rollout/active")
                == str(old), "候选容器无法读取定时任务标记")
        require(SITE.read_text() == site and build(old) == before, "发布过程中线上版本发生变更")
        probe(old, before[0], True)
        print(f"切换 {old} -> {new}，{before[0]} -> {version}")
        switched = True
        pids = reload_site(PROXY.sub(lambda m: f"{m[1]}{new};", site))
        wait_ready(new, version, True)
        if managed:
            atomic(MARKER, f"{new}\n", 0o644)
    except BaseException:
        atomic(OVERRIDE, original)
        if switched:
            print("入口验证失败，切回原版本")
            rollback_pids = reload_site(site)
            wait_ready(old, before[0], True)
            drain(new, old, before[0], rollback_pids)
        elif started:
            run("docker", "stop", "--time", "-1", SLOTS[new])
        raise
    print(f"两个入口已验证 {version} {sha}")
    drain(old, new, version, pids)
    if not managed:  # legacy instance ignores the marker until it exits
        atomic(MARKER, f"{new}\n", 0o644)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("commit")
    args = parser.parse_args()
    require(re.fullmatch(r"\d+\.\d+\.\d+", args.version) and re.fullmatch(r"[0-9a-f]{40}", args.commit),
            "请提供不带 v 的版本号和完整提交 SHA")
    os.umask(0o077)
    with open(".deploy.lock", "a") as lock, open(".supplygate-deploy.lock", "a") as legacy:
        for fd in (lock, legacy):
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        deploy(args.version, args.commit)


if __name__ == "__main__":
    main()
