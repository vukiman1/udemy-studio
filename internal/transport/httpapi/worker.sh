#!/usr/bin/env bash
# Udemy Studio compression worker: lends this machine's CPU to the server's H.265 compression.
#
#   curl -fsS __SERVER_URL__/join | bash
#
# That asks to be let in and, once approved in the app, runs this with a token of its own, which ends with it.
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
LOAD_SAMPLE_SECONDS=5
LOAD_EVERY_SECONDS=15
DOWNLOAD_ATTEMPTS=5
UPLOAD_ATTEMPTS=5
# Asked every 10 s, a server that is away for as long as a lease lasts still gets the encode.
UNREACHABLE_ATTEMPTS=18
# Cloudflare refuses a request over 100 MB, so an encode is sent in parts.
PART_MEGABYTES=48
FFMPEG_VERSION=9.1
FFMPEG_DOWNLOADS=https://ffmpeg.martin-riedl.de/download

usage() {
	cat <<'USAGE'
Usage: curl -fsS __SERVER_URL__/join | bash -s -- [options]

  --max-videos N     claim at most N videos at a time (the server caps a claim at 15 videos and 2 GB)
  --once             stop when there is nothing left instead of asking again every minute
  --docker           encode in the server's Docker image even if ffmpeg is installed
  --plain            print one line per step instead of the full screen, as when the output is not a terminal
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
size_text() { awk -v bytes="$1" 'BEGIN { if (bytes >= 1e9) printf "%.2f GB", bytes / 1e9; else printf "%.0f MB", bytes / 1e6 }'; }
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
	NAME=""
	MAX_VIDEOS=""
	ONCE=0
	USE_DOCKER=0
	PLAIN=0
	while [ $# -gt 0 ]; do
		case $1 in
		--max-videos) MAX_VIDEOS=${2:-} && shift ;;
		--work-dir) WORK_DIR=${2:-} && shift ;;
		--once) ONCE=1 ;;
		--docker) USE_DOCKER=1 ;;
		--plain) PLAIN=1 ;;
		-h | --help) usage && exit 0 ;;
		*) usage >&2 && fail "unknown option $1" ;;
		esac
		shift
	done
	case $MAX_VIDEOS in '' | *[!0-9]*) MAX_VIDEOS="" ;; esac
}

open_session() {
	local response="$WORK_DIR/session-$$.json" status state=""
	status=$(api GET /api/compression/session "$response" --max-time 20)
	if [ "$status" = 200 ]; then state=$(json_strings state "$response" | head -1); fi
	NAME=$(json_strings machineName "$response" 2>/dev/null | head -1)
	case "$status $state" in
	'200 approved') rm -f "$response" ;;
	401* | 200*)
		SESSION_OPEN=0
		fail "this run was not approved or its access has ended; run the command again"
		;;
	000*) fail "cannot reach $SERVER_URL. If that is a Tailscale address, is Tailscale running on this machine?" ;;
	*) fail "the server answered $status: $(problem_detail "$response")" ;;
	esac
}

end_session() {
	rm -f "$WORK_DIR/session-$$.json"
	if [ "$SESSION_OPEN" = 0 ]; then return; fi
	SESSION_OPEN=0
	api DELETE /api/compression/session /dev/null --max-time 15 >/dev/null
}

on_leave_early() {
	trap '' INT TERM HUP
	trap - EXIT
	end_session
	exit 130
}

can_encode() { "$1" -hide_banner -encoders 2>/dev/null | grep libx265 >/dev/null; }

# ffmpeg_build prints the download folder and the SHA-256 of the ffmpeg for this machine, or nothing if there is none.
ffmpeg_build() {
	case "$(uname -s) $(uname -m)" in
	'Darwin arm64') echo "macos/arm64/1795207104 1f66e9a690a7f1c9e60b012379f8869c11818d1797f45b21dbb2f2564ba61ae1" ;;
	'Darwin x86_64') echo "macos/amd64/1795212433 35b3d82cccc2c1d644d49d15f5e57eb913a08ef68f798042c90eecec62c51f1e" ;;
	'Linux aarch64') echo "linux/arm64/1795204341 e42242dd20b01cf9fe6cff1902b6e5e72be07c2b551d95abc8f332cdb0ff7d86" ;;
	'Linux x86_64') echo "linux/amd64/1795205506 707d4fa675932cc310e39e1506ac9224049786119689e345fed1c453a8a0896e" ;;
	esac
}

unpack() {
	if command -v unzip >/dev/null 2>&1; then
		unzip -qo "$1" -d "$2"
	elif command -v python3 >/dev/null 2>&1; then
		python3 -m zipfile -e "$1" "$2"
	else
		log "unpacking ffmpeg needs unzip; install it and run this again"
		return 1
	fi
}

