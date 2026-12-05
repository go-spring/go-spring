#!/usr/bin/env bash
#
# 维护者工具:校验每个 starter 的 schema.json 与它的 Config 声明一致。
#
# 规则: 能由 Config 结构体生成的 starter，schema.json 是生成物；代码改了而
# schema 没重新生成 = 漂移。生成器见 gs/gs-schema（T1 第一步）。
#
# 用法:
#   bash scripts/check-schemas.sh
#   bash scripts/check-schemas.sh -w   # 重新生成漂移的 schema
#
# 新增一个"配置不是单个结构体"的 starter 时，必须显式加入 MANUAL；漏登记会
# 以 "no config struct binding found" 失败，而不是静默通过。
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

WRITE=0
case "${1:-}" in
-w | --write) WRITE=1 ;;
-h | --help)
	echo "usage: $0 [-w|--write]"
	exit 0
	;;
esac

# 配置描述的是一套机制而不是一个结构体，schema 只能手写。新增成员必须在此登记。
MANUAL=(
	starter/starter-config-etcd
	starter/starter-config-nacos
	starter/starter-config-apollo
	starter/starter-config-consul
	starter/starter-config-k8s
	starter/starter-config-vault
	starter/starter-governance-etcd
	starter/starter-governance-nacos
	starter/starter-governance-sentinel
	starter/starter-scheduler
	starter/experimental/starter-batch
	starter/experimental/starter-admin-ui
	starter/experimental/starter-gateway
	starter/experimental/starter-lua-filter
)

is_manual() {
	local d="$1" m
	for m in "${MANUAL[@]}"; do
		[[ "$d" == "$m" ]] && return 0
	done
	return 1
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

echo "building gs-schema..."
if ! (cd gs/gs-schema && GOWORK=off go build -o "$TMP/gs-schema" .); then
	echo "FAIL: gs-schema build failed"
	exit 1
fi

checked=0
skipped=0
failed=0

for schema in $(find starter -name schema.json | grep -v "/example" | sort); do
	dir=$(dirname "$schema")

	if is_manual "$dir"; then
		skipped=$((skipped + 1))
		continue
	fi

	if [[ $WRITE -eq 1 ]]; then
		if ! out=$("$TMP/gs-schema" -dir "$dir" -write 2>&1); then
			echo "FAIL $dir"
			echo "$out" | sed 's/^/  /'
			failed=$((failed + 1))
		else
			checked=$((checked + 1))
		fi
		continue
	fi

	if out=$("$TMP/gs-schema" -dir "$dir" -check 2>&1); then
		checked=$((checked + 1))
	else
		echo "FAIL $dir"
		echo "$out" | sed 's/^/  /'
		failed=$((failed + 1))
	fi
done

if [[ $WRITE -eq 1 ]]; then
	echo "regenerated $checked, manual skipped $skipped, failed $failed"
else
	echo "checked $checked, manual skipped $skipped, failed $failed"
fi

[[ $failed -eq 0 ]]
