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

port_of() { echo $((7000 + ${1#n})); }

# port_open succeeds if something accepts connections on localhost:$1.
port_open() { (exec 3<>"/dev/tcp/localhost/$1") 2>/dev/null; }

# running prints the pid of node $1 if its pid file names a live process.
running() {
	local pidfile="data/$1.pid"
	[[ -f "$pidfile" ]] || return 1
	local pid
	pid="$(cat "$pidfile")"
	if kill -0 "$pid" 2>/dev/null; then
		echo "$pid"
		return 0
	fi
	return 1
}

# check_free fails if node $1 can't start: it's running, or its port is taken.
check_free() {
	local pid port
	port="$(port_of "$1")"
	if pid="$(running "$1")"; then
		echo "$1 is already running (pid $pid); stop it first: scripts/cluster.sh kill $1" >&2
		return 1
	fi
	if port_open "$port"; then
		echo "port $port, needed by $1, is in use by another program" >&2
		echo "  find it with: lsof -i :$port  (Windows: netstat -ano | findstr :$port)" >&2
		return 1
	fi
}

start_node() {
	local port pid
	port="$(port_of "$1")"
	mkdir -p data
	"$exe" -id "$1" -peers "$peers" -data-dir "data/$1" 2>>"data/$1.log" &
	pid=$!
	echo "$pid" >"data/$1.pid"
	for _ in $(seq 50); do
		if ! kill -0 "$pid" 2>/dev/null; then
			rm -f "data/$1.pid"
			echo "$1 exited at startup; last lines of data/$1.log:" >&2
			tail -n 3 "data/$1.log" >&2
			return 1
		fi
		if port_open "$port"; then
			echo "started $1 (pid $pid)"
			return 0
		fi
		sleep 0.1
	done
	echo "warning: $1 (pid $pid) isn't listening on port $port yet; see data/$1.log" >&2
}

stop_node() {
	local pid
	if pid="$(running "$1")"; then
		kill "$pid" 2>/dev/null || true
		for _ in $(seq 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
		if kill -0 "$pid" 2>/dev/null; then
			echo "warning: $1 (pid $pid) is still running" >&2
		else
			echo "stopped $1 (pid $pid)"
		fi
		rm -f "data/$1.pid"
	elif port_open "$(port_of "$1")"; then
		echo "$1 has no pid file here, but port $(port_of "$1") is in use; if you started it by hand, stop it with Ctrl+C in its terminal" >&2
	else
		echo "$1 isn't running"
	fi
}

node_arg() { echo "${1:?node id, e.g. n2}"; }

case "${1:-}" in
start)
	for id in "${ids[@]}"; do check_free "$id"; done
	go build -o bin/ ./cmd/...
	for id in "${ids[@]}"; do start_node "$id"; done
	echo "try: bin/keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status"
	;;
stop) for id in "${ids[@]}"; do stop_node "$id"; done ;;
kill) stop_node "$(node_arg "${2:-}")" ;;
restart)
	id="$(node_arg "${2:-}")"
	check_free "$id"
	start_node "$id"
	;;
wipe)
	for id in "${ids[@]}"; do stop_node "$id"; done
	rm -rf data
	;;
*)
	sed -n '2,10p' "$0"
	exit 2
	;;
esac
