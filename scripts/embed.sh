#!/usr/bin/env bash
# 将 deployments/netpulse.service 与 deployments/Caddyfile.snippet
# 同步内嵌进 netpulse.sh 的内存模板函数中，保证单脚本 curl | bash 零外部依赖，
# 同时防止脚本内嵌模板与 deployments/ 源文件漂移。
#
#   bash scripts/embed.sh           重新同步 netpulse.sh 的内嵌段
#   bash scripts/embed.sh --check   校验内嵌段是否与源文件完全一致

set -euo pipefail

ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
TARGET="${ROOT}/netpulse.sh"

CHECK=0
case "${1:-}" in
  --check) CHECK=1 ;;
  "") ;;
  *) echo "用法：$0 [--check]" >&2; exit 2 ;;
esac

[ -f "$TARGET" ] || { echo "error: 缺少 $TARGET" >&2; exit 1; }

replace_block() {
  local file="$1" name="$2" src="$3" out="$4"
  [ -f "$src" ] || { echo "error: 缺少 $src" >&2; return 1; }
  [ -z "$(tail -c1 "$src")" ] || { echo "error: $src 末尾缺少换行" >&2; return 1; }

  local begin_mark="#@@ begin ${name}"
  local end_mark="#@@ end ${name}"
  local heredoc_open="cat <<'__NP_EMBED_EOF__'"
  local heredoc_close="__NP_EMBED_EOF__"

  if grep -qx -e "$end_mark" -e "$heredoc_close" "$src"; then
    echo "error: $src 含有保留标记" >&2
    return 1
  fi

  awk -v b="$begin_mark" -v e="$end_mark" \
      -v hopen="$heredoc_open" -v hclose="$heredoc_close" \
      -v src="$src" '
    $0 == b {
      print
      print hopen
      while ((getline line < src) > 0) {
        print line
      }
      close(src)
      print hclose
      skip = 1
      found_begin = 1
      next
    }
    skip && $0 == e {
      print
      skip = 0
      found_end = 1
      next
    }
    !skip { print }
    END {
      if (!found_begin || !found_end) {
        exit 1
      }
    }
  ' "$file" > "$out" || {
    echo "error: $TARGET 中未找到完整的标记块：$begin_mark .. $end_mark" >&2
    return 1
  }
}

tmp1="$(mktemp)"
tmp2="$(mktemp)"
trap 'rm -f "$tmp1" "$tmp2"' EXIT

replace_block "$TARGET" "netpulse.service" "${ROOT}/deployments/netpulse.service" "$tmp1"
replace_block "$tmp1" "Caddyfile.snippet" "${ROOT}/deployments/Caddyfile.snippet" "$tmp2"
bash -n "$tmp2"

if [ "$CHECK" -eq 1 ]; then
  if ! cmp -s "$tmp2" "$TARGET"; then
    echo "error: netpulse.sh 的内嵌模板与 deployments/ 源文件不一致，请运行 bash scripts/embed.sh 同步" >&2
    diff -u "$TARGET" "$tmp2" | head -n 40 >&2 || true
    exit 1
  fi
  echo "  OK (netpulse.sh embedded templates in sync)"
  exit 0
fi

cat "$tmp2" > "$TARGET"
chmod 0755 "$TARGET"
echo "==> 已同步 netpulse.sh 内嵌模板（$(du -h "$TARGET" | cut -f1)）"
