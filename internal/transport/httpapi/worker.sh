#!/usr/bin/env bash
# Udemy Studio compression worker: lends this machine's CPU to the server's H.265 compression.
#
#   curl -fsS __SERVER_URL__/api/compression/worker.sh | bash -s -- --token <TOKEN>
#
# It claims one chapter at a time from the end of the server's compression queue, downloads each video,
# encodes it with the server's own ffmpeg options and sends it back. The server checks every encode before it
# replaces the original, so nothing here can damage the library. Ctrl+C gives unfinished videos back.
#
# Everything runs from main, called on the last line, so bash has read the whole script before any of it runs.

set -uo pipefail

SERVER_URL='__SERVER_URL__'
DOCKER_IMAGE='__DOCKER_IMAGE__'
IDLE_SECONDS=60
DOWNLOAD_ATTEMPTS=5
UPLOAD_ATTEMPTS=5
# Cloudflare refuses a request over 100 MB, so an encode is sent in parts.
PART_MEGABYTES=48

usage() {
	cat <<'USAGE'
Usage: worker.sh --token TOKEN [options]

  --token TOKEN      the worker token made on the Compression page (or env UDEMY_STUDIO_WORKER_TOKEN)
  --name NAME        how this machine shows on the server (default: its host name)
  --server URL       the server to help (default: the one the script came from)
  --max-videos N     claim at most N videos at a time (the server caps a claim at 15 videos and 2 GB)
  --once             stop when there is nothing left instead of asking again every minute
  --docker           encode in the server's Docker image even if ffmpeg is installed
  --work-dir DIR     where videos wait while they are encoded (default: ~/.cache/udemy-studio-worker)
USAGE
}

log() { printf '%s %s\n' "$(date +%H:%M:%S)" "$*"; }
fail() {
	log "error: $*" >&2
	exit 1
}

# status_line overwrites the current terminal line, for progress that changes every few seconds.
status_line() {
	if [ -t 1 ]; then printf '\r\033[K         %s' "$*"; fi
}
end_status_line() {
	if [ -t 1 ]; then printf '\r\033[K'; fi
}

megabytes() { awk -v bytes="$1" 'BEGIN { printf "%.1f MB", bytes / 1000000 }'; }
clock() { awk -v seconds="$1" 'BEGIN { s = int(seconds); printf "%d:%02d", s / 60, s % 60 }'; }

file_size() { wc -c <"$1" | tr -d ' '; }

sha256() {
	if command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d' ' -f1
	else
		sha256sum "$1" | cut -d' ' -f1
	fi
}

# json_strings KEY FILE prints each string value of KEY in FILE, in order, one per line, unescaped for display.
json_strings() {
	grep -oE "\"$1\":\"([^\"\\\\]|\\\\.)*\"" "$2" |
		sed -E "s/^\"$1\":\"//; s/\"\$//" |
		sed -e 's/\\"/"/g' -e 's/\\u0026/\&/g' -e 's/\\u003c/</g' -e 's/\\u003e/>/g' -e 's/\\\\/\\/g'
}

# json_numbers KEY FILE prints each number value of KEY in FILE, in order, one per line.
json_numbers() {
	grep -oE "\"$1\":-?[0-9][0-9.eE+-]*" "$2" | sed "s/^\"$1\"://"
}

# json_quote prints its argument as a JSON string, on one line and at most 300 characters.
json_quote() {
	printf '"%s"' "$(printf '%s' "$1" | tr '\n\r\t' '   ' | cut -c1-300 | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g')"
}

problem_detail() {
	local detail
	detail=$(json_strings detail "$1" 2>/dev/null | head -1)
	printf '%s' "${detail:-no details}"
}

# api METHOD PATH OUTPUT [curl options...] prints the HTTP status, or 000 when the server cannot be reached.
api() {
	local method=$1 path=$2 output=$3
	shift 3
	curl -sS --connect-timeout 10 -o "$output" -w '%{http_code}' -X "$method" \
		-H "Authorization: Bearer $TOKEN" "$@" "$SERVER_URL$path" 2>/dev/null || true
}