# fetch_ffmpeg FOLDER leaves a checked ffmpeg in FOLDER.
fetch_ffmpeg() {
	local build archive="$1/ffmpeg.zip" progress=--silent
	build=$(ffmpeg_build)
	if [ -t 2 ]; then progress=--progress-bar; fi
	if ! curl -fSL "$progress" --proto '=https' --connect-timeout 20 --retry 3 -o "$archive" \
		"$FFMPEG_DOWNLOADS/${build% *}_$FFMPEG_VERSION/ffmpeg.zip"; then
		log "could not download ffmpeg"
		return 1
	fi
	if [ "$(sha256 "$archive")" != "${build#* }" ]; then
		log "the ffmpeg that was downloaded is not the expected one"
		return 1
	fi
	unpack "$archive" "$1" || return 1
	chmod +x "$1/ffmpeg"
	if ! can_encode "$1/ffmpeg"; then
		log "the ffmpeg that was downloaded does not run on this machine"
		return 1
	fi
}

# prepare_own_ffmpeg makes sure OWN_FFMPEG, the ffmpeg this script keeps in its own folder, is there.
prepare_own_ffmpeg() {
	local folder status
	OWN_FFMPEG="$WORK_DIR/ffmpeg-$FFMPEG_VERSION"
	if [ -x "$OWN_FFMPEG" ]; then return 0; fi
	if [ -z "$(ffmpeg_build)" ]; then return 1; fi
	log "this machine has no ffmpeg that can encode H.265; downloading ffmpeg $FFMPEG_VERSION, only for this script"
	folder=$(mktemp -d "$WORK_DIR/ffmpeg.XXXXXX") || return 1
	fetch_ffmpeg "$folder" && mv -f "$folder/ffmpeg" "$OWN_FFMPEG"
	status=$?
	rm -rf "$folder"
	return "$status"
}

use_ffmpeg() {
	FFMPEG=("$1")
	log "encoding with $1 ($("$1" -version | head -1 | cut -d' ' -f3 | cut -d- -f1))"
}

choose_ffmpeg() {
	if [ "$USE_DOCKER" = 0 ]; then
		if command -v ffmpeg >/dev/null 2>&1 && can_encode ffmpeg; then
			use_ffmpeg "$(command -v ffmpeg)"
			return
		fi
		if prepare_own_ffmpeg; then
			use_ffmpeg "$OWN_FFMPEG"
			return
		fi
		log "trying Docker"
	fi
	if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
		log "pulling $DOCKER_IMAGE for its ffmpeg"
		docker pull --quiet "$DOCKER_IMAGE" >/dev/null || fail "could not pull $DOCKER_IMAGE"
		# The work directory is mounted at the same path, so paths mean the same inside and out.
		FFMPEG=(docker run --rm --user "$(id -u):$(id -g)" -v "$WORK_DIR:$WORK_DIR" --entrypoint ffmpeg "$DOCKER_IMAGE")
		log "encoding with ffmpeg in $DOCKER_IMAGE"
		return
	fi
	fail "no ffmpeg with libx265 and no running Docker"
}

keep_awake() {
	# caffeinate keeps a Mac from sleeping while this script, and so the encode, runs.
	if command -v caffeinate >/dev/null 2>&1; then
		caffeinate -i -w $$ &
	fi
}

stop_background() {
	local pid
	for pid in "${ENCODE_PID:-}" "${DOWNLOAD_PID:-}" "${HEARTBEAT_PID:-}" "${LOAD_PID:-}" "${IDLE_PID:-}"; do
		# A paused encode has to run again to notice it was told to stop.
		if [ -n "$pid" ]; then kill "$pid" 2>/dev/null && kill -CONT "$pid" 2>/dev/null; fi
	done
	ENCODE_PID="" DOWNLOAD_PID="" HEARTBEAT_PID="" LOAD_PID="" IDLE_PID=""
}

on_exit() {
	trap '' INT TERM HUP
	trap - EXIT
	stop_background
	end_session
	if [ -n "${CLAIM_ID:-}" ]; then log "gave the unfinished videos back to the server"; fi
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
	local seconds=$1 videos load body status
	while sleep "$seconds"; do
		videos=$(cat "$CLAIM_DIR/state" 2>/dev/null)
		load=$(cat "$CLAIM_DIR/load" 2>/dev/null)
		body="{\"videos\":[$videos]${load:+,\"load\":$load}}"
		status=$(api POST "/api/compression/claims/$CLAIM_ID/heartbeat" "$CLAIM_DIR/heartbeat.json" \
			-H 'Content-Type: application/json' -d "$body")
		if [ "$status" = 409 ] || [ "$status" = 401 ]; then
			: >"$CLAIM_DIR/gone"
			return
		fi
	done
}

cpu_times() { awk '/^cpu / { print $2 + $3 + $4 + $7 + $8 + $9, $5 + $6 }' /proc/stat; }

cpu_percent() {
	local before
	if [ "$(uname -s)" = Darwin ]; then
		iostat -n 0 -c 2 -w "$LOAD_SAMPLE_SECONDS" | awk 'END { printf "%d", 100 - $3 }'
		return
	fi
	before=$(cpu_times)
	sleep "$LOAD_SAMPLE_SECONDS"
	printf '%s %s' "$before" "$(cpu_times)" | awk '{ all = $3 + $4 - $1 - $2; printf "%d", (all > 0 ? 100 * ($3 - $1) / all : 0) }'
}

