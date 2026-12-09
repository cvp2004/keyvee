#!/usr/bin/env bash
# Runs a local 3-node keyvee cluster for trying things out.
#
#   scripts/cluster.sh start        build, then start n1..n3 on ports 7001..7003
#   scripts/cluster.sh stop         stop every node
#   scripts/cluster.sh kill n2      stop one node (simulate a crash)
#   scripts/cluster.sh restart n2   start it again from its data directory
#   scripts/cluster.sh wipe         stop everything and delete ./data
#
# Logs: data/<id>.log. Data: data/<id>/.
set -euo pipefail
cd "$(dirname "$0")/.."

ids=(n1 n2 n3)
peers="n1=localhost:7001,n2=localhost:7002,n3=localhost:7003"
exe=bin/keyveed
[[ "$(go env GOOS)" == windows ]] && exe=bin/keyveed.exe

start_node() {
	mkdir -p data
	"$exe" -id "$1" -peers "$peers" -data-dir "data/$1" 2>>"data/$1.log" &
	echo $! >"data/$1.pid"
	echo "started $1 (pid $!)"
}

stop_node() {
	local pidfile="data/$1.pid"
	[[ -f "$pidfile" ]] || return 0
	kill "$(cat "$pidfile")" 2>/dev/null || true
	rm -f "$pidfile"
	echo "stopped $1"
}

case "${1:-}" in
start)
	go build -o bin/ ./cmd/...
	for id in "${ids[@]}"; do start_node "$id"; done
	echo "try: bin/keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status"
	;;
stop) for id in "${ids[@]}"; do stop_node "$id"; done ;;
kill) stop_node "${2:?node id, e.g. n2}" ;;
restart) start_node "${2:?node id, e.g. n2}" ;;
wipe)
	for id in "${ids[@]}"; do stop_node "$id"; done
	rm -rf data
	;;
*)
	sed -n '2,10p' "$0"
	exit 2
	;;
esac
