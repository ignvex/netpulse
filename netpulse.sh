#!/usr/bin/env bash
# NetPulse — 安装、更新与运维脚本（linux/amd64）
#
# 目录：/root/netpulse/（二进制、脚本、反代配置与单槽回滚备份），全局命令：np。
#
# 用法：
#   netpulse.sh install [选项] [版本号]      安装并启动服务
#   netpulse.sh update  [选项] [版本号]      更新二进制并保留配置
#   np update --rollback                     回滚上一版二进制
#   np doctor                                运行自检
#   np status | start | stop | restart       管理 systemd 服务
#   np logs [-f] [-n 100]                    查看日志
#   np uninstall [--purge]                   卸载服务（--purge 一并删除目录）
#   np version                               查看版本
#
# 示例：
#   curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- install
#   curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- update
#   ./netpulse.sh install --port 9001
#   np update v0.1.0
#   np update --from /root
#   GH_PROXY=https://ghfast.top np update
#
# 选项：
#   -v, --version VER     指定版本
#   -f, --force           强制重新下载并覆盖
#   --rollback            回滚上一版二进制（限 update）
#   --from PATH           从本地目录或归档读取二进制
#   --url URL             从指定 URL 下载二进制或归档
#   --proxy URL           GitHub 加速前缀（同 GH_PROXY）
#   --port PORT           监听 127.0.0.1:PORT（限 install，默认 9001）
#   --addr HOST:PORT      监听地址（限 install，默认 127.0.0.1:9001）
#   --mem-limit MIB       Go 软内存上限 MiB（默认 40）
#   --log-level LEVEL     日志级别 DEBUG|INFO|WARN|ERROR（默认 WARN）
#   --no-start            安装后不启动服务（限 install）
#   --no-journal-cap      不写入 journald 100M 配额
#   -y, --yes             跳过交互确认
#   --dry-run             仅校验与打印动作，不改动系统
#   -h, --help            显示帮助

set -euo pipefail

REPO="${NP_REPO:-ignvex/netpulse}"
BIN_NAME="netpulse"
SVC_NAME="netpulse"
INSTALL_DIR="/root/netpulse"
BIN_DEST="${INSTALL_DIR}/${BIN_NAME}"
SELF_DEST="${INSTALL_DIR}/netpulse.sh"
CADDY_FILE="${INSTALL_DIR}/Caddyfile.snippet"
BACKUP_DIR="${INSTALL_DIR}/backup"
PREV_BIN="${BACKUP_DIR}/${BIN_NAME}.prev"
STATE_VER="${INSTALL_DIR}/.version"
STATE_TAR_SHA="${INSTALL_DIR}/.tarball.sha256"
CLI_LINK="/usr/local/bin/np"
LEGACY_BIN="/usr/local/bin/netpulse"
UNIT_FILE="/etc/systemd/system/${SVC_NAME}.service"
JOURNAL_DROPIN="/etc/systemd/journald.conf.d/90-netpulse-quota.conf"
GH_PROXY="${GH_PROXY:-}"

CMD=""
TARGET_VER=""
OPT_YES=0
OPT_FORCE=0
OPT_ROLLBACK=0
OPT_PURGE=0
OPT_DRY=0
OPT_NO_START=0
OPT_NO_JOURNAL_CAP=0
OPT_FROM=""
OPT_URL=""
OPT_PORT=""
OPT_ADDR=""
OPT_MEM_LIMIT=""
OPT_LOG_LEVEL=""
OPT_FOLLOW=0
OPT_LINES=100

TMP_DIR=""
BIN_SRC=""
RESOLVED_TAG=""
RECORD_TAR_SHA=""
SELF_SCRIPT=""

if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${BASH_SOURCE[0]}" ]; then
  SELF_SCRIPT="$(readlink -f -- "${BASH_SOURCE[0]}" 2>/dev/null || printf '%s' "${BASH_SOURCE[0]}")"
fi

if [ -t 1 ]; then
  C_OK=$'\033[32m' C_WARN=$'\033[33m' C_ERR=$'\033[31m' C_DIM=$'\033[2m' C_END=$'\033[0m'
else
  C_OK='' C_WARN='' C_ERR='' C_DIM='' C_END=''
fi

cleanup() {
  if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
    rm -rf -- "$TMP_DIR"
  fi
}
trap cleanup EXIT

step() { printf '\n%s==>%s %s\n' "$C_DIM" "$C_END" "$*"; }
ok()   { printf '    %s✓%s %s\n' "$C_OK" "$C_END" "$*"; }
warn() { printf '    %s!%s %s\n' "$C_WARN" "$C_END" "$*"; }
note() { printf '    %s%s%s\n' "$C_DIM" "$*" "$C_END"; }
die()  { printf '\n%serror:%s %s\n' "$C_ERR" "$C_END" "$*" >&2; exit 1; }

have() { command -v "$1" >/dev/null 2>&1; }

run() {
  if [ "$OPT_DRY" -eq 1 ]; then
    printf '    %s[dry-run]%s %s\n' "$C_DIM" "$C_END" "$*"
  else
    "$@"
  fi
}

ensure_tmp_dir() {
  if [ -z "$TMP_DIR" ] || [ ! -d "$TMP_DIR" ]; then
    TMP_DIR="$(mktemp -d /tmp/netpulse-op.XXXXXX)"
  fi
}

