#!/usr/bin/env bash
#
# 维护者工具:检查插桩是否遵循观测规约。**规约的正文在 starter/DESIGN{,_CN}.md §3**,
# 这里只写执行面,不重复规则本身 —— 一份规则只有一个家。
#
# 规则一句话:同类型 → 同名、同型、同齐整,名字取能力不取实现。由三条原则支撑 ——
# 完整性(缺信号/缺成败维度是缺陷)、共同性(同族在**含义相同**的部分上一致)、
# 灵活性(组件特有字段允许)。两档模型:同名只在同义时才要求,`rpc.grpc.status_code`
# 这类各家取值词表不同的键**不要求**同名。
#
# 本脚本只查前两条。**它不检查"有没有多余的键"** —— 那是第三条原则明确许可的
# (scheduler 的 reason、gin 的 request_id 都合法)。
#
# 因此族用"共同内容清单"而不是"词汇表比对":族规列出一组必须出现的东西,
# 每个成员都得有、且同名同型;清单之外的东西一律不管。加一个族 = 加一段族规。
#
# client 侧的"齐整"已从成员挪到**唯一的发射点**上(resilience 的观测层):
# client starter 不再自建 span/指标/访问日志,只**声明**每个操作是什么
# (observability.WithOperation)并把调用路由进 executor。于是:
#   * 声明族(DB、消息、email)—— 查"声明齐不齐",并查它**没有**退回去自建;
#   * 发射点 —— 唯一的发射点一次性满足齐整,在那里查一次,别处不再查。
#
# 分节(每节一种机制,别把它们的判据互相套用):
#   §声明族  client 后端族(DB、消息、email):成员靠"声明了该族的 Metric 前缀"识别
#   §发射点  唯一的发射点一次性满足齐整(span/两级时长/在途/访问日志)
#   §仪器    三条横向规则:tracer 不得缓存、gauge 不用创建期回调、同名同描述符
#   §discovery 后端在自己的缝上上报(委托调用点存在性,不是名字)
#   §config   配置源完全委托 observability.RefreshConf:查接线,且不得自建仪器
#   §底线     自建插桩但无同类的单例:只有完整性与可 join 可查
#   §委托     信号全部来自共享层:查接线还在不在
#   §cloud    cloud 域包的身份类日志键必须能 join
#   §守卫/正向 有插桩却没归类 = 漏检;必须插桩却没插桩 = 缺陷
#
# 每节末尾都有一条"未扫到任何成员即失败"的兜底:空结果不是"没有问题",是扫描坏了 ——
# 静默假绿是本脚本最该避免的失败模式。
#
# 用法: bash scripts/check-observability.sh
set -uo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.." || exit 1

fail=0
report() { printf '%s\n' "$1"; fail=1; }

# 扫描用的临时目录(跑完删)
TMPDIR_PREP=$(mktemp -d)
trap 'rm -rf "$TMPDIR_PREP"' EXIT

# ── 工具 ────────────────────────────────────────────────────────────────

