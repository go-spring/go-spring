#!/usr/bin/env bash
#
# 扫描仓库里所有 Docker 镜像引用，生成批量拉取脚本。
#
# 收集范围：
#   - 任意 *.yml / *.yaml 中的 `image:`（docker-compose、k8s 部署清单）
#   - 任意 Dockerfile* 中的 `FROM`（会解析 ARG 默认值）
#   - *.sh / *.md 中的 `docker pull <镜像>` 和 `docker run ... <镜像>`
#
# 用法：
#   bash scripts/collect-images.sh                # 生成 scripts/pull-all-images.sh
#   bash scripts/collect-images.sh -o other.sh    # 生成到指定文件
#   bash scripts/collect-images.sh --list         # 只打印镜像列表
#
# 说明：
#   - 无 tag 的镜像统一补 :latest。
#   - 带变量的（Helm 模板 {{ .Values... }} 等）无法解析，会跳过。

set -uo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SELF="$(basename "${BASH_SOURCE[0]}")"
OUTPUT="$ROOT/scripts/pull-all-images.sh"
LIST_ONLY=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    -o|--output) OUTPUT="$2"; shift 2 ;;
    --list)      LIST_ONLY=1; shift ;;
    -h|--help)   sed -n '2,20p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "未知参数: $1" >&2; exit 2 ;;
  esac
done

OUTPUT_BASE="$(basename "$OUTPUT")"

# 生成产物本身也含 `docker pull`，必须排除，否则会把上一轮结果当成输入（自锁死）。
is_generated() {
  [[ "$(basename "$1")" == "$SELF" || "$(basename "$1")" == "$OUTPUT_BASE" ]] && return 0
  grep -q '由 scripts/collect-images.sh 自动生成' "$1" 2>/dev/null
}

# 从 `docker run` 命令里取镜像：跳过选项及其取值，第一个非选项 token 即镜像。
scan_runs() {
  find "$ROOT" -type f \( -name '*.md' -o -name '*.sh' \) 2>/dev/null \
    | while IFS= read -r f; do
        is_generated "$f" && continue
        awk '
          function emit(line,   t,n,i,start,tok,skip) {
            n = split(line, t, /[[:space:]]+/)
            start = 0
            for (i = 1; i <= n; i++) if (t[i] == "run") { start = i + 1; break }
            if (start == 0) return
            skip = 0
            for (i = start; i <= n; i++) {
              tok = t[i]
              gsub(/[`"\047,;)]/, "", tok)
              if (tok == "") continue
              if (skip) { skip = 0; continue }
              if (tok ~ /^--?[A-Za-z]/) {
                if (tok ~ /^(-e|--env|-p|--publish|-v|--volume|--name|--network|--mount|-w|--workdir|-u|--user|--restart|--platform|--entrypoint|--hostname|--add-host|--label|--env-file|--volume-driver|--log-driver|--log-opt|--cap-add|--cap-drop|--device|--dns)$/) skip = 1
                continue
              }
              print tok
              return
            }
          }
          {
            line = $0
            sub(/[[:space:]]*\\[[:space:]]*$/, "", line)
            buf = (buf == "" ? line : buf " " line)
            if ($0 ~ /\\[[:space:]]*$/) next
            if (buf ~ /docker[[:space:]]+run/) emit(buf)
            buf = ""
          }
        ' "$f"
      done
}

collect() {
  # 1) compose / k8s: image:
  grep -rhE '^[[:space:]]*image:[[:space:]]*[^[:space:]#]+' \
    --include='*.yml' --include='*.yaml' --exclude="$SELF" "$ROOT" 2>/dev/null \
    | sed -E 's/^[[:space:]]*image:[[:space:]]*//'

  # 2) Dockerfile: FROM
  find "$ROOT" -type f -name 'Dockerfile*' 2>/dev/null \
    | while IFS= read -r f; do
        awk '
          /^[[:space:]]*ARG[[:space:]]+/ {
            line = $0; sub(/.*ARG[[:space:]]+/, "", line)
            split(line, a, "=")
            if (a[2] != "") vars[a[1]] = a[2]
          }
          /^[[:space:]]*FROM[[:space:]]+/ {
            line = $0; sub(/.*FROM[[:space:]]+/, "", line)
            sub(/[[:space:]]+AS[[:space:]].*$/, "", line)
            sub(/^--[^[:space:]]+[[:space:]]+/, "", line)   # 去掉 --platform=... 等前置参数
            while (match(line, /\$\{[A-Za-z_][A-Za-z0-9_]*\}/)) {
              var = substr(line, RSTART + 2, RLENGTH - 3)
              line = substr(line, 1, RSTART - 1) vars[var] substr(line, RSTART + RLENGTH)
            }
            while (match(line, /\$[A-Za-z_][A-Za-z0-9_]*/)) {
              var = substr(line, RSTART + 1, RLENGTH - 1)
              line = substr(line, 1, RSTART - 1) vars[var] substr(line, RSTART + RLENGTH)
            }
            print line
          }
        ' "$f"
      done

  # 3) 脚本 / 文档: docker pull
  find "$ROOT" -type f \( -name '*.md' -o -name '*.sh' \) 2>/dev/null \
    | while IFS= read -r f; do
        is_generated "$f" && continue
        grep -hE 'docker[[:space:]]+pull[[:space:]]+' "$f" 2>/dev/null
      done \
    | sed -E 's/.*docker[[:space:]]+pull[[:space:]]+//' \
    | sed -E 's/^[`"'"'"']//; s/[`"'"'"'[:space:]].*$//'

  # 4) 脚本 / 文档: docker run
  scan_runs
}

# 清洗 + 补 :latest + 去重
IMAGES=$(collect \
  | tr -d '"'"'"'`' \
  | sed -E 's/[[:space:]]*$//' \
  | grep -vE '^\s*$' \
  | grep -vE '\$|\{|\}|^#' \
  | grep -vE '^my-app(:.*)?$' \
  | grep -vE '^[^:]*[A-Z<>]' \
  | grep -E '^[a-z0-9][a-z0-9._/-]*(:[a-zA-Z0-9._-]+)?$' \
  | awk '{
      slash = $0; sub(/.*\//, "", slash)
      if (slash !~ /:/) $0 = $0 ":latest"
      print
    }' \
  | sort -u)

count=$(printf '%s\n' "$IMAGES" | grep -c .)

if [[ $LIST_ONLY -eq 1 ]]; then
  printf '%s\n' "$IMAGES"
  exit 0
fi

{
  echo '#!/usr/bin/env bash'
  echo '#'
  echo "# 仓库内所有 Docker 镜像的批量拉取命令（共 $count 个）"
  echo '# 由 scripts/collect-images.sh 自动生成，请勿手工编辑。'
  echo '# 用法：bash scripts/pull-all-images.sh'
  echo ''
  printf '%s\n' "$IMAGES" | sed 's/^/docker pull /'
} > "$OUTPUT"

chmod +x "$OUTPUT"
echo "已生成 $count 条镜像拉取命令 -> $OUTPUT"
