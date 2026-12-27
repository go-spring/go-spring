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
# 以 "no conf.BindByBackend / conf.BindEach call and no starter.Component component found" 失败，而不是静默通过。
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
	starter/starter-governance-sentinel
	starter/experimental/starter-gateway
)

is_manual() {
	local d="$1" m
	for m in "${MANUAL[@]}"; do
		[[ "$d" == "$m" ]] && return 0
	done
	return 1
}

# has_component_decl reports whether dir's non-test Go files contain a
# starter.Component(...) call. MANUAL dirs usually have none; when one does,
# gs-schema -json validates the declaration even though no schema is generated.
has_component_decl() {
	local d="$1" f
	while IFS= read -r f; do
		grep -q 'starter\.Component(' "$f" && return 0
	done < <(find "$d" -maxdepth 1 -name '*.go' ! -name '*_test.go')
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
warned=0
failed=0

for schema in $(find starter -name schema.json | grep -v "/example" | sort); do
	dir=$(dirname "$schema")

	if is_manual "$dir"; then
		skipped=$((skipped + 1))
		# "Manual" means no generated schema; a Component declaration the dir
		# carries is still validated by gs-schema -json (which runs
		# checkComponent before returning the generated JSON).
		if has_component_decl "$dir"; then
			if ! out=$("$TMP/gs-schema" -dir "$dir" -json 2>&1 >/dev/null); then
				echo "FAIL $dir"
				echo "$out" | sed 's/^/  /'
				failed=$((failed + 1))
			fi
		fi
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

# Starter module directories without schema.json: gs-schema -json tells a real
# starter (a Component declaration or recognised bindings) from an inert shared
# or umbrella module. A real starter with no schema.json is surfaced as a
# warning instead of being silently invisible; non-starter modules are skipped.
while IFS= read -r mod; do
	dir=$(dirname "$mod")
	[ -f "$dir/schema.json" ] && continue
	is_manual "$dir" && continue
	find "$dir" -maxdepth 1 -name '*.go' ! -name '*_test.go' | grep -q . || continue
	out=$("$TMP/gs-schema" -dir "$dir" -json 2>&1 >/dev/null)
	rc=$?
	if [[ $rc -eq 0 ]]; then
		echo "WARN $dir: starter has no schema.json"
		warned=$((warned + 1))
	elif echo "$out" | grep -q 'no conf.BindByBackend / conf.BindEach call and no starter.Component component found'; then
		skipped=$((skipped + 1))
	else
		echo "FAIL $dir"
		echo "$out" | sed 's/^/  /'
		failed=$((failed + 1))
	fi
done < <(find starter -name go.mod ! -path '*/examples/*' ! -path '*/example/*' | sort)

if [[ $WRITE -eq 1 ]]; then
	echo "regenerated $checked, manual skipped $skipped, warned $warned, failed $failed"
else
	echo "checked $checked, manual skipped $skipped, warned $warned, failed $failed"
fi

[[ $failed -eq 0 ]]
