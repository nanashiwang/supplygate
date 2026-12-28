#!/usr/bin/env bash
# Run locally after the tagged GitHub release and both GHCR architectures are ready.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
tag=${1:-}
if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "用法: deploy/starpool-release.sh vX.Y.Z" >&2
  exit 2
fi
git fetch origin main "refs/tags/$tag:refs/tags/$tag"
sha=$(git rev-parse "$tag^{commit}")
git merge-base --is-ancestor "$sha" origin/main
test "$(git show "$sha:backend/cmd/server/VERSION")" = "${tag#v}"
assets=$(gh release view "$tag" --repo nanashiwang/supplygate --json isDraft,assets \
  --jq 'select(.isDraft == false) | .assets[] | select(.state == "uploaded" and .size > 0) | .name')
for name in checksums.txt supplygate_${tag#v}_{darwin,linux}_{amd64,arm64}.tar.gz supplygate_${tag#v}_windows_amd64.zip; do
  grep -Fxq "$name" <<< "$assets" || { echo "缺少发布附件 $name" >&2; exit 1; }
done
unit="starpool-rollout-${sha:0:12}-$(date +%s)"
script="/opt/supplygate/$unit.py"
git show "$sha:deploy/starpool_rollout.py" |
  starpool-ssh "umask 077; cat > '$script'"
# systemd owns the deployment even if the local SSH session goes away.
echo "部署日志 journalctl -u $unit"
starpool-ssh "cd /opt/supplygate && {
  result=0
  systemd-run --unit='$unit' --wait --collect --working-directory=/opt/supplygate \
    /usr/bin/python3 -u '$script' '${tag#v}' '$sha' || result=\$?
  journalctl --no-pager -u '$unit' -n 60
  exit \$result
}"