usage() {
  cat <<'EOF'
NetPulse — 安装、更新与运维脚本（linux/amd64）

用法：
  netpulse.sh install [选项] [版本号]      安装并启动服务
  netpulse.sh update  [选项] [版本号]      更新二进制并保留配置
  np update --rollback                     回滚上一版二进制
  np doctor                                运行自检
  np status | start | stop | restart       管理 systemd 服务
  np logs [-f] [-n 100]                    查看日志
  np uninstall [--purge]                   卸载服务（--purge 一并删除目录）
  np version                               查看版本

示例：
  curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- install
  curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- update
  ./netpulse.sh install --port 9001
  np update v0.1.0
  np update --from /root
  GH_PROXY=https://ghfast.top np update

选项：
  -v, --version VER     指定版本
  -f, --force           强制重新下载并覆盖
  --rollback            回滚上一版二进制（限 update）
  --from PATH           从本地目录或归档读取二进制
  --url URL             从指定 URL 下载二进制或归档
  --proxy URL           GitHub 加速前缀（同 GH_PROXY）
  --port PORT           监听 127.0.0.1:PORT（限 install，默认 9001）
  --addr HOST:PORT      监听地址（限 install，默认 127.0.0.1:9001）
  --mem-limit MIB       Go 软内存上限 MiB（默认 40）
  --log-level LEVEL     日志级别 DEBUG|INFO|WARN|ERROR（默认 WARN）
  --no-start            安装后不启动服务（限 install）
  --no-journal-cap      不写入 journald 100M 配额
  -y, --yes             跳过交互确认
  --dry-run             仅校验与打印动作，不改动系统
  -h, --help            显示帮助
EOF
}

emit_unit_template() {
#@@ begin netpulse.service
cat <<'__NP_EMBED_EOF__'
[Unit]
Description=NetPulse Stateless Network & Protocol Diagnostic Console (np)
Documentation=https://github.com/ignvex/netpulse
After=network-online.target
Wants=network-online.target

StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
Type=simple
WorkingDirectory=/

# Dynamically allocate unprivileged UID; mask /root with empty read-only tmpfs
# and bind-mount only the static binary into /run/netpulse.
DynamicUser=yes
RuntimeDirectory=netpulse
RuntimeDirectoryMode=0755
ProtectSystem=strict
ProtectHome=tmpfs
BindReadOnlyPaths=/root/netpulse/netpulse:/run/netpulse/netpulse

ExecStart=/run/netpulse/netpulse
Restart=on-failure
RestartSec=2s
TimeoutStopSec=15s
KillSignal=SIGTERM

# Runtime & Go GC aggressive reclamation bounds (target RSS 12~20MB)
Environment="LISTEN_ADDR=127.0.0.1:9001"
Environment="LOG_LEVEL=WARN"
Environment="GOMEMLIMIT=40MiB"
Environment="GOGC=50"

# Cgroup v2 memory guardrails
MemoryHigh=48M
MemoryMax=64M
MemorySwapMax=0
TasksMax=64
LimitNOFILE=2048
OOMPolicy=stop

# Zero local log files: stderr only -> systemd-journald
StandardOutput=null
StandardError=journal
SyslogIdentifier=netpulse

# Systemd sandbox & privilege isolation
NoNewPrivileges=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectHostname=yes
ProtectClock=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
RestrictAddressFamilies=AF_INET AF_INET6
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
UMask=0077

[Install]
WantedBy=multi-user.target
__NP_EMBED_EOF__
#@@ end netpulse.service
}

