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
SCRIPT_VERSION='__SCRIPT_VERSION__'
UPDATED_STATUS=75
RESUMED_SESSION_ATTEMPTS=30
IDLE_SECONDS=60
LOAD_SAMPLE_SECONDS=5
LOAD_EVERY_SECONDS=15
DOWNLOAD_ATTEMPTS=5
UPLOAD_ATTEMPTS=5
# Asked every 10 s, a server that is away for as long as a lease lasts still gets the encode.
UNREACHABLE_ATTEMPTS=18
LOG_FILES_KEPT=10
LOG_COPY=""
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

log() {
	local line
	line="$(date +%H:%M:%S) $*"
	printf '%s\n' "$line"
	if [ -n "$LOG_COPY" ]; then printf '%s\n' "$line" >>"$LOG_COPY"; fi
}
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
size_text() { awk -v bytes="$1" 'BEGIN { if (bytes >= 1e9) printf "%.2f GB", bytes / 1e9; else if (bytes < 1e7) printf "%.1f MB", bytes / 1e6; else printf "%.0f MB", bytes / 1e6 }'; }
clock() { awk -v seconds="$1" 'BEGIN { s = int(seconds); printf "%d:%02d", s / 60, s % 60 }'; }
duration_text() { if [ "$1" -lt 60 ]; then printf '%ds' "$1"; else clock "$1"; fi; }
change_text() { awk -v before="$1" -v after="$2" 'BEGIN { printf "%+.0f%%", (before > 0 ? 100 * after / before - 100 : 0) }'; }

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

ask_session() { api GET /api/compression/session "$1" --max-time 20; }

open_session() {
	local response="$WORK_DIR/session-$$.json" status state="" attempt=1
	status=$(ask_session "$response")
	while [ -n "$RESUMED_LOG" ] && [ "$attempt" -lt "$RESUMED_SESSION_ATTEMPTS" ]; do
		case $status in 000 | 5*) ;; *) break ;; esac
		sleep 10
		attempt=$((attempt + 1))
		status=$(ask_session "$response")
	done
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

open_log() {
	local old
	mkdir -p "$WORK_DIR/logs"
	if [ -f "$RESUMED_LOG" ]; then
		LOG_FILE=$RESUMED_LOG
		LOG_COPY=$LOG_FILE
		return
	fi
	LOG_FILE="$WORK_DIR/logs/$(date +%Y-%m-%d-%H%M%S)-$$.log"
	: >"$LOG_FILE" || fail "cannot write to $WORK_DIR/logs"
	LOG_COPY=$LOG_FILE
	find "$WORK_DIR/logs" -type f -name '????-??-??-??????-*.log' | sort -r | tail -n +$((LOG_FILES_KEPT + 1)) |
		while IFS= read -r old; do rm -f "$old"; done
}

end_session() {
	rm -f "$WORK_DIR/session-$$.json"
	if [ "$SESSION_OPEN" = 0 ]; then return; fi
	SESSION_OPEN=0
	api DELETE /api/compression/session /dev/null --max-time 15 >/dev/null
}

end_session_on_signal() {
	trap on_leave_early INT TERM
	trap 'exec >/dev/null 2>&1; on_leave_early' HUP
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
		AWAKE_PID=$!
		disown "$AWAKE_PID"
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

heat_text() {
	local celsius=${1##*:}
	case $1 in
	*celsius*) printf '%s°C' "${celsius%%.*}" ;;
	*veryHot*) printf 'very hot' ;;
	*thermalState*) printf '%s' "$celsius" | tr -d '"' ;;
	esac
}

load_text() {
	local others=" · other apps $2%"
	if [ "$2" = - ]; then others=""; fi
	printf 'CPU %s%%%s%s' "$1" "$others" "${3:+ · $3}"
}