parse_arguments() {
	TOKEN=${UDEMY_STUDIO_WORKER_TOKEN:-}
	NAME=""
	MAX_VIDEOS=""
	ONCE=0
	USE_DOCKER=0
	WORK_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/udemy-studio-worker"
	while [ $# -gt 0 ]; do
		case $1 in
		--token) TOKEN=${2:-} && shift ;;
		--name) NAME=${2:-} && shift ;;
		--server) SERVER_URL=${2%/} && shift ;;
		--max-videos) MAX_VIDEOS=${2:-} && shift ;;
		--work-dir) WORK_DIR=${2:-} && shift ;;
		--once) ONCE=1 ;;
		--docker) USE_DOCKER=1 ;;
		-h | --help) usage && exit 0 ;;
		*) usage >&2 && fail "unknown option $1" ;;
		esac
		shift
	done
	[ -n "$TOKEN" ] || fail "pass the worker token: --token <TOKEN>"
	case $MAX_VIDEOS in '' | *[!0-9]*) MAX_VIDEOS="" ;; esac
	if [ -z "$NAME" ]; then
		NAME=$(scutil --get LocalHostName 2>/dev/null || hostname -s 2>/dev/null || echo worker)
	fi
	# The name goes into JSON unquoted by any tool, so it keeps only characters that need no escaping.
	NAME=$(printf '%s' "$NAME" | tr -c 'A-Za-z0-9._-' '-' | cut -c1-64)
}

check_server() {
	local status
	status=$(curl -sS --connect-timeout 5 -o /dev/null -w '%{http_code}' "$SERVER_URL/healthz" 2>/dev/null || true)
	if [ "$status" = 000 ]; then
		fail "cannot reach $SERVER_URL. If that is a Tailscale address, is Tailscale running on this machine?"
	fi
}

choose_ffmpeg() {
	if [ "$USE_DOCKER" = 0 ] && command -v ffmpeg >/dev/null 2>&1; then
		if ffmpeg -hide_banner -encoders 2>/dev/null | grep -q libx265; then
			FFMPEG=(ffmpeg)
			log "encoding with $(command -v ffmpeg) ($(ffmpeg -version | head -1 | cut -d' ' -f3))"
			return
		fi
		log "this ffmpeg has no libx265; trying Docker"
	fi
	if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
		log "pulling $DOCKER_IMAGE for its ffmpeg"
		docker pull --quiet "$DOCKER_IMAGE" >/dev/null || fail "could not pull $DOCKER_IMAGE"
		# The work directory is mounted at the same path, so paths mean the same inside and out.
		FFMPEG=(docker run --rm --user "$(id -u):$(id -g)" -v "$WORK_DIR:$WORK_DIR" --entrypoint ffmpeg "$DOCKER_IMAGE")
		log "encoding with ffmpeg in $DOCKER_IMAGE"
		return
	fi
	fail "no ffmpeg with libx265 and no running Docker. On a Mac: brew install ffmpeg"
}

keep_awake() {
	# caffeinate keeps a Mac from sleeping while this script, and so the encode, runs.
	if command -v caffeinate >/dev/null 2>&1; then
		caffeinate -i -w $$ &
	fi
}

stop_background() {
	local pid
	for pid in "${ENCODE_PID:-}" "${DOWNLOAD_PID:-}" "${HEARTBEAT_PID:-}"; do
		if [ -n "$pid" ]; then kill "$pid" 2>/dev/null; fi
	done
	ENCODE_PID="" DOWNLOAD_PID="" HEARTBEAT_PID=""
}

on_exit() {
	trap - INT TERM EXIT
	stop_background
	if [ -n "${CLAIM_ID:-}" ]; then
		api DELETE "/api/compression/claims/$CLAIM_ID" /dev/null >/dev/null
		log "gave the unfinished videos back to the server"
	fi
	if [ -n "${CLAIM_DIR:-}" ]; then rm -rf "$CLAIM_DIR"; fi
	rm -f "$WORK_DIR/claim.json"
}

on_interrupt() {
	end_status_line
	echo
	on_exit
	exit 130
}

# set_state records what this machine is doing with a video, for the next heartbeat.
set_state() {
	printf '{"id":"%s","state":"%s","encodedSeconds":%s}' "$1" "$2" "${3:-0}" >"$CLAIM_DIR/state"
}