emit_caddy_snippet() {
#@@ begin Caddyfile.snippet
cat <<'__NP_EMBED_EOF__'
# ==============================================================================
# NetPulse (net.ignvex.cc) — Caddy v2 Reverse Proxy Integration Snippet
# Upstream: 127.0.0.1:9001 (Loopback only, zero public port exposure)
# ==============================================================================

net.ignvex.cc {
	encode zstd gzip

	# Security hardening at edge
	header {
		Strict-Transport-Security "max-age=31536000; includeSubDomains; preload"
		-Server
	}

	reverse_proxy 127.0.0.1:9001 {
		# Pass verified visitor endpoint & edge TLS/HTTP negotiation metadata to NetPulse.
		# Note: If Cloudflare/CDN sits in front of Caddy and trusted_proxies is configured
		# in global options, replace {http.request.remote.host} with {client_ip}.
		header_up X-Forwarded-For {http.request.remote.host}
		header_up X-Client-Port {http.request.remote.port}
		header_up X-HTTP-Proto {http.request.proto}
		header_up X-TLS-Version {http.request.tls.version}
		header_up X-TLS-Cipher {http.request.tls.cipher_suite}

		transport http {
			dial_timeout 2s
			response_header_timeout 6s
			keepalive 30s
			keepalive_idle_conns 8
		}
	}

	# Zero-disk inline fallback during brief 1~2s systemd restart windows
	handle_errors 502 503 504 {
		header Cache-Control "no-store"
		header Retry-After "2"

		@api path /api/*
		handle @api {
			header Content-Type "application/json; charset=utf-8"
			respond `{"ok":false,"error":{"code":"UPSTREAM_RESTARTING","message":"NetPulse service is reloading; please retry in 2 seconds"}}` 503
		}

		handle {
			header Content-Type "text/html; charset=utf-8"
			respond `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta http-equiv="refresh" content="2"><title>503 — NetPulse</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#FAF9F5;color:#1F1E1D;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;padding:24px}.card{max-width:420px;background:#FFFEFA;border:1px solid #DCD8CE;border-radius:6px;overflow:hidden}.bar{background:#0047AB;color:#FAF9F5;padding:10px 18px;font:700 12px/1.4 monospace}.box{padding:20px}p{margin:0;color:#4E4B46;font-size:14px;line-height:1.6}@media(prefers-color-scheme:dark){body{background:#161513;color:#F2EFE8}.card{background:#22211E;border-color:#35332E}p{color:#C2BDB3}}</style></head><body><main class="card"><div class="bar">503</div><div class="box"><p>服务正在重启，2 秒后自动刷新。</p></div></main></body></html>` 503
		}
	}
}
__NP_EMBED_EOF__
#@@ end Caddyfile.snippet
}

need_root() {
  if [ "$OPT_DRY" -eq 1 ]; then
    return 0
  fi
  [ "$(id -u)" -eq 0 ] || die "需要 root 权限：请使用 root 或 sudo 执行（预演可加 --dry-run）"
}

need_systemd() {
  if [ "$OPT_DRY" -eq 1 ]; then
    return 0
  fi
  have systemctl || die "未检测到 systemctl：本脚本面向 systemd Linux 服务器"
  [ -d /run/systemd/system ] || die "systemd 未作为 PID 1 运行"
}

ask() {
  local q="$1" def="$2" hint answer
  if [ "$OPT_YES" -eq 1 ] || [ ! -t 0 ]; then
    [ "$def" = y ] && return 0 || return 1
  fi
  case "$def" in
    y) hint='[Y/n]' ;;
    n) hint='[y/N]' ;;
  esac
  while :; do
    printf '    %s %s ' "$q" "$hint"
    read -r answer || answer=''
    answer="${answer:-$def}"
    case "$answer" in
      y|Y|yes|YES) return 0 ;;
      n|N|no|NO)   return 1 ;;
      *) printf '      请输入 y 或 n\n' ;;
    esac
  done
}

validate_version() {
  local v="v${1#v}"
  [[ "$v" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] \
    || die "版本号格式无效：$1（示例：v0.1.0 或 0.1.0）"
  printf '%s' "$v"
}

validate_proxy() {
  local p="${1%/}"
  [ -z "$p" ] && { printf '%s' ""; return 0; }
  [[ "$p" =~ ^https?:// ]] || die "--proxy / GH_PROXY 必须以 http:// 或 https:// 开头：$1"
  printf '%s' "$p"
}

validate_addr() {
  local addr="$1" port
  [[ "$addr" == *:* ]] || die "--addr 格式无效（需为 HOST:PORT，如 0.0.0.0:9001）：$addr"
  port="${addr##*:}"
  [[ "$port" =~ ^[0-9]+$ ]] && [ "$port" -ge 1 ] && [ "$port" -le 65535 ] \
    || die "--addr 端口必须是 1..65535 的整数：$addr"
  printf '%s' "$addr"
}

validate_log_level() {
  local lv="${1^^}"
  case "$lv" in
    DEBUG|INFO|WARN|ERROR) printf '%s' "$lv" ;;
    *) die "--log-level 仅支持 DEBUG | INFO | WARN | ERROR：$1" ;;
  esac
}

wrap_url() {
  if [ -n "$GH_PROXY" ]; then
    printf '%s/%s' "$GH_PROXY" "$1"
  else
    printf '%s' "$1"
  fi
}

parse_args() {
  if [ $# -eq 0 ]; then
    printf 'error: 请指定子命令（运行 --help 查看完整帮助）\n' >&2
    printf '常用：\n' >&2
    printf '  netpulse.sh install [选项] [版本号]\n' >&2
    printf '  netpulse.sh update  [选项] [版本号]\n' >&2
    printf '  np doctor | status | logs -f | update --rollback | uninstall\n' >&2
    exit 1
  fi

  case "$1" in
    -h|--help|help)
      usage
      exit 0
      ;;
    install|uninstall|doctor|version|start|stop|restart|status|logs)
      CMD="$1"
      shift
      ;;
    update|upgrade)
      CMD="update"
      shift
      ;;
    *)
      die "未知子命令：$1（运行 --help 查看帮助）"
      ;;
  esac

  while [ $# -gt 0 ]; do
    case "$1" in
      -h|--help)
        usage
        exit 0
        ;;
      -y|--yes)
        OPT_YES=1
        ;;
      -f|--force|--follow)
        if [ "$CMD" = "logs" ]; then
          OPT_FOLLOW=1
        else
          OPT_FORCE=1
        fi
        ;;
      --rollback)
        OPT_ROLLBACK=1
        ;;
      --purge)
        OPT_PURGE=1
        ;;
      --dry-run)
        OPT_DRY=1
        ;;
      --no-start)
        OPT_NO_START=1
        ;;
      --no-journal-cap)
        OPT_NO_JOURNAL_CAP=1
        ;;
      -v|--version)
        [ $# -ge 2 ] || die "$1 需要版本号参数"
        TARGET_VER="$(validate_version "$2")"
        shift
        ;;
      --from)
        [ $# -ge 2 ] || die "--from 需要本地目录或归档路径参数"
        OPT_FROM="$2"
        shift
        ;;
      --url)
        [ $# -ge 2 ] || die "--url 需要下载链接参数"
        OPT_URL="$2"
        shift
        ;;
      --proxy)
        [ $# -ge 2 ] || die "--proxy 需要加速前缀 URL 参数"
        GH_PROXY="$(validate_proxy "$2")"
        shift
        ;;
      --port)
        [ $# -ge 2 ] || die "--port 需要端口号"
        [[ "$2" =~ ^[0-9]+$ ]] && [ "$2" -ge 1 ] && [ "$2" -le 65535 ] \
          || die "--port 必须是 1..65535 的整数：$2"
        OPT_PORT="$2"
        OPT_ADDR="127.0.0.1:$2"
        shift
        ;;
      --addr)
        [ $# -ge 2 ] || die "--addr 需要 HOST:PORT"
        OPT_ADDR="$(validate_addr "$2")"
        shift
        ;;
      --mem-limit)
        [ $# -ge 2 ] || die "--mem-limit 需要正整数 MiB"
        [[ "$2" =~ ^[0-9]+$ ]] && [ "$2" -ge 1 ] \
          || die "--mem-limit 必须是正整数 MiB：$2"
        OPT_MEM_LIMIT="$2"
        shift
        ;;
      --log-level)
        [ $# -ge 2 ] || die "--log-level 需要级别参数（DEBUG|INFO|WARN|ERROR）"
        OPT_LOG_LEVEL="$(validate_log_level "$2")"
        shift
        ;;
      -n|--lines)
        [ $# -ge 2 ] || die "$1 需要行数参数"
        [[ "$2" =~ ^[0-9]+$ ]] && [ "$2" -ge 1 ] \
          || die "$1 行数必须是正整数：$2"
        OPT_LINES="$2"
        shift
        ;;
      v[0-9]*|[0-9]*)
        if [ "$CMD" = "install" ] || [ "$CMD" = "update" ]; then
          [ -z "$TARGET_VER" ] || die "重复指定了版本号：$TARGET_VER 与 $1"
          TARGET_VER="$(validate_version "$1")"
        else
          die "子命令 $CMD 不接受版本号参数：$1"
        fi
        ;;
      *)
        die "未知选项：$1（运行 --help 查看帮助）"
        ;;
    esac
    shift
  done

  if [ -n "$GH_PROXY" ]; then
    GH_PROXY="$(validate_proxy "$GH_PROXY")"
  fi

  if [ "$CMD" != "update" ] && [ "$OPT_ROLLBACK" -eq 1 ]; then
    die "--rollback 仅支持在 update 子命令下使用：np update --rollback"
  fi

  if [ -n "$OPT_FROM" ] && [ -n "$OPT_URL" ]; then
    die "--from 与 --url 不能同时指定"
  fi

  if [ "$OPT_ROLLBACK" -eq 1 ] && { [ -n "$OPT_FROM" ] || [ -n "$OPT_URL" ] || [ -n "$TARGET_VER" ]; }; then
    die "--rollback 不能与版本号、--from 或 --url 同时指定"
  fi

  if [ "$CMD" = "update" ]; then
    if [ -n "$OPT_PORT" ] || [ -n "$OPT_ADDR" ]; then
      die "update 不会覆盖已有监听地址，不能使用 --port / --addr；请编辑 $UNIT_FILE 后执行 systemctl daemon-reload && np restart"
    fi
    if [ "$OPT_NO_START" -eq 1 ]; then
      die "--no-start 仅支持在 install 子命令下使用"
    fi
  fi
}

check_platform_and_deps() {
  local os arch
  os="$(uname -s)"
  arch="$(uname -m)"
  [ "$os" = "Linux" ] && [ "$arch" = "x86_64" ] \
    || die "当前仅支持 linux/amd64（检测到 ${os}/${arch}）"

  local dep
  for dep in tar sha256sum mktemp awk sed od; do
    have "$dep" || die "缺少依赖命令：${dep}"
  done
}

resolve_tag() {
  if [ -n "$TARGET_VER" ]; then
    RESOLVED_TAG="$TARGET_VER"
    return 0
  fi

  have curl || die "在线获取 GitHub Release 需要系统已安装 curl"
  step "查询 GitHub 最新 Release（${REPO}）"
  local latest_url eff tag=""
  latest_url="$(wrap_url "https://github.com/${REPO}/releases/latest")"

  eff="$(curl -fsSLI -o /dev/null --connect-timeout 10 --max-time 30 -w '%{url_effective}' "$latest_url" 2>/dev/null || true)"
  tag="${eff##*/}"
  if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
    eff="$(curl -fsSL -o /dev/null --connect-timeout 10 --max-time 30 -w '%{url_effective}' "$latest_url" 2>/dev/null || true)"
    tag="${eff##*/}"
  fi
  if [[ ! "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
    tag="$(curl -fsSL --connect-timeout 10 --max-time 30 "https://api.github.com/repos/${REPO}/releases/latest" \
      | sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p' | head -n1 || true)"
  fi

  [[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] \
    || die "无法解析最新版本号，请检查网络或手动指定版本（如：$CMD v0.1.0）"

  RESOLVED_TAG="$tag"
}

extract_sha_opt() {
  local sums_file="$1" target="$2" digest
  digest="$(awk -v name="$target" '
    $2 == name || $2 == "*" name { print tolower($1); exit }
  ' "$sums_file")"
  if [[ "$digest" =~ ^[0-9a-f]{64}$ ]]; then
    printf '%s' "$digest"
  fi
}

extract_sha() {
  local digest
  digest="$(extract_sha_opt "$1" "$2")"
  [ -n "$digest" ] || die "SHA256SUMS 中未找到有效的校验值：$2"
  printf '%s' "$digest"
}

file_sha() {
  sha256sum "$1" | awk '{print tolower($1)}'
}

verify_sha() {
  local file="$1" expected="$2" actual
  actual="$(file_sha "$file")"
  [ "$actual" = "$expected" ] \
    || die "SHA-256 校验失败：$(basename -- "$file")（期望 ${expected}，实际 ${actual}）"
}

unpack_archive_to_tmp() {
  local archive="$1"
  ensure_tmp_dir
  tar -xzf "$archive" -C "$TMP_DIR"
  if [ -f "$TMP_DIR/netpulse" ]; then
    BIN_SRC="$TMP_DIR/netpulse"
  elif [ -f "$TMP_DIR/netpulse-linux-amd64" ]; then
    mv -f "$TMP_DIR/netpulse-linux-amd64" "$TMP_DIR/netpulse"
    BIN_SRC="$TMP_DIR/netpulse"
  else
    die "归档中未找到 netpulse 二进制：$archive"
  fi
  chmod 0755 "$BIN_SRC"
}

fetch_from_github() {
  have curl || die "在线安装/更新需要系统已安装 curl"
  resolve_tag
  ok "目标版本：${RESOLVED_TAG}"

  ensure_tmp_dir
  local tarball="netpulse-linux-amd64.tar.gz"
  local bin_asset="netpulse-linux-amd64"
  local self_asset="netpulse.sh"
  local base_url="https://github.com/${REPO}/releases/download/${RESOLVED_TAG}"
  local sums_file="${TMP_DIR}/SHA256SUMS"

  step "下载校验清单 SHA256SUMS"
  curl -fsSL --retry 3 --connect-timeout 10 --max-time 30 \
    -o "$sums_file" "$(wrap_url "${base_url}/SHA256SUMS")" \
    || die "下载 SHA256SUMS 失败：${base_url}/SHA256SUMS"

  local exp_tar exp_bin exp_self
  exp_tar="$(extract_sha "$sums_file" "$tarball")"
  exp_bin="$(extract_sha_opt "$sums_file" "$bin_asset")"
  exp_self="$(extract_sha_opt "$sums_file" "$self_asset")"

  if [ "$CMD" = "update" ] && [ "$OPT_FORCE" -eq 0 ] && [ "$OPT_DRY" -eq 0 ] && [ -x "$BIN_DEST" ]; then
    local bin_up_to_date=0 self_up_to_date=1
    if [ -n "$exp_bin" ] && [ "$(file_sha "$BIN_DEST")" = "$exp_bin" ]; then
      bin_up_to_date=1
    elif [ -z "$exp_bin" ] && [ -f "$STATE_TAR_SHA" ] && [ "$(cat "$STATE_TAR_SHA" 2>/dev/null || true)" = "$exp_tar" ]; then
      bin_up_to_date=1
    fi
    if [ -n "$exp_self" ]; then
      if [ ! -f "$SELF_DEST" ] || [ "$(file_sha "$SELF_DEST")" != "$exp_self" ]; then
        self_up_to_date=0
      fi
    fi
    if [ "$bin_up_to_date" -eq 1 ] && [ "$self_up_to_date" -eq 1 ]; then
      ok "当前已是最新版本 ${RESOLVED_TAG}（SHA-256 完全一致，无需更新；强制重装请加 --force）"
      exit 0
    fi
  fi

  step "下载 ${tarball}"
  curl -fL --retry 3 --connect-timeout 10 --max-time 180 \
    -o "${TMP_DIR}/${tarball}" "$(wrap_url "${base_url}/${tarball}")" \
    || die "下载失败：${base_url}/${tarball}"

  step "校验 SHA-256 并解压"
  verify_sha "${TMP_DIR}/${tarball}" "$exp_tar"
  unpack_archive_to_tmp "${TMP_DIR}/${tarball}"
  if [ -n "$exp_bin" ]; then
    verify_sha "$BIN_SRC" "$exp_bin"
  fi
  if [ -f "${TMP_DIR}/${self_asset}" ] && [ -n "$exp_self" ]; then
    verify_sha "${TMP_DIR}/${self_asset}" "$exp_self"
  fi
  RECORD_TAR_SHA="$exp_tar"
  ok "归档与解压产物 SHA-256 校验通过"
}

fetch_from_url() {
  have curl || die "使用 --url 需要系统已安装 curl"
  ensure_tmp_dir
  step "从指定 URL 下载产物"
  local dl="${TMP_DIR}/download.bin"
  if [ "$OPT_DRY" -eq 1 ]; then
    note "[dry-run] curl -fL '$OPT_URL' -o '$dl'"
    BIN_SRC="$dl"
    return 0
  fi
  curl -fL --retry 3 --connect-timeout 10 --max-time 180 -o "$dl" "$OPT_URL" \
    || die "下载失败：$OPT_URL"
  case "$OPT_URL" in
    *.tar.gz|*.tgz)
      unpack_archive_to_tmp "$dl"
      ;;
    *)
      mv -f "$dl" "${TMP_DIR}/netpulse"
      chmod 0755 "${TMP_DIR}/netpulse"
      BIN_SRC="${TMP_DIR}/netpulse"
      ;;
  esac
}

locate_from_local() {
  local target="$1"
  if [ -f "$target" ]; then
    case "$target" in
      *.tar.gz|*.tgz)
        step "解压本地归档：$target"
        unpack_archive_to_tmp "$target"
        return 0
        ;;
      *)
        BIN_SRC="$(readlink -f -- "$target" 2>/dev/null || printf '%s' "$target")"
        [ "$CMD" = "update" ] && [ "$BIN_SRC" = "$BIN_DEST" ] \
          && die "--from 不能直接指向当前运行中的安装目标 $BIN_DEST"
        return 0
        ;;
    esac
  fi

  [ -d "$target" ] || die "--from 路径不存在：$target"
  local dir
  dir="$(cd -- "$target" && pwd)"

  local cand
  for cand in "${dir}/netpulse" "${dir}/netpulse-linux-amd64"; do
    if [ -f "$cand" ]; then
      if [ "$CMD" = "update" ] && [ "$cand" = "$BIN_DEST" ]; then
        continue
      fi
      BIN_SRC="$cand"
      if [ -f "${dir}/netpulse.sh" ]; then
        ensure_tmp_dir
        cp -f "${dir}/netpulse.sh" "${TMP_DIR}/netpulse.sh"
      fi
      return 0
    fi
  done

  if [ -f "${dir}/netpulse-linux-amd64.tar.gz" ]; then
    step "解压本地归档：${dir}/netpulse-linux-amd64.tar.gz"
    unpack_archive_to_tmp "${dir}/netpulse-linux-amd64.tar.gz"
    return 0
  fi

  die "在 $dir 中未找到 netpulse、netpulse-linux-amd64 或 netpulse-linux-amd64.tar.gz"
}

