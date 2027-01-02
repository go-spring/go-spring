#!/usr/bin/env bash
#
# 维护者工具:校验非测试代码里的后台协程一律用 goutil.Go(...),不写裸 go 语句。
#
# 规则(CODING_GUIDELINES.md §8 "Go Idioms"):
#    后台协程统一用 goutil.Go(ctx, f, mode) 启动 —— panic 由它 recover 并经
#    OnPanic 上报,不会崩进程;ctx 与取消模式也在调用点写明。禁止裸 go。
#
# 查全仓库的非测试 Go 文件(temp/ 是临时草稿目录,不查)。生成代码不查(文件头带
# "Code generated" 的文件,以及 idl/ 目录下的产物)—— 它们由生成器重新生成,不手改。
# stdlib/goutil/goutil.go 是 goutil.Go 的定义本身,它必须用裸 go,豁免。
# 测试文件不查:_test.go 里的假服务与并发测试不在门禁范围内。
#
# 用法: bash scripts/check-bare-go.sh
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

files=$(find . -type f -name '*.go' \
	! -name '*_test.go' \
	! -path '*/testdata/*' ! -path '*/vendor/*' \
	! -path './temp/*' ! -path './.git/*' | sort)
if [ -z "$files" ]; then
	echo "check-bare-go: no non-test Go files found"
	exit 1
fi

checked=0
hits=""

for f in $files; do
	# goutil.Go 的定义本身必须以裸 go 启动协程。
	if [ "$f" = "./stdlib/goutil/goutil.go" ]; then
		continue
	fi
	# 生成代码不手改,不在门禁范围内。
	if head -n 3 "$f" | grep -q '^// Code generated'; then
		continue
	fi
	checked=$((checked + 1))
	# 注释里提到 go 不算;只看代码行。
	found=$(grep -nHE '^[[:space:]]*go[[:space:]]+(func\b|[A-Za-z_])' "$f" | grep -vE '^[^:]+:[0-9]+:[[:space:]]*//' || true)
	[ -n "$found" ] && hits+="$found"$'\n'
done

if [ -n "$hits" ]; then
	echo "check-bare-go: bare go statement in non-test code (use goutil.Go instead):"
	printf '%s' "$hits" | sed 's/^/FAIL /'
fi

echo "check-bare-go: $checked non-test Go files checked, $(printf '%s' "$hits" | grep -c .) failed"
[ -z "$hits" ]