average_load() {
	local cpu others heat
	read -r cpu others heat < <(awk '
		{ cpu += $1; if ($2 != "-") { others += $2; known++ } $1 = $2 = ""; heat = $0 }
		END { if (NR > 0) printf "%.0f %s %s\n", cpu / NR, (known > 0 ? sprintf("%.0f", others / known) : "-"), heat }
	' "$CLAIM_DIR/samples" 2>/dev/null)
	if [ -n "$cpu" ]; then load_text "$cpu" "$others" "$heat"; fi
}

load_loop() {
	local cpu encode heat others
	while :; do
		cpu=$(cpu_percent)
		encode=$(encode_percent)
		heat=$(heat_json)
		if [ -n "$cpu" ]; then
			printf '{"cpuPercent":%s%s%s}' "$cpu" "${encode:+,\"encodePercent\":$encode}" "${heat:+,$heat}" >"$CLAIM_DIR/load.new"
			mv -f "$CLAIM_DIR/load.new" "$CLAIM_DIR/load"
			others=-
			if [ -n "$encode" ]; then others=$((cpu > encode ? cpu - encode : 0)); fi
			heat=$(heat_text "$heat")
			ui_put load "$(load_text "$cpu" "$others" "$heat")"
			if [ -e "$CLAIM_DIR/encode.pid" ] && ! is_paused; then
				printf '%s %s %s\n' "$cpu" "$others" "$heat" >>"$CLAIM_DIR/samples"
			fi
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
	find "$WORK_DIR" -mindepth 1 -maxdepth 1 -type f -name 'update-*' -mtime +1 -exec rm -f {} + 2>/dev/null
	find "$WORK_DIR/unsent" -type f -name '*.mp4' -mtime +7 -exec rm -f {} + 2>/dev/null
}

title_of() { printf '%s' "${VIDEO_TITLES[$1]:-${VIDEO_IDS[$1]}}"; }

received_bytes() {
	local file="$CLAIM_DIR/${VIDEO_IDS[$1]}.source.mp4"
	if [ -e "$file" ]; then file_size "$file"; else echo 0; fi
}

# download INDEX fetches a claimed video, resuming after a dropped connection.
download() {
	local id=${VIDEO_IDS[$1]} size=${VIDEO_SIZES[$1]} target attempt started
	if [ -e "$(encoded_path "$1")" ]; then return 0; fi
	target="$CLAIM_DIR/$id.source.mp4"
	started=$(date +%s)
	for attempt in $(seq 1 "$DOWNLOAD_ATTEMPTS"); do
		if [ -e "$target" ] && [ "$(file_size "$target")" -ge "$size" ]; then break; fi
		if curl -fsS --connect-timeout 10 -C - -o "$target" -H "Authorization: Bearer $TOKEN" \
			"$SERVER_URL/api/compression/claims/$CLAIM_ID/videos/$id/source" 2>"$target.error"; then
			continue
		fi
		if claim_gone; then return 1; fi
		end_status_line
		log "  ! $(title_of "$1"): download broke off at $(megabytes "$(received_bytes "$1")"), try $attempt of $DOWNLOAD_ATTEMPTS: $(tail -1 "$target.error")"
		sleep "$attempt"
	done
	if [ "$(received_bytes "$1")" != "$size" ]; then return 1; fi
	printf '%s' $(($(date +%s) - started)) >"$CLAIM_DIR/$id.download"
}

show_download() {
	local id=${VIDEO_IDS[$1]:-} size=${VIDEO_SIZES[$1]:-0}
	if [ -z "$UI_DIR" ] || [ -z "$id" ]; then return; fi
	if [ -n "$DOWNLOAD_PID" ] && kill -0 "$DOWNLOAD_PID" 2>/dev/null; then
		ui_video "$1" downloading "$(awk -v received="$(received_bytes "$1")" -v size="$size" -v seconds=$(($(date +%s) - DOWNLOAD_STARTED)) \
			'BEGIN { printf "downloading %.0f of %.0f MB  %.1f MB/s", received / 1e6, size / 1e6, received / 1e6 / (seconds > 0 ? seconds : 1) }')"
	elif [ -e "$CLAIM_DIR/$id.download" ]; then
		ui_video "$1" waiting "downloaded $(size_text "$size")  $(clock "${VIDEO_LENGTHS[$1]}")"
	fi
}

start_download() {
	DOWNLOAD_PID=""
	if [ "$1" -lt "${#VIDEO_IDS[@]}" ]; then
		download "$1" &
		DOWNLOAD_PID=$!
		DOWNLOAD_STARTED=$(date +%s)
	fi
}

length_after() { printf '%s\n' "${VIDEO_LENGTHS[@]}" | awk -v index_shown=$(($1 + 1)) 'NR > index_shown { sum += $1 } END { print sum + 0 }'; }

# encode INDEX encodes a downloaded video with the server's options, showing its progress.
encode() {
	local id=${VIDEO_IDS[$1]} length=${VIDEO_LENGTHS[$1]} source target progress encoded speed later started paused
	source="$CLAIM_DIR/$id.source.mp4"
	target="$CLAIM_DIR/$id.h265.mp4"
	progress="$CLAIM_DIR/$id.progress"
	later=$(length_after "$1")
	: >"$CLAIM_DIR/samples"
	started=$(date +%s) paused=$(paused_seconds)
	nice -n 10 "${FFMPEG[@]}" -hide_banner -nostdin -loglevel error -y -i "$source" "${FFMPEG_ARGS[@]}" \
		-progress "$progress" -f mp4 "$target" 2>"$CLAIM_DIR/$id.encode.error" &
	ENCODE_PID=$!
	printf '%s' "$ENCODE_PID" >"$CLAIM_DIR/encode.pid"
	ui_put encode_pid "$ENCODE_PID"
	ui_put activity encoding
	ui_put percent 0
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
		ui_put left "$(awk -v ahead="$length" -v encoded="$encoded" -v later="$later" -v speed="${speed%x}" -v finished="$FINISHED_LENGTH" -v worked="$WORKED_SECONDS" 'BEGIN {
			if (finished > 0 && worked > 0) speed = finished / worked
			printf "%d", (speed > 0 ? (ahead - encoded + later) / speed : -1)
		}')"
		show_download $(($1 + 1))
		status_line "$(awk -v done="$encoded" -v all="$length" 'BEGIN { printf "encoding %d%%", (all > 0 ? 100 * done / all : 0) }') ${speed:+at $speed}"
	done
	wait "$ENCODE_PID"
	local status=$?
	ENCODE_PID=""
	ENCODE_SECONDS=$(($(date +%s) - started - $(paused_seconds) + paused))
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

timings_text() {
	local id=${VIDEO_IDS[$1]} text="" check=${CHECK_SECONDS%%.*}
	if [ -e "$CLAIM_DIR/$id.download" ]; then text="down $(duration_text "$(cat "$CLAIM_DIR/$id.download")") · "; fi
	if [ -n "$ENCODE_SECONDS" ]; then
		text="${text}encode $(duration_text "$ENCODE_SECONDS") ($(awk -v length_s="${VIDEO_LENGTHS[$1]}" -v seconds="$ENCODE_SECONDS" 'BEGIN { printf "%.1fx", length_s / (seconds > 0 ? seconds : 1) }')) · "
	fi
	if [ -z "$check" ]; then
		text="${text}up and check $(duration_text "$SEND_SECONDS")"
	else
		text="${text}up $(duration_text $((SEND_SECONDS > check ? SEND_SECONDS - check : 0))) · check $(duration_text "$check")"
	fi
	printf '%s' "$text"
}

count_video() {
	VIDEO_SECONDS=$(($(date +%s) - VIDEO_STARTED - $(paused_seconds) + VIDEO_PAUSED))
	WORKED_SECONDS=$((WORKED_SECONDS + VIDEO_SECONDS))
	if [ "$2" != failed ]; then
		FINISHED_LENGTH=$(awk -v sum="$FINISHED_LENGTH" -v more="${VIDEO_LENGTHS[$1]}" 'BEGIN { printf "%.1f", sum + more }')
	fi
	case $2 in
	compressed) COMPRESSED=$((COMPRESSED + 1)) ;;
	kept) KEPT=$((KEPT + 1)) ;;
	failed) FAILED=$((FAILED + 1)) ;;
	esac
	show_totals
}