acquire_binary() {
  if [ -n "$OPT_FROM" ]; then
    locate_from_local "$OPT_FROM"
  elif [ -n "$OPT_URL" ]; then
    fetch_from_url
  else
    fetch_from_github
  fi
}

binary_supports_cli() {
  grep -qa "netpulse-cli-v1" "$1" 2>/dev/null
}

verify_binary() {
  local bin="$1"
  if [ "$OPT_DRY" -eq 1 ] && [ ! -s "$bin" ]; then
    note "[dry-run] 跳过二进制校验：$bin"
    return 0
  fi
  [ -f "$bin" ] || die "二进制不存在：$bin"

  local magic elf_class elf_machine
  magic="$(head -c 4 "$bin" | od -An -tx1 | tr -d ' \n')"
  [ "$magic" = "7f454c46" ] || die "$bin 不是合法的 Linux ELF 可执行文件"

  elf_class="$(dd if="$bin" bs=1 skip=4 count=1 2>/dev/null | od -An -tx1 | tr -d ' \n')"
  elf_machine="$(dd if="$bin" bs=1 skip=18 count=2 2>/dev/null | od -An -tx1 | tr -d ' \n')"
  if [ "$elf_class" != "02" ] || [ "$elf_machine" != "3e00" ]; then
    die "$bin 不是 linux/amd64 (x86_64) ELF 二进制"
  fi

  chmod 0755 "$bin" 2>/dev/null || true
  if binary_supports_cli "$bin"; then
    local ver
    if ! ver="$("$bin" version 2>&1)"; then
      die "$bin 无法在本机执行：$ver"
    fi
    ok "二进制校验通过：$ver"
  else
    ok "二进制校验通过：netpulse ${RESOLVED_TAG:-legacy} (linux/amd64 static ELF)"
  fi

  if ! grep -qa "assets/" "$bin"; then
    warn "检测到二进制内未包含前端构建产物 (assets/)，页面将回退占位提示"
  fi
}