heartbeat_loop() {
	local seconds=$1 body status
	while sleep "$seconds"; do
		body='{"videos":[]}'
		if [ -s "$CLAIM_DIR/state" ]; then body="{\"videos\":[$(cat "$CLAIM_DIR/state")]}"; fi
		status=$(api POST "/api/compression/claims/$CLAIM_ID/heartbeat" "$CLAIM_DIR/heartbeat.json" \
			-H 'Content-Type: application/json' -d "$body")
		if [ "$status" = 409 ]; then
			: >"$CLAIM_DIR/gone"
			return
		fi
	done
}

claim_gone() { [ -e "$CLAIM_DIR/gone" ]; }

# download INDEX fetches a claimed video, resuming after a dropped connection.
download() {
	local id=${VIDEO_IDS[$1]} size=${VIDEO_SIZES[$1]} target attempt
	target="$CLAIM_DIR/$id.source.mp4"
	for attempt in $(seq 1 "$DOWNLOAD_ATTEMPTS"); do
		if [ -e "$target" ] && [ "$(file_size "$target")" -ge "$size" ]; then break; fi
		curl -fsS --connect-timeout 10 -C - -o "$target" -H "Authorization: Bearer $TOKEN" \
			"$SERVER_URL/api/compression/claims/$CLAIM_ID/videos/$id/source" 2>"$target.error" || sleep "$attempt"
	done
	[ -e "$target" ] && [ "$(file_size "$target")" = "$size" ]
}

start_download() {
	DOWNLOAD_PID=""
	if [ "$1" -lt "${#VIDEO_IDS[@]}" ]; then
		download "$1" &
		DOWNLOAD_PID=$!
	fi
}

# encode INDEX encodes a downloaded video with the server's options, showing its progress.
encode() {
	local id=${VIDEO_IDS[$1]} length=${VIDEO_LENGTHS[$1]} source target progress encoded speed
	source="$CLAIM_DIR/$id.source.mp4"
	target="$CLAIM_DIR/$id.h265.mp4"
	progress="$CLAIM_DIR/$id.progress"
	nice -n 10 "${FFMPEG[@]}" -hide_banner -nostdin -loglevel error -y -i "$source" "${FFMPEG_ARGS[@]}" \
		-progress "$progress" -f mp4 "$target" 2>"$CLAIM_DIR/$id.encode.error" &
	ENCODE_PID=$!
	while kill -0 "$ENCODE_PID" 2>/dev/null; do
		sleep 2
		if claim_gone; then
			kill "$ENCODE_PID" 2>/dev/null
			break
		fi
		encoded=$(grep -E '^out_time_us=[0-9]+$' "$progress" 2>/dev/null | tail -1 | cut -d= -f2)
		speed=$(grep '^speed=' "$progress" 2>/dev/null | tail -1 | cut -d= -f2 | tr -d ' ')
		encoded=$(awk -v us="${encoded:-0}" 'BEGIN { printf "%.1f", us / 1000000 }')
		set_state "$id" encoding "$encoded"
		status_line "$(awk -v done="$encoded" -v all="$length" 'BEGIN { printf "encoding %d%%", (all > 0 ? 100 * done / all : 0) }') ${speed:+at $speed}"
	done
	wait "$ENCODE_PID"
	local status=$?
	ENCODE_PID=""
	end_status_line
	return $status
}

# send_part INDEX OFFSET SUM RESULT sends the part of an encode starting at OFFSET and prints the HTTP status.
send_part() {
	local id=${VIDEO_IDS[$1]} target part
	target="$CLAIM_DIR/$id.h265.mp4"
	part="$CLAIM_DIR/$id.part"
	dd if="$target" of="$part" bs=1048576 skip=$(($2 / 1048576)) count="$PART_MEGABYTES" 2>/dev/null || return
	api PUT "/api/compression/claims/$CLAIM_ID/videos/$id/result" "$4" \
		-H "X-Content-SHA256: $3" -H "X-Upload-Offset: $2" -H "X-Upload-Length: $(file_size "$target")" \
		-H 'Content-Type: application/octet-stream' -T "$part"
}