show_totals() {
	if [ "$COMPRESSED" -gt 0 ]; then
		ui_put totals "$COMPRESSED compressed · $(size_text "$BYTES_BEFORE") → $(size_text "$BYTES_AFTER") · saved $(size_text $((BYTES_BEFORE - BYTES_AFTER))) ($(change_text "$BYTES_BEFORE" "$BYTES_AFTER"))"
	fi
	ui_put tally "$KEPT kept · $FAILED failed · $(((COMPRESSED + KEPT) * 3600 / (WORKED_SECONDS > 0 ? WORKED_SECONDS : 1))) videos/hour"
}

log_timings() {
	local load
	log "    $(timings_text "$1")"
	load=$(average_load)
	if [ -n "$load" ]; then log "    $load"; fi
}

finish_compressed() {
	local size=${VIDEO_SIZES[$1]} change
	BYTES_BEFORE=$((BYTES_BEFORE + size)) BYTES_AFTER=$((BYTES_AFTER + $2))
	count_video "$1" compressed
	change=$(change_text "$size" "$2")
	log "  ✓ $(megabytes "$size") → $(megabytes "$2") ($change) · $(duration_text "$VIDEO_SECONDS")"
	log_timings "$1"
	ui_video "$1" "done" "$(size_text "$size") → $(size_text "$2")  $change  $(clock "$VIDEO_SECONDS")"
}

finish_kept() {
	count_video "$1" kept
	log "  – kept the original: $2 · $(duration_text "$VIDEO_SECONDS")"
	log_timings "$1"
	ui_video "$1" kept "original kept, it is already small"
}

finish_failed() {
	count_video "$1" failed
	log "  ✗ $(title_of "$1"): $2"
	ui_video "$1" failed "$3"
}