read_unit_env() {
  local key="$1" def="$2" val=""
  if [ -f "$UNIT_FILE" ]; then
    val="$(sed -nE "s/^Environment=\"?${key}=([^\"]+)\"?$/\1/p" "$UNIT_FILE" | head -n1)"
  fi
  printf '%s' "${val:-$def}"
}

write_unit_and_journal_cap() {
  local cur_addr cur_level cur_mem
  cur_addr="$(read_unit_env "LISTEN_ADDR" "127.0.0.1:9001")"
  cur_level="$(read_unit_env "LOG_LEVEL" "WARN")"
  cur_mem="$(read_unit_env "GOMEMLIMIT" "40MiB")"

  [ -n "$OPT_ADDR" ] && cur_addr="$OPT_ADDR"
  [ -n "$OPT_LOG_LEVEL" ] && cur_level="$OPT_LOG_LEVEL"
  [ -n "$OPT_MEM_LIMIT" ] && cur_mem="${OPT_MEM_LIMIT}MiB"

  ensure_tmp_dir
  local tmp_unit="${TMP_DIR}/netpulse.service.gen"
  emit_unit_template \
    | sed -E \
        -e "s|^Environment=\"LISTEN_ADDR=.*\"$|Environment=\"LISTEN_ADDR=${cur_addr}\"|" \
        -e "s|^Environment=\"LOG_LEVEL=.*\"$|Environment=\"LOG_LEVEL=${cur_level}\"|" \
        -e "s|^Environment=\"GOMEMLIMIT=.*\"$|Environment=\"GOMEMLIMIT=${cur_mem}\"|" \
    > "$tmp_unit"

  [ -s "$tmp_unit" ] || die "脚本内嵌的 netpulse.service 模板为空"

  if [ "$OPT_DRY" -eq 1 ]; then
    note "[dry-run] install -m 0644 netpulse.service -> $UNIT_FILE (LISTEN_ADDR=${cur_addr}, LOG_LEVEL=${cur_level}, GOMEMLIMIT=${cur_mem})"
  else
    install -o root -g root -m 0644 "$tmp_unit" "$UNIT_FILE"
  fi
  ok "已写入 systemd 单元：$UNIT_FILE（LISTEN_ADDR=${cur_addr}，GOMEMLIMIT=${cur_mem}）"

  if [ "$OPT_NO_JOURNAL_CAP" -eq 0 ] && [ ! -f "$JOURNAL_DROPIN" ]; then
    if [ "$OPT_DRY" -eq 1 ]; then
      note "[dry-run] 写入 journald 100M 日志上限：$JOURNAL_DROPIN"
    else
      install -d -m 0755 "$(dirname -- "$JOURNAL_DROPIN")"
      cat > "$JOURNAL_DROPIN" <<'EOF'
# 由 NetPulse 安装脚本生成：保护 20 GB 小磁盘不被历史系统日志撑满。
[Journal]
SystemMaxUse=100M
MaxRetentionSec=14day
EOF
      systemctl try-reload-or-restart systemd-journald >/dev/null 2>&1 || true
    fi
    ok "已配置 journald 日志上限（100M / 14天）：$JOURNAL_DROPIN"
  fi
}