encode_percent() {
	local pid cores
	pid=$(cat "$CLAIM_DIR/encode.pid" 2>/dev/null)
	if [ -z "$pid" ] || [ "${FFMPEG[0]}" = docker ]; then return; fi
	cores=$(sysctl -n hw.ncpu 2>/dev/null || nproc 2>/dev/null || echo 1)
	ps -o %cpu= -p "$pid" 2>/dev/null | awk -v cores="$cores" '{ printf "%d", $1 / cores }'
}

# shellcheck disable=SC2016 # JavaScript, not shell
MAC_HEAT_SCRIPT='
ObjC.import("Foundation")
ObjC.import("IOKit")
const APPLE_VENDOR_PAGE = 0xff00
const TEMPERATURE_SENSOR = 5
const TEMPERATURE_EVENT = 15
function dieTemperatures() {
	ObjC.bindFunction("IOHIDEventSystemClientCreate", ["id", ["id"]])
	ObjC.bindFunction("IOHIDEventSystemClientSetMatching", ["int", ["id", "id"]])
	ObjC.bindFunction("IOHIDEventSystemClientCopyServices", ["id", ["id"]])
	ObjC.bindFunction("IOHIDServiceClientCopyProperty", ["id", ["id", "id"]])
	ObjC.bindFunction("IOHIDServiceClientCopyEvent", ["id", ["id", "int64", "int32", "int64"]])
	ObjC.bindFunction("IOHIDEventGetFloatValue", ["double", ["id", "int32"]])
	const client = $.IOHIDEventSystemClientCreate($())
	$.IOHIDEventSystemClientSetMatching(client, $({ PrimaryUsagePage: APPLE_VENDOR_PAGE, PrimaryUsage: TEMPERATURE_SENSOR }))
	const services = $.IOHIDEventSystemClientCopyServices(client)
	const temperatures = []
	for (let index = 0; index < services.count; index++) {
		const service = services.objectAtIndex(index)
		const name = ObjC.unwrap($.IOHIDServiceClientCopyProperty(service, $("Product")))
		if (!String(name).startsWith("PMU tdie")) continue
		const event = $.IOHIDServiceClientCopyEvent(service, TEMPERATURE_EVENT, 0, 0)
		if (!event.isNil()) temperatures.push($.IOHIDEventGetFloatValue(event, TEMPERATURE_EVENT << 16))
	}
	return temperatures.filter((celsius) => celsius > 0)
}
function heat() {
	try {
		const temperatures = dieTemperatures()
		if (temperatures.length > 0) return `"celsius":${Math.max(...temperatures).toFixed(1)}`
	} catch (error) {}
	const state = ["normal", "warm", "hot", "veryHot"][Number($.NSProcessInfo.processInfo.thermalState)]
	return state === undefined ? "" : `"thermalState":"${state}"`
}
heat()
'

heat_json() {
	local sensor
	if [ "$(uname -s)" = Darwin ]; then
		osascript -l JavaScript -e "$MAC_HEAT_SCRIPT" 2>/dev/null
		return
	fi
	for sensor in /sys/class/hwmon/hwmon*; do
		case $(cat "$sensor/name" 2>/dev/null) in
		coretemp | k10temp | zenpower | cpu_thermal)
			awk '{ printf "\"celsius\":%.1f", $1 / 1000 }' "$sensor/temp1_input" 2>/dev/null
			return
			;;
		esac
	done
}

load_loop() {
	local cpu encode heat
	while :; do
		cpu=$(cpu_percent)
		encode=$(encode_percent)
		heat=$(heat_json)
		if [ -n "$cpu" ]; then
			printf '{"cpuPercent":%s%s%s}' "$cpu" "${encode:+,\"encodePercent\":$encode}" "${heat:+,$heat}" >"$CLAIM_DIR/load.new"
			mv -f "$CLAIM_DIR/load.new" "$CLAIM_DIR/load"
		fi
		sleep "$LOAD_EVERY_SECONDS"
	done
}

claim_gone() { [ -e "$CLAIM_DIR/gone" ]; }

# encoded_path INDEX is where an encode stays until the server has answered for it, even past the end of this script.
# The name holds what it was made from, so a changed original or other ffmpeg options never match an old encode.
encoded_path() {
	printf '%s/%s-%s-%s.mp4' "$WORK_DIR/unsent" "${VIDEO_IDS[$1]}" "${VIDEO_SIZES[$1]}" \
		"$(printf '%s ' "${FFMPEG_ARGS[@]}" | cksum | cut -d' ' -f1)"
}

# remove_leftovers clears what an earlier run that was killed left behind; only names this script makes.
remove_leftovers() {
	local claim_name
	claim_name=$(printf '[A-Z2-7]%.0s' $(seq 26))
	find "$WORK_DIR" -mindepth 1 -maxdepth 1 -type d \( -name "$claim_name" -o -name 'ui.??????' -o -name 'ffmpeg.??????' \) -mtime +1 -exec rm -rf {} + 2>/dev/null
	find "$WORK_DIR/unsent" -type f -name '*.mp4' -mtime +7 -exec rm -f {} + 2>/dev/null
}