# upload INDEX sends an encode back and prints what the server made of it. It fails, keeping the encode for a later
# claim of the same video, if the server never answered or gave the video to another machine.
upload() {
	local id=${VIDEO_IDS[$1]} size=${VIDEO_SIZES[$1]} target sum status failures=0 unreachable=0 offset=0 outcome reason result started away_since
	target=$(encoded_path "$1")
	result="$CLAIM_DIR/$id.result.json"
	sum=$(sha256 "$target")
	set_state "$id" uploading
	ui_put activity sending
	ui_video "$1" sending "sending $(size_text "$(file_size "$target")"), then the server checks it"
	started=$(date +%s)
	while [ "$failures" -lt "$UPLOAD_ATTEMPTS" ]; do
		status=$(send_part "$1" "$offset" "$sum" "$result")
		case $status in
		000 | 100 | 5*) ;;
		*) if [ "$unreachable" -gt 0 ]; then log "  ! the server answers again after $(duration_text $(($(date +%s) - away_since)))"; fi ;;
		esac
		case $status in
		202) offset=$((offset + PART_MEGABYTES * 1048576)) failures=0 unreachable=0 ;;
		200)
			outcome=$(json_strings outcome "$result" | head -1)
			reason=$(json_strings reason "$result" | head -1)
			CHECK_SECONDS=$(json_numbers checkSeconds "$result" | head -1)
			SEND_SECONDS=$(($(date +%s) - started))
			case $outcome in
			compressed) finish_compressed "$1" "$(file_size "$target")" ;;
			notWorthIt) finish_kept "$1" "$reason" ;;
			*) finish_failed "$1" "the server refused the encode and will encode it itself: $reason" "left to the server" ;;
			esac
			rm -f "$target"
			return 0
			;;
		400)
			offset=0 failures=$((failures + 1)) unreachable=0
			log "  ! upload damaged on the way, try $failures of $UPLOAD_ATTEMPTS: $(problem_detail "$result")"
			;;
		# A proxy gives up on a long check with a 5xx; asking again then gets the answer once the check is done.
		000 | 100 | 5*)
			unreachable=$((unreachable + 1))
			if [ "$unreachable" = 1 ]; then away_since=$(date +%s); fi
			if claim_gone || [ "$unreachable" -ge "$UNREACHABLE_ATTEMPTS" ]; then return 1; fi
			log "  ! no answer from the server ($status), try $unreachable of $UNREACHABLE_ATTEMPTS; sending the last part again in 10 s"
			ui_video "$1" sending "no answer, try $unreachable of $UNREACHABLE_ATTEMPTS"
			sleep 10
			;;
		*)
			reason="the server answered $status: $(problem_detail "$result")"
			case $status in
			401 | 409)
				log "  ✗ $(title_of "$1"): $reason"
				# The machine may be let in again and get this video again.
				if [ "$status" = 401 ]; then : >"$CLAIM_DIR/gone"; fi
				return 1
				;;
			esac
			finish_failed "$1" "$reason; left to the server" "the server answered $status"
			rm -f "$target"
			return 0
			;;
		esac
	done
	return 1
}

