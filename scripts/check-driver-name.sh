#!/usr/bin/env bash
#
# 维护者工具:校验 client 侧 Driver 的 name 参数保持"不透明"。
#
# 规则(starter/DESIGN.md §2.2 "The name a Driver receives is opaque"):
#   1. Driver 构造函数的实现体里,name 只能被打印、当 label、原样透传 ——
#      不得比较(name == / !=)、不得 switch、不得当 map 下标。实例差异走 Config,
#      换实现走条目的 ${driver} key;按 name 分叉等于把配置硬编码进 driver。
#   2. 声明了带 name 参数的 Driver / Server 接口的 driver.go / factory.go / server.go,
#      接口注释必须含 OPAQUE 契约,各 starter 措辞可以不同,但这条契约不能在某个
#      starter 上悄悄消失。
#
# 用法: bash scripts/check-driver-name.sh
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

# 凡是 driver.go / factory.go / server.go 都查(含 examples/ 下的自定义实现 —— 那是用户照抄的模板)。
files=$(find starter contrib \( -name driver.go -o -name factory.go -o -name server.go \) -type f 2>/dev/null | sort)
if [ -z "$files" ]; then
	echo "check-driver-name: no driver.go, factory.go or server.go found"
	exit 1
fi

checked=0
failed=0

# 对单个文件:找到所有参数列表含 "name string" 的 func,取其函数体,在其中找违规模式。
scan_funcs() {
	local f="$1"
	awk '
	# 进入一个 func 声明:签名可能跨行,直到遇到 "{" 为止。
	/^func / {
		in_sig = 1; sig = $0; start_line = NR
		if ($0 !~ /\{[ \t]*$/) next
	}
	in_sig {
		sig = sig "\n" $0
		if ($0 ~ /\{[ \t]*$/) {
			in_sig = 0
			has_name = (sig ~ /[^A-Za-z0-9_]name[ \t]+string([^A-Za-z0-9_]|$)/)
			in_body = has_name
			body = ""
		}
		next
	}
	in_body {
		if ($0 ~ /^}/) {
			# 函数体结束,检查。
			if (body ~ /[^A-Za-z0-9_]name[ \t]*(==|!=)/)           print FILENAME ":" start_line ": name is compared (==/!=)"
			if (body ~ /switch[ \t]+name[ \t]*\{/)                 print FILENAME ":" start_line ": switch on name"
			if (body ~ /case[ \t]+[^:]*[^A-Za-z0-9_]name[ \t]*:/) print FILENAME ":" start_line ": case on name"
			if (body ~ /\[[ \t]*name[ \t]*\]/)                     print FILENAME ":" start_line ": name used as map index"
			in_body = 0
		} else {
			body = body "\n" $0
		}
	}
	' "$f"
}

for f in $files; do
	checked=$((checked + 1))
	out=""

	# 规则 1:实现体不得按 name 分叉。
	scan=$(scan_funcs "$f")
	[ -n "$scan" ] && out+="$scan"$'\n'

	# 规则 2:接口声明带 name 参数 => 注释里必须有 OPAQUE 契约。
	if grep -qE '^type [A-Za-z]*(Driver|Factory|Server) interface' "$f" && \
		grep -qE '[^A-Za-z0-9_]name[ \t]+string' "$f" && \
		! grep -q 'OPAQUE' "$f"; then
		out+="$f: Driver/Server interface takes name but its comment lacks the OPAQUE contract"$'\n'
	fi

	if [ -n "$out" ]; then
		failed=$((failed + 1))
		echo "FAIL $f"
		printf '%s\n' "$out" | sed 's/^/     | /'
	fi
done

echo "check-driver-name: $checked driver.go/factory.go/server.go checked, $failed failed"
[ "$failed" -eq 0 ]