# download INDEX fetches a claimed video, resuming after a dropped connection.
download() {
	local id=${VIDEO_IDS[$1]} size=${VIDEO_SIZES[$1]} target attempt
	if [ -e "$(encoded_path "$1")" ]; then return 0; fi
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
	printf '%s' "$ENCODE_PID" >"$CLAIM_DIR/encode.pid"
	ui_put encode_pid "$ENCODE_PID"
	ui_put activity encoding
	ui_video "$1" encoding "0%"
	while kill -0 "$ENCODE_PID" 2>/dev/null; do
		sleep 2
		if claim_gone; then
			kill "$ENCODE_PID" 2>/dev/null
			kill -CONT "$ENCODE_PID" 2>/dev/null
			break
		fi
		encoded=$(grep -E '^out_time_us=[0-9]+$' "$progress" 2>/dev/null | tail -1 | cut -d= -f2)
		speed=$(grep '^speed=' "$progress" 2>/dev/null | tail -1 | cut -d= -f2 | tr -d ' ')
		encoded=$(awk -v us="${encoded:-0}" 'BEGIN { printf "%.1f", us / 1000000 }')
		set_state "$id" encoding "$encoded"
		ui_put percent "$(awk -v done="$encoded" -v all="$length" 'BEGIN { p = (all > 0 ? int(100 * done / all) : 0); print (p > 100 ? 100 : p) }')"
		ui_video "$1" encoding "$(awk -v done="$encoded" -v all="$length" -v speed="${speed%x}" 'BEGIN {
			printf "%d%%", (all > 0 ? 100 * done / all : 0)
			if (speed > 0) { left = (all - done) / speed; if (left < 0) left = 0; printf "  %sx  %d:%02d left", speed, left / 60, left % 60 }
		}')"
		status_line "$(awk -v done="$encoded" -v all="$length" 'BEGIN { printf "encoding %d%%", (all > 0 ? 100 * done / all : 0) }') ${speed:+at $speed}"
	done
	wait "$ENCODE_PID"
	local status=$?
	ENCODE_PID=""
	rm -f "$CLAIM_DIR/encode.pid"
	ui_put encode_pid -
	end_status_line
	# Moved only once complete, so what is kept is never half an encode.
	if [ "$status" = 0 ]; then mv -f "$target" "$(encoded_path "$1")" || status=1; fi
	return $status
}

# send_part INDEX OFFSET SUM RESULT sends the part of an encode starting at OFFSET and prints the HTTP status.
send_part() {
	local id=${VIDEO_IDS[$1]} target part
	target=$(encoded_path "$1")
	part="$CLAIM_DIR/$id.part"
	dd if="$target" of="$part" bs=1048576 skip=$(($2 / 1048576)) count="$PART_MEGABYTES" 2>/dev/null || return
	api PUT "/api/compression/claims/$CLAIM_ID/videos/$id/result" "$4" \
		-H "X-Content-SHA256: $3" -H "X-Upload-Offset: $2" -H "X-Upload-Length: $(file_size "$target")" \
		-H 'Content-Type: application/octet-stream' -T "$part"
}

# count_compressed INDEX BEFORE AFTER adds a video to what this run achieved.
count_compressed() {
	COMPRESSED=$((COMPRESSED + 1)) BYTES_BEFORE=$((BYTES_BEFORE + $2)) BYTES_AFTER=$((BYTES_AFTER + $3))
	ui_video "$1" "done" "$(size_text "$2") → $(size_text "$3")"
	ui_put totals "$COMPRESSED compressed · $(size_text "$BYTES_BEFORE") → $(size_text "$BYTES_AFTER") · saved $(size_text $((BYTES_BEFORE - BYTES_AFTER)))"
}