sync_self_and_caddy() {
  ensure_tmp_dir
  local tmp_caddy="${TMP_DIR}/Caddyfile.snippet.gen"
  emit_caddy_snippet > "$tmp_caddy"
  if [ -s "$tmp_caddy" ]; then
    if [ "$OPT_DRY" -eq 1 ]; then
      note "[dry-run] install -m 0644 Caddyfile.snippet -> $CADDY_FILE"
    else
      install -m 0644 "$tmp_caddy" "$CADDY_FILE"
    fi
  fi

  local src_script=""
  if [ -f "${TMP_DIR}/netpulse.sh" ]; then
    src_script="${TMP_DIR}/netpulse.sh"
  elif [ -n "$SELF_SCRIPT" ] && [ -f "$SELF_SCRIPT" ]; then
    src_script="$SELF_SCRIPT"
  elif have curl; then
    local raw_url
    raw_url="$(wrap_url "https://raw.githubusercontent.com/${REPO}/main/netpulse.sh")"
    if curl -fsSL --retry 2 --connect-timeout 10 --max-time 30 -o "${TMP_DIR}/self-netpulse.sh" "$raw_url" 2>/dev/null \
      && bash -n "${TMP_DIR}/self-netpulse.sh" 2>/dev/null; then
      src_script="${TMP_DIR}/self-netpulse.sh"
    fi
  fi

  if [ -n "$src_script" ]; then
    if [ "$OPT_DRY" -eq 1 ]; then
      note "[dry-run] install -m 0755 $(basename -- "$src_script") -> $SELF_DEST"
    elif [ "$src_script" != "$SELF_DEST" ]; then
      install -m 0755 "$src_script" "${SELF_DEST}.new"
      mv -f "${SELF_DEST}.new" "$SELF_DEST"
    else
      chmod 0755 "$SELF_DEST"
    fi
  fi

  if [ "$OPT_DRY" -eq 1 ]; then
    note "[dry-run] ln -sfn $SELF_DEST $CLI_LINK"
    ok "已同步运维脚本与全局快捷命令：np"
  elif [ -x "$SELF_DEST" ]; then
    ln -sfn "$SELF_DEST" "$CLI_LINK"
    ok "已同步运维脚本：$SELF_DEST（全局快捷命令：np）"
  else
    warn "未能离线保存 $SELF_DEST（管道执行且无法拉取脚本副本），服务本身不受影响"
  fi
}

record_release_metadata() {
  [ "$OPT_DRY" -eq 0 ] || return 0
  if [ -n "$RESOLVED_TAG" ]; then
    printf '%s\n' "$RESOLVED_TAG" > "$STATE_VER"
  fi
  if [ -n "$RECORD_TAR_SHA" ]; then
    printf '%s\n' "$RECORD_TAR_SHA" > "$STATE_TAR_SHA"
  else
    rm -f -- "$STATE_TAR_SHA"
  fi
}

