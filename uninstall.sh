#!/system/bin/sh
MODDIR=${0%/*}
case "$MODDIR" in
  ""|"$0"|".")
    if [ -d "/data/adb/modules/teleweb" ]; then
      MODDIR="/data/adb/modules/teleweb"
    elif [ -d "/data/adb/modules_update/teleweb" ]; then
      MODDIR="/data/adb/modules_update/teleweb"
    else
      MODDIR="$(dirname "$(readlink -f "$0" 2>/dev/null || realpath "$0" 2>/dev/null || echo "$0")")"
    fi
    ;;
esac

export TELEWEB_DIR=/data/adb/teleweb
export TELEWEB_MOD="$MODDIR"

run_with_timeout() {
  local secs="$1"
  shift
  if command -v timeout >/dev/null 2>&1; then
    timeout "$secs" "$@"
  else
    "$@"
  fi
}

_CR="$(printf '\r')"

# Stop verified supervisor first so it cannot respawn tgws while tearing down
if [ -f "$TELEWEB_DIR/supervisor.pid" ]; then
  SPID=""
  read -r SPID < "$TELEWEB_DIR/supervisor.pid" 2>/dev/null || true
  SPID="${SPID%"$_CR"}"
  if [ -n "$SPID" ] && [ -d "/proc/$SPID" ] && grep -a -q "service.sh" "/proc/$SPID/cmdline" 2>/dev/null; then
    kill "$SPID" >/dev/null 2>&1 || true
    sleep 1
    kill -9 "$SPID" >/dev/null 2>&1 || true
  fi
fi

[ -x "$MODDIR/bin/tgws" ] && run_with_timeout 10 "$MODDIR/bin/tgws" stop >/dev/null 2>&1 || true

# Clean up NAT/mangle/filter rules only when present in -S snapshots (avoids ~70 blind spawns)
for ipt in iptables ip6tables; do
  command -v "$ipt" >/dev/null 2>&1 || continue
  nat_rules="$(run_with_timeout 5 "$ipt" -t nat -S 2>/dev/null || true)"
  case "$nat_rules" in
    *TELEWEB*)
      for ch in TELEWEB TELEWEB_OUT; do
        for i in 1 2 3 4 5 6 7 8; do
          run_with_timeout 5 "$ipt" -t nat -D OUTPUT -j "$ch" 2>/dev/null || break
        done
      done
      for i in 1 2 3 4 5 6 7 8; do
        run_with_timeout 5 "$ipt" -t nat -D OUTPUT -m owner ! --uid-owner 0 -j TELEWEB 2>/dev/null || break
      done
      for i in 1 2 3 4 5 6 7 8; do
        run_with_timeout 5 "$ipt" -t nat -D PREROUTING -p tcp -j TELEWEB 2>/dev/null || break
      done
      for i in 1 2 3 4 5 6 7 8; do
        run_with_timeout 5 "$ipt" -t nat -D PREROUTING -j TELEWEB 2>/dev/null || break
      done
      for ch in TELEWEB_OUT TELEWEB; do
        run_with_timeout 5 "$ipt" -t nat -F "$ch" 2>/dev/null || true
        run_with_timeout 5 "$ipt" -t nat -X "$ch" 2>/dev/null || true
      done
      ;;
  esac

  mangle_rules="$(run_with_timeout 5 "$ipt" -t mangle -S 2>/dev/null || true)"
  case "$mangle_rules" in
    *teleweb-calls*)
      for i in 1 2 3 4; do
        run_with_timeout 5 "$ipt" -t mangle -D OUTPUT -p udp -m multiport --dports 3478,596:599 -m comment --comment "teleweb-calls" -j RETURN 2>/dev/null || break
      done
      for i in 1 2 3 4; do
        run_with_timeout 5 "$ipt" -t mangle -D PREROUTING -p udp -m multiport --dports 3478,596:599 -m comment --comment "teleweb-calls" -j RETURN 2>/dev/null || break
      done
      ;;
  esac
  case "$mangle_rules" in
    *teleweb-mss*)
      for i in 1 2 3 4; do
        run_with_timeout 5 "$ipt" -t mangle -D FORWARD -p tcp --tcp-flags SYN,RST SYN -m comment --comment "teleweb-mss" -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || break
      done
      ;;
  esac
done

if command -v ip6tables >/dev/null 2>&1; then
  v6_filter="$(run_with_timeout 5 ip6tables -t filter -S 2>/dev/null || true)"
  for cidr in 2001:b28::/32 2001:67c:4e8::/48 2a0a:f280::/32 2001:b88::/32; do
    case "$v6_filter" in
      *"$cidr"*)
        for ch in OUTPUT FORWARD; do
          for i in 1 2 3 4; do
            run_with_timeout 5 ip6tables -t filter -D "$ch" -p tcp -d "$cidr" -m owner ! --uid-owner 0 -j REJECT --reject-with tcp-reset 2>/dev/null || break
          done
          for i in 1 2 3 4; do
            run_with_timeout 5 ip6tables -t filter -D "$ch" -p tcp -d "$cidr" -m owner ! --uid-owner 0 -j DROP 2>/dev/null || break
          done
          for i in 1 2 3 4; do
            run_with_timeout 5 ip6tables -t filter -D "$ch" -p tcp -d "$cidr" -j REJECT --reject-with tcp-reset 2>/dev/null || break
          done
          for i in 1 2 3 4; do
            run_with_timeout 5 ip6tables -t filter -D "$ch" -p tcp -d "$cidr" -j DROP 2>/dev/null || break
          done
        done
        ;;
    esac
  done
fi

# Restore stock tether BPF offload props if we modified them
run_with_timeout 5 settings delete global tether_offload_disabled >/dev/null 2>&1 || true
run_with_timeout 5 device_config delete tethering override_bpf_offload >/dev/null 2>&1 || true

rm -rf /data/adb/teleweb