report_failure() {
	local id=${VIDEO_IDS[$1]} line
	api POST "/api/compression/claims/$CLAIM_ID/videos/$id/failure" /dev/null \
		-H 'Content-Type: application/json' -d "{\"reason\":$(json_quote "$2: $(tail -3 "$3" 2>/dev/null)")}" >/dev/null
	finish_failed "$1" "$2; left to the server" "$2, left to the server"
	while IFS= read -r line; do log "    | $line"; done < <(grep -v '^[[:space:]]*$' "$3" 2>/dev/null | tail -5)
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

log_chapter() {
	local chapter=${VIDEO_CHAPTERS[0]:-this chapter} handled=$((COMPRESSED + KEPT + FAILED - $1 - $2 - $3)) before=$((BYTES_BEFORE - $4)) after=$((BYTES_AFTER - $5)) sizes=""
	if [ "$handled" = 0 ]; then return; fi
	if [ "$before" -gt 0 ]; then sizes=" · $(size_text "$before") → $(size_text "$after") ($(change_text "$before" "$after"))"; fi
	log "$chapter: $handled of ${#VIDEO_IDS[@]} videos · $((COMPRESSED - $1)) compressed · $((KEPT - $2)) kept · $((FAILED - $3)) failed$sizes · $(duration_text $((WORKED_SECONDS - $6)))"
}

work_on_claim() {
	local count=${#VIDEO_IDS[@]} index tallies
	tallies=("$COMPRESSED" "$KEPT" "$FAILED" "$BYTES_BEFORE" "$BYTES_AFTER" "$WORKED_SECONDS")
	CLAIM_DIR="$WORK_DIR/$CLAIM_ID"
	mkdir -p "$CLAIM_DIR"
	log "claimed $count video(s) of ${VIDEO_CHAPTERS[0]:-a chapter}"
	ui_put activity downloading
	ui_put count 0
	for ((index = 0; index < count; index++)); do
		ui_put "title.$index" "$(title_of "$index")"
		ui_video "$index" waiting "$(size_text "${VIDEO_SIZES[$index]}")  $(clock "${VIDEO_LENGTHS[$index]}")"
	done
	ui_put chapter "${VIDEO_CHAPTERS[0]:-}"
	ui_put current 0
	ui_put left -1
	ui_put count "$count"
	heartbeat_loop "${HEARTBEAT_SECONDS:-30}" &
	HEARTBEAT_PID=$!
	load_loop 2>/dev/null &
	LOAD_PID=$!
	set_state "${VIDEO_IDS[0]}" downloading
	start_download 0
	for ((index = 0; index < count; index++)); do
		local id=${VIDEO_IDS[$index]}
		VIDEO_STARTED=$(date +%s) VIDEO_PAUSED=$(paused_seconds) ENCODE_SECONDS="" SEND_SECONDS=0 CHECK_SECONDS=""
		rm -f "$CLAIM_DIR/samples"
		log "[$((index + 1))/$count] $(title_of "$index") ($(megabytes "${VIDEO_SIZES[$index]}"), $(clock "${VIDEO_LENGTHS[$index]}"))"
		ui_put current "$index"
		if kill -0 "$DOWNLOAD_PID" 2>/dev/null; then
			ui_put activity downloading
			while kill -0 "$DOWNLOAD_PID" 2>/dev/null; do
				show_download "$index"
				sleep 1
			done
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
			report_failure "$index" "download failed" "$CLAIM_DIR/$id.source.mp4.error"
			continue
		fi
		if [ -e "$(encoded_path "$index")" ]; then
			log "  already encoded by an earlier run; sending it"
		elif ! encode "$index"; then
			claim_gone && continue
			report_failure "$index" "ffmpeg failed" "$CLAIM_DIR/$id.encode.error"
			rm -f "$CLAIM_DIR/$id".*
			continue
		fi
		if ! upload "$index"; then
			finish_failed "$index" "could not send the encode; it is kept in case this machine gets the video again" "not sent, kept for later"
		fi
		rm -f "$CLAIM_DIR/$id".*
		if stop_requested; then
			log "stopping after this video, as asked"
			break
		fi
	done
	stop_background
	log_chapter "${tallies[@]}"
	ui_put load -
	# Gives back whatever the loop did not get to, such as after a failed download.
	api DELETE "/api/compression/claims/$CLAIM_ID" /dev/null >/dev/null
	rm -rf "$CLAIM_DIR"
	CLAIM_ID="" CLAIM_DIR=""
}

# --- The full screen. The work runs in the background and leaves short notes in UI_DIR; the screen only reads them.

ui_put() { if [ -n "$UI_DIR" ]; then printf '%s\n' "$2" >"$UI_DIR/$1"; fi; }
ui_video() { ui_put "video.$1" "$2 $3"; }
stop_requested() { [ -n "$UI_DIR" ] && [ -e "$UI_DIR/stop" ]; }
is_paused() { [ -n "$UI_DIR" ] && [ -e "$UI_DIR/paused" ]; }
paused_seconds() { cat "$UI_DIR/paused_seconds" 2>/dev/null || echo 0; }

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
	local rows=$((UI_LINES - 17)) first=0 index title note state detail mark style room gap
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

ui_log_lines() {
	awk -v rows="$1" -v offset="$LOG_OFFSET" -v seen="$LOG_TOTAL" -v only_problems="$ONLY_PROBLEMS" '
		!only_problems || substr($0, 10) ~ /^(  ✗ |    \| |error: |(  )?! )/ { lines[++total] = $0 }
		END {
			if (offset > 0 && seen > 0) offset += total - seen
			if (offset > total - rows) offset = total - rows
			if (offset < 0) offset = 0
			print total + 0, offset
			for (at = total - offset - rows + 1; at <= total - offset; at++) if (at > 0) print lines[at]
		}' "$LOG_FILE" 2>/dev/null
}

ui_log_view() {
	local line style position="" problems_key="[e] problems only"
	{
		IFS=' ' read -r LOG_TOTAL LOG_OFFSET
		if [ "$LOG_TOTAL" = 0 ]; then ui_line "$DIM" "  No problems in this run"; fi
		while IFS= read -r line; do
			case ${line:9} in
			"  ✓ "*) style=$GOOD ;;
			"  ✗ "* | "    | "* | "error: "*) style=$BAD ;;
			"  ! "* | "! "*) style=$WARN ;;
			"["*) style=$BOLD ;;
			*) style=$DIM ;;
			esac
			ui_line "$style" "  $line"
		done
	} < <(ui_log_lines $((UI_LINES - 8)))
	if [ "$LOG_OFFSET" -gt 0 ]; then position="  ↓ $LOG_OFFSET newer lines"; fi
	if [ "$ONLY_PROBLEMS" = 1 ]; then problems_key="[e] everything"; fi
	ui_line "$DIM" "$position"
	ui_line "" "  [↑↓] scroll  $problems_key  [l] back  [q] quit"
}