# upload INDEX sends an encode back and prints what the server made of it. It fails, keeping the encode for a later
# claim of the same video, if the server never answered or gave the video to another machine.
upload() {
	local id=${VIDEO_IDS[$1]} size=${VIDEO_SIZES[$1]} target sum status failures=0 unreachable=0 offset=0 outcome reason result
	target=$(encoded_path "$1")
	result="$CLAIM_DIR/$id.result.json"
	sum=$(sha256 "$target")
	set_state "$id" uploading
	ui_put activity sending
	ui_video "$1" sending "sending, then the server checks it"
	while [ "$failures" -lt "$UPLOAD_ATTEMPTS" ]; do
		status=$(send_part "$1" "$offset" "$sum" "$result")
		case $status in
		202) offset=$((offset + PART_MEGABYTES * 1048576)) failures=0 unreachable=0 ;;
		200)
			outcome=$(json_strings outcome "$result" | head -1)
			reason=$(json_strings reason "$result" | head -1)
			case $outcome in
			compressed)
				log "  ✓ $(megabytes "$size") → $(megabytes "$(file_size "$target")") ($(awk -v a="$(file_size "$target")" -v b="$size" 'BEGIN { printf "-%d%%", 100 - 100 * a / b }'))"
				count_compressed "$1" "$size" "$(file_size "$target")"
				;;
			notWorthIt)
				log "  – kept the original: $reason"
				ui_video "$1" kept "original kept, it is already small"
				;;
			*)
				log "  ✗ the server refused the encode and will encode it itself: $reason"
				ui_video "$1" failed "left to the server"
				;;
			esac
			rm -f "$target"
			return 0
			;;
		400)
			log "  upload damaged on the way ($(problem_detail "$result")); sending it again"
			offset=0 failures=$((failures + 1))
			;;
		# A proxy gives up on a long check with a 5xx; asking again then gets the answer once the check is done.
		000 | 5*)
			unreachable=$((unreachable + 1))
			if claim_gone || [ "$unreachable" -ge "$UNREACHABLE_ATTEMPTS" ]; then return 1; fi
			log "  no answer from the server ($status); sending the last part again in 10 s"
			ui_video "$1" sending "no answer, trying again"
			sleep 10
			;;
		*)
			log "  ✗ the server answered $status: $(problem_detail "$result")"
			ui_video "$1" failed "the server answered $status"
			case $status in
			# The machine may be let in again and get this video again.
			401) : >"$CLAIM_DIR/gone" && return 1 ;;
			409) return 1 ;;
			esac
			rm -f "$target"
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
	ui_video "$1" failed "left to the server"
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
	ui_put activity downloading
	ui_put count 0
	for ((index = 0; index < count; index++)); do
		ui_put "title.$index" "${VIDEO_TITLES[$index]:-${VIDEO_IDS[$index]}}"
		ui_video "$index" waiting "$(size_text "${VIDEO_SIZES[$index]}")  $(clock "${VIDEO_LENGTHS[$index]}")"
	done
	ui_put chapter "${VIDEO_CHAPTERS[0]:-}"
	ui_put current 0
	ui_put count "$count"
	heartbeat_loop "${HEARTBEAT_SECONDS:-30}" &
	HEARTBEAT_PID=$!
	load_loop 2>/dev/null &
	LOAD_PID=$!
	set_state "${VIDEO_IDS[0]}" downloading
	start_download 0
	for ((index = 0; index < count; index++)); do
		local id=${VIDEO_IDS[$index]}
		log "[$((index + 1))/$count] ${VIDEO_TITLES[$index]:-$id} ($(megabytes "${VIDEO_SIZES[$index]}"), $(clock "${VIDEO_LENGTHS[$index]}"))"
		ui_put current "$index"
		if kill -0 "$DOWNLOAD_PID" 2>/dev/null; then
			ui_put activity downloading
			ui_video "$index" downloading "downloading $(size_text "${VIDEO_SIZES[$index]}")"
		fi
		wait "$DOWNLOAD_PID"
		local downloaded=$?
		if claim_gone; then
			log "the server took these videos back; asking for new work"
			break
		fi
		# The next video downloads while this one encodes, so the CPU never waits on the network.
		start_download $((index + 1))
		if [ "$downloaded" != 0 ]; then
			report_failure "$index" "download failed: $(tail -1 "$CLAIM_DIR/$id.source.mp4.error" 2>/dev/null)"
			continue
		fi
		started=$(date +%s)
		if [ -e "$(encoded_path "$index")" ]; then
			log "  already encoded by an earlier run; sending it"
		elif ! encode "$index"; then
			claim_gone && continue
			report_failure "$index" "ffmpeg failed: $(tail -3 "$CLAIM_DIR/$id.encode.error" 2>/dev/null)"
			rm -f "$CLAIM_DIR/$id".*
			continue
		fi
		if ! upload "$index"; then
			log "  ✗ could not send the encode; it is kept in case this machine gets the video again"
			ui_video "$index" failed "not sent, kept for later"
		else
			log "    in $(clock $(($(date +%s) - started)))"
		fi
		rm -f "$CLAIM_DIR/$id".*
		if stop_requested; then
			log "stopping after this video, as asked"
			break
		fi
	done
	stop_background
	# Gives back whatever the loop did not get to, such as after a failed download.
	api DELETE "/api/compression/claims/$CLAIM_ID" /dev/null >/dev/null
	rm -rf "$CLAIM_DIR"
	CLAIM_ID="" CLAIM_DIR=""
}

# --- The full screen. The work runs in the background and leaves short notes in UI_DIR; the screen only reads them.

ui_put() { if [ -n "$UI_DIR" ]; then printf '%s\n' "$2" >"$UI_DIR/$1"; fi; }
ui_video() { ui_put "video.$1" "$2 $3"; }
stop_requested() { [ -n "$UI_DIR" ] && [ -e "$UI_DIR/stop" ]; }

# ui_get KEY VARIABLE reads a note, leaving VARIABLE alone while the note is missing or half written.
ui_get() {
	local ui_note=""
	if [ -e "$UI_DIR/$1" ]; then IFS= read -r ui_note <"$UI_DIR/$1"; fi
	if [ -n "$ui_note" ]; then printf -v "$2" '%s' "$ui_note"; fi
}

ui_wanted() {
	[ "$PLAIN" = 0 ] && [ -t 1 ] && [ "${TERM:-dumb}" != dumb ] && (exec </dev/tty) 2>/dev/null
}