migrate_or_backup_existing_binary() {
  if [ -f "$BIN_DEST" ] && [ "$BIN_SRC" != "$BIN_DEST" ]; then
    run install -m 0755 "$BIN_DEST" "$PREV_BIN"
    ok "旧版已备份至：$PREV_BIN"
  elif [ ! -f "$BIN_DEST" ] && [ -f "$LEGACY_BIN" ] && [ ! -L "$LEGACY_BIN" ]; then
    run install -m 0755 "$LEGACY_BIN" "$PREV_BIN"
    note "检测到旧版 $LEGACY_BIN，已迁移备份至 -> $PREV_BIN"
  fi
}

cleanup_legacy_binary() {
  if [ -f "$LEGACY_BIN" ] && [ ! -L "$LEGACY_BIN" ]; then
    run rm -f -- "$LEGACY_BIN"
    note "已清理旧版遗留路径：$LEGACY_BIN"
  fi
}

probe_health() {
  local addr host port probe_url
  addr="$(read_unit_env "LISTEN_ADDR" "127.0.0.1:9001")"
  host="${addr%:*}"
  port="${addr##*:}"
  case "$host" in
    ""|"0.0.0.0") host="127.0.0.1" ;;
    "[::]"|"::")  host="[::1]" ;;
  esac
  probe_url="http://${host}:${port}/api/v1/echo"

  local i
  for i in 1 2 3 4 5 6 7 8 9 10 11 12; do
    if have curl; then
      if curl -fsS --max-time 2 "$probe_url" >/dev/null 2>&1; then
        ok "健康探针就绪：$probe_url -> 200 OK"
        return 0
      fi
    elif have wget; then
      if wget -q -T 2 -O - "$probe_url" >/dev/null 2>&1; then
        ok "健康探针就绪：$probe_url -> 200 OK"
        return 0
      fi
    else
      local tcp_host="${host#[}"
      tcp_host="${tcp_host%]}"
      if (exec 3<>"/dev/tcp/${tcp_host}/${port}") 2>/dev/null; then
        ok "监听端口已就绪：${host}:${port}"
        return 0
      fi
    fi
    sleep 0.3
  done
  warn "健康探针未在预期时间内响应：$probe_url（请运行 np logs 排查）"
  return 1
}

print_resource_footprint() {
  local pid rss_kb mem_cur disk_usage
  pid="$(systemctl show -p MainPID --value "$SVC_NAME" 2>/dev/null || echo 0)"
  mem_cur="$(systemctl show -p MemoryCurrent --value "$SVC_NAME" 2>/dev/null || echo "")"
  disk_usage="$(du -sh "$INSTALL_DIR" 2>/dev/null | awk '{print $1}')"

  if [ -n "$pid" ] && [ "$pid" != "0" ] && [ -r "/proc/$pid/status" ]; then
    rss_kb="$(awk '/^VmRSS:/ {print $2}' "/proc/$pid/status" 2>/dev/null || echo "")"
    if [ -n "$rss_kb" ]; then
      ok "实时进程内存 (VmRSS)：$(awk -v k="$rss_kb" 'BEGIN{printf "%.2f MiB", k/1024}')（PID $pid）"
    fi
  elif [ -n "$mem_cur" ] && [ "$mem_cur" != "[not set]" ] && [ "$mem_cur" != "18446744073709551615" ]; then
    ok "cgroup 当前内存：$(awk -v b="$mem_cur" 'BEGIN{printf "%.2f MiB", b/1048576}')"
  fi

  if [ -n "$disk_usage" ]; then
    ok "安装目录总磁盘占用：$disk_usage（$INSTALL_DIR）"
  fi
}

install_binary_atomically() {
  if [ "$OPT_DRY" -eq 1 ]; then
    note "[dry-run] install -m 0755 $BIN_SRC -> $BIN_DEST"
  elif [ "$BIN_SRC" != "$BIN_DEST" ]; then
    install -m 0755 "$BIN_SRC" "${BIN_DEST}.new"
    mv -f "${BIN_DEST}.new" "$BIN_DEST"
  else
    chmod 0755 "$BIN_DEST"
  fi
}

cmd_install() {
  need_root
  need_systemd
  check_platform_and_deps
  cd / 2>/dev/null || true

  acquire_binary
  verify_binary "$BIN_SRC"

  step "创建 /root 单目录安装结构：$INSTALL_DIR"
  run install -d -m 0750 "$INSTALL_DIR"
  run install -d -m 0750 "$BACKUP_DIR"

  migrate_or_backup_existing_binary
  install_binary_atomically
  record_release_metadata
  ok "已安装主程序：$BIN_DEST"

  sync_self_and_caddy

  step "注册并加固 systemd 服务"
  write_unit_and_journal_cap
  run systemctl daemon-reload
  run systemctl enable "$SVC_NAME" >/dev/null

  if [ "$OPT_NO_START" -eq 1 ]; then
    cleanup_legacy_binary
    note "已按 --no-start 跳过启动；稍后可执行 np start"
    return 0
  fi

  step "启动服务并执行自检"
  run systemctl restart "$SVC_NAME"
  cleanup_legacy_binary
  if [ "$OPT_DRY" -eq 0 ]; then
    probe_health || true
    print_resource_footprint
  fi

  local listen_addr="${OPT_ADDR:-$(read_unit_env "LISTEN_ADDR" "127.0.0.1:9001")}"
  printf '\n%s安装完成！%s\n' "$C_OK" "$C_END"
  printf '  - 安装目录：%s\n' "$INSTALL_DIR"
  printf '  - 监听地址：http://%s\n' "$listen_addr"
  printf '  - 反代示例：%s\n' "$CADDY_FILE"
  printf '  - 常用命令：np status | np doctor | np logs -f | np update\n'
}