ui_left() {
	LEFT_TEXT=""
	if [ "$LEFT" -lt 0 ]; then return; fi
	if [ "$LEFT" -lt 60 ]; then
		LEFT_TEXT=" · under a minute left"
	elif [ "$LEFT" -lt 3600 ]; then
		LEFT_TEXT=" · ~$(((LEFT + 30) / 60)) min left"
	else
		LEFT_TEXT=" · ~$((LEFT / 3600)) h $((LEFT % 3600 / 60)) min left"
	fi
}

ui_draw() {
	local machine=$MACHINE stop_key="[s] stop after this video" pause_key="[p] pause"
	ui_get activity ACTIVITY
	ui_get chapter CHAPTER
	ui_get count COUNT
	ui_get current CURRENT
	ui_get percent PERCENT
	ui_get idle_until IDLE_UNTIL
	ui_get totals TOTALS
	ui_get tally TALLY
	ui_get load LOAD
	ui_get left LEFT
	if [ "$LOAD" != - ]; then machine="$MACHINE · $LOAD"; fi
	FRAME=""
	ui_line "" ""
	ui_rainbow_line "$BOLD" "  ★ Udemy Studio · helping with compression ★"
	ui_line "$DIM" "  $NAME → ${SERVER_URL#*://}"
	ui_line "$DIM" "  $machine"
	ui_line "" ""
	if [ "$SHOW_LOG" = 1 ]; then
		ui_log_view
	else
		ui_status
		ui_line "" ""
		if [ "$ACTIVITY" != idle ] && [ "$COUNT" -gt 0 ]; then
			ui_left
			ui_line "$BOLD$ACCENT" "  $CHAPTER  ($((CURRENT + 1))/$COUNT)$LEFT_TEXT"
			ui_videos
			ui_line "" ""
		fi
		if [ "$TOTALS" = "$NO_TOTALS" ]; then ui_line "$DIM" "  $TOTALS"; else ui_rainbow_line "" "  ♥ $TOTALS"; fi
		ui_line "$DIM" "${TALLY:+    $TALLY}"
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
		PAUSED_SECONDS=$((PAUSED_SECONDS + SECONDS - PAUSED_AT))
		ui_put paused_seconds "$PAUSED_SECONDS"
		rm -f "$UI_DIR/paused"
		log "resumed after $(duration_text $((SECONDS - PAUSED_AT)))" >>"$LOG_FILE"
		if [ "$pid" != - ]; then kill -CONT "$pid" 2>/dev/null; fi
	elif [ "$pid" = - ]; then
		NOTICE="Only an encode can be paused; wait until one runs."
	elif kill -STOP "$pid" 2>/dev/null; then
		PAUSED_AT=$SECONDS
		: >"$UI_DIR/paused"
		log "paused" >>"$LOG_FILE"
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

ui_scroll() {
	if [ "$SHOW_LOG" = 0 ]; then return; fi
	LOG_OFFSET=$((LOG_OFFSET + $1))
	if [ "$LOG_OFFSET" -lt 0 ]; then LOG_OFFSET=0; fi
}

ui_key() {
	case $1 in
	p | P) ui_toggle_pause ;;
	s | S) ui_toggle_stop ;;
	l | L) SHOW_LOG=$((1 - SHOW_LOG)) LOG_OFFSET=0 LOG_TOTAL=0 ;;
	e | E) ONLY_PROBLEMS=$((1 - ONLY_PROBLEMS)) LOG_OFFSET=0 LOG_TOTAL=0 ;;
	q | Q | $'\003') ui_quit ;;
	esac
}

ui_keys() {
	local keys=$1
	while [ -n "$keys" ] && [ "$QUIT" = 0 ]; do
		case $keys in
		$'\033[A'* | $'\033OA'*) ui_scroll "$SCROLL_LINES" && keys=${keys:3} ;;
		$'\033[B'* | $'\033OB'*) ui_scroll "-$SCROLL_LINES" && keys=${keys:3} ;;
		$'\033[5~'*) ui_scroll $((UI_LINES - 8)) && keys=${keys:4} ;;
		$'\033[6~'*) ui_scroll $((8 - UI_LINES)) && keys=${keys:4} ;;
		$'\033'*) keys="" ;;
		*) ui_key "${keys:0:1}" && keys=${keys:1} ;;
		esac
	done
}

ui_describe_machine() {
	local cpu cores
	if [ "$(uname -s)" = Darwin ]; then
		cpu=$(sysctl -n machdep.cpu.brand_string) cores=$(sysctl -n hw.ncpu)
	else
		cpu=$(sed -n 's/^model name[[:space:]]*: //p' /proc/cpuinfo | head -1) cores=$(nproc)
	fi
	MACHINE="${cpu:+$cpu · }$cores cores"
}