ui_measure() {
	local size
	size=$(stty size <&3 2>/dev/null)
	UI_LINES=${size% *} UI_COLUMNS=${size#* }
	case $UI_LINES in '' | 0 | *[!0-9]*) UI_LINES=24 ;; esac
	case $UI_COLUMNS in '' | 0 | *[!0-9]*) UI_COLUMNS=80 ;; esac
}

# ui_line STYLE TEXT adds a line to the frame, cut to the width of the screen.
ui_line() { FRAME="$FRAME$1${2:0:$((UI_COLUMNS - 1))}$PLAIN_STYLE$ERASE_LINE"$'\n'; }

ui_repeat() {
	REPEATED=""
	while [ "${#REPEATED}" -lt "$2" ]; do REPEATED="$REPEATED$1"; done
}

# ui_rainbow TEXT leaves TEXT in PAINTED with a color per character; the colors move one step each frame.
ui_rainbow() {
	local position
	PAINTED=""
	if [ -n "${NO_COLOR:-}" ]; then PAINTED=$1 && return; fi
	for ((position = 0; position < ${#1}; position++)); do
		PAINTED="$PAINTED"$'\033[38;5;'"${RAINBOW[$(((position + ${#RAINBOW[@]} - TICK % ${#RAINBOW[@]}) % ${#RAINBOW[@]}))]}m${1:$position:1}"
	done
	PAINTED="$PAINTED$PLAIN_STYLE"
}

ui_rainbow_line() {
	ui_rainbow "${2:0:$((UI_COLUMNS - 1))}"
	FRAME="$FRAME$1$PAINTED$ERASE_LINE"$'\n'
}

ui_bar() {
	local width=$((UI_COLUMNS - 10)) empty
	if [ "$width" -gt 50 ]; then width=50; fi
	ui_repeat ░ $((width - width * $1 / 100)) && empty=$REPEATED
	ui_repeat █ $((width * $1 / 100)) && ui_rainbow "$REPEATED"
	FRAME="$FRAME      $PAINTED$DIM$empty$PLAIN_STYLE$ERASE_LINE"$'\n'
}

# ui_videos shows the claim's videos, or those around the current one when the screen is short.
ui_videos() {
	local rows=$((UI_LINES - 15)) first=0 index title note state detail mark style room gap
	if [ "$rows" -lt 1 ]; then rows=1; fi
	if [ "$COUNT" -gt "$rows" ]; then
		first=$((CURRENT - rows / 2))
		if [ "$first" -gt $((COUNT - rows)) ]; then first=$((COUNT - rows)); fi
		if [ "$first" -lt 0 ]; then first=0; fi
	fi
	for ((index = first; index < COUNT && index < first + rows; index++)); do
		title="" note="waiting"
		ui_get "title.$index" title
		ui_get "video.$index" note
		state=${note%% *} detail=${note#* }
		case $state in
		done) mark="✓" style=$GOOD ;;
		kept) mark="–" style=$DIM ;;
		failed) mark="✗" style=$BAD ;;
		waiting) mark="·" style=$DIM ;;
		downloading) mark="↓" style=$ACCENT ;;
		sending) mark="↑" style=$SENDING_STYLE ;;
		*) mark="▶" style=$BOLD ;;
		esac
		room=$((UI_COLUMNS - ${#detail} - 9))
		if [ "$room" -gt 48 ]; then room=48; fi
		if [ "$room" -lt 8 ]; then room=8; fi
		if [ "${#title}" -gt "$room" ]; then title="${title:0:$((room - 1))}…"; fi
		ui_repeat " " $((room - ${#title})) && gap=$REPEATED
		ui_line "$style" "    $mark $title$gap  $detail"
		if [ "$state" = encoding ]; then ui_bar "$PERCENT"; fi
	done
}

ui_status() {
	local elapsed left spinner="⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"
	spinner=${spinner:$((TICK % 10)):1}
	printf -v elapsed '%d:%02d:%02d' $((SECONDS / 3600)) $((SECONDS / 60 % 60)) $((SECONDS % 60))
	case $ACTIVITY in
	encoding) if [ "$PAUSED" = 1 ]; then ui_line "$WARN" "  ‖ Paused  $elapsed"; else ui_line "$GOOD" "  $spinner Encoding  $elapsed"; fi ;;
	sending) ui_line "$SENDING_STYLE" "  $spinner Sending  $elapsed" ;;
	downloading) ui_line "$ACCENT" "  $spinner Downloading  $elapsed" ;;
	idle)
		left=$((IDLE_UNTIL - $(date +%s)))
		if [ "$left" -lt 0 ]; then left=0; fi
		ui_line "$DIM" "  ○ Waiting for work, asking again in ${left}s  $elapsed"
		;;
	*) ui_line "$DIM" "  ○ Connecting  $elapsed" ;;
	esac
}