# metric_labels 打印一个文件里所有在 metric.WithAttributes(...) 内声明的 attribute 键,每行一个。
# 用括号配平而非行匹配,因为属性列表经常跨行。
# 不区分具体仪器:同族的 duration 与 active_requests 共用身份 label,
# 差别只在 status,按并集判定足够;区分仪器名的做法试过,正则很脆且会静默失配。
metric_labels() {
  local src="$1"
  awk '
    function keys_of(seg,   k) {
      while (match(seg, /attribute\.[A-Za-z0-9]+\("[^"]*"/)) {
        k = substr(seg, RSTART, RLENGTH)
        sub(/^.*\("/, "", k); sub(/"$/, "", k)
        print k
        seg = substr(seg, RSTART + RLENGTH)
      }
    }
    BEGIN {
      while ((getline line < ARGV[1]) > 0) src = src "\n" line
      close(ARGV[1])
      rest = src
      while (match(rest, /metric\.WithAttributes\(/)) {
        body = substr(rest, RSTART + RLENGTH)
        depth = 1; i = 1
        while (i <= length(body) && depth > 0) {
          c = substr(body, i, 1)
          if (c == "(") depth++
          else if (c == ")") depth--
          if (depth == 0) break
          i++
        }
        keys_of(substr(body, 1, i - 1))
        rest = substr(body, i + 1)
      }
    }' "$1"
}

# attr_keys 打印文件里所有 attribute 键(span 属性与 metric label 一起)。
attr_keys() {
  grep -oE 'attribute\.[A-Za-z0-9]+\("[^"]*"' "$1" 2>/dev/null \
    | sed 's/^.*("/"/; s/"$//; s/^"//' | sort -u
}

# log_keys 打印文件里所有结构化日志字段的键。取"任何 log.Xxx(\"...\")"再排掉已知的非字段构造器,
# 而不是白名单列字段构造器 —— 后者漏一个(最初就漏了 `log.Float`)会让整族静默误报。
log_keys() {
  grep -oE 'log\.[A-Za-z0-9]+\("[^"]*"' "$1" 2>/dev/null \
    | grep -vE 'log\.(Register|BuildTag|Msg)' \
    | sed 's/^.*("/"/; s/"$//; s/^"//' | sort -u
}

# tagged_log_keys 只取"该组件自己的观测行"(tag 不是 log.TagAppDef 的那种)里的字段键。
#
# 为什么按 tag 收窄:可 join 这条不变量针对的是**解释自己指标/span 的那行日志**。一行
# 走 log.TagAppDef 的日志是这个组件的普通应用日志(启动、路由、调度器的 fire-time 告警),
# 它既不是访问日志、也不带该组件观测词汇的身份,拿它去 join 指标是把规则套错了对象。
# (loadbalance 的 address/label、transaction 的 saga/transaction、scheduling 的 key/task
# 都只出现在 TagAppDef 行上;若连它们也算,规则就会逼着代码把普通日志改成指标词汇。)
#
# 用括号配平剥出每个 log.X(...) 调用,含 log.TagAppDef 的整个跳过 —— 属性列表经常跨行,
# 按行过滤会把同一调用的键一起漏掉。
tagged_log_keys() {
  awk '
    function emit(seg,   k, fn) {
      while (match(seg, /log\.[A-Za-z0-9]+\("[^"]*"/)) {
        k = substr(seg, RSTART, RLENGTH)
        fn = k; sub(/\(.*/, "", fn); sub(/^log\./, "", fn)
        # 与 log_keys 同一个排除表:这些构造器带的字符串是消息/注册名,不是字段键。
        if (fn != "Register" && fn != "BuildTag" && fn != "Msg") {
          sub(/^[^"]*"/, "", k); sub(/"$/, "", k)
          print k
        }
        seg = substr(seg, RSTART + RLENGTH)
      }
    }
    BEGIN {
      while ((getline line < ARGV[1]) > 0) src = src "\n" line
      close(ARGV[1])
      rest = src
      while (match(rest, /log\.[A-Za-z0-9]+\(/)) {
        start = RSTART + RLENGTH
        body = substr(rest, start)
        depth = 1; i = 1
        while (i <= length(body)) {
          c = substr(body, i, 1)
          if (c == "(") depth++
          else if (c == ")") { depth--; if (depth == 0) break }
          i++
        }
        if (substr(body, 1, i - 1) !~ /log\.TagAppDef/) emit(substr(body, 1, i - 1))
        rest = substr(rest, start + i)
      }
    }' "$1" | sort -u
}

# code_only 打印去掉注释后的源码。**登记表的证据必须落在真实调用点上**:
# 注释里、文档里提到同一个名字不算接入点 —— 否则把接线删掉、注释留着,登记照样"通过",
# 登记表就成了免检牌。这不是假想:实测 kitex 的 tracing.NewServerSuite() 在 2 个
# USAGE 文档与 1 处注释里都出现,只按原始源码 grep 时,删掉真正的调用点也不报错。
#
# 只去整行注释与块注释;行尾注释保留(在那里切会把字符串里的 // 一起切掉,例如
# "https://…",反而可能截掉同一行后面的真代码)。各族的证据都锚在调用形态上(带 \(),
# 行尾注释碰巧写出同样形态的概率可以忽略。
code_only() {
  perl -0777 -pe 's{/\*.*?\*/}{}gs; s{^\s*//.*$}{}gm' "$1"
}

# component_src 拼接一个组件目录下全部非测试源码(排除 example*),输出到 $2。
# maxdepth 3,不是 2:日志桥这类内部包在 internal/<pkg>/ 下,是第 3 层
# (kitex/kratos 的 RegisterRPCTag 就写在 internal/logger/logger.go,漏掉 = 静默误报)。
# 排除 example*:示例程序不是组件的插桩,把它们拼进来只会**多出**属性键,
# 从而掩盖真实的缺失 —— 只能造成假绿,不能造成假红。
comp_dir() {
  local path="$1"
  if [ -d "starter/$path" ]; then printf '%s\n' "starter/$path"; return 0; fi
  find starter -maxdepth 2 -type d -name "$path" 2>/dev/null | head -1
}

component_src() {
  find "$1" -maxdepth 3 -name '*.go' ! -name '*_test.go' \
    ! -path '*/example/*' ! -path '*/example-*/*' ! -path '*/examples/*' -exec cat {} + > "$2" 2>/dev/null
}

# comp_of 把组件目录路径收敛成登记用的组件名(去掉 starter/ 与 experimental/ 前缀)。
comp_of() {
  printf '%s' "$1" | sed 's|^starter/experimental/||; s|^starter/||; s|/$||'
}

# CLASSIFIED 累积所有已归节的组件名,末尾的反向守卫靠它兜"有插桩却没归类"。
# (实验目录下的组件在归节时已剥掉 experimental/ 前缀 —— 守卫比对的也是剥过前缀的名字。)
CLASSIFIED=''

# ── 声明族:client 侧只声明,发射在 resilience 的上报链上 ─────────────────
#
# 参数:族名 Metric 前缀 有界属性键列表(逗号或空格分隔的多个键)
#
# 成员识别靠"声明了本族的 Metric 前缀"(Metric: "db.client"),而不靠"建了本族的仪器" ——
# 后者正是本模型拆掉的东西,再用它识别会让整族静默熄灭(成员一个也扫不到)。
# 因此这里额外要求 WithOperation 在场,免得只写了个前缀字面量的文件被误当成员。
#
# 每个成员查两类、且**方向相反**:
#   正:声明齐不齐 —— WithOperation 在场、Metric 前缀对、有界属性键齐、带 LogTag、
#       自己的 access tag 已注册、调用确实被路由进 executor(声明才读得到);
#   负:没有退回去自建 —— 不得出现 otel.Tracer(span 归发射点)、不得出现
#       Float64Histogram/Int64UpDownCounter(operation 指标归发射点)。
# 齐整本身不在这里查 —— 它是发射点的义务,见 §发射点。
#
# 允许的例外(连接的**非**per-call 遥测):连接状态计数器(mqtt/nats/rabbitmq 的
# Int64Counter(messaging.client.connection.state_changes))不在禁止之列 —— 它由客户端库
# 自己的连接回调驱动,不是每调用信号,归 starter 自己。故负检查只禁 span 与
# duration/in-flight 两类仪器,不去碰 Int64Counter。
declare_members() {
  local prefix="$1" builder="${2:-}" d src
  for d in starter/*/ starter/experimental/*/; do
    [ -d "$d" ] || continue
    case "$d" in starter/experimental/|*/example/|*/example-*/|*/examples/) continue;; esac
    src=$(find "$d" -maxdepth 3 -name '*.go' ! -name '*_test.go' \
      ! -path '*/example/*' ! -path '*/example-*/*' ! -path '*/examples/*' -exec cat {} + 2>/dev/null)
    # 三种声明形态都算成员:逐 starter 的旧字面量(Metric: "prefix" + WithOperation)、
    # 内联的 chain.Observe 字面量(chain.Metric{Name: "prefix"})、以及 cloud 里的族构造器
    # chain.<Builder>Op()(声明随构造器走,成员只调用它)。少任何一种,整族都会"静默熄灭"。
    # here-string, not `printf | grep -q`: see the note in check_declare.
    if [ -n "$builder" ]; then
      # 构造器族只认构造器调用:字面量形式(chain.Observe{})属于自己发射的
      # observability-only 组件,不能因为写了同一个 Metric 前缀就被算成声明式成员。
      grep -qE "chain\.${builder}Op\(" <<<"$src" || continue
      printf '%s\n' "${d%/}"
      continue
    fi
    grep -qE "(Metric|Name): *\"$prefix\"" <<<"$src" || continue
    grep -qE 'observability\.WithOperation\(|chain\.Observe\{' <<<"$src" || continue
    printf '%s\n' "${d%/}"
  done
}

# 声明族成员"有没有退回去自建仪器"的判据。
# descscan 输出仪器清单,每行 `<L|P>\t名字或模板\t仪器类型\t单位\t描述`。
#   L = 名字是字面量;P = 名字由 `前缀+"后缀"` 拼出(记后缀模板)。
# 用 perl 而不是 grep:名字、描述、单位常跨行,且描述本身可能是拼接表达式,需要括号配平。
descscan() {
  cat <<'PERL'
use strict; use warnings;
local $/; my $src = <STDIN> // '';
my %INSTR = map { $_ => 1 } qw(Float64Histogram Int64Histogram Float64Counter Int64Counter
  Float64UpDownCounter Int64UpDownCounter Float64ObservableGauge Int64ObservableGauge
  Float64Gauge Int64Gauge Float64ObservableCounter Int64ObservableCounter);
sub body {
  my ($s, $i) = @_; my $d = 0; my $out = '';
  for (my $j = $i; $j < length($s); $j++) {
    my $c = substr($s, $j, 1);
    if ($c eq '(') { $d++; next if $d == 1; }
    elsif ($c eq ')') { $d--; return $out if $d == 0; }
    $out .= $c;
  }
  return $out;
}
sub topcomma {
  my ($s) = @_; my $d = 0; my $c = '';
  for my $ch (split //, $s) {
    if ($ch =~ /[(\[{]/) { $d++ } elsif ($ch =~ /[)\]}]/) { $d-- }
    elsif ($ch eq ',' && $d == 0) { return $c }
    $c .= $ch;
  }
  return $s;
}
sub opt {
  my ($seg, $name) = @_;
  return '' unless $seg =~ /\Q$name\E\s*\(/;
  my $b = body($seg, $-[0] + length($name));
  $b =~ s/^\s+|\s+$//g; return $b;
}
while ($src =~ /\.([A-Za-z0-9_]+)\s*\(/g) {
  my $instr = $1; next unless $INSTR{$instr};
  my $args = body($src, $-[0] + length($1) + 1);
  my $a1 = topcomma($args); $a1 =~ s/^\s+|\s+$//g;
  my ($kind, $name);
  if ($a1 =~ /^"/) { $kind = 'L'; ($name = $a1) =~ s/^"//; $name =~ s/".*$//s; }
  elsif ($a1 =~ /"([^"]*)"\s*$/) { $kind = 'P'; $name = $1; }
  else { next }
  print join("\t", $kind, $name, $instr, opt($args, 'WithUnit'), opt($args, 'WithDescription')), "\n";
}
PERL
}
#
# 按**指标名**查,不按方法名拼写查:OTel 的仪器构造器是一个封闭的定长集合,而**指标名
# 永远是第一个参数** —— 于是"哪个拼写被禁"这种规则会随 OTel 加新仪器(Int64Gauge…)漂,
# "哪个**指标**被建出来"不会。规则因此是:声明族成员建出的每一个仪器,其名字都必须在
# 登记表里;表里只放**非 per-call** 的信号 —— 它们不在发射点的齐整性范围内,成员可以
# 自建;其余一律归发射点。
#
# 登记的非 per-call 仪器(每项都要能说出"为什么它不是每调用一条"):
#   * messaging.client.connection.state_changes —— 连接状态迁移,与调用次数无关(nats / mqtt / rabbitmq)
#
# 边界(写明白,免得以为它拦得住一切):解析器只认**第一个参数是字面量**的构造调用。名字
# 非常量(如 bigcache 的缓存 gauge,名字来自它的 stats 表)的仪器扫不到,因此也报不出 ——
# 这是刻意的取舍:另一条路是把"非常量名"一律报出来,代价是给一个合法的登记项常年报警。
DECLARE_EXTRA_INSTRUMENTS=" messaging.client.connection.state_changes "

check_self_built_instruments() {
  local fam="$1" comp="$2" code="$3" name
  # 复用 §仪器 那段同一个解析器(它做括号配平,跨行、选项里带括号都不怕),不另写正则:
  # 两处对"什么算一个仪器"的定义必须一致,否则两个规则会互相打架。
  descscan > "$TMPDIR_PREP/descscan.pl"
  while IFS=$'\t' read -r kind name instr unit desc; do
    [ -n "$name" ] || continue
    case "$DECLARE_EXTRA_INSTRUMENTS" in
      *" $name "*) ;;
      *) report "[$fam] $comp: 自建仪器 $name —— per-call 信号归发射点(只有登记的非 per-call 仪器可自建)" ;;
    esac
  done < <(perl "$TMPDIR_PREP/descscan.pl" < "$code")
}

check_declare() {
  local fam="$1" prefix="$2" attrs="$3" needs_kind="${4:-}" builder="${5:-}"
  local d comp src code k n=0 nkind=0 bsrc
  local members
  members=$(declare_members "$prefix" "$builder")
  # 与族规同一个防漏检要求:扫不到任何成员不是"这个族还没有成员",是声明字面量漂了。
  [ -n "$members" ] || { report "[$fam] 未扫到任何成员 —— 声明字面量 $prefix 可能已与代码漂开(整族静默熄灭)"; return; }

  # 构造器形态:声明住在 cloud 的 chain 包里,对族查一次,而不是逐成员查。
  if [ -n "$builder" ]; then
    bsrc="cloud/governance/dataplane/outbound/chain/operation.go"
    grep -qE "metric${builder} *= *\"$prefix\"" "$bsrc" \
      || report "[$fam] 构造器 chain.${builder}Op 的 Metric 前缀不是 \"$prefix\"(词汇须与发射点同名)"
    for k in $attrs; do
      grep -q "attribute\.String(\"$k\"" "$bsrc" \
        || report "[$fam] 构造器 chain.${builder}Op 声明缺有界属性 $k(有界属性进 metric label/span/日志)"
    done
  fi

  for d in $members; do
    n=$((n+1))
    comp=$(comp_of "$d")
    CLASSIFIED="$CLASSIFIED $comp"
    src="$TMPDIR_PREP/decl_$(printf '%s' "$comp" | tr '/' '_').go"
    component_src "$d" "$src"
    code="$src.code"
    code_only "$src" > "$code" 2>/dev/null || cp "$src" "$code"

    if [ -n "$builder" ] && grep -qE "chain\.${builder}Op\(" "$code"; then
      # 构造器成员:声明是构造器的,成员自己欠的是三件事 —— 调用路由进 executor、
      # 注册自己的 access 日志 tag、不退回去自建仪器。
      grep -qE 'ExecutorFor\(|resilience\.Run\(|exec\.Execute\(|chain\.Run\(' "$code" \
        || report "[$fam] $comp: 调用未路由进 resilience executor —— chain.${builder}Op 的声明不会被任何人读到"
      grep -qE 'RegisterAppTag\([^)]*"access"' "$code" \
        || report "[$fam] $comp: 未注册自己的 access 日志 tag(访问日志的 tag 归 client 自己)"
      grep -qE 'otel\.Tracer\(' "$code" \
        && report "[$fam] $comp: 自建 span(otel.Tracer)—— span 归发射点,client 只声明"
      check_self_built_instruments "$fam" "$comp" "$code"
      if [ "$needs_kind" = kind ]; then
        nkind=$((nkind+1))
        # 消息族经构造器声明方向:producer 侧调用 chain.MessagingOp 并按方向传入
        # SpanKindProducer,consumer 侧经 InboundFor + MessagingServerOp(固定 Consumer)。
        grep -qE 'trace\.SpanKindProducer' "$code" \
          || report "[$fam] $comp: chain.${builder}Op 调用未按方向声明 Producer span kind"
        if [ -d "$d/consumer" ]; then
          grep -qE 'InboundFor\(' "$code" \
            || report "[$fam] $comp: consumer 未路由进 InboundFor —— MessagingServerOp 的声明不会被读到"
          grep -qE 'MessagingServerOp\(' "$code" \
            || report "[$fam] $comp: consumer 未声明 MessagingServerOp"
        fi
      fi
      continue
    fi

    # 正:声明齐不齐(字面量形态:旧式 observability.WithOperation,或内联 chain.Observe)
    grep -qE "(Metric|Name): *\"$prefix\"" "$code" \
      || report "[$fam] $comp: 声明的 Metric 前缀不是 \"$prefix\""
    grep -qE 'observability\.WithOperation\(|chain\.Observe\{' "$code" \
      || report "[$fam] $comp: 未声明 operation(缺 observability.WithOperation / chain.Observe)"
    for k in $attrs; do
      grep -q "attribute\.String(\"$k\"" "$code" \
        || report "[$fam] $comp: 声明缺有界属性 $k(有界属性进 metric label/span/日志)"
    done
    grep -qE 'LogTag:|Log: *chain\.Log\{' "$code" \
      || report "[$fam] $comp: 声明的 Operation 未带 LogTag(访问日志的 tag 归 client 自己)"
    grep -qE 'RegisterAppTag\([^)]*"access"' "$code" \
      || report "[$fam] $comp: 未注册自己的 access 日志 tag"
    grep -qE 'ExecutorFor\(|resilience\.Run\(|exec\.Execute\(|chain\.Run\(' "$code" \
      || report "[$fam] $comp: 调用未路由进 resilience executor —— 声明不会被任何人读到"

    # 负:不得退回自建(齐整归发射点)
    grep -qE 'otel\.Tracer\(' "$code" \
      && report "[$fam] $comp: 自建 span(otel.Tracer)—— span 归发射点,client 只声明"
    check_self_built_instruments "$fam" "$comp" "$code"

    # 消息族额外的一条:声明必须带 span kind。一条 publish / consume 在 trace 上是一条
    # producer→consumer 的边,丢了它就只剩 internal,跨服务的拓扑断在这里。方向由 client
    # 自己知道(只有它知道这次是发还是收),所以判据也落在它的声明上。
    if [ "$needs_kind" = kind ]; then
      nkind=$((nkind+1))
      grep -qE 'SpanKind:' "$code" \
        || report "[$fam] $comp: 声明未带 SpanKind —— 消息族的 producer/consumer 边不能省"
      grep -qE 'SpanKind:[[:space:]]*(spanKind\(|trace\.SpanKind(Producer|Consumer))' "$code" \
        || report "[$fam] $comp: SpanKind 未按方向声明(publish=Producer / consume=Consumer)"
    fi
  done
  # 防漏检:要求查 kind,却一个都没查到,是规则静默失效(前缀漂了 → 没有成员 → 上面已报,
  # 但成员在、只是这条路没走,同样要报)。
  [ "$needs_kind" != kind ] || [ "$nkind" -gt 0 ] \
    || report "[$fam] span kind 规则静默失效(扫到成员但一个都没查)"
  echo "[$fam] 成员 $n 个(声明式)"
}

# ── 声明式 server 成员(方向相反,模型相同)────────────────────────────
#
check_declare DB 'db.client' 'db.system db.operation' '' DB
check_declare email 'email.client' 'email.system email.operation'
check_declare 消息 'messaging.client' 'messaging.system messaging.operation' kind Messaging

# ── 只实现可观测:对 executor 不友好的 client ─────────────────────────────
#
# 这些组件对 executor 缝不友好,不走 resilience executor / inbound 准入;
# 义务只有可观测 —— 它们各自持一个 observability.OperationObserver / ServerObserver,
# 由它发 span/指标/访问日志,词汇与发射点一致(同样的 metric 名与 label)。
#
# 本轮**不**为这一档写判定规则(判据待定),只把它们归入 CLASSIFIED,否则末尾的反向守卫
# 会报「未归类」。成员靠目录存在性校验,避免登记表漂移成免检牌。
check_observability_only() {
  local comp dir n=0
  for comp in "$@"; do
    dir=$(comp_dir "$comp")
    [ -n "$dir" ] || { report "[仅可观测] $comp: 目录不存在(登记漂移)"; continue; }
    n=$((n+1))
    CLASSIFIED="$CLASSIFIED $comp"
  done
  [ "$n" -gt 0 ] || report "[仅可观测] 未扫到任何成员 —— 本段静默失效"
}

# 对 executor 不友好、只要求实现可观测的成员:HTTP server 族、webhook 等。它们自建发射(经
# observability.OperationObserver),不声明给发射点、不接治理。判据本轮不定,只归类,
# 否则末尾反向守卫会把它们报成「未归类」。消息族已是有声明式判定的成员(见上方),不再列在这里。
check_observability_only \
  starter-webhook starter-http/server

# ── 原登记缺口:mongodb 已闭合 ─────────────────────────────────────────────
#
# starter-mongodb 曾是唯一不走声明式的 client(driver v2 没有 per-command 钩子,只能在
# command 层用 CommandMonitor 自建发射)。它现在是普通的声明式成员:chain.DBOp 声明、
# ExecutorFor 路由,由上面的 DB 族一并检查,不再单列。


# ── 发射点:唯一的发射点一次性满足齐整 ──────────────────────────────────
#
# 完整性这条原则以前逐组件查("每个组件都要有 span/时长/在途/一行访问日志")。现在它
# 是**一个**发射点的义务,故在这里查一次 —— 客户端的齐整靠声明(见 §声明族),
# 发射点靠这段。发射点位于 cloud/governance/dataplane/outbound/observe(已从 resilience 迁出:可观测依赖
# 服务治理,而非反过来),查的是 cloud/governance/dataplane/outbound/observe/client.go 的 call 发射,
# 仪器名则在同包的 executor.go:
#   * 调用级 span(otel.Tracer( 开的那个),形状是 SpanKindInternal;
#   * 两级时长:operation.duration(整次调用,含重试与退避)与 attempt.duration(每次下游尝试);
#   * 在途 gauge active_requests(整次调用,与 span 同跨度);
#   * 永远开启的 resilience.client.calls{status}(不分声明与否,落进兜底路径);
#   * 每调用一行访问日志,且分级正确:失败 Warn、带 Detail 的成功 Debug(惰性)、
#     不带 Detail 的成功 Info;状态与时长字段是 status / duration_ms。
#   * Detail 不得进 metric label —— 发射时给指标用的只有 Attrs(callLabels(op.Attrs, ...))。
check_emitter() {
  local f="cloud/governance/dataplane/outbound/observe/client.go"
  local g="cloud/governance/dataplane/outbound/observe/client.go"
  [ -f "$f" ] || { report "[发射点] $f 不存在 —— 发射点漂移,client 侧信号无处发出"; return; }

  grep -qE 'otel\.Tracer\(' "$f" \
    || report "[发射点] 未开调用级 span"
  grep -qE 'prefix\+"\.operation\.duration"' "$f" \
    || report "[发射点] 缺调用级时长 <prefix>.operation.duration"
  grep -qE 'prefix\+"\.attempt\.duration"' "$f" \
    || report "[发射点] 缺尝试级时长 <prefix>.attempt.duration"
  grep -qE 'prefix\+"\.active_requests"' "$f" \
    || report "[发射点] 缺在途 gauge <prefix>.active_requests"
  grep -qE '"resilience\.client\.calls"' "$f" "$g" \
    || report "[发射点] 缺永远开启的 resilience.client.calls{status}"
  # 每调用一行访问日志,且分级覆盖三档。分开断言:合成一条会让"少了某一档"混过去。
  grep -qE 'log\.Warn\(' "$f" \
    || report "[发射点] 访问日志缺失败档(Warn)"
  grep -qE 'log\.Debug\(' "$f" \
    || report "[发射点] 访问日志缺带 Detail 的成功档(Debug,惰性)"
  grep -qE 'log\.Info\(' "$f" \
    || report "[发射点] 访问日志缺无 Detail 的成功档(Info)"
  grep -qE 'log\.Float\("duration_ms"' "$f" \
    || report "[发射点] 访问日志缺 duration_ms"
  grep -qE '"status"' "$f" \
    || report "[发射点] 访问日志缺 status"
  # Detail 与 Attrs 的分界:给指标上标签的必须是 callLabels(op.Attrs, ...),不是 op.Detail。
  grep -qE 'callLabels\(op\.Attrs' "$f" \
    || report "[发射点] metric label 未限定在声明 Attrs(Detail 可能进了 label)"
  # Detail 的另一半:它还必须进 span 属性 —— Detail 的定义是"span + 日志",只进日志就
  # 漏了一半。断言落在 spanAttrs 的函数体上,不是全文:全文里 op.Detail 也出现在写日志
  # 的那一行,全文 grep 等于没查(这正是这条规则此前"没有执行面"的原因)。
  local spanattrs
  spanattrs="$(awk '/^func .*spanAttrs\(/{f=1} f{print} f && /^}/{exit}' "$f")"
  grep -q 'op\.Detail' <<<"$spanattrs" \
    || report "[发射点] Detail 未进 span 属性(spanAttrs 里没有 op.Detail)—— Detail = span + 日志"
  echo "[发射点] 单点发射(span/两级时长/在途/status 计数/访问日志)"
}

# ── 仪器规约:三条横向规则(不属于任何族)────────────────────────────────
#
# 逐文件扫 cloud/ 与 starter/ 的非测试、非 example 源码(注释先剥掉:注释里提到不算
# 证据)。三条规则都无族可依 —— 族的成员靠"建了该族仪器"识别,而这三条问的是**仪器本身
# 建得对不对**,任何文件都适用:
#
#   1. **tracer 不得缓存。** `otel.Tracer(...)` 必须在用点现调(紧跟 `.Start(`)。存进包级
#      变量或结构体字段,provider 更换后缓存指向旧 provider —— 之后 span 静默丢失,而代码
#      看上去完全正常。
#   2. **gauge 不得用创建期回调。** ObservableGauge 只能用 `meter.RegisterCallback` 挂回调。
#      创建期回调(`metric.WithInt64Callback`)在仪器尚不可观测时会被丢弃,且不可追加、不可
#      注销;RegisterCallback 可多回调、可注销。
#   3. **同名同描述符。** 同一个 metric 名在不同模块必须同型、同单位、同描述 —— OTel 按
#      (name, unit, description) 去重,同进程内第二个注册者的描述被静默丢弃。名字是运行时
#      拼出来的(`prefix+".operation.duration"`)按各自模板比对,不会与字面名互撞。
#
# 每条都带"扫不到即失败"的兜底:空结果不是"没有问题",是扫描坏了 —— 与各族同一口径。

# KNOWN_MULTI_DESC:同一 metric 名存在多于一种描述、当前**接受**的登记表。登记的是"待统一
# 的既有分歧",不是设计许可。新增一项必须在此登记并同步 starter/DESIGN{,_CN}.md §3。
#   * http./rpc.server.* —— 服务端族本轮未迁移(见 starter/DESIGN.md §3),各 starter
#     各写各的措辞;迁移时统一到 OTel semconv 的官方描述。
# messaging.client.connection.state_changes 曾在此:三家把 system 名写进了描述,已统一为
# 中性措辞("reported by the messaging client")并从表里摘除 —— system 由 messaging.system
# 标签表达,描述里再写一遍是同一个信息两处维护。
#   * `.active_requests` —— 这一项**不是待统一**,是扫描器的固有限制:名字是 `前缀+后缀`
#     模板时,扫描器只看得见后缀,而 resilience 的发射点里有**两个**同后缀的构造器
#     (客户端在途 `operationInstruments`、入站在途 `serverOperationInstruments`),它们的
#     真名不同(db.client.active_requests vs http.server.active_requests)、描述本就该不同。
#     按后缀比等于拿两个指标互相比 —— 与其为了讨好扫描器把两者描述改成同一句(那是拿文档
#     迁就工具),不如把这条限制登记下来。字面量名字不受影响,仍全局严格比。
KNOWN_MULTI_DESC="http.server.request.duration http.server.active_requests
rpc.server.request.duration rpc.server.active_requests rpc.server.request_count
.active_requests"


check_instrument_hygiene() {
  local f code hit entries known new n_tracer=0 n_gauge=0
  descscan > "$TMPDIR_PREP/descscan.pl"
  : > "$TMPDIR_PREP/metrics.tsv"
  for f in $(find cloud starter -name '*.go' ! -name '*_test.go' \
             ! -path '*/example/*' ! -path '*/example-*/*' ! -path '*/examples/*' 2>/dev/null | sort); do
    code="$TMPDIR_PREP/hyg_$(printf '%s' "$f" | tr '/' '_')"
    code_only "$f" > "$code" 2>/dev/null || cp "$f" "$code"

    if grep -q 'otel\.Tracer(' "$code"; then
      n_tracer=$((n_tracer + 1))
      # 现调形态是 `otel.Tracer(x).Start(...)` —— 同一行必带 .Start(。带不上的就是被拿走了。
      hit="$(grep -n 'otel\.Tracer(' "$code" | grep -v '\.Start(')"
      [ -z "$hit" ] || report "[仪器] $f: tracer 非用点现调(疑被缓存):$hit"
      grep -qE '^[[:space:]]*[A-Za-z_][A-Za-z0-9_]*[[:space:]]+(oteltrace|trace)\.Tracer[[:space:]]' "$code" \
        && report "[仪器] $f: 结构体字段缓存了 tracer —— tracer 必须用点现调"
    fi

    if grep -q 'ObservableGauge(' "$code"; then
      n_gauge=$((n_gauge + 1))
      grep -qE 'With(Int64|Float64)Callback\(' "$code" \
        && report "[仪器] $f: ObservableGauge 用了创建期回调 —— 应为 meter.RegisterCallback"
    fi

    perl "$TMPDIR_PREP/descscan.pl" < "$code" \
      | awk -F'\t' -v F="$f" '{print $0"\t"F}' >> "$TMPDIR_PREP/metrics.tsv"
  done
  [ "$n_tracer" -gt 0 ] || report "[仪器] 扫不到任何 otel.Tracer( —— tracer 规则静默失效"
  [ "$n_gauge"  -gt 0 ] || report "[仪器] 扫不到任何 ObservableGauge( —— gauge 规则静默失效"
  entries=$(wc -l < "$TMPDIR_PREP/metrics.tsv" | tr -d ' ')
  [ "$entries" -gt 0 ] || report "[仪器] 扫不到任何 metric 仪器 —— 同名同描述符规则静默失效"

  # 同名不同(型|单位|描述)的项。名字碰巧相同的不同仪器(如 P 模板与 L 字面名)不会互撞,
  # 因为键就是名字本身。
  new=''
  local known_list
  known_list=" $(printf '%s' "$KNOWN_MULTI_DESC" | tr '\n' ' ') "
  for known in $(awk -F'\t' '
      { k=$2; v=$3"|"$4"|"$5; if (!(k SUBSEP v in s)) { s[k SUBSEP v]=1; n[k]++ } }
      END { for (k in n) if (n[k] > 1) print k }
    ' "$TMPDIR_PREP/metrics.tsv" | sort); do
    printf '%s\n' "$known_list" | grep -q " $known " || new="$new $known"
  done
  [ -z "$new" ] || report "[仪器] 同名不同描述符(未登记):$(printf '%s ' $new)—— 统一措辞,或登记进 KNOWN_MULTI_DESC"
  echo "[仪器] tracer 现调 $n_tracer 文件 / gauge 回调 $n_gauge 文件 / 仪器 $entries 条"
}

# ── discovery 族:后端在自己的缝上上报 ───────────────────────────────────
#
# 规则来自 starter/DESIGN{,_CN}.md §3「Discovery backends report at their own seams」,
# 原先由 scripts/check-registry-observability.sh 单独跑,现已并入本脚本 —— 一个入口,
# 免得"例外表在哪"有两份答案。
#
# 为什么查"上报点"而不是"接口装饰":自愈重注册不经过 discovery.Registrar 接口,
# 只在后端自己的漏斗里(etcd publish / zk createNode / consul upsert),所以
# "在接口外面包一层"看起来合规却漏掉最高价值的信号。名字全部落在 cloud/discovery/observe.go,
# 后端从不自己命名 instrument —— 本段查的是"调用确实存在于模块内"。
#
# 无自愈路径的后端:存活由 SDK 自身的 ephemeral 心跳维持,故永远不产出 self_heal 上报。
# 新增例外必须在此登记,并同步 starter/DESIGN{,_CN}.md §3。
NO_SELF_HEAL="nacos"

# 无注册写侧的后端(k8s):集群内平台已经把每个 Pod 注册在 Service 之后,故它只做读侧发现,
# 没有 registrar。规则 2/2b 的三个注册操作与 Reason 对它无对象;规则 1 与规则 3 照旧适用。
# 新增例外必须在此登记,并同步 starter/DESIGN{,_CN}.md §3。
NO_REGISTRAR="k8s"

check_discovery() {
  local b dir backends synced
  backends=$(ls -d starter/starter-discovery-* 2>/dev/null \
             | sed 's|^starter/starter-discovery-||' | sort)
  [ -n "$backends" ] || { report "[discovery] 未扫到任何后端 —— 本段静默失效"; return; }

  for b in $backends; do
    dir="starter/starter-discovery-$b"

    # 1) 后端名常量(指标的 system 属性取值)
    grep -q "obsSystem = " "$dir/starter.go" 2>/dev/null \
      || report "[discovery] $b: starter.go 未定义 obsSystem(后端名/指标 system 属性)"
    CLASSIFIED="$CLASSIFIED starter-discovery-$b"

    # 2) & 2b) 写侧:只对真正有 registrar 的后端要求
    case " $NO_REGISTRAR " in
      *" $b "*) ;;
      *)
        has_call() { grep -rq "$1" --include='*.go' --exclude='*_test.go' "$dir"; }
        # 上报走块自己的 observer 层(cloud/discovery.Observer),不写包级状态:
        # 匹配的是方法名,实例变量名随各后端自便。
        has_call '\.RegisterAttempt(' \
          || report "[discovery] $b: 未上报 RegisterAttempt(注册,含自愈重注册)"
        has_call '\.DeregisterAttempt(' \
          || report "[discovery] $b: 未上报 DeregisterAttempt"
        has_call '\.WeightChange(' \
          || report "[discovery] $b: 未上报 WeightChange"
        has_call 'discovery.ReasonInitial' \
          || report "[discovery] $b: RegisterAttempt 未用 ReasonInitial"
        case " $NO_SELF_HEAL " in
          *" $b "*)
            has_call 'discovery.ReasonSelfHeal' \
              && report "[discovery] $b: 登记为无自愈路径,却使用了 ReasonSelfHeal"
            ;;
          *)
            has_call 'discovery.ReasonSelfHeal' \
              || report "[discovery] $b: 有自愈路径却未用 ReasonSelfHeal(自愈重注册会退化成 initial)"
            ;;
        esac
        ;;
    esac

    # 3) 读侧成功/失败两侧都报。数出现次数而非命中行数:一行两处也要算两处。
    synced=$(grep -ro '\.Synced(' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null | wc -l | tr -d ' ')
    [ "$synced" -ge 2 ] \
      || report "[discovery] $b: 同步上报调用仅 $synced 处(需要成功与失败两侧)"
  done
}

# ── config 族:完全委托 observability.RefreshConf ───────────────────────
#
# 七个配置源 starter 自身零插桩:每条配置的刷新由 cloud/observability/conf 的 Refresh
# 漏斗观测(config.refresh.total / duration / last_success),starter 只负责把它接上。
# (旧的 cloud/confrefresh 已并入 observability,故认的是 observability.RefreshConf。)
# 成员是**显式清单**:加一个配置源 = 在下面加一个名字。
#
# 判据全部用目录级 grep:starter-config-file 的调用点在 watch.go,任何"只看 starter.go"
# 的写法都会漏掉它。
CONFIG_DELEGATES="apollo consul etcd k8s nacos vault file"

check_config() {
  local b dir n
  for b in $CONFIG_DELEGATES; do
    dir="starter/starter-config-$b"
    [ -d "$dir" ] || { report "[config] $b: 目录不存在(config 族清单漂移)"; continue; }

    n=$(grep -roE 'observability\.RefreshConf\(ctx, gs\.RefreshProperties\)' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null | wc -l | tr -d ' ')
    [ "$n" -eq 1 ] \
      || report "[config] $b: observability.RefreshConf 调用 $n 处(需要恰好 1 处,多一处即重复刷新)"

    grep -rqE 'RegisterAppTag\("config_' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      || report "[config] $b: 无 config_<backend> 生命周期 tag"

    # 回归绊线:配置源的插桩全在 cloud/observability/conf 的刷新漏斗,本地出现仪器就是重复上报。
    grep -rqE 'Float64Histogram\(|Int64Counter\(|Int64UpDownCounter\(|metric\.WithAttributes\(|otel\.Tracer\(' \
         --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      && report "[config] $b: 自建插桩 —— config 族的可观测性完全委托 observability.RefreshConf,不该有本地仪器"

    CLASSIFIED="$CLASSIFIED starter-config-$b"
  done
}

# ── 自发射的进程内组件:bigcache ──────────────────────────────────────────
#
# bigcache(堆缓存)是纯进程内组件:没有外部依赖,于是没有可保护的下游,因此
# **不走执行器链** —— 不接治理、也不借信封 —— 但和自己的 Observer 缝一起发完整的
# 三类信号:每次调用一条 span、一行访问日志,以及 OTel 指标(计数器 + 实例状态 gauge)。
#
# 检查四项正向(这些信号就是这个类别的观测本体)加一条回归绊线。
SELF_EMITTING="starter-bigcache"

check_self_emitting() {
  local comp dir
  for comp in $SELF_EMITTING; do
    dir="starter/$comp"
    [ -d "$dir" ] || { report "[自发射] $comp: 目录不存在(清单漂移)"; continue; }

    grep -rqE 'otel\.Meter\(' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      || report "[自发射] $comp: 找不到 otel.Meter( —— 自建 OTel 指标是这个类别的观测本体"
    grep -rqE 'Int64Counter\(' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      || report "[自发射] $comp: 找不到自建指标 —— 这个类别自己发 metric"
    grep -rqE 'otel\.Tracer\(' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      || report "[自发射] $comp: 找不到逐调用 span"
    grep -rqE 'RegisterAppTag\([^)]*"access"' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      || report "[自发射] $comp: 找不到访问日志 tag"

    # 回归绊线:接回执行器链,就是把"永不设防、不借信封"这个决定撤销了 —— 那正是它从链上
    # 摘下来的原因(进程内缓存的瞬时失败会被熔断放大成拒服务)。
    grep -rqE 'ExecutorFor\(|resilience\.Run\(' --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      && report "[自发射] $comp: 接回了执行器链 —— 进程内组件没有可保护的外部依赖"

    CLASSIFIED="$CLASSIFIED $comp"
  done
}

# ── 底线段:自建插桩、但不成族的单例组件 ─────────────────────────────────
#
# gateway 是独一无二的能力(网关),没有可互换的同族,所以**共同性没有对象** ——
# 谈不上"换个后端看板还得改"。于是就只剩两条硬要求,也就是本段查的东西:
#
#   1. 成败可辨:必须有名为 status 的属性(metric label)。
#      "分不出成败"是缺陷,与它在哪个族无关。
#   2. 可 join:身份类日志键必须与某个属性同名,否则失败指标落不到解释它的日志行上。
#      时长(键以 _ms 结尾)与 error 是日志行自身的载荷,不是身份,豁免;
#      组件特有的叙述性字段在 PAYLOAD_KEYS 里登记豁免。
#      join 只在"该组件自己的观测行"上判定,TagAppDef 的普通应用日志不在范围内
#      (见 tagged_log_keys)。
#
# 另加一条自建断言:这些组件不委托任何后端,信号应当自己发 —— 没有 otel.Meter( 说明
# 插桩被拆掉了(或这个组件根本还没插桩,那它该进正向清单而不是这里)。
#
# 注:mail 已不在本段。mail 走声明式(见 §声明族的 email),不再是"自建插桩的单例"。
BASELINE_MEMBERS="starter-gateway"

# 载荷豁免:日志行自身的叙述,不是被观测实体的身份。新增一个都要在这里登记并说明理由。
# key 形如 `<组件名>:<键,逗号分隔>`;cloud 段的组件名前缀是 `cloud/`。
PAYLOAD_KEYS="
  cloud/scheduling:reason
"

# join_missing 打印身份类日志键里、找不到同名属性的那些。cloud 段与底线段共用同一实现 ——
# 两份实现必然漂开,而这两段判的是同一条不变量。
# 只取该组件自己的观测行(tagged_log_keys):TagAppDef 的普通应用日志不是"解释信号的
# 那行",拿它去 join 指标是把规则套错了对象。
join_missing() {
  local src="$1" comp="$2" have k miss='' payload='' p
  have=$(attr_keys "$src")
  for p in $PAYLOAD_KEYS; do
    [ "${p%%:*}" = "$comp" ] && payload="$(printf '%s' "${p#*:}" | tr ',' ' ')"
  done
  for k in $(tagged_log_keys "$src"); do
    case "$k" in *_ms|error) continue;; esac
    case " $payload " in *" $k "*) continue;; esac
    printf '%s\n' "$have" | grep -qx "$k" || miss="$miss $k"
  done
  printf '%s' "$miss"
}

check_baseline() {
  local comp dir src n=0 k
  for comp in $BASELINE_MEMBERS; do
    dir=$(comp_dir "$comp")
    [ -n "$dir" ] || { report "[底线] $comp: 目录不存在(成员表漂移)"; continue; }
    n=$((n+1))
    src="$TMPDIR_PREP/base_$(printf '%s' "$comp" | tr '/' '_').go"
    component_src "$dir" "$src"

    grep -qE 'otel\.Meter\(|GetMeterProvider\(\)\.Meter\(' "$src" \
      || report "[底线] $comp: 无自建 instrument —— 单例组件不委托后端,信号应当自己发"

    # 成败可辨。与族规同一策略:能精确取 metric label 就精确取(span 上孤零零一个
    # status 不算"分得出成败"),组件用了变量展开式 WithAttributes 时回退到并集。
    if ! grep -qE 'WithAttributes\( *[A-Za-z_][A-Za-z0-9_]* *(\.\.\.|[,)])' "$src"; then
      printf '%s\n' "$(metric_labels "$src")" | grep -qx status \
        || report "[底线] $comp: metric label 里没有 status(分不出成败)"
    else
      printf '%s\n' "$(attr_keys "$src")" | grep -qx status \
        || report "[底线] $comp: 没有任何名为 status 的属性(分不出成败)"
    fi

    k="$(join_missing "$src" "$comp")"
    [ -z "$k" ] || report "[底线] $comp: 身份类日志键无同名属性(join 不上):$k"

    CLASSIFIED="$CLASSIFIED $comp"
  done
  [ "$n" -gt 0 ] || report "[底线] 未扫到任何成员 —— 本段静默失效"
}

# ── 委托段:可观测完全由共享层提供的组件 ────────────────────────────────
#
# 这些组件自己不建仪器、也不发每调用信号 —— 信号全部来自它们装配的共享层
# (starter-http/client:span 由 `NewTransport` 装的 otelhttp 发出,指标与每调用的日志由
# cloud/governance/dataplane/outbound/observe 经 ExecutorFor(..., WithTransportSpan()) 发出)。
# 因此这里能查的**不是**"词汇齐不齐",而是"接线还在不在":每条登记必须能 grep 到全部
# 接入点,少一处即报错。
#
# 登记形如 组件:证据1|证据2 —— 竖线分隔,全部都要命中。证据同样在**去注释源码**上匹配。
#
# lock, ants 与 transaction 也走这里:它们自己不建仪器,只把 cloud 侧的观测接上
# (lock.ObservedLocker / gopool.Observer / transaction.WithObserver),所以可查的就是"接线还在不在"。
# lock 的证据里**带上后端名**(System: "redis") —— 那个字符串同时是指标的
# system 取值,写错后端名等于把两个后端的遥测混在一起,是这族最该防的一种漂移。
# 新增一个都必须写清:信号来自哪个共享层、本组件为什么不自己发。这条登记比族规弱
# (它证明不了成不成立,只能证明接线没被拆),登记表不是免检牌。
DELEGATES="
  starter-ants:pool\.Observer[[:space:]]*=[[:space:]]*obs|goroutine\.SubmitStatus\(
  starter-http/client:otelhttp.NewTransport|ExecutorFor\(
  starter-oauth2-client:otelhttp.NewTransport|resilience.NewRoundTripper\(
  starter-lock-consul:ObservedLocker\{Locker:[[:space:]]*inner,[[:space:]]*System:[[:space:]]*\"consul\"
  starter-lock-etcd:ObservedLocker\{Locker:[[:space:]]*inner,[[:space:]]*System:[[:space:]]*\"etcd\"
  starter-lock-k8s:ObservedLocker\{Locker:[[:space:]]*inner,[[:space:]]*System:[[:space:]]*\"k8s\"
  starter-lock-redis:ObservedLocker\{Locker:[[:space:]]*inner,[[:space:]]*System:[[:space:]]*\"redis\"
  starter-transaction-at-gorm:\.WithObserver\(transaction\.AtObserver\{\}\)
  starter-transaction-saga:\.WithObserver\(transaction\.SagaObserver\{\}\)
  starter-transaction-tcc:\.WithObserver\(transaction\.TccObserver\{\}\)
"
# starter-http/client / starter-oauth2-client 的每调用日志和指标**来自共享 observe 层**:
# http-client 经 `NewTransport` 用注入的 Runtime 的 ExecutorFor 拿执行器(WithTransportSpan
# 只发指标与日志,span 留给 otelhttp);oauth2-client 则用 resilience.NewRoundTripper 把执行器
# 装到自己的 http.Client 上。两者都在装配处把执行器接上,拆掉这条接线,日志与指标会一起消失。
#
# oauth2 的 token 端点换取(2026-12-14 起)也经过这个 RoundTripper:starter 把
# provider 的端点 client 经 resilience.NewRoundTripper 装好,再经 context
# (oauth2.HTTPClient)交给 oauth2 库,所以换取与业务调用一样有访问日志。

check_delegates() {
  local e comp dir ev evs src n=0
  for e in $DELEGATES; do
    comp="${e%%:*}"; evs="${e#*:}"
    dir=$(comp_dir "$comp")
    [ -n "$dir" ] || { report "[委托] $comp: 目录不存在(登记漂移)"; continue; }
    n=$((n+1))
    src="$TMPDIR_PREP/dlg_$(printf '%s' "$comp" | tr '/' '_').go"
    component_src "$dir" "$src"
    code_only "$src" > "$src.code" 2>/dev/null || cp "$src" "$src.code"
    for ev in $(printf '%s' "$evs" | tr '|' ' '); do
      grep -qE "$ev" "$src.code" \
        || report "[委托] $comp: 找不到接入点 /$ev/ —— 接线被拆,该组件可观测归零"
    done
    CLASSIFIED="$CLASSIFIED $comp"
  done
  [ "$n" -gt 0 ] || report "[委托] 未扫到任何组件 —— 本段静默失效"
}

# ── 连接状态指标:报了的必须一直在报 ─────────────────────────────────────
#
# `messaging.client.connection.state_changes` 只在**客户端提供连接状态回调**的成员上出现
# (mqtt/nats/rabbitmq),不进族规的共同清单:对没有这种回调的库,硬要求只能逼出假数据 ——
# 与「goframe 不把位置参数假装成键值对」是同一条道理。
#
# 所以规则是两句话:报了的,必须一直在报(否则一次重构就悄悄丢了);没登记的报了,
# 说明它其实也能观测到 —— 那是规则该更新,不是它违规。
# 它也不是每调用信号,所以不在 §声明族 的"不得自建仪器"之列(那是 span 与 duration/in-flight)。
CONN_STATE_METRIC="messaging.client.connection.state_changes"

# 已登记的、上报连接状态的成员。**用目录名**:反向守卫比对的是从路径推导出的名字,
# 两处命名空间不一致就会把已登记的成员误报成"未登记"。
CONN_STATE_MEMBERS="starter-mqtt starter-nats starter-rabbitmq"

check_connection_state() {
  local m dir stray n=0
  for m in $CONN_STATE_MEMBERS; do
    dir=$(find starter -maxdepth 2 -type d -name "$m" 2>/dev/null | head -1)
    [ -n "$dir" ] || { report "[连接状态] $m: 目录不存在(登记漂移)"; continue; }
    n=$((n+1))
    grep -rq "$CONN_STATE_METRIC" --include='*.go' --exclude='*_test.go' "$dir" 2>/dev/null \
      || report "[连接状态] $m: 登记为上报 $CONN_STATE_METRIC,却查不到了"
  done
  [ "$n" -gt 0 ] || report "[连接状态] 未扫到任何登记成员 —— 本段静默失效"

  # 反向:报了却没登记。不是违规,是登记表该补 —— 但必须有人知道。
  stray=''
  for m in $(grep -rl "$CONN_STATE_METRIC" --include='*.go' starter/ 2>/dev/null \
             | grep -v _test | sed 's|^starter/experimental/||; s|^starter/||; s|/.*$||' | sort -u); do
    printf '%s\n' " $CONN_STATE_MEMBERS " | grep -q " $m " || stray="$stray $m"
  done
  [ -z "$stray" ] || report "[连接状态] 上报了该指标却没登记:$stray(补进 CONN_STATE_MEMBERS)"
}

# ── cloud 域包:身份类日志键必须能 join ────────────────────────────────
# cloud 的域包(discovery/lock/resilience/scheduling …)不是可互换后端,没有"族"可言,
# 但它们都适用同一条不变量 —— discovery/observe.go 里写明、全生态都该满足的那条:
# **失败指标要能落到解释它的那行日志**,所以日志里的身份键必须与某个属性(spans 或 metric
# label)同名。lock 的日志写 key、span 写 lock.key,这条就断了 —— 那正是本段要抓的。
#
# 判定只落在该包自己的观测行上(tagged_log_keys):走 log.TagAppDef 的普通应用日志
# (loadbalance 的端点告警、transaction 的提交叙述、scheduling 的 fire-time 告警)不算
# "解释信号的那行",规则不套它们。
#
# 取值:时长(键以 _ms 结尾)与 error 是日志行自身的载荷,不是身份,豁免。
check_cloud_join() {
  local f d comp k miss src have n=0
  for f in $(grep -rl 'otel\.Meter(\|otel\.Tracer(' --include='*.go' cloud/ 2>/dev/null | grep -v _test | sort); do
    n=$((n+1))
    d=$(dirname "$f"); comp=${d#cloud/}
    # 用独立变量名,不碰族检查共用的 $PREP —— 共享可变全局在这里是不确定性的来源。
    src="$TMPDIR_PREP/cloud_$(printf '%s' "$comp" | tr '/' '_').go"
    find "$d" -maxdepth 2 -name '*.go' ! -name '*_test.go' | sort | xargs cat > "$src" 2>/dev/null
    miss="$(join_missing "$src" "cloud/$comp")"
    [ -z "$miss" ] || report "[cloud] $comp: 身份类日志键无同名属性(join 不上):$miss"
  done
  # 与族检查同一个防漏检要求:扫不到任何域包不是"没有问题",是扫描失效。
  [ "$n" -gt 0 ] || report "[cloud] 未扫到任何域包 —— 本段静默失效"
}

check_emitter
check_instrument_hygiene
check_discovery
check_config
check_self_emitting
check_connection_state
check_baseline
check_delegates
check_cloud_join

# ── 完整性守卫:注册了访问 tag 却未归入任何族的 starter ─────────────────
# 族成员靠"创建了该族仪器"识别,会漏掉"只打日志"或"指标由库提供"的成员 —— go-redis 与
# starter-kafka 都这样整族漏掉过。漏检比误报危险得多,故反向兜底。
#
# 只认「访问日志 tag」RegisterAppTag(x, "access")。生命周期 tag RegisterAppTag(x, "") 是
# starter 自己的日志分类,不是访问日志 —— config / discovery 族的每操作可观测性委托给
# cloud/governance/dataplane/outbound/observe 与 cloud/discovery,本来就没有 per-starter 访问日志,不该被算作漏检。
#
# 谓词是「有插桩迹象」,不是「有 access tag」:后者只覆盖自己发访问日志的 starter,
# 而真正会漏的恰恰是不发的那种(kitex/kratos 的仪器由库发、http-client 连日志都由共享层发)。
# 用纯 otel 谓词同样会漏掉 http-client —— 它自己一行 otel.Tracer( 都没有。
# 声明迹象也算:声明式成员只声明、不自建仪器——出向用 chain.{DB,Messaging,HTTP}Op() 声明操作,
# 入向 server 用 observability.ServerObserve{} 声明;少这几项它们会被漏掉(http-server、milvus 曾因此被误报)。
INSTRUMENTED_SIGNAL='otel\.Tracer\(|otel\.Meter\(|GetMeterProvider\(\)\.Meter\(|otelhttp\.|metric\.WithAttributes\(|semconv\.|observability\.NewOperationObserver\(|observability\.NewServerObserver\(|chain\.(DB|Messaging|HTTP)Op\(|observability\.ServerObserve\{'

unclassified=''
for rel in $(grep -rlE "$INSTRUMENTED_SIGNAL" --include='*.go' starter/ 2>/dev/null \
             | grep -v _test | grep -v '/example' \
             | sed 's|^starter/experimental/||; s|^starter/||' | sort -u); do
  name=''
  for comp in $CLASSIFIED; do
    case "$rel" in
      "$comp"|"$comp/"*) name="$comp"; break ;;
    esac
  done
  [ -n "$name" ] || name=$(printf '%s' "$rel" | sed 's|/.*$||')
  printf '%s\n' " $CLASSIFIED " | grep -q " $name " || unclassified="$unclassified $name"
done
# 有插桩却没归入任何一节 = 真漏检,置 fail。这条只有在**遍历域足够宽**时才有意义 ——
# 窄谓词下它永远为空,那是"看起来加了守卫、其实什么都没查"。
[ -z "$unclassified" ] || report "未归类(有插桩迹象却没归入任何一节,补一节或补登记):$(printf '%s ' $unclassified)"

# ── 正向清单:必须被插桩、却没有插桩迹象的 starter ──────────────────────
#
# 上面那条抓的是"做了但没归类",这里抓的是"该做而没做" —— 后者更值钱,因为整套模型
# 是**反向**识别的:成员靠"已经建了仪器"发现,一个从未插桩的 starter 对任何检查都隐形。
#
# 登记 = 声明"这个组件应当有可观测能力"。它在清单里而扫描不到插桩,就是缺陷。
EXPECT_INSTRUMENTED="starter-http/server starter-webhook starter-milvus"

for name in $EXPECT_INSTRUMENTED; do
  dir=$(comp_dir "$name")
  [ -n "$dir" ] || { report "[正向] $name: 目录不存在(清单漂移)"; continue; }
  grep -rqE "$INSTRUMENTED_SIGNAL" --include='*.go' --exclude='*_test.go' \
       --exclude-dir=example --exclude-dir=example-otel --exclude-dir=examples "$dir" 2>/dev/null \
    || report "[正向] $name: 登记为必须插桩,却一处插桩迹象都没有"
done

if [ "$fail" -eq 0 ]; then
  echo ""
  echo "observability OK"
else
  echo ""
  echo "观测规则见 starter/DESIGN.md §3。"
  echo "注:脚本只查\"共同内容齐不齐\",不查\"有没有多余的键\" —— 组件特有字段是允许的。"
  exit 1
fi