cmd_update() {
  need_root
  need_systemd
  if [ "$OPT_DRY" -eq 0 ] && [ ! -f "$UNIT_FILE" ]; then
    die "检测到尚未安装 NetPulse（缺少 $UNIT_FILE），请先运行 install"
  fi
  check_platform_and_deps
  cd / 2>/dev/null || true

  if [ "$OPT_ROLLBACK" -eq 1 ]; then
    [ -f "$PREV_BIN" ] || die "没有可回滚的备份二进制：$PREV_BIN"
    verify_binary "$PREV_BIN"
    step "回滚到上一版二进制"
    if [ "$OPT_DRY" -eq 0 ]; then
      local cur_tmp
      cur_tmp="$(mktemp "${BACKUP_DIR}/swap.XXXXXX")"
      if [ -f "$BIN_DEST" ]; then
        cp -f "$BIN_DEST" "$cur_tmp"
        install -m 0755 "$PREV_BIN" "${BIN_DEST}.new"
        mv -f "${BIN_DEST}.new" "$BIN_DEST"
        mv -f "$cur_tmp" "$PREV_BIN"
      else
        rm -f "$cur_tmp"
        install -m 0755 "$PREV_BIN" "${BIN_DEST}.new"
        mv -f "${BIN_DEST}.new" "$BIN_DEST"
      fi
      rm -f -- "$STATE_TAR_SHA"
    else
      note "[dry-run] swap $PREV_BIN <-> $BIN_DEST"
    fi
    run systemctl restart "$SVC_NAME"
    if [ "$OPT_DRY" -eq 0 ]; then
      probe_health || true
      print_resource_footprint
    fi
    ok "已回滚完成"
    return 0
  fi

  acquire_binary
  verify_binary "$BIN_SRC"

  step "更新 $BIN_NAME（仅保留单份回滚备份以节约 20G 磁盘）"
  run install -d -m 0750 "$INSTALL_DIR"
  run install -d -m 0750 "$BACKUP_DIR"
  migrate_or_backup_existing_binary
  install_binary_atomically
  record_release_metadata
  sync_self_and_caddy

  write_unit_and_journal_cap
  run systemctl daemon-reload
  run systemctl restart "$SVC_NAME"
  cleanup_legacy_binary
  if [ "$OPT_DRY" -eq 0 ]; then
    probe_health || true
    print_resource_footprint
  fi
  ok "更新完成（如需回退可执行：np update --rollback）"
}

cmd_uninstall() {
  need_root
  step "停止并移除 systemd 服务"
  if have systemctl && [ -f "$UNIT_FILE" ]; then
    run systemctl disable --now "$SVC_NAME" >/dev/null 2>&1 || true
    run rm -f -- "$UNIT_FILE"
    run systemctl daemon-reload
    ok "已移除 $UNIT_FILE"
  fi

  if [ -L "$CLI_LINK" ] || [ -f "$CLI_LINK" ]; then
    run rm -f -- "$CLI_LINK"
    ok "已移除命令软链 $CLI_LINK"
  fi

  cleanup_legacy_binary

  if [ "$OPT_PURGE" -eq 1 ]; then
    if ask "确认彻底删除 $INSTALL_DIR 及其备份与配置？" y; then
      run rm -rf -- "$INSTALL_DIR" "$JOURNAL_DROPIN"
      ok "已彻底清理 $INSTALL_DIR"
    fi
  else
    note "保留了 $INSTALL_DIR（如需连目录与备份一并删除，请加 --purge）"
  fi
}

print_installed_version() {
  local target=""
  if [ -x "$BIN_DEST" ]; then
    target="$BIN_DEST"
  elif [ -x "$LEGACY_BIN" ]; then
    target="$LEGACY_BIN"
  else
    return 1
  fi

  if binary_supports_cli "$target"; then
    "$target" version 2>&1
  elif [ -f "$STATE_VER" ]; then
    printf 'netpulse %s (%s)\n' "$(cat "$STATE_VER")" "$target"
  else
    printf 'netpulse (legacy binary: %s, sha256: %.12s)\n' "$target" "$(file_sha "$target")"
  fi
}

cmd_doctor() {
  step "NetPulse 运行自检"
  local ver_str
  if ver_str="$(print_installed_version)"; then
    ok "二进制：$ver_str"
  else
    warn "二进制未安装：$BIN_DEST"
  fi

  if [ -f "$UNIT_FILE" ]; then
    local addr lv mem
    addr="$(read_unit_env "LISTEN_ADDR" "127.0.0.1:9001")"
    lv="$(read_unit_env "LOG_LEVEL" "WARN")"
    mem="$(read_unit_env "GOMEMLIMIT" "40MiB")"
    ok "单元配置：LISTEN_ADDR=${addr}, LOG_LEVEL=${lv}, GOMEMLIMIT=${mem}"
  else
    warn "systemd 单元不存在：$UNIT_FILE"
  fi

  if have systemctl && systemctl is-active --quiet "$SVC_NAME"; then
    ok "systemd 服务状态：active (running)"
    probe_health || true
    print_resource_footprint
  else
    warn "systemd 服务未在运行（可执行 np status 查看详情）"
  fi
}

main() {
  local orig_pwd="$PWD"
  if [ -n "$OPT_FROM" ]; then
    :
  fi
  parse_args "$@"
  if [ -n "$OPT_FROM" ] && [[ "$OPT_FROM" != /* ]] && [ -e "${orig_pwd}/${OPT_FROM}" ]; then
    OPT_FROM="${orig_pwd}/${OPT_FROM}"
  fi

  case "$CMD" in
    install)   cmd_install ;;
    update)    cmd_update ;;
    uninstall) cmd_uninstall ;;
    doctor)    cmd_doctor ;;
    version)
      if ver_out="$(print_installed_version)"; then
        printf '%s\n' "$ver_out"
      else
        die "尚未安装到 $BIN_DEST"
      fi
      ;;
    start|stop|restart)
      need_root
      need_systemd
      run systemctl "$CMD" "$SVC_NAME"
      if [ "$CMD" != "stop" ] && [ "$OPT_DRY" -eq 0 ]; then
        probe_health || true
        print_resource_footprint
      fi
      ;;
    status)
      need_systemd
      exec systemctl status "$SVC_NAME" --no-pager
      ;;
    logs)
      if [ "$OPT_FOLLOW" -eq 1 ]; then
        exec journalctl -u "$SVC_NAME" -n "$OPT_LINES" -f
      else
        exec journalctl -u "$SVC_NAME" -n "$OPT_LINES" --no-pager
      fi
      ;;
  esac
}

main "$@"; exit 0