ui_draw() {
	local line stop_key="[s] stop after this video" pause_key="[p] pause"
	ui_get activity ACTIVITY
	ui_get chapter CHAPTER
	ui_get count COUNT
	ui_get current CURRENT
	ui_get percent PERCENT
	ui_get idle_until IDLE_UNTIL
	ui_get totals TOTALS
	FRAME=""
	ui_line "" ""
	ui_rainbow_line "$BOLD" "  ★ Udemy Studio · helping with compression ★"
	ui_line "$DIM" "  $NAME → $SERVER_URL"
	ui_line "" ""
	if [ "$SHOW_LOG" = 1 ]; then
		while IFS= read -r line; do ui_line "$DIM" "  $line"; done < <(tail -n $((UI_LINES - 8)) "$UI_DIR/log" 2>/dev/null)
		ui_line "" ""
		ui_line "" "  [l] back  [q] quit"
	else
		ui_status
		ui_line "" ""
		if [ "$ACTIVITY" != idle ] && [ "$COUNT" -gt 0 ]; then
			ui_line "$BOLD$ACCENT" "  $CHAPTER  ($((CURRENT + 1))/$COUNT)"
			ui_videos
			ui_line "" ""
		fi
		if [ "$TOTALS" = "$NO_TOTALS" ]; then ui_line "$DIM" "  $TOTALS"; else ui_rainbow_line "" "  ♥ $TOTALS"; fi
		ui_line "" ""
		if [ "$PAUSED" = 1 ]; then pause_key="[p] resume"; fi
		if stop_requested; then
			stop_key="[s] keep going"
			NOTICE="Stopping after this video."
		fi
		ui_line "$WARN" "  $NOTICE"
		if [ "$UI_COLUMNS" -lt 66 ]; then
			ui_line "" "  [p]ause  [s]top after  [l]og  [q]uit"
		else
			ui_line "" "  $pause_key  $stop_key  [l] log  [q] quit now"
		fi
	fi
	# The last line gets no newline, which would scroll a screen that is exactly full.
	printf '%s%s%s' "$CURSOR_HOME" "${FRAME%$'\n'}" "$ERASE_BELOW"
}

ui_toggle_pause() {
	local pid=-
	ui_get encode_pid pid
	if [ "${FFMPEG[0]}" = docker ]; then
		NOTICE="An encode in Docker cannot be paused."
	elif [ "$PAUSED" = 1 ]; then
		PAUSED=0 NOTICE=""
		if [ "$pid" != - ]; then kill -CONT "$pid" 2>/dev/null; fi
	elif [ "$pid" = - ]; then
		NOTICE="Only an encode can be paused; wait until one runs."
	elif kill -STOP "$pid" 2>/dev/null; then
		PAUSED=1 NOTICE="Paused. This machine keeps its videos; resume or quit when you are done."
	fi
}

ui_toggle_stop() {
	if stop_requested; then
		rm -f "$UI_DIR/stop"
		NOTICE=""
	elif [ "$ACTIVITY" = idle ]; then
		ui_quit
	else
		: >"$UI_DIR/stop"
	fi
}

descendants() {
	local child
	for child in $(pgrep -P "$1" 2>/dev/null); do
		descendants "$child"
		printf '%s\n' "$child"
	done
}

# ui_quit stops the work at once; the worker's own trap gives its unfinished videos back.
ui_quit() {
	local family
	QUIT=1
	printf '%s%s' "$CURSOR_HOME$ERASE_BELOW" "  Giving the unfinished videos back to the server…"
	family=$(descendants "$WORKER_PID")
	kill -TERM "$WORKER_PID" 2>/dev/null
	if [ -n "$family" ]; then
		# shellcheck disable=SC2086 # one process id per word
		kill -TERM $family 2>/dev/null
		# shellcheck disable=SC2086
		kill -CONT $family 2>/dev/null
	fi
}

ui_close() {
	trap - INT TERM HUP EXIT WINCH
	if [ "$QUIT" = 0 ] && kill -0 "$WORKER_PID" 2>/dev/null; then ui_quit; fi
	wait "$WORKER_PID"
	WORKER_STATUS=$?
	printf '%s' "$CURSOR_SHOW$SCREEN_LEAVE"
	stty "$SAVED_TERMINAL" <&3 2>/dev/null
	ui_get totals TOTALS
	mv -f "$UI_DIR/log" "$WORK_DIR/last-run.log" 2>/dev/null
	rm -rf "$UI_DIR"
}

