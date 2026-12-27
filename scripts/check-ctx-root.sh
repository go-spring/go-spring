#!/usr/bin/env bash
#
# 维护者工具:校验非测试代码里的孤儿 ctx 根走 log.RootFields(),不写标准库的
# context.Background()。
#
# 规则(CODING_GUIDELINES.md §8 "Use context correctly"):
#    非测试代码需要一条新的 ctx 路径时,从 log.RootFields(...) 起头 —— 它同时是
#    "这里确实需要一个孤儿根"的标记;裸的 context.Background() 只留给测试。
#
# 查全仓库的非测试 Go 文件(temp/ 是临时草稿目录,不查)。生成代码不查(文件头带
# "Code generated" 的文件,以及 idl/ 目录下的产物)—— 它们由生成器重新生成,不手改。
# log/context.go 是 log.RootFields() 的定义本身,它必须调 context.Background(),豁免。
#
# 用法: bash scripts/check-ctx-root.sh
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

files=$(find . -type f -name '*.go' \
	! -name '*_test.go' \
	! -path '*/testdata/*' ! -path '*/vendor/*' \
	! -path './temp/*' ! -path './.git/*' | sort)
if [ -z "$files" ]; then
	echo "check-ctx-root: no non-test Go files found"
	exit 1
fi

checked=0
hits=""

for f in $files; do
	# RootFields 定义本身必须以 context.Background() 起头。
	if [ "$f" = "./log/context.go" ]; then
		continue
	fi
	# 生成代码不手改,不在门禁范围内。
	if head -n 3 "$f" | grep -q '^// Code generated'; then
		continue
	fi
	checked=$((checked + 1))
	# 注释里提到 context.Background() 不算;只看代码行。
	found=$(grep -nHE 'context\.Background\(\)' "$f" | grep -vE '^[^:]+:[0-9]+:[[:space:]]*//' || true)
	[ -n "$found" ] && hits+="$found"$'\n'
done

if [ -n "$hits" ]; then
	echo "check-ctx-root: context.Background() in non-test code (start an orphan ctx root with log.RootFields() instead):"
	printf '%s' "$hits" | sed 's/^/FAIL /'
fi

echo "check-ctx-root: $checked non-test Go files checked, $(printf '%s' "$hits" | grep -c .) failed"
[ -z "$hits" ]