ui_leave() {
	ui_close
	end_session
}

ui_close() {
	end_session_on_signal
	trap - EXIT WINCH
	if [ "$QUIT" = 0 ] && kill -0 "$WORKER_PID" 2>/dev/null; then ui_quit; fi
	wait "$WORKER_PID"
	WORKER_STATUS=$?
	printf '%s' "$CURSOR_SHOW$SCREEN_LEAVE"
	stty "$SAVED_TERMINAL" <&3 2>/dev/null
	ui_get totals TOTALS
	ui_get tally TALLY
	if stop_requested; then QUIT=1; fi
	rm -rf "$UI_DIR"
}

run_with_ui() {
	# Titles are cut by characters, which bash counts only in a UTF-8 locale.
	case "$(uname -s) ${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
	*[Uu][Tt][Ff]*8*) ;;
	Darwin*) LC_ALL=en_US.UTF-8 ;;
	*) LC_ALL=C.UTF-8 ;;
	esac
	BOLD=$'\033[1m' DIM=$'\033[2m' GOOD=$'\033[32m' WARN=$'\033[33m' BAD=$'\033[31m' ACCENT=$'\033[96m' SENDING_STYLE=$'\033[95m' PLAIN_STYLE=$'\033[0m'
	if [ -n "${NO_COLOR:-}" ]; then GOOD="" WARN="" BAD="" ACCENT="" SENDING_STYLE=""; fi
	ERASE_LINE=$'\033[K' ERASE_BELOW=$'\033[J' CURSOR_HOME=$'\033[H' CURSOR_SHOW=$'\033[?25h' SCREEN_LEAVE=$'\033[?1049l'
	ACTIVITY="" CHAPTER="" COUNT=0 CURRENT=0 PERCENT=0 IDLE_UNTIL=0 NO_TOTALS="Nothing compressed yet in this run" TICK=0 PAINTED=""
	TOTALS=$NO_TOTALS
	RAINBOW=(196 202 208 214 220 226 190 154 118 82 46 48 50 51 45 39 33 63 99 135 171 201 200 199 198 197)
	SCROLL_LINES=3 LOG_OFFSET=0 LOG_TOTAL=0 ONLY_PROBLEMS=0 LOAD=- LEFT=-1 LEFT_TEXT="" TALLY="" PAUSED_AT=0 PAUSED_SECONDS=0
	PAUSED=0 SHOW_LOG=0 NOTICE="" QUIT=0 REPEATED=""
	exec 3</dev/tty
	SAVED_TERMINAL=$(stty -g <&3)
	UI_DIR=$(mktemp -d "$WORK_DIR/ui.XXXXXX") || fail "cannot write to $WORK_DIR"
	ui_describe_machine
	LOG_COPY=""
	work </dev/null >>"$LOG_FILE" 2>&1 3<&- &
	WORKER_PID=$!
	trap ui_leave EXIT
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
		ui_keys "$(dd bs=64 count=1 <&3 2>/dev/null)"
		if [ "$PAUSED" = 0 ]; then TICK=$((TICK + 1)); fi
	done
	ui_close
	if [ "$WORKER_STATUS" = "$UPDATED_STATUS" ]; then
		if [ "$QUIT" = 0 ]; then restart_updated; fi
		WORKER_STATUS=0
	fi
	end_session
	if [ "$QUIT" = 0 ] && [ "$WORKER_STATUS" != 0 ]; then tail -n 5 "$LOG_FILE"; fi
	LOG_COPY=$LOG_FILE
	log "$TOTALS"
	if [ -n "$TALLY" ]; then log "$TALLY"; fi
	log "The full log is in $LOG_FILE"
	exit "$WORKER_STATUS"
}

is_whole_script() {
	[ "$(tail -n 1 "$1" 2>/dev/null)" = 'main "$@"' ] && grep -qxF "SERVER_URL='$SERVER_URL'" "$1" && "$BASH" -n "$1" 2>/dev/null
}

fetch_update() {
	local script="$WORK_DIR/update-$$.sh" status version
	status=$(api GET /api/compression/worker.sh "$script.part" --max-time 60 -H "If-None-Match: \"$SCRIPT_VERSION\"")
	if [ "$status" = 200 ]; then
		version=$(sed -n "s/^SCRIPT_VERSION='\([0-9a-f]*\)'\$/\1/p" "$script.part" 2>/dev/null)
		if is_whole_script "$script.part"; then
			if [ -n "$version" ] && [ "$version" != "$SCRIPT_VERSION" ] && mv -f "$script.part" "$script"; then return 0; fi
		elif [ "$HAS_BROKEN_UPDATE" = 0 ]; then
			HAS_BROKEN_UPDATE=1
			log "! the newer script did not arrive whole; carrying on with this one"
		fi
	fi
	rm -f "$script.part"
	return 1
}

