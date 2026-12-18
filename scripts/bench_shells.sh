#!/usr/bin/env bash
set -euo pipefail

LINES="${1:-40000}"
ITERS="${2:-5}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

cd "$REPO_ROOT"
go build -o "$TMP_DIR/unishell" ./cmd/unishell

DATA_FILE="$TMP_DIR/input.txt"
awk -v n="$LINES" 'BEGIN { for (i = 0; i < n; i++) { if (i % 20 == 0) print "2026-12-18 ERROR worker timeout on shard-04 retry=3"; else print "2026-12-18 INFO request completed status=200 latency=12ms"; } }' > "$DATA_FILE"

cat > "$TMP_DIR/startup.ush" <<'EOF'
exit 0
EOF

cat > "$TMP_DIR/pipeline.ush" <<EOF
cat $DATA_FILE | grep ERROR | wc -l
EOF

measure_avg_ms() {
  local cmd="$1"
  python3 - "$ITERS" "$cmd" <<'PY'
import subprocess, sys, time
iters = int(sys.argv[1])
cmd = sys.argv[2]
elapsed = 0.0
for _ in range(iters):
    t0 = time.perf_counter()
    subprocess.run(cmd, shell=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)
    elapsed += (time.perf_counter() - t0) * 1000.0
print(f"{elapsed / iters:.2f}")
PY
}

echo "| Shell | Startup (ms) | Large Pipeline (ms) |"
echo "| :--- | ---: | ---: |"
echo "| unishell | $(measure_avg_ms "$TMP_DIR/unishell $TMP_DIR/startup.ush") | $(measure_avg_ms "$TMP_DIR/unishell $TMP_DIR/pipeline.ush") |"
for sh_bin in bash zsh pwsh; do
  if command -v "$sh_bin" >/dev/null 2>&1; then
    case "$sh_bin" in
      bash|zsh)
        s_ms="$(measure_avg_ms "$sh_bin -c 'true'")"
        p_ms="$(measure_avg_ms "$sh_bin -c \"cat '$DATA_FILE' | grep ERROR | wc -l\"")"
        ;;
      pwsh)
        s_ms="$(measure_avg_ms "pwsh -NoProfile -Command 'exit 0'")"
        p_ms="$(measure_avg_ms "pwsh -NoProfile -Command \"(Select-String -Path '$DATA_FILE' -Pattern 'ERROR' -SimpleMatch).Count\"")"
        ;;
    esac
    echo "| $sh_bin | $s_ms | $p_ms |"
  fi
done