run_with_ui() {
	local key
	# Titles are cut by characters, which bash counts only in a UTF-8 locale.
	case ${LC_ALL:-${LC_CTYPE:-${LANG:-}}} in *[Uu][Tt][Ff]*8*) ;; *) LC_ALL=en_US.UTF-8 ;; esac
	BOLD=$'\033[1m' DIM=$'\033[2m' GOOD=$'\033[32m' WARN=$'\033[33m' BAD=$'\033[31m' ACCENT=$'\033[96m' SENDING_STYLE=$'\033[95m' PLAIN_STYLE=$'\033[0m'
	if [ -n "${NO_COLOR:-}" ]; then GOOD="" WARN="" BAD="" ACCENT="" SENDING_STYLE=""; fi
	ERASE_LINE=$'\033[K' ERASE_BELOW=$'\033[J' CURSOR_HOME=$'\033[H' CURSOR_SHOW=$'\033[?25h' SCREEN_LEAVE=$'\033[?1049l'
	ACTIVITY="" CHAPTER="" COUNT=0 CURRENT=0 PERCENT=0 IDLE_UNTIL=0 NO_TOTALS="Nothing compressed yet in this run" TICK=0 PAINTED=""
	TOTALS=$NO_TOTALS
	RAINBOW=(196 202 208 214 220 226 190 154 118 82 46 48 50 51 45 39 33 63 99 135 171 201 200 199 198 197)
	PAUSED=0 SHOW_LOG=0 NOTICE="" QUIT=0 REPEATED=""
	exec 3</dev/tty
	SAVED_TERMINAL=$(stty -g <&3)
	UI_DIR=$(mktemp -d "$WORK_DIR/ui.XXXXXX") || fail "cannot write to $WORK_DIR"
	: >"$UI_DIR/log"
	work </dev/null >>"$UI_DIR/log" 2>&1 3<&- &
	WORKER_PID=$!
	trap ui_close EXIT
	trap 'exit 130' INT TERM
	# Bash 3.2 keeps text a closed terminal refused, and would add it to the output of every $(command).
	trap 'exec >/dev/null 2>&1; exit 130' HUP
	trap ui_measure WINCH
	# Ctrl+C arrives as a key, so it cannot stop ffmpeg before the videos are given back.
	stty -echo -icanon -isig min 0 time 3 <&3
	printf '\033[?1049h\033[?25l'
	ui_measure
	while kill -0 "$WORKER_PID" 2>/dev/null && [ "$QUIT" = 0 ]; do
		ui_draw
		# The terminal answers after 0.3 s without a key, which paces the colors.
		key=$(dd bs=1 count=1 <&3 2>/dev/null)
		if [ "$PAUSED" = 0 ]; then TICK=$((TICK + 1)); fi
		case $key in
		p | P) ui_toggle_pause ;;
		s | S) ui_toggle_stop ;;
		l | L) SHOW_LOG=$((1 - SHOW_LOG)) ;;
		q | Q | $'\003') ui_quit ;;
		esac
	done
	ui_close
	if [ "$QUIT" = 0 ] && [ "$WORKER_STATUS" != 0 ]; then tail -n 5 "$WORK_DIR/last-run.log"; fi
	log "$TOTALS"
	log "The full log is in $WORK_DIR/last-run.log"
	exit "$WORKER_STATUS"
}

main() {
	UI_DIR=""
	WORK_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/udemy-studio-worker"
	TOKEN=${UDEMY_STUDIO_WORKER_TOKEN:-}
	[ -n "$TOKEN" ] || fail "run this instead: curl -fsS $SERVER_URL/join | bash"
	SESSION_OPEN=1
	trap on_leave_early INT TERM
	trap 'exec >/dev/null 2>&1; on_leave_early' HUP
	trap end_session EXIT
	parse_arguments "$@"
	mkdir -p "$WORK_DIR/unsent" || fail "cannot create $WORK_DIR"
	remove_leftovers
	open_session
	choose_ffmpeg
	if ui_wanted; then run_with_ui; else work; fi
}

idle() {
	ui_put idle_until $(($(date +%s) + IDLE_SECONDS))
	ui_put activity idle
	sleep "$IDLE_SECONDS" &
	IDLE_PID=$!
	wait "$IDLE_PID"
	IDLE_PID=""
}

# work claims and encodes until there is nothing left or it is stopped.
work() {
	CLAIM_ID="" CLAIM_DIR="" ENCODE_PID="" DOWNLOAD_PID="" HEARTBEAT_PID="" LOAD_PID="" COMPRESSED=0 BYTES_BEFORE=0 BYTES_AFTER=0
	trap on_interrupt INT TERM
	trap 'exec >/dev/null 2>&1; on_interrupt' HUP
	trap on_exit EXIT
	keep_awake
	local response status body
	body="{${MAX_VIDEOS:+\"maxVideos\":$MAX_VIDEOS}}"
	response="$WORK_DIR/claim.json"
	log "helping $SERVER_URL as $NAME; Ctrl+C to stop"
	while ! stop_requested; do
		status=$(api POST /api/compression/claims "$response" -H 'Content-Type: application/json' -d "$body")
		case $status in
		200)
			if read_claim "$response"; then
				work_on_claim
			else
				log "could not read the server's claim; asking again in $IDLE_SECONDS s"
				idle
			fi
			;;
		204)
			if [ "$ONCE" = 1 ]; then
				log "nothing left to compress; $COMPRESSED video(s) compressed here"
				exit 0
			fi
			log "nothing to compress; asking again in $IDLE_SECONDS s"
			idle
			;;
		401)
			SESSION_OPEN=0
			fail "this machine's access has ended; run the command again"
			;;
		302 | 403) fail "$SERVER_URL asks for a login before it takes help; its proxy must let /api/compression/claims through" ;;
		404) fail "the server does not take help: $(problem_detail "$response")" ;;
		000)
			log "cannot reach $SERVER_URL; trying again in $IDLE_SECONDS s"
			idle
			;;
		*)
			log "the server answered $status: $(problem_detail "$response"); trying again in $IDLE_SECONDS s"
			idle
			;;
		esac
	done
}

main "$@"