# upload INDEX sends an encode back and prints what the server made of it; it fails if the server never answered.
upload() {
	local id=${VIDEO_IDS[$1]} size=${VIDEO_SIZES[$1]} target sum status failures=0 offset=0 outcome reason result
	target="$CLAIM_DIR/$id.h265.mp4"
	result="$CLAIM_DIR/$id.result.json"
	sum=$(sha256 "$target")
	set_state "$id" uploading
	while [ "$failures" -lt "$UPLOAD_ATTEMPTS" ]; do
		status=$(send_part "$1" "$offset" "$sum" "$result")
		case $status in
		202) offset=$((offset + PART_MEGABYTES * 1048576)) failures=0 ;;
		200)
			outcome=$(json_strings outcome "$result" | head -1)
			reason=$(json_strings reason "$result" | head -1)
			case $outcome in
			compressed)
				log "  ✓ $(megabytes "$size") → $(megabytes "$(file_size "$target")") ($(awk -v a="$(file_size "$target")" -v b="$size" 'BEGIN { printf "-%d%%", 100 - 100 * a / b }'))"
				COMPRESSED=$((COMPRESSED + 1))
				;;
			notWorthIt) log "  – kept the original: $reason" ;;
			*) log "  ✗ the server refused the encode and will encode it itself: $reason" ;;
			esac
			return 0
			;;
		400)
			log "  upload damaged on the way ($(problem_detail "$result")); sending it again"
			offset=0 failures=$((failures + 1))
			;;
		# A proxy gives up on a long check with a 5xx; asking again then gets the answer once the check is done.
		000 | 5*)
			failures=$((failures + 1))
			log "  no answer from the server ($status); sending the last part again in 10 s"
			sleep 10
			;;
		*)
			log "  ✗ the server answered $status: $(problem_detail "$result")"
			return 0
			;;
		esac
	done
	return 1
}

report_failure() {
	local id=${VIDEO_IDS[$1]}
	api POST "/api/compression/claims/$CLAIM_ID/videos/$id/failure" /dev/null \
		-H 'Content-Type: application/json' -d "{\"reason\":$(json_quote "$2")}" >/dev/null
	log "  ✗ $2; left to the server"
}

read_claim() {
	local file=$1 line
	CLAIM_ID=$(json_strings claimId "$file" | head -1)
	HEARTBEAT_SECONDS=$(json_numbers heartbeatSeconds "$file" | head -1)
	FFMPEG_ARGS=() VIDEO_IDS=() VIDEO_CHAPTERS=() VIDEO_TITLES=() VIDEO_SIZES=() VIDEO_LENGTHS=()
	while IFS= read -r line; do FFMPEG_ARGS+=("$line"); done < <(
		grep -oE '"ffmpegArgs":\[[^]]*\]' "$file" | sed 's/^"ffmpegArgs"://' | grep -oE '"([^"\\]|\\.)*"' | sed 's/^"//; s/"$//'
	)
	while IFS= read -r line; do VIDEO_IDS+=("$line"); done < <(json_strings id "$file")
	while IFS= read -r line; do VIDEO_CHAPTERS+=("$line"); done < <(json_strings chapter "$file")
	while IFS= read -r line; do VIDEO_TITLES+=("$line"); done < <(json_strings lectureTitle "$file")
	while IFS= read -r line; do VIDEO_SIZES+=("$line"); done < <(json_numbers sizeBytes "$file")
	while IFS= read -r line; do VIDEO_LENGTHS+=("$line"); done < <(json_numbers durationSeconds "$file")
	[ -n "$CLAIM_ID" ] && [ "${#FFMPEG_ARGS[@]}" -gt 0 ] && [ "${#VIDEO_IDS[@]}" -gt 0 ] &&
		[ "${#VIDEO_SIZES[@]}" = "${#VIDEO_IDS[@]}" ] && [ "${#VIDEO_LENGTHS[@]}" = "${#VIDEO_IDS[@]}" ]
}