leave_for_update() {
	end_session_on_signal
	trap - EXIT
	stop_background
	if [ -n "$AWAKE_PID" ]; then kill "$AWAKE_PID" 2>/dev/null; fi
	printf '%s\n' "$COMPRESSED $KEPT $FAILED $BYTES_BEFORE $BYTES_AFTER $WORKED_SECONDS $FINISHED_LENGTH" >"$WORK_DIR/update-$$.tallies"
	rm -f "$WORK_DIR/claim.json"
	log "switching to a newer script"
}

restore_tallies() {
	local saved="" file="$WORK_DIR/update-$$.tallies"
	if [ -z "$RESUMED_LOG" ] || [ ! -e "$file" ]; then return; fi
	IFS= read -r saved <"$file"
	rm -f "$file"
	if ! printf '%s\n' "$saved" | grep -qE '^([0-9]+ ){6}[0-9.]+$'; then return; fi
	IFS=' ' read -r COMPRESSED KEPT FAILED BYTES_BEFORE BYTES_AFTER WORKED_SECONDS FINISHED_LENGTH <<<"$saved"
	if [ $((COMPRESSED + KEPT + FAILED)) -gt 0 ]; then show_totals; fi
}

restart_updated() {
	local script file="$WORK_DIR/update-$$.sh"
	end_session_on_signal
	trap end_session EXIT
	script=$(cat "$file")
	rm -f "$file"
	export UDEMY_STUDIO_WORKER_LOG=$LOG_FILE UDEMY_STUDIO_WORKER_SECONDS=$SECONDS
	shopt -s execfail
	if [ -n "$script" ]; then exec "$BASH" -c "$script" udemy-studio ${ARGUMENTS[@]+"${ARGUMENTS[@]}"}; fi
	end_session
	fail "could not start the newer script; run the command again"
}

main() {
	ARGUMENTS=("$@")
	RESUMED_LOG=${UDEMY_STUDIO_WORKER_LOG:-}
	SECONDS=${UDEMY_STUDIO_WORKER_SECONDS:-0}
	UI_DIR=""
	WORK_DIR="${XDG_CACHE_HOME:-$HOME/.cache}/udemy-studio-worker"
	TOKEN=${UDEMY_STUDIO_WORKER_TOKEN:-}
	[ -n "$TOKEN" ] || fail "run this instead: curl -fsS $SERVER_URL/join | bash"
	SESSION_OPEN=1
	end_session_on_signal
	trap end_session EXIT
	parse_arguments "$@"
	mkdir -p "$WORK_DIR/unsent" || fail "cannot create $WORK_DIR"
	remove_leftovers
	open_session
	open_log
	choose_ffmpeg
	if ui_wanted; then run_with_ui; fi
	work
	if [ $? = "$UPDATED_STATUS" ]; then restart_updated; fi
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
	KEPT=0 FAILED=0 WORKED_SECONDS=0 FINISHED_LENGTH=0 AWAY_SINCE="" AWAKE_PID="" HAS_BROKEN_UPDATE=0
	trap on_interrupt INT TERM
	trap 'exec >/dev/null 2>&1; on_interrupt' HUP
	trap on_exit EXIT
	keep_awake
	restore_tallies
	local response status body is_first=1
	body="{${MAX_VIDEOS:+\"maxVideos\":$MAX_VIDEOS}}"
	response="$WORK_DIR/claim.json"
	log "helping $SERVER_URL as $NAME; Ctrl+C to stop"
	while ! stop_requested; do
		if [ "$is_first" = 0 ] && fetch_update; then
			leave_for_update
			return "$UPDATED_STATUS"
		fi
		is_first=0
		if stop_requested; then break; fi
		status=$(api POST /api/compression/claims "$response" -H 'Content-Type: application/json' -d "$body")
		if [ -n "$AWAY_SINCE" ] && [ "$status" != 000 ]; then
			log "! reached $SERVER_URL again after $(duration_text $(($(date +%s) - AWAY_SINCE)))"
			AWAY_SINCE=""
		fi
		case $status in
		200)
			if read_claim "$response"; then
				work_on_claim
			else
				log "! could not read the server's claim; asking again in $IDLE_SECONDS s"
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
			AWAY_SINCE=${AWAY_SINCE:-$(date +%s)}
			log "! cannot reach $SERVER_URL for $(duration_text $(($(date +%s) - AWAY_SINCE))); trying again in $IDLE_SECONDS s"
			idle
			;;
		*)
			log "! the server answered $status: $(problem_detail "$response"); trying again in $IDLE_SECONDS s"
			idle
			;;
		esac
	done
	exit 0
}

main "$@"
