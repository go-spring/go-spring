#!/usr/bin/env bash
#
# 维护者工具:一次跑完所有**只读**校验。人工与 CI 共用同一个入口。
#
# 为什么需要它:各 checker 都是独立脚本,散着跑等于没有门禁 —— 漏跑一个没人会知道。
# 一个入口才有"这次提交过了没有"的单一答案。
#
# **本脚本只跑只读检查。** 下面的脚本故意不在里面,别顺手加进来:
#   - scripts/check-go-modules.sh —— 它会就地 go fix / modernize **改写源码**,是"修"不是"查";
#     放进预提交或 CI 会静默改工作区,让"检查通过"与"文件没变"两件事混为一谈。
#   - scripts/check-observability.sh —— 它的规则还停在 2026-12-08 之前的接线形状上
#     (observability.RefreshConf、pool.Observer = obs 等都已不存在),在 HEAD 上恒红;
#     规则对齐当前代码之前不进清单,一个恒红的门禁等于没有门禁。
#
# BOM 版本治理只跑只读的 `scripts/versions.sh check`;`versions.sh apply` 会改
# go.mod,属于发布流程,不在本脚本里。
#
# 用法: bash scripts/check-all.sh
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

failed=()

run() {
  local name="$1" desc="$2"; shift 2
  printf '── %s —— %s\n' "$name" "$desc"
  if "$@" > /tmp/check-all.out 2>&1; then
    printf '   ✓ %s\n' "$name"
  else
    local rc=$?
    printf '   ✗ %s(退出码 %s),输出:\n' "$name" "$rc"
    sed 's/^/     | /' /tmp/check-all.out | tail -40
    failed+=("$name")
  fi
}

# 便宜的排前面:格式不对是最常见的,先出结果。
run gofmt          "所有 Go 源码的格式与 import 分组(goimports)"   bash scripts/gofmt-all.sh --check
run config-namespace "配置命名空间规约"   bash scripts/check-config-namespace.sh
run schemas        "schema.json 与 Config 一致" bash scripts/check-schemas.sh
run driver-name    "Driver 的 name 保持不透明"   bash scripts/check-driver-name.sh
run ctx-root       "非测试代码的孤儿 ctx 根走 log.RootFields()"   bash scripts/check-ctx-root.sh
run bare-go        "非测试代码的后台协程统一用 goutil.Go"   bash scripts/check-bare-go.sh
# versions 这一项已年久失修(到处报漂移),2026-12-30 定先搁置:这一行恒红,略过即可,见 KNOWN_ISSUES_CN.md「存量失败」。
run versions       "BOM 依赖版本无漂移（versions.yaml）" bash scripts/versions.sh check
run starter-conformance "十类 server starter 的 Driver 契约" bash -c 'cd contrib/conformance && go test -count=1 ./starters/...'
run build-all       "go.work 里全部模块可编译"   bash scripts/check-build-all.sh

echo
if [ "${#failed[@]}" -eq 0 ]; then
  echo "check-all: 全绿"
else
  echo "check-all: ${#failed[@]} 项未通过 —— ${failed[*]}"
  exit 1
fi
