#!/usr/bin/env bash
set -uo pipefail

SERVER_URL='__SERVER_URL__'
SESSION_PATH=/api/compression/session
APPROVAL_POLL_SECONDS=3
REQUEST_SECONDS=600
TOKEN=""

fail() {
	printf '%s\n' "$*" >&2
	exit 1
}

json_quote() {
	printf '"%s"' "$(printf '%s' "$1" | tr '\n\r\t' '   ' | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g')"
}

json_text() {
	printf '%s' "$2" | grep -oE "\"$1\":\"([^\"\\\\]|\\\\.)*\"" | head -1 | sed -E "s/^\"$1\":\"//; s/\"\$//"
}

ask_studio() {
	local method=$1 response
	shift
	response=$(curl -sS --connect-timeout 10 --max-time 20 -w '\n%{http_code}' -X "$method" \
		-H "Authorization: Bearer $TOKEN" "$@" "$SERVER_URL$SESSION_PATH" 2>/dev/null)
	STATUS=${response##*$'\n'}
	ANSWER=${response%$'\n'*}
}

cpu_times() { awk '/^cpu / { print $2 + $3 + $4 + $7 + $8 + $9, $5 + $6 }' /proc/stat; }

describe_mac() {
	HOST=$(scutil --get LocalHostName 2>/dev/null || hostname -s)
	SYSTEM="macOS $(sw_vers -productVersion)"
	CPU=$(sysctl -n machdep.cpu.brand_string)
	CORES=$(sysctl -n hw.ncpu)
	MEMORY=$(sysctl -n hw.memsize)
	FREE_MEMORY=$(memory_pressure -Q 2>/dev/null | awk -v all="$MEMORY" '/free percentage/ { printf "%.0f", all * $NF / 100 }')
	BUSY=$(iostat -n 0 -c 2 -w 1 | awk 'END { printf "%d", 100 - $3 }')
}

describe_linux() {
	local before
	HOST=$(hostname -s 2>/dev/null || cat /proc/sys/kernel/hostname)
	SYSTEM=$(sed -n 's/^PRETTY_NAME="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' /etc/os-release 2>/dev/null)
	CPU=$(sed -n 's/^model name[[:space:]]*: //p' /proc/cpuinfo | head -1)
	CORES=$(nproc 2>/dev/null || grep -c '^processor' /proc/cpuinfo)
	MEMORY=$(awk '/^MemTotal:/ { printf "%.0f", $2 * 1024 }' /proc/meminfo)
	FREE_MEMORY=$(awk '/^MemAvailable:/ { printf "%.0f", $2 * 1024 }' /proc/meminfo)
	before=$(cpu_times)
	sleep 1
	BUSY=$(printf '%s %s' "$before" "$(cpu_times)" | awk '{ all = $3 + $4 - $1 - $2; printf "%d", (all > 0 ? 100 * ($3 - $1) / all : 0) }')
}

describe_computer() {
	HOST="" SYSTEM="" CPU="" CORES="" MEMORY="" FREE_MEMORY="" BUSY=""
	case $(uname -s) in
	Darwin) describe_mac ;;
	Linux) describe_linux ;;
	*) fail "This runs on macOS, Linux and Windows." ;;
	esac
	SYSTEM=${SYSTEM:-Linux}
	DESCRIPTION="{\"name\":$(json_quote "$HOST"),\"os\":$(json_quote "$SYSTEM"),\"cpu\":$(json_quote "$CPU"),\"cores\":${CORES:-0}"
	DESCRIPTION="$DESCRIPTION${MEMORY:+,\"memoryBytes\":$MEMORY}${FREE_MEMORY:+,\"freeMemoryBytes\":$FREE_MEMORY}${BUSY:+,\"cpuPercent\":$BUSY}}"
}

show_sent() {
	printf 'Sent to %s: %s · %s%s · %s cores%s%s\n' "$SERVER_URL" "$HOST" "$SYSTEM" "${CPU:+ · $CPU}" "$CORES" \
		"$(awk -v all="${MEMORY:-0}" -v free="${FREE_MEMORY:-0}" 'BEGIN { if (all > 0) printf " · %.0f of %.0f GB free", free / 1073741824, all / 1073741824 }')" \
		"${BUSY:+ · CPU $BUSY% busy}"
}

request_session() {
	local detail
	ask_studio POST -H 'Content-Type: application/json' -d "$DESCRIPTION"
	TOKEN=$(json_text token "$ANSWER")
	if [ "$STATUS" = 201 ] && [ -n "$TOKEN" ]; then return; fi
	detail=$(json_text detail "$ANSWER")
	if [ -n "$detail" ]; then fail "Studio said: $detail."; fi
	case $STATUS in
	000 | '') fail "Cannot reach $SERVER_URL." ;;
	302 | 403) fail "$SERVER_URL asks for a login; its proxy must let $SESSION_PATH through." ;;
	*) fail "Studio answered $STATUS." ;;
	esac
}

show_time_left() {
	local left=$((REQUEST_SECONDS - SECONDS))
	if [ ! -t 1 ]; then return; fi
	if [ "$left" -lt 0 ]; then left=0; fi
	printf '\r\033[K%d:%02d left · Ctrl+C to stop' $((left / 60)) $((left % 60))
}

clear_time_left() {
	if [ -t 1 ]; then printf '\r\033[K'; fi
}

wait_for_approval() {
	local tick=0
	echo "Waiting for approval in Studio…"
	SECONDS=0
	while :; do
		show_time_left
		if [ $((tick % APPROVAL_POLL_SECONDS)) = 0 ]; then
			ask_studio GET
			case "$STATUS $(json_text state "$ANSWER")" in
			'200 approved')
				clear_time_left
				echo "Approved."
				return
				;;
			'200 rejected') clear_time_left && fail "Rejected." ;;
			401*) clear_time_left && fail "Nobody answered in time. Run the command again." ;;
			esac
		fi
		tick=$((tick + 1))
		sleep 1
	done
}

end_session() {
	if [ -n "$TOKEN" ]; then ask_studio DELETE; fi
}

leave() {
	trap '' INT TERM HUP
	echo
	exit 130
}

main() {
	local worker
	echo "Udemy Studio"
	describe_computer
	trap end_session EXIT
	trap leave INT TERM
	trap 'exec >/dev/null 2>&1; leave' HUP
	request_session
	show_sent
	wait_for_approval
	worker=$(curl -fsS --connect-timeout 10 "$SERVER_URL/api/compression/worker.sh") || fail "Could not download the rest from $SERVER_URL."
	export UDEMY_STUDIO_WORKER_TOKEN=$TOKEN
	trap - EXIT INT TERM HUP
	exec bash -c "$worker" udemy-studio "$@"
}

main "$@"
