#!/usr/bin/env bash
#
# 维护者工具:检查配置族命名法(starter/DESIGN.md §2.2)是否被遵守。
#
# 规则一:直接子键是"用户自选实例名"的家族,前缀下只有实例条目,形状按前缀语义分两种:
#   实现型前缀(spring.redis / spring.kafka / spring.gorm.mysql):
#     spring.<family>.<name>.*               一个实例,无 backend 字段
#     用 conf.BindEach(p, "${spring.<family>}", ...) 绑定
#   能力型前缀(spring.lock / spring.batch-repository / spring.outbox):
#     spring.<family>.<name>.backend=<impl>  认领该条目的实现(必填)
#     spring.<family>.<name>.*               该实例的完整配置
#     用 conf.BindByBackend(p, "${spring.<family>}", "<impl>") 认领
# 两种形状的门控都是同一个裸家族前缀 gs.OnProperty("spring.<family>")。不得再出现
# instances 桶、家族级 default 桶或 flatten.WithFallback。闭命名空间家族(discovery)
# 与单实例家族不受此限。
#
# 规则二:框架/生态侧的绑定根必须是 spring.(DESIGN §2.2)。应用自己加的字段用
# 应用自己的前缀,不属于本检查范围 —— 只扫框架侧目录且整体跳过 example/。
# 只查"显式写死前缀"的调用点(OnProperty / BindByBackend / BindEach / gs.Group /
# conf.Bind 第三参):value tag 里的点号宿主是相对键,无法静态分辨,故不查。
#
# 用法: bash scripts/check-config-namespace.sh
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

# 闭命名空间家族:子键名由框架决定(用户的实例名在更深一层),故不套条目模型。
# 新增例外必须在此显式登记,并同步 starter/DESIGN.md §2.2。
ALLOW="spring.discovery"

# 框架侧允许的绑定根(规则二)。logging 是启动期日志配置(容器 refresh 之前由
# gs_app 读取);source.* 是服务治理控制面的并列根(一个策略源一个根,见 DESIGN
# 控制面章节),两者都不在 spring. 下。新增豁免必须在此显式登记,并同步 DESIGN。
ALLOW_ROOTS="spring logging source"

fail=0
report() { printf '%s\n' "$1"; fail=1; }

# 1) 能力型家族 = BindByBackend 的 tag(只有这些才允许/要求 backend 字段)
families=$(grep -rhoE 'BindByBackend\[[^]]*\]\(p, "\$\{spring\.[a-zA-Z0-9._-]+\}"' \
             --include='*.go' starter/ \
           | grep -oE '\$\{spring\.[a-zA-Z0-9._-]+\}' \
           | sed 's/^\${spring\.//; s/}$//' | sort -u)
[ -n "$families" ] || { echo "no claimed family found — check the scan"; exit 1; }

# 2) 认领模型的 tag 必须是裸家族前缀:不得再挂在 instances 桶上
while IFS= read -r hit; do
  file="${hit%%:*}"; line="${hit#*:}"
  fam=$(printf '%s' "$line" | grep -oE '\$\{spring\.[a-zA-Z0-9._-]+\}' | head -1)
  case "$fam" in
    *".instances}") report "认领 tag 仍挂在 instances 桶上: $file ($fam)" ;;
  esac
done < <(grep -rn 'BindByBackend\[[^]]*\](p, "\${spring\.' --include='*.go' starter/ | grep -v '_test.go' || true)

# 3) 每个被认领的家族,门控必须是同一个裸家族前缀
while IFS= read -r fam; do
  if ! grep -rq "OnProperty(\"spring.$fam\")" --include='*.go' starter/ 2>/dev/null; then
    report "认领家族缺少同前缀门控: gs.OnProperty(\"spring.$fam\")"
  fi
done <<< "$families"

# 4) 旧模型必须绝迹:instances 桶 / 家族 default 桶 / WithFallback
while IFS= read -r hit; do
  report "仍在用 flatten.WithFallback: ${hit%%:*}"
done < <(grep -rn 'flatten\.WithFallback' --include='*.go' . | grep -v '/example' || true)

while IFS= read -r hit; do
  report "仍在用 instances 桶绑定/门控: $hit"
done < <(grep -rnE 'OnProperty\("spring\.[a-zA-Z0-9._-]+\.instances"\)|BindEach\(p, "\$\{spring\.[a-zA-Z0-9._-]+\.instances\}"' \
             --include='*.go' starter/ | grep -v '_test.go' | grep -v 'starter-discovery-' || true)

# 4b) 同一个家族不能同时使用两种模型:已走 BindByBackend 的家族不得再 BindEach
while IFS= read -r hit; do
  file="${hit%%:*}"; line="${hit#*:}"
  fam=$(printf '%s' "$line" | grep -oE '\$\{spring\.[a-zA-Z0-9._-]+\}' | head -1 | sed 's/^\${spring\.//; s/}$//')
  printf '%s\n' "$families" | grep -qx "$fam" && report "能力型家族又用 BindEach 绑定: $file ($fam)"
done < <(grep -rn 'BindEach(p, "\${spring\.' --include='*.go' starter/ | grep -v '_test.go' || true)

# 5) 共享注册助手(前缀是变量,如 gorm 的 Dialect.Prefix)必须走裸家族前缀
while IFS= read -r hit; do
  file="${hit%%:*}"; line="${hit#*:}"
  case "$line" in
    *".instances"*) report "计算前缀仍走 instances 桶: $file (${line##*:})" ;;
  esac
done < <(grep -rn 'OnProperty(d\.Prefix)\|BindEach(p, "\${" *+\|TagArg("\${" *+\|OnProperty(d\.Prefix + ' --include='*.go' starter/ | grep -v '_test.go' || true)

# 6) 框架/生态侧的绑定根必须是 spring.(规则二)
while IFS= read -r hit; do
  file="${hit%%:*}"; line="${hit#*:}"
  root=$(printf '%s' "$line" | grep -oE '"\$\{[a-zA-Z][a-zA-Z0-9._-]*|"[a-zA-Z][a-zA-Z0-9._-]*"' \
         | head -1 | sed 's/^"\$*{*//; s/^"//; s/\..*$//')
  [ -n "$root" ] || continue
  case " $ALLOW_ROOTS " in
    *" $root "*) ;;
    *) report "绑定根不是 spring. 前缀: $file (${root}.*)" ;;
  esac
done < <(grep -rnE 'gs\.OnProperty\("|BindByBackend\[[^]]*\]\(p, "\$\{|BindEach\(p, "\$\{|gs\.Group\("\$\{|conf\.Bind\([^,]+, *&[^,]+, *"\$\{' \
             --include='*.go' cloud/ spring/ log/ gs/ starter/ 2>/dev/null \
         | grep -v '/example' | grep -v '_test.go' | perl -ne 'next if /:\s*\/\//; print')

if [ "$fail" -eq 0 ]; then
  echo "config namespace OK — claimed families: $(printf '%s ' $families)"
else
  echo ""
  echo "规则见 starter/DESIGN.md §2.2;例外清单见本脚本 ALLOW。"
  exit 1
fi