work_on_claim() {
	local count=${#VIDEO_IDS[@]} index started
	CLAIM_DIR="$WORK_DIR/$CLAIM_ID"
	mkdir -p "$CLAIM_DIR"
	log "claimed $count video(s) of ${VIDEO_CHAPTERS[0]:-a chapter}"
	heartbeat_loop "${HEARTBEAT_SECONDS:-30}" &
	HEARTBEAT_PID=$!
	set_state "${VIDEO_IDS[0]}" downloading
	start_download 0
	for ((index = 0; index < count; index++)); do
		local id=${VIDEO_IDS[$index]}
		log "[$((index + 1))/$count] ${VIDEO_TITLES[$index]:-$id} ($(megabytes "${VIDEO_SIZES[$index]}"), $(clock "${VIDEO_LENGTHS[$index]}"))"
		wait "$DOWNLOAD_PID"
		local downloaded=$?
		if claim_gone; then
			log "the server took the claim back (its lease expired); asking for new work"
			break
		fi
		# The next video downloads while this one encodes, so the CPU never waits on the network.
		start_download $((index + 1))
		if [ "$downloaded" != 0 ]; then
			report_failure "$index" "download failed: $(tail -1 "$CLAIM_DIR/$id.source.mp4.error" 2>/dev/null)"
			continue
		fi
		started=$(date +%s)
		if ! encode "$index"; then
			claim_gone && continue
			report_failure "$index" "ffmpeg failed: $(tail -3 "$CLAIM_DIR/$id.encode.error" 2>/dev/null)"
		elif ! upload "$index"; then
			log "  ✗ could not send the encode; the video goes back to the server when the lease ends"
		else
			log "    in $(clock $(($(date +%s) - started)))"
		fi
		rm -f "$CLAIM_DIR/$id".*
	done
	stop_background
	# Gives back whatever the loop did not get to, such as after a failed download.
	api DELETE "/api/compression/claims/$CLAIM_ID" /dev/null >/dev/null
	rm -rf "$CLAIM_DIR"
	CLAIM_ID="" CLAIM_DIR=""
}

main() {
	parse_arguments "$@"
	mkdir -p "$WORK_DIR" || fail "cannot create $WORK_DIR"
	CLAIM_ID="" CLAIM_DIR="" ENCODE_PID="" DOWNLOAD_PID="" HEARTBEAT_PID="" COMPRESSED=0
	trap on_interrupt INT TERM
	trap on_exit EXIT
	check_server
	choose_ffmpeg
	keep_awake
	local cores os response status body
	os=$(uname -s | tr '[:upper:]' '[:lower:]')
	cores=$(sysctl -n hw.ncpu 2>/dev/null || nproc 2>/dev/null || echo 0)
	body="{\"worker\":{\"name\":\"$NAME\",\"os\":\"$os\",\"cores\":$cores}${MAX_VIDEOS:+,\"maxVideos\":$MAX_VIDEOS}}"
	response="$WORK_DIR/claim.json"
	log "helping $SERVER_URL as $NAME; Ctrl+C to stop"
	while true; do
		status=$(api POST /api/compression/claims "$response" -H 'Content-Type: application/json' -d "$body")
		case $status in
		200)
			if read_claim "$response"; then
				work_on_claim
			else
				log "could not read the server's claim; asking again in $IDLE_SECONDS s"
				sleep "$IDLE_SECONDS"
			fi
			;;
		204)
			if [ "$ONCE" = 1 ]; then
				log "nothing left to compress; $COMPRESSED video(s) compressed here"
				exit 0
			fi
			log "nothing to compress; asking again in $IDLE_SECONDS s"
			sleep "$IDLE_SECONDS"
			;;
		401) fail "the server refused the token: $(problem_detail "$response"). Make a new one on the Compression page." ;;
		302 | 403) fail "$SERVER_URL asks for a login before it takes help; its proxy must let /api/compression/claims through" ;;
		404) fail "the server does not take help: $(problem_detail "$response")" ;;
		000)
			log "cannot reach $SERVER_URL; trying again in $IDLE_SECONDS s"
			sleep "$IDLE_SECONDS"
			;;
		*)
			log "the server answered $status: $(problem_detail "$response"); trying again in $IDLE_SECONDS s"
			sleep "$IDLE_SECONDS"
			;;
		esac
	done
}

main "$@"
