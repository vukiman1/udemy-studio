# Udemy Studio compression worker for Windows: lends this machine's CPU to the server's H.265 compression.
#
#   irm __SERVER_URL__/join | iex
#
# It does what worker.sh does: claims videos, encodes them with the
# server's own ffmpeg options and sends them back. The server checks every encode, so nothing here can damage the
# library. Ctrl+C gives unfinished videos back.
#
# That command asks to be let in and, once approved in the app, runs this with a token of its own, which ends with it.
#
# It has to run on the Windows PowerShell 5.1 every Windows comes with. That reads a script as Latin-1 unless told
# otherwise, so this file is plain ASCII. One loop does it all: whatever takes time is a child process, and waiting for
# one calls Step, which sends heartbeats, downloads the next video and draws the screen.

param(
	[string]$Server = '__SERVER_URL__',
	[int]$MaxVideos = 0,
	[switch]$Once,
	[switch]$Plain,
	[string]$WorkDir = ''
)

$ErrorActionPreference = 'Stop'
# Numbers are written with a point whatever this machine's language.
[Threading.Thread]::CurrentThread.CurrentCulture = [Globalization.CultureInfo]::InvariantCulture

$IdleSeconds = 60
$DownloadAttempts = 5
$UploadAttempts = 5
# Asked every 10 s, a server that is away for as long as a lease lasts still gets the encode.
$UnreachableAttempts = 18
# Cloudflare refuses a request over 100 MB, so an encode is sent in parts.
$PartBytes = 48MB
$OnWindows = [Environment]::OSVersion.Platform -eq 'Win32NT'
$FfmpegVersion = '9.1'
$FfmpegUrl = "https://github.com/GyanD/codexffmpeg/releases/download/$FfmpegVersion/ffmpeg-$FfmpegVersion-essentials_build.zip"
$FfmpegSha256 = 'b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd'
$Utf8 = New-Object Text.UTF8Encoding $false
$Quitting = 'udemy-studio-worker: quit'
$ScriptVersion = '__SCRIPT_VERSION__'
$UpdateFile = "$env:UDEMY_STUDIO_WORKER_UPDATE"
$ResumedSessionAttempts = 30
$LogLinesCarried = 500
$EncodesOnRoomyCpu = 2
$RoomyCpuShare = 0.6
$LoadSampleSeconds = 15
$LogFilesKept = 10
$LogLinesKept = 2000
$ScrollLines = 3

$Run = @{
	Token = "$env:UDEMY_STUDIO_WORKER_TOKEN"; Name = ''; SessionOpen = $false
	Curl = ''; Ffmpeg = ''; Children = New-Object Collections.ArrayList; Log = New-Object Collections.ArrayList
	Claim = $null; ClaimDir = ''; Gone = $false; Heartbeat = $null; HeartbeatAt = [DateTime]::MaxValue
	Jobs = @(); EncodeLimit = 1; Load = $null; MachineTimes = $null; SampledAt = [DateTime]::MinValue; Compressed = 0; Before = [long]0; After = [long]0
	Kept = 0; Failed = 0; WorkedSeconds = 0.0; FinishedLength = 0.0; CountedAt = [DateTime]::MinValue; PausedSeconds = 0.0; PausedAt = [DateTime]::MinValue; PausedBefore = 0.0; AwaySince = $null
	Machine = ''; LogOffset = 0; ProblemsOnly = $false; IsResumed = $false; LogFile = ''; IsUpdating = $false; HasBrokenUpdate = $false
	Stop = $false; Paused = $false; Keys = $false; Screen = $false; ShowLog = $false; Activity = 'connecting'; Notice = ''
	Rows = @(); Current = 0; IdleUntil = [DateTime]::MinValue; Started = [DateTime]::UtcNow; DrawnAt = [DateTime]::MinValue; Tick = 0
}

function Write-Entry([string]$Text, [string]$Kind = 'note') {
	$line = '{0:HH:mm:ss} {1}' -f [DateTime]::Now, $Text
	[void]$Run.Log.Add(@{ Text = $line; Kind = $Kind })
	if ($Run.Log.Count -gt $LogLinesKept) { $Run.Log.RemoveAt(0) }
	if ($Run.LogOffset -gt 0 -and (Test-Shown $Kind)) { $Run.LogOffset++ }
	if (-not $Run.Screen) { [Console]::WriteLine($line) }
	try { [IO.File]::AppendAllText($LogFile, $line + "`r`n", $Utf8) } catch { $null = $_ }
}

function Test-Shown([string]$Kind) {
	return -not $Run.ProblemsOnly -or $Kind -eq 'problem' -or $Kind -eq 'retry'
}

function Format-Size([double]$Bytes) {
	if ($Bytes -ge 1e9) { return '{0:0.00} GB' -f ($Bytes / 1e9) }
	if ($Bytes -lt 1e7) { return '{0:0.0} MB' -f ($Bytes / 1e6) }
	return '{0:0} MB' -f ($Bytes / 1e6)
}

function Format-Clock([double]$Seconds) {
	$whole = [Math]::Max(0, [int][Math]::Floor($Seconds))
	return '{0}:{1:00}' -f [Math]::Floor($whole / 60), ($whole % 60)
}

function Format-Duration([double]$Seconds) {
	if ($Seconds -lt 60) { return '{0:0}s' -f [Math]::Floor([Math]::Max(0.0, $Seconds)) }
	return Format-Clock $Seconds
}

function Format-Change([double]$Before, [double]$After) {
	if ($Before -le 0) { return '0%' }
	return '{0:+0;-0;0}%' -f [Math]::Round(100 * $After / $Before - 100)
}

function Format-Load([double]$Cpu, [double]$Others) {
	return "CPU $([Math]::Round($Cpu))% $([char]0x00B7) other apps $([Math]::Round([Math]::Max(0.0, $Others)))%"
}

# --- Child processes

# ConvertTo-Argument quotes an argument the way Windows programs take their command line apart.
function ConvertTo-Argument([string]$Text) {
	if ($Text -ne '' -and $Text -notmatch '[\s"]') { return $Text }
	return '"' + (($Text -replace '(\\*)"', '$1$1\"') -replace '(\\+)$', '$1$1') + '"'
}

# Start-Child runs a program in a folder. Names of files are given relative to it, since the curl of Windows cannot open
# a path with letters outside the system's code page, as a user's name may have.
function Start-Child([string]$Program, [string[]]$Arguments, [string]$Folder) {
	$info = New-Object Diagnostics.ProcessStartInfo
	$info.FileName = $Program
	$info.Arguments = (($Arguments | ForEach-Object { ConvertTo-Argument $_ }) -join ' ')
	$info.WorkingDirectory = $Folder
	# Without a console of its own, the child ends when this window is closed.
	$info.UseShellExecute = $false
	$info.RedirectStandardOutput = $true
	$info.RedirectStandardError = $true
	$info.StandardOutputEncoding = $Utf8
	$info.StandardErrorEncoding = $Utf8
	$process = [Diagnostics.Process]::Start($info)
	$child = @{ Process = $process; Errors = $process.StandardError.ReadToEndAsync() }
	[void]$Run.Children.Add($child)
	return $child
}

function Remove-Child($Child) {
	$Run.Children.Remove($Child)
	$Child.Process.Dispose()
}

function Stop-Child($Child) {
	if ($null -eq $Child) { return }
	try {
		if (-not $Child.Process.HasExited) { $Child.Process.Kill() }
		[void]$Child.Process.WaitForExit(5000)
	} catch { $null = $_ }
	Remove-Child $Child
}

function Get-LastLine([string]$Text) {
	$lines = @($Text -split "`r?`n" | Where-Object { $_.Trim() -ne '' })
	if ($lines.Count -eq 0) { return 'no details' }
	return $lines[-1].Trim()
}

function Get-LastLines([string]$Text) {
	return @($Text -split "`r?`n" | Where-Object { $_.Trim() -ne '' } | Select-Object -Last 5)
}

function Start-Curl([string]$Method, [string]$Path, [string]$Output, [string[]]$More, [string]$Folder) {
	$arguments = @('-sS', '--connect-timeout', '10', '-o', $Output, '-w', '%{http_code}', '-X', $Method, '-H', "Authorization: Bearer $($Run.Token)") + $More + @($Server + $Path)
	return Start-Child $Run.Curl $arguments $Folder
}

# Complete-Curl gives the HTTP status, or 0 when the server could not be reached.
function Complete-Curl($Child) {
	$text = $Child.Process.StandardOutput.ReadToEnd()
	$Child.Process.WaitForExit()
	Remove-Child $Child
	$status = 0
	[void][int]::TryParse($text.Trim(), [ref]$status)
	return $status
}

function Invoke-Api([string]$Method, [string]$Path, [string]$Output, [string[]]$More, [string]$Folder) {
	$child = Start-Curl $Method $Path $Output $More $Folder
	while (-not $child.Process.HasExited) { Step }
	return Complete-Curl $child
}

function Read-Json([string]$File) {
	try { return [IO.File]::ReadAllText($File, $Utf8) | ConvertFrom-Json } catch { return $null }
}

function Get-Problem([string]$File) {
	$problem = Read-Json $File
	if ($null -ne $problem -and $problem.detail) { return [string]$problem.detail }
	return 'no details'
}

# --- What goes on while waiting

function Step {
	Step-Heartbeat
	Step-Download
	Step-Encodes
	if ($Run.Keys) { Read-Keys }
	if ($Run.Screen -and ([DateTime]::UtcNow - $Run.DrawnAt).TotalMilliseconds -ge 300) { Show-Screen }
	Start-Sleep -Milliseconds 100
}

function Get-State {
	$videos = @($Run.Jobs | Where-Object { $_.State -ne '' } | ForEach-Object { @{ id = $_.Video.id; state = $_.State; encodedSeconds = [Math]::Round($_.Seconds, 1) } })
	$state = @{ videos = $videos }
	if ($null -ne $Run.Load) { $state.load = $Run.Load }
	return $state | ConvertTo-Json -Depth 4 -Compress
}

function Step-Heartbeat {
	if ($null -ne $Run.Heartbeat) {
		if (-not $Run.Heartbeat.Process.HasExited) { return }
		$status = Complete-Curl $Run.Heartbeat
		$Run.Heartbeat = $null
		if ($status -eq 409 -or $status -eq 401) { $Run.Gone = $true }
		return
	}
	if ($null -eq $Run.Claim -or $Run.Gone -or [DateTime]::UtcNow -lt $Run.HeartbeatAt) { return }
	$Run.HeartbeatAt = [DateTime]::UtcNow.AddSeconds($Run.Claim.heartbeatSeconds)
	[IO.File]::WriteAllText((Join-Path $Run.ClaimDir 'state.json'), (Get-State), $Utf8)
	$Run.Heartbeat = Start-Curl 'POST' "/api/compression/claims/$($Run.Claim.claimId)/heartbeat" 'heartbeat.json' @('--max-time', '60', '-H', 'Content-Type: application/json', '--data-binary', '@state.json') $Run.ClaimDir
}

function Get-FileSize([string]$File) {
	if ([IO.File]::Exists($File)) { return (New-Object IO.FileInfo $File).Length }
	return [long]-1
}

# Get-EncodedPath is where an encode stays until the server has answered for it, even past the end of this script. The
# name holds what it was made from, so a changed original or other ffmpeg options never match an old encode.
function Get-EncodedPath($Video) {
	$hasher = [Security.Cryptography.SHA256]::Create()
	$hash = [BitConverter]::ToString($hasher.ComputeHash($Utf8.GetBytes($Run.Claim.ffmpegArgs -join ' '))).Replace('-', '').Substring(0, 10)
	$hasher.Dispose()
	return Join-Path (Join-Path $WorkDir 'unsent') "$($Video.id)-$($Video.sizeBytes)-$hash.mp4"
}

function New-Job([int]$Index) {
	$video = $Run.Claim.videos[$Index]
	return @{
		Index = $Index; Video = $video; State = ''; Titled = $false; Download = $null; Child = $null; Line = $null; Seconds = 0.0; Speed = 0.0
		StartedAt = [DateTime]::MinValue; SampledCpu = 0.0; Encoded = [IO.File]::Exists((Get-EncodedPath $video)); Problem = ''; Details = @()
		EncodeSeconds = $null; PausedBefore = 0.0; Samples = 0; CpuSum = 0.0; OthersSum = 0.0
	}
}

function New-Download($Job) {
	return @{
		Video = $Job.Video; File = "$($Job.Video.id).source.mp4"; Child = $null; Attempts = 0; RetryAt = [DateTime]::MinValue; Error = 'no details'; StartedAt = [DateTime]::UtcNow; Seconds = $null
		Done = $Job.Encoded; Succeeded = $true
	}
}

# Step-Download fetches one video at a time, far enough ahead that an encode never waits on the network. It resumes after
# a dropped connection.
function Step-Download {
	$job = $Run.Jobs | Where-Object { $null -eq $_.Download -or -not $_.Download.Done } | Select-Object -First 1
	if ($null -eq $job -or $job.Index -gt $Run.Current + $Run.EncodeLimit) { return }
	if ($null -eq $job.Download) { $job.Download = New-Download $job }
	$download = $job.Download
	if ($download.Done) { return }
	if ($null -ne $download.Child) {
		if (-not $download.Child.Process.HasExited) {
			Show-Download $job
			return
		}
		$download.Error = Get-LastLine $download.Child.Errors.Result
		$hasBrokenOff = $download.Child.Process.ExitCode -ne 0
		[void](Complete-Curl $download.Child)
		$download.Child = $null
		if ($hasBrokenOff -and -not $Run.Gone) {
			$received = [Math]::Max([long]0, (Get-FileSize (Join-Path $Run.ClaimDir $download.File)))
			Write-Result $download.Video "download broke off at $(Format-Size $received), try $($download.Attempts) of ${DownloadAttempts}: $($download.Error)" 'retry'
		}
		$download.RetryAt = [DateTime]::UtcNow.AddSeconds($download.Attempts)
	}
	$size = Get-FileSize (Join-Path $Run.ClaimDir $download.File)
	if ($size -ge $download.Video.sizeBytes -or $download.Attempts -ge $DownloadAttempts -or $Run.Gone) {
		$download.Done = $true
		$download.Succeeded = $size -eq $download.Video.sizeBytes
		$download.Seconds = ([DateTime]::UtcNow - $download.StartedAt).TotalSeconds
		if ($download.Succeeded) { Set-Row $job.Index 'waiting' "downloaded $(Format-Size $size)  $(Format-Clock $download.Video.durationSeconds)" }
		return
	}
	if ($download.Attempts -gt 0 -and [DateTime]::UtcNow -lt $download.RetryAt) { return }
	$download.Attempts++
	# -f keeps the text of an error out of the video.
	$download.Child = Start-Curl 'GET' "/api/compression/claims/$($Run.Claim.claimId)/videos/$($download.Video.id)/source" $download.File @('-f', '-C', '-') $Run.ClaimDir
}

function Show-Download($Job) {
	$received = [Math]::Max([long]0, (Get-FileSize (Join-Path $Run.ClaimDir $Job.Download.File)))
	$seconds = [Math]::Max(1.0, ([DateTime]::UtcNow - $Job.Download.StartedAt).TotalSeconds)
	Set-Row $Job.Index 'downloading' ('downloading {0:0} of {1:0} MB  {2:0.0} MB/s' -f ($received / 1e6), ($Job.Video.sizeBytes / 1e6), ($received / 1e6 / $seconds))
}

# --- The work on one video

function Set-Row([int]$Index, [string]$State, [string]$Detail) {
	$Run.Rows[$Index].State = $State
	$Run.Rows[$Index].Detail = $Detail
}

function Write-Title($Job) {
	if ($Job.Titled) { return }
	$Job.Titled = $true
	Write-Entry "[$($Job.Index + 1)/$($Run.Jobs.Count)] $($Job.Video.lectureTitle) ($(Format-Size $Job.Video.sizeBytes), $(Format-Clock $Job.Video.durationSeconds))" 'title'
}

function Write-Result($Video, [string]$Text, [string]$Kind = 'note') {
	$mark = @{ done = [char]0x221A; problem = 'x'; retry = '!'; kept = [char]0x2013; note = ' ' }[$Kind]
	Write-Entry "  $mark $($Video.lectureTitle): $Text" $Kind
}

function Get-PausedSeconds {
	if ($Run.Paused) { return $Run.PausedSeconds + ([DateTime]::UtcNow - $Run.PausedAt).TotalSeconds }
	return $Run.PausedSeconds
}

function Stop-Pause {
	if (-not $Run.Paused) { return }
	$paused = ([DateTime]::UtcNow - $Run.PausedAt).TotalSeconds
	$Run.PausedSeconds += $paused
	$Run.Paused = $false
	Write-Entry "resumed after $(Format-Duration $paused)"
}

function Get-JobSeconds($Job) {
	return ([DateTime]::UtcNow - $Job.StartedAt).TotalSeconds - (Get-PausedSeconds) + $Job.PausedBefore
}

function Add-Outcome($Job, [string]$Outcome) {
	$now = [DateTime]::UtcNow
	$paused = Get-PausedSeconds
	$Run.WorkedSeconds += ($now - $Run.CountedAt).TotalSeconds - $paused + $Run.PausedBefore
	$Run.CountedAt = $now
	$Run.PausedBefore = $paused
	$Run[$Outcome]++
	if ($Outcome -ne 'Failed') { $Run.FinishedLength += $Job.Video.durationSeconds }
}

function Write-Timings($Job, [double]$SendSeconds, $CheckSeconds) {
	$parts = @()
	if ($null -ne $Job.Download.Seconds) { $parts += "down $(Format-Duration $Job.Download.Seconds)" }
	if ($null -ne $Job.EncodeSeconds) {
		$speed = $Job.Video.durationSeconds / [Math]::Max(1.0, $Job.EncodeSeconds)
		$parts += "encode $(Format-Duration $Job.EncodeSeconds) ($('{0:0.0}' -f $speed)x)"
	}
	if ($null -eq $CheckSeconds) { $parts += "up and check $(Format-Duration $SendSeconds)" } else {
		$parts += "up $(Format-Duration ($SendSeconds - $CheckSeconds))"
		$parts += "check $(Format-Duration $CheckSeconds)"
	}
	$separator = " $([char]0x00B7) "
	Write-Entry "    $($parts -join $separator)"
	if ($Job.Samples -gt 0) { Write-Entry "    $(Format-Load ($Job.CpuSum / $Job.Samples) ($Job.OthersSum / $Job.Samples))" }
}

function Set-Failed($Job, [string]$Reason, [string]$Detail) {
	Add-Outcome $Job 'Failed'
	Write-Result $Job.Video $Reason 'problem'
	Set-Row $Job.Index 'failed' $Detail
}

# Read-Progress takes what ffmpeg said since the last time, without waiting for more.
function Read-Progress($Job) {
	while ($null -ne $Job.Line -and $Job.Line.IsCompleted) {
		$line = $Job.Line.Result
		if ($null -eq $line) {
			$Job.Line = $null
			return
		}
		if ($line -match '^out_time_us=(\d+)$') { $Job.Seconds = [double]$Matches[1] / 1000000 }
		if ($line -match '^speed=\s*([0-9.]+)x') { $Job.Speed = [double]$Matches[1] }
		$Job.Line = $Job.Child.Process.StandardOutput.ReadLineAsync()
	}
}

function Set-FullSpeed($Process) {
	if (-not ('UdemyStudio.Native' -as [type])) { return }
	try { [void][UdemyStudio.Native]::StopPowerThrottling($Process.Handle) } catch { $null = $_ }
}

function Get-RunningJob {
	return $Run.Jobs | Where-Object { $null -ne $_.Child }
}

function Start-Encode($Job) {
	Write-Title $Job
	$id = $Job.Video.id
	$arguments = @('-hide_banner', '-nostdin', '-loglevel', 'error', '-y', '-i', "$id.source.mp4") + @($Run.Claim.ffmpegArgs) + @('-progress', 'pipe:1', '-f', 'mp4', "$id.h265.mp4")
	$Job.Child = Start-Child $Run.Ffmpeg $arguments $Run.ClaimDir
	Set-FullSpeed $Job.Child.Process
	$Job.Line = $Job.Child.Process.StandardOutput.ReadLineAsync()
	$Job.State = 'encoding'
	$Job.StartedAt = [DateTime]::UtcNow
	$Job.PausedBefore = Get-PausedSeconds
}

function Complete-Encode($Job) {
	$child = $Job.Child
	$child.Process.WaitForExit()
	$status = $child.Process.ExitCode
	$errors = $child.Errors.Result
	$Job.EncodeSeconds = Get-JobSeconds $Job
	$Job.Child = $null
	Remove-Child $child
	if ($status -ne 0) {
		$Job.Problem = "ffmpeg failed: $(Get-LastLine $errors)"
		$Job.Details = Get-LastLines $errors
		return
	}
	# Moved only once complete, so what is kept is never half an encode.
	Move-Item -LiteralPath (Join-Path $Run.ClaimDir "$($Job.Video.id).h265.mp4") -Destination (Get-EncodedPath $Job.Video) -Force
	$Job.Encoded = $true
	$Run.Rows[$Job.Index].Percent = 100
	Set-Row $Job.Index 'encoding' 'encoded, waiting to be sent'
}

function Show-Progress($Job) {
	$length = $Job.Video.durationSeconds
	$percent = 0
	if ($length -gt 0) { $percent = [Math]::Min(100, [int][Math]::Floor(100 * $Job.Seconds / $length)) }
	$detail = "$percent%"
	if ($Job.Speed -gt 0) { $detail += "  $($Job.Speed)x  $(Format-Clock (($length - $Job.Seconds) / $Job.Speed)) left" }
	Set-Row $Job.Index 'encoding' $detail
	$Run.Rows[$Job.Index].Percent = $percent
}

function Get-MachineTimes {
	if (-not ('UdemyStudio.Native' -as [type])) { return $null }
	$idle = [long]0
	$kernel = [long]0
	$user = [long]0
	if (-not [UdemyStudio.Native]::GetSystemTimes([ref]$idle, [ref]$kernel, [ref]$user)) { return $null }
	return @{ Idle = $idle; Total = $kernel + $user }
}

function Measure-Load {
	$now = [DateTime]::UtcNow
	$sampledBefore = $Run.SampledAt
	$elapsed = ($now - $sampledBefore).TotalSeconds
	if ($elapsed -lt $LoadSampleSeconds -and -not $Run.Paused) { return }
	$running = @(Get-RunningJob)
	$used = 0.0
	try {
		foreach ($job in $running) {
			$job.Child.Process.Refresh()
			$total = $job.Child.Process.TotalProcessorTime.TotalSeconds
			$used += $total - $job.SampledCpu
			$job.SampledCpu = $total
		}
	} catch { return }
	$timesBefore = $Run.MachineTimes
	$Run.MachineTimes = Get-MachineTimes
	$Run.SampledAt = $now
	$Run.Load = $null
	if ($Run.Paused -or $elapsed -gt 2 * $LoadSampleSeconds) { return }
	$encodeShare = $used / $elapsed / [Environment]::ProcessorCount
	$cpuShare = $encodeShare
	if ($null -ne $timesBefore -and $null -ne $Run.MachineTimes -and $Run.MachineTimes.Total -gt $timesBefore.Total) {
		$cpuShare = 1 - ($Run.MachineTimes.Idle - $timesBefore.Idle) / ($Run.MachineTimes.Total - $timesBefore.Total)
		foreach ($job in $running) {
			$job.Samples++
			$job.CpuSum += 100 * $cpuShare
			$job.OthersSum += 100 * [Math]::Max(0.0, $cpuShare - $encodeShare)
		}
		$Run.Load = @{ cpuPercent = [Math]::Round(100 * $cpuShare); encodePercent = [Math]::Round(100 * $encodeShare) }
	}
	$isWholeSample = @($running | Where-Object { $_.StartedAt -gt $sampledBefore }).Count -eq 0
	if ($running.Count -gt 0 -and $isWholeSample) { Set-EncodeLimit $running.Count $cpuShare $encodeShare }
}

function Set-EncodeLimit([int]$Running, [double]$CpuShare, [double]$EncodeShare) {
	$limit = $Run.EncodeLimit
	if ($Running -ge $EncodesOnRoomyCpu) {
		if ($CpuShare - $EncodeShare -ge 1 - $RoomyCpuShare) { $limit = 1 }
	} elseif ($CpuShare -lt $RoomyCpuShare) {
		$limit = $EncodesOnRoomyCpu
	} else {
		$limit = 1
	}
	if ($limit -eq $Run.EncodeLimit) { return }
	$Run.EncodeLimit = $limit
	Write-Entry "the CPU is $([Math]::Round(100 * $CpuShare))% busy; encoding at most $limit video(s) at once"
}

function Step-Encodes {
	foreach ($job in @(Get-RunningJob)) {
		if ($Run.Gone) {
			Stop-Child $job.Child
			$job.Child = $null
		} elseif ($job.Child.Process.HasExited) {
			Complete-Encode $job
		} else {
			Read-Progress $job
			Show-Progress $job
		}
	}
	Measure-Load
	$running = @(Get-RunningJob).Count
	if ($running -eq 0) { Stop-Pause }
	if ($Run.Gone -or $Run.Paused -or $running -ge $Run.EncodeLimit) { return }
	$next = $Run.Jobs | Where-Object {
		$_.Index -ge $Run.Current -and -not $_.Encoded -and $null -eq $_.Child -and $_.Problem -eq '' -and $null -ne $_.Download -and $_.Download.Done -and $_.Download.Succeeded
	} | Select-Object -First 1
	if ($null -eq $next -or ($Run.Stop -and $next.Index -ne $Run.Current)) { return }
	Start-Encode $next
}

function Send-Part($Video, [string]$File, [long]$Offset, [string]$Sum, [string]$Output) {
	$part = "$($Video.id).part"
	$source = [IO.File]::OpenRead($File)
	try {
		$total = $source.Length
		$buffer = New-Object byte[] ([Math]::Min($PartBytes, $total - $Offset))
		[void]$source.Seek($Offset, 'Begin')
		$filled = 0
		while ($filled -lt $buffer.Length) {
			$read = $source.Read($buffer, $filled, $buffer.Length - $filled)
			if ($read -eq 0) { throw "$File ended early" }
			$filled += $read
		}
	} finally { $source.Dispose() }
	[IO.File]::WriteAllBytes((Join-Path $Run.ClaimDir $part), $buffer)
	return Invoke-Api 'PUT' "/api/compression/claims/$($Run.Claim.claimId)/videos/$($Video.id)/result" $Output @(
		'-H', "X-Content-SHA256: $Sum", '-H', "X-Upload-Offset: $Offset", '-H', "X-Upload-Length: $total", '-H', 'Content-Type: application/octet-stream', '-T', $part
	) $Run.ClaimDir
}

function Wait-Seconds([int]$Seconds) {
	$until = [DateTime]::UtcNow.AddSeconds($Seconds)
	while ([DateTime]::UtcNow -lt $until) { Step }
}

# Send-Video sends an encode back and says what the server made of it. It gives false, keeping the encode for a later
# claim of the same video, if the server never answered or gave the video to another machine.
function Send-Video([int]$Index) {
	$video = $Run.Claim.videos[$Index]
	$job = $Run.Jobs[$Index]
	$file = Get-EncodedPath $video
	$result = "$($video.id).result.json"
	$resultFile = Join-Path $Run.ClaimDir $result
	$size = Get-FileSize $file
	$Run.Jobs[$Index].State = 'uploading'
	$Run.Jobs[$Index].Seconds = 0.0
	$Run.Activity = 'sending'
	Set-Row $Index 'sending' "sending $(Format-Size $size), then the server checks it"
	$sum = (Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash.ToLowerInvariant()
	$started = [DateTime]::UtcNow
	$awaySince = $started
	$offset = [long]0
	$failures = 0
	$unreachable = 0
	while ($failures -lt $UploadAttempts) {
		$status = Send-Part $video $file $offset $sum $result
		if ($unreachable -gt 0 -and $status -ge 200 -and $status -lt 500) {
			Write-Result $video "the server answers again after $(Format-Duration ([DateTime]::UtcNow - $awaySince).TotalSeconds)" 'retry'
		}
		if ($status -eq 202) {
			$offset += $PartBytes
			$failures = 0
			$unreachable = 0
		} elseif ($status -eq 200) {
			$answer = Read-Json $resultFile
			$sendSeconds = ([DateTime]::UtcNow - $started).TotalSeconds
			$took = Get-JobSeconds $job
			if ($answer.outcome -eq 'compressed') {
				$Run.Before += $video.sizeBytes
				$Run.After += $size
				Add-Outcome $job 'Compressed'
				$sizes = "$(Format-Size $video.sizeBytes) -> $(Format-Size $size)"
				$change = Format-Change $video.sizeBytes $size
				Write-Result $video "$sizes ($change) $([char]0x00B7) $(Format-Duration $took)" 'done'
				Write-Timings $job $sendSeconds $answer.checkSeconds
				Set-Row $Index 'done' "$sizes  $change  $(Format-Clock $took)"
			} elseif ($answer.outcome -eq 'notWorthIt') {
				Add-Outcome $job 'Kept'
				Write-Result $video "kept the original: $($answer.reason) $([char]0x00B7) $(Format-Duration $took)" 'kept'
				Write-Timings $job $sendSeconds $answer.checkSeconds
				Set-Row $Index 'kept' 'original kept, it is already small'
			} else {
				Set-Failed $job "the server refused the encode and will encode it itself: $($answer.reason)" 'left to the server'
			}
			Remove-Item -LiteralPath $file -Force -ErrorAction SilentlyContinue
			return $true
		} elseif ($status -eq 400) {
			$offset = [long]0
			$failures++
			$unreachable = 0
			Write-Result $video "upload damaged on the way, try $failures of ${UploadAttempts}: $(Get-Problem $resultFile)" 'retry'
		} elseif ($status -lt 200 -or $status -ge 500) {
			# A proxy gives up on a long check with a 5xx; asking again then gets the answer once the check is done.
			$unreachable++
			if ($unreachable -eq 1) { $awaySince = [DateTime]::UtcNow }
			if ($Run.Gone -or $unreachable -ge $UnreachableAttempts) { return $false }
			Write-Result $video "no answer from the server ($status), try $unreachable of $UnreachableAttempts; sending the last part again in 10 s" 'retry'
			Set-Row $Index 'sending' "no answer, try $unreachable of $UnreachableAttempts"
			Wait-Seconds 10
		} else {
			$reason = "the server answered ${status}: $(Get-Problem $resultFile)"
			if ($status -eq 401 -or $status -eq 409) {
				Write-Result $video $reason 'problem'
				# The machine may be let in again and get this video again.
				if ($status -eq 401) { $Run.Gone = $true }
				return $false
			}
			Set-Failed $job "$reason; left to the server" "the server answered $status"
			Remove-Item -LiteralPath $file -Force -ErrorAction SilentlyContinue
			return $true
		}
	}
	return $false
}

function Send-Failure([int]$Index, [string]$Reason, [string[]]$Details) {
	$video = $Run.Claim.videos[$Index]
	if ($Reason.Length -gt 300) { $Reason = $Reason.Substring(0, 300) }
	[IO.File]::WriteAllText((Join-Path $Run.ClaimDir 'failure.json'), (@{ reason = $Reason } | ConvertTo-Json -Compress), $Utf8)
	[void](Invoke-Api 'POST' "/api/compression/claims/$($Run.Claim.claimId)/videos/$($video.id)/failure" 'answer.json' @('-H', 'Content-Type: application/json', '--data-binary', '@failure.json') $Run.ClaimDir)
	Set-Failed $Run.Jobs[$Index] "$($Reason.Split(':')[0]); left to the server" "$($Reason.Split(':')[0]), left to the server"
	foreach ($line in $Details) { Write-Entry "    | $line" 'problem' }
}

function Stop-Children {
	foreach ($child in @($Run.Children)) { Stop-Child $child }
	$Run.Heartbeat = $null
	$Run.Jobs = @()
	Stop-Pause
}

function Remove-Claim {
	if ($null -eq $Run.Claim) { return }
	$Run.Claim = $null
	Remove-Item -LiteralPath $Run.ClaimDir -Recurse -Force -ErrorAction SilentlyContinue
}

# Close-Claim gives back whatever was not done.
function Close-Claim {
	Stop-Children
	$child = Start-Curl 'DELETE' "/api/compression/claims/$($Run.Claim.claimId)" 'answer.json' @('--max-time', '15') $Run.ClaimDir
	[void](Complete-Curl $child)
	Remove-Claim
}

# Close-Session ends this machine's access, which gives its videos back. It must not call Step, since it runs while quitting.
function Close-Session {
	Stop-Children
	if ($Run.SessionOpen) {
		$Run.SessionOpen = $false
		$child = Start-Curl 'DELETE' '/api/compression/session' "session-$PID.json" @('--max-time', '15') $WorkDir
		[void](Complete-Curl $child)
	}
	Remove-Claim
}

function Complete-Job($Job) {
	$video = $Job.Video
	Write-Title $Job
	if (-not $Job.Encoded -and ($null -eq $Job.Download -or -not $Job.Download.Done)) {
		$Run.Activity = 'downloading'
		$Job.State = 'downloading'
	}
	while (-not $Run.Gone -and ($null -eq $Job.Download -or -not $Job.Download.Done)) { Step }
	if ($Run.Gone) { return }
	if (-not $Job.Download.Succeeded) {
		Send-Failure $Job.Index "download failed: $($Job.Download.Error)" @($Job.Download.Error)
		return
	}
	if ($Job.Encoded -and $Job.StartedAt -eq [DateTime]::MinValue) {
		Write-Result $video 'already encoded by an earlier run; sending it'
		$Job.StartedAt = [DateTime]::UtcNow
		$Job.PausedBefore = Get-PausedSeconds
	}
	$Run.Activity = 'encoding'
	while (-not $Run.Gone -and -not $Job.Encoded -and $Job.Problem -eq '') { Step }
	if ($Run.Gone) { return }
	if ($Job.Problem -ne '') {
		Send-Failure $Job.Index $Job.Problem $Job.Details
		return
	}
	if (-not (Send-Video $Job.Index)) {
		Set-Failed $Job 'could not send the encode; it is kept in case this machine gets the video again' 'not sent, kept for later'
	}
	Remove-Item -Path (Join-Path $Run.ClaimDir "$($video.id).*") -Force -ErrorAction SilentlyContinue
}

function Write-ChapterTotals($Tallies) {
	$compressed = $Run.Compressed - $Tallies.Compressed
	$kept = $Run.Kept - $Tallies.Kept
	$failed = $Run.Failed - $Tallies.Failed
	$handled = $compressed + $kept + $failed
	if ($handled -eq 0) { return }
	$parts = @("$($Run.Claim.videos[0].chapter): $handled of $($Run.Rows.Count) videos", "$compressed compressed", "$kept kept", "$failed failed")
	$before = $Run.Before - $Tallies.Before
	$after = $Run.After - $Tallies.After
	if ($before -gt 0) { $parts += "$(Format-Size $before) -> $(Format-Size $after) ($(Format-Change $before $after))" }
	$parts += Format-Duration ($Run.WorkedSeconds - $Tallies.WorkedSeconds)
	Write-Entry ($parts -join " $([char]0x00B7) ")
}

function Invoke-Claim($Claim) {
	$Run.Claim = $Claim
	$Run.ClaimDir = Join-Path $WorkDir $Claim.claimId
	[void][IO.Directory]::CreateDirectory($Run.ClaimDir)
	$Run.Gone = $false
	$Run.HeartbeatAt = [DateTime]::UtcNow.AddSeconds($Claim.heartbeatSeconds)
	$Run.CountedAt = [DateTime]::UtcNow
	$Run.PausedBefore = Get-PausedSeconds
	$tallies = @{ Compressed = $Run.Compressed; Kept = $Run.Kept; Failed = $Run.Failed; Before = $Run.Before; After = $Run.After; WorkedSeconds = $Run.WorkedSeconds }
	$count = $Claim.videos.Count
	$Run.Current = 0
	$Run.Rows = @($Claim.videos | ForEach-Object { @{ Title = [string]$_.lectureTitle; State = 'waiting'; Percent = 0; Detail = "$(Format-Size $_.sizeBytes)  $(Format-Clock $_.durationSeconds)" } })
	Write-Entry "claimed $count video(s) of $($Claim.videos[0].chapter)"
	$Run.Jobs = @(for ($index = 0; $index -lt $count; $index++) { New-Job $index })
	foreach ($job in $Run.Jobs) {
		$Run.Current = $job.Index
		Complete-Job $job
		$job.State = ''
		if ($Run.Gone) {
			Write-Entry 'the server took these videos back; asking for new work'
			break
		}
		$started = @($Run.Jobs | Where-Object { $_.Index -gt $job.Index -and $_.StartedAt -ne [DateTime]::MinValue })
		if ($Run.Stop -and $started.Count -eq 0) {
			Write-Entry 'stopping, as asked'
			break
		}
	}
	Write-ChapterTotals $tallies
	Close-Claim
}

function Wait-Idle {
	$Run.Activity = 'idle'
	$Run.IdleUntil = [DateTime]::UtcNow.AddSeconds($IdleSeconds)
	while ([DateTime]::UtcNow -lt $Run.IdleUntil -and -not $Run.Stop) { Step }
}

function Test-WholeScript([string]$Text) {
	if (-not $Text.TrimEnd().EndsWith('exit $exitCode') -or -not $Text.Contains("`$Server = '$Server'")) { return $false }
	$problems = $null
	[void][Management.Automation.Language.Parser]::ParseInput($Text, [ref]$null, [ref]$problems)
	return $problems.Count -eq 0
}

function Save-Run {
	Write-Entry 'switching to a newer script'
	$saved = @{
		compressed = $Run.Compressed; kept = $Run.Kept; failed = $Run.Failed; before = $Run.Before; after = $Run.After
		workedSeconds = $Run.WorkedSeconds; finishedLength = $Run.FinishedLength; startedTicks = $Run.Started.Ticks
		logFile = $LogFile; log = @($Run.Log | Select-Object -Last $LogLinesCarried)
	}
	[IO.File]::WriteAllText("$UpdateFile.json", ($saved | ConvertTo-Json -Depth 4 -Compress), $Utf8)
}

function Restore-Run {
	if ($UpdateFile -eq '' -or -not [IO.File]::Exists("$UpdateFile.json")) { return }
	$saved = Read-Json "$UpdateFile.json"
	Remove-Item -LiteralPath "$UpdateFile.json" -Force -ErrorAction SilentlyContinue
	$Run.IsResumed = $true
	if ($null -eq $saved) { return }
	$Run.Compressed = [int]$saved.compressed
	$Run.Kept = [int]$saved.kept
	$Run.Failed = [int]$saved.failed
	$Run.Before = [long]$saved.before
	$Run.After = [long]$saved.after
	$Run.WorkedSeconds = [double]$saved.workedSeconds
	$Run.FinishedLength = [double]$saved.finishedLength
	if ($saved.startedTicks) { $Run.Started = New-Object DateTime ([long]$saved.startedTicks), ([DateTimeKind]::Utc) }
	foreach ($line in @($saved.log)) { if ($null -ne $line) { [void]$Run.Log.Add($line) } }
	if ($saved.logFile -and [IO.File]::Exists($saved.logFile)) { $Run.LogFile = [string]$saved.logFile }
}

function Save-Update([string]$Path) {
	$text = ''
	if ([IO.File]::Exists($Path)) { $text = [IO.File]::ReadAllText($Path, $Utf8) }
	if (-not (Test-WholeScript $text)) { throw 'the newer script did not arrive whole' }
	if ($text -notmatch "(?m)^\`$ScriptVersion = '([0-9a-f]+)'" -or $Matches[1] -eq $ScriptVersion) { return $false }
	Save-Run
	Move-Item -LiteralPath $Path -Destination $UpdateFile -Force
	return $true
}

function Get-Update {
	if ($UpdateFile -eq '') { return $false }
	$download = "update-$PID.ps1"
	$status = Invoke-Api 'GET' '/api/compression/worker.ps1' $download @('--max-time', '60', '-H', "If-None-Match: `"$ScriptVersion`"") $WorkDir
	if ($status -ne 200 -or $Run.Stop) { return $false }
	try { return Save-Update (Join-Path $WorkDir $download) } catch {
		if (-not $Run.HasBrokenUpdate) { Write-Entry "! $_; carrying on with this one" 'retry' }
		$Run.HasBrokenUpdate = $true
		return $false
	}
}

# Invoke-Work claims and encodes until there is nothing left or it is stopped.
function Invoke-Work {
	$request = @{}
	if ($MaxVideos -gt 0) { $request.maxVideos = $MaxVideos }
	$requestFile = "request-$PID.json"
	$answerFile = Join-Path $WorkDir "claim-$PID.json"
	[IO.File]::WriteAllText((Join-Path $WorkDir $requestFile), ($request | ConvertTo-Json -Compress), $Utf8)
	Write-Entry "helping $Server as $($Run.Name); Ctrl+C to stop"
	$isFirst = $true
	while (-not $Run.Stop) {
		if (-not $isFirst -and (Get-Update)) {
			$Run.IsUpdating = $true
			$Run.SessionOpen = $false
			return
		}
		$isFirst = $false
		if ($Run.Stop) { return }
		$status = Invoke-Api 'POST' '/api/compression/claims' "claim-$PID.json" @('-H', 'Content-Type: application/json', '--data-binary', "@$requestFile") $WorkDir
		if ($null -ne $Run.AwaySince -and $status -ne 0) {
			Write-Entry "! reached $Server again after $(Format-Duration ([DateTime]::UtcNow - $Run.AwaySince).TotalSeconds)" 'retry'
			$Run.AwaySince = $null
		}
		switch ($status) {
			200 {
				$claim = Read-Json $answerFile
				if ($null -ne $claim -and $claim.claimId -match '^[A-Za-z0-9_-]+$' -and @($claim.videos).Count -gt 0) { Invoke-Claim $claim } else {
					Write-Entry "! could not read the server's claim; asking again in $IdleSeconds s" 'retry'
					Wait-Idle
				}
			}
			204 {
				if ($Once) {
					Write-Entry "nothing left to compress; $($Run.Compressed) video(s) compressed here"
					return
				}
				Write-Entry "nothing to compress; asking again in $IdleSeconds s"
				Wait-Idle
			}
			401 {
				$Run.SessionOpen = $false
				throw "this machine's access has ended; run the command again"
			}
			{ $_ -eq 302 -or $_ -eq 403 } { throw "$Server asks for a login before it takes help; its proxy must let /api/compression/claims through" }
			404 { throw "the server does not take help: $(Get-Problem $answerFile)" }
			0 {
				if ($null -eq $Run.AwaySince) { $Run.AwaySince = [DateTime]::UtcNow }
				Write-Entry "! cannot reach $Server for $(Format-Duration ([DateTime]::UtcNow - $Run.AwaySince).TotalSeconds); trying again in $IdleSeconds s" 'retry'
				Wait-Idle
			}
			default {
				Write-Entry "! the server answered ${status}: $(Get-Problem $answerFile); trying again in $IdleSeconds s" 'retry'
				Wait-Idle
			}
		}
	}
}

# --- The full screen. Only characters every Windows console font has.

$Escape = [string][char]27
$Style = @{ Bold = "$Escape[1m"; Dim = "$Escape[90m"; Good = "$Escape[32m"; Warn = "$Escape[33m"; Bad = "$Escape[31m"; Accent = "$Escape[96m"; Sending = "$Escape[95m"; Plain = "$Escape[0m" }
$Rainbow = 196, 202, 208, 214, 220, 226, 190, 154, 118, 82, 46, 48, 50, 51, 45, 39, 33, 63, 99, 135, 171, 201, 200, 199, 198, 197
$Marks = @{
	done = [char]0x221A; kept = [char]0x2013; failed = 'x'; waiting = [char]0x00B7; downloading = [char]0x2193; sending = [char]0x2191; encoding = [char]0x25BA
}
$LogStyles = @{ note = 'Dim'; title = 'Bold'; done = 'Good'; kept = 'Dim'; problem = 'Bad'; retry = 'Warn' }
$RowStyles = @{ done = 'Good'; kept = 'Dim'; failed = 'Bad'; waiting = 'Dim'; downloading = 'Accent'; sending = 'Sending'; encoding = 'Bold' }

function Get-Cut([string]$Text, [int]$Width) {
	if ($Text.Length -le $Width) { return $Text }
	return $Text.Substring(0, [Math]::Max(0, $Width))
}

# Get-Rainbow gives each character a color; the colors move one step each time the screen is drawn.
function Get-Rainbow([string]$Text) {
	if ($env:NO_COLOR) { return $Text }
	$painted = New-Object Text.StringBuilder
	for ($position = 0; $position -lt $Text.Length; $position++) {
		$color = $Rainbow[($position + $Rainbow.Count - $Run.Tick % $Rainbow.Count) % $Rainbow.Count]
		[void]$painted.Append("$Escape[38;5;${color}m").Append($Text[$position])
	}
	return $painted.Append($Style.Plain).ToString()
}

function Get-StatusLine {
	$elapsed = ([DateTime]::UtcNow - $Run.Started).ToString('h\:mm\:ss')
	$spinner = '|/-\'[$Run.Tick % 4]
	switch ($Run.Activity) {
		'encoding' { if ($Run.Paused) { return "$($Style.Warn)  = Paused  $elapsed" } else { return "$($Style.Good)  $spinner Encoding  $elapsed" } }
		'sending' { return "$($Style.Sending)  $spinner Sending  $elapsed" }
		'downloading' { return "$($Style.Accent)  $spinner Downloading  $elapsed" }
		'idle' {
			$left = [Math]::Max(0, [int]($Run.IdleUntil - [DateTime]::UtcNow).TotalSeconds)
			return "$($Style.Dim)  o Waiting for work, asking again in ${left}s  $elapsed"
		}
		default { return "$($Style.Dim)  o Connecting  $elapsed" }
	}
}

# Get-VideoLines shows the claim's videos, or those around the current one when the window is short.
function Get-VideoLines([int]$Width, [int]$Height) {
	$rows = [Math]::Max(1, $Height - 18)
	$first = [Math]::Max(0, [Math]::Min($Run.Current - [Math]::Floor($rows / 2), $Run.Rows.Count - $rows))
	$last = [Math]::Min($Run.Rows.Count, $first + $rows)
	for ($index = $first; $index -lt $last; $index++) {
		$row = $Run.Rows[$index]
		$room = [Math]::Max(8, [Math]::Min(48, $Width - $row.Detail.Length - 9))
		$title = $row.Title
		if ($title.Length -gt $room) { $title = $title.Substring(0, $room - 2) + '..' }
		$Style[$RowStyles[$row.State]] + (Get-Cut "    $($Marks[$row.State]) $($title.PadRight($room))  $($row.Detail)" $Width)
		if ($row.State -eq 'encoding') {
			$bar = [Math]::Max(1, [Math]::Min(50, $Width - 10))
			$full = [int][Math]::Floor($bar * $row.Percent / 100)
			'      ' + (Get-Rainbow ([string][char]0x2588 * $full)) + $Style.Dim + ([string][char]0x2591 * ($bar - $full))
		}
	}
}

function Get-LogLines([int]$Width, [int]$Height) {
	$rows = [Math]::Max(1, $Height - 8)
	$shown = $Run.Log
	if ($Run.ProblemsOnly) { $shown = @($Run.Log | Where-Object { Test-Shown $_.Kind }) }
	$Run.LogOffset = [Math]::Max(0, [Math]::Min($Run.LogOffset, $shown.Count - $rows))
	if ($shown.Count -eq 0) { $Style.Dim + '  No problems in this run' }
	$first = [Math]::Max(0, $shown.Count - $rows - $Run.LogOffset)
	for ($index = $first; $index -lt [Math]::Min($shown.Count, $first + $rows); $index++) {
		$Style[$LogStyles[$shown[$index].Kind]] + (Get-Cut "  $($shown[$index].Text)" $Width)
	}
	if ($Run.LogOffset -gt 0) { $Style.Dim + "  $([char]0x2193) $($Run.LogOffset) newer lines" } else { '' }
	$problemsKey = 'problems only'
	if ($Run.ProblemsOnly) { $problemsKey = 'everything' }
	Get-Cut "  [$([char]0x2191)$([char]0x2193)] scroll  [e] $problemsKey  [l] back  [q] quit" $Width
}

function Get-TimeLeft {
	$left = 0.0
	$speed = 0.0
	foreach ($job in @($Run.Jobs | Where-Object { $_.Index -ge $Run.Current })) {
		if ($job.Encoded -or $job.Problem -ne '') { continue }
		$left += [Math]::Max(0.0, $job.Video.durationSeconds - $job.Seconds)
		if ($null -ne $job.Child) { $speed += $job.Speed }
	}
	if ($Run.FinishedLength -gt 0 -and $Run.WorkedSeconds -gt 0) { $speed = $Run.FinishedLength / $Run.WorkedSeconds }
	if ($speed -le 0) { return '' }
	$minutes = [int][Math]::Round($left / $speed / 60)
	$separator = " $([char]0x00B7) "
	if ($minutes -lt 1) { return "${separator}under a minute left" }
	if ($minutes -lt 60) { return "$separator~$minutes min left" }
	return "$separator~$([Math]::Floor($minutes / 60)) h $($minutes % 60) min left"
}

function Show-Screen {
	$Run.DrawnAt = [DateTime]::UtcNow
	if (-not $Run.Paused) { $Run.Tick++ }
	$width = [Math]::Max(20, [Console]::WindowWidth - 1)
	$height = [Math]::Max(10, [Console]::WindowHeight)
	$lines = @('', ($Style.Bold + (Get-Rainbow (Get-Cut "  $([char]0x2666) Udemy Studio $([char]0x00B7) helping with compression $([char]0x2666)" $width))), ($Style.Dim + (Get-Cut "  $($Run.Name) -> $($Server -replace '^https?://')" $width)))
	$machine = $Run.Machine
	if ($null -ne $Run.Load) { $machine += " $([char]0x00B7) $(Format-Load $Run.Load.cpuPercent ($Run.Load.cpuPercent - $Run.Load.encodePercent))" }
	$lines += @(($Style.Dim + (Get-Cut "  $machine" $width)), '')
	if ($Run.ShowLog) {
		$lines += @(Get-LogLines $width $height)
	} else {
		$lines += @((Get-StatusLine), '')
		if ($null -ne $Run.Claim) {
			$lines += $Style.Bold + $Style.Accent + (Get-Cut "  $($Run.Claim.videos[0].chapter)  ($($Run.Current + 1)/$($Run.Rows.Count))$(Get-TimeLeft)" $width)
			$lines += @(Get-VideoLines $width $height) + ''
		}
		if ($Run.Compressed -eq 0) { $lines += $Style.Dim + '  Nothing compressed yet in this run' } else { $lines += Get-Rainbow (Get-Cut "  $([char]0x2665) $(Get-Totals)" $width) }
		if ($Run.Compressed + $Run.Kept + $Run.Failed -gt 0) { $lines += $Style.Dim + (Get-Cut "    $(Get-Tally)" $width) }
		$notice = $Run.Notice
		if ($Run.Stop) { $notice = 'Stopping once the running videos are sent.' }
		$pauseKey = 'pause'
		if ($Run.Paused) { $pauseKey = 'resume' }
		$stopKey = 'stop after the running videos'
		if ($Run.Stop) { $stopKey = 'keep going' }
		$lines += @('', ($Style.Warn + (Get-Cut "  $notice" $width)), (Get-Cut "  [p] $pauseKey  [s] $stopKey  [l] log  [q] quit now" $width))
	}
	$ending = "$($Style.Plain)$Escape[K"
	# The last line gets no newline, which would scroll a window that is exactly full.
	[Console]::Write("$Escape[H" + ((@($lines | Select-Object -First $height)) -join "$ending`r`n") + "$ending$Escape[J")
}

function Get-Totals {
	return "$($Run.Compressed) compressed, $(Format-Size $Run.Before) -> $(Format-Size $Run.After), saved $(Format-Size ($Run.Before - $Run.After)) ($(Format-Change $Run.Before $Run.After))"
}

function Get-Tally {
	$dot = [char]0x00B7
	$perHour = [Math]::Floor(3600 * ($Run.Compressed + $Run.Kept) / [Math]::Max(1.0, $Run.WorkedSeconds))
	return "$($Run.Kept) kept $dot $($Run.Failed) failed $dot $perHour videos/hour"
}

function Move-Log([int]$Lines) {
	if ($Run.ShowLog) { $Run.LogOffset = [Math]::Max(0, $Run.LogOffset + $Lines) }
}

function Read-Keys {
	while ([Console]::KeyAvailable) {
		$key = [Console]::ReadKey($true)
		$isInterrupt = $key.Key -eq 'C' -and ($key.Modifiers -band [ConsoleModifiers]::Control)
		if ($isInterrupt -or ($Run.Screen -and $key.KeyChar -eq 'q')) { throw $Quitting }
		if (-not $Run.Screen) { continue }
		switch ([string]$key.Key) {
			'UpArrow' { Move-Log $ScrollLines }
			'DownArrow' { Move-Log (-$ScrollLines) }
			'PageUp' { Move-Log ([Console]::WindowHeight - 8) }
			'PageDown' { Move-Log (8 - [Console]::WindowHeight) }
		}
		switch ([string]$key.KeyChar) {
			'p' { Switch-Pause }
			's' { if ($Run.Activity -eq 'idle') { throw $Quitting } else { $Run.Stop = -not $Run.Stop } }
			'l' {
				$Run.ShowLog = -not $Run.ShowLog
				$Run.LogOffset = 0
			}
			'e' {
				$Run.ProblemsOnly = -not $Run.ProblemsOnly
				$Run.LogOffset = 0
			}
		}
	}
}

function Switch-Pause {
	$running = @(Get-RunningJob | Where-Object { -not $_.Child.Process.HasExited })
	if ($running.Count -eq 0) {
		$Run.Notice = 'Only an encode can be paused; wait until one runs.'
		return
	}
	try {
		$changed = 0
		foreach ($job in $running) {
			$handle = $job.Child.Process.Handle
			if ($Run.Paused) { $result = [UdemyStudio.Native]::NtResumeProcess($handle) } else { $result = [UdemyStudio.Native]::NtSuspendProcess($handle) }
			if ($result -eq 0) { $changed++ }
		}
		if ($changed -eq 0) { throw "Windows answered $result" }
		$Run.Notice = ''
		if ($Run.Paused) {
			Stop-Pause
			return
		}
		$Run.Paused = $true
		$Run.PausedAt = [DateTime]::UtcNow
		Write-Entry 'paused'
		$Run.Notice = 'Paused. This machine keeps its videos; resume or quit when you are done.'
	} catch { $Run.Notice = 'This machine cannot pause an encode.' }
}

# --- Getting ready

function Open-Session {
	$answerFile = Join-Path $WorkDir "session-$PID.json"
	$attempt = 0
	do {
		if ($attempt -gt 0) { Wait-Seconds 10 }
		$attempt++
		$status = Invoke-Api 'GET' '/api/compression/session' "session-$PID.json" @('--max-time', '20') $WorkDir
	} while ($Run.IsResumed -and ($status -lt 200 -or $status -ge 500) -and $attempt -lt $ResumedSessionAttempts)
	$answer = Read-Json $answerFile
	Remove-Item -LiteralPath $answerFile -Force -ErrorAction SilentlyContinue
	if ($status -eq 0) { throw "cannot reach $Server. If that is a Tailscale address, is Tailscale running on this machine?" }
	if ($status -eq 401 -or ($status -eq 200 -and $answer.state -ne 'approved')) { throw 'this run was not approved or its access has ended; run the command again' }
	if ($status -ne 200) { throw "the server answered ${status}: $($answer.detail)" }
	$Run.Name = [string]$answer.machineName
	$Run.SessionOpen = $true
	if ('UdemyStudio.Native' -as [type]) { [UdemyStudio.Native]::EndSessionOnClose("$Server/api/compression/session", $Run.Token) }
}

function Find-Program([string]$Program) {
	$found = Get-Command $Program -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
	if ($null -eq $found) { return '' }
	return $found.Source
}

function Find-Curl {
	$program = 'curl'
	if ($OnWindows) { $program = 'curl.exe' }
	$Run.Curl = Find-Program $program
	if ($Run.Curl -eq '') { throw 'this needs curl, which Windows 10 (since 2018) and Windows 11 come with' }
}

function Test-Encoder([string]$Program) {
	$child = Start-Child $Program @('-hide_banner', '-encoders') $WorkDir
	$encoders = $child.Process.StandardOutput.ReadToEnd()
	Remove-Child $child
	return $encoders -match 'libx265'
}

function Find-Ffmpeg {
	if ($OnWindows) {
		# A window opened before ffmpeg was installed does not know where it is.
		$env:Path = (@($env:Path, [Environment]::GetEnvironmentVariable('Path', 'Machine'), [Environment]::GetEnvironmentVariable('Path', 'User')) | Where-Object { $_ }) -join ';'
		$installed = Find-Program 'ffmpeg.exe'
	} else {
		$installed = Find-Program 'ffmpeg'
	}
	if ($installed -ne '' -and (Test-Encoder $installed)) {
		$Run.Ffmpeg = $installed
	} elseif ($OnWindows) {
		$Run.Ffmpeg = Get-OwnFfmpeg
	} else {
		throw 'this needs an ffmpeg with libx265'
	}
	Write-Entry "encoding with $($Run.Ffmpeg)"
}

# Get-OwnFfmpeg gives the ffmpeg this script keeps in its own folder, downloading it the first time.
function Get-OwnFfmpeg {
	$program = Join-Path $WorkDir "ffmpeg-$FfmpegVersion.exe"
	if (Test-Path -LiteralPath $program) { return $program }
	$archive = "ffmpeg-$PID.zip"
	$archivePath = Join-Path $WorkDir $archive
	$unpacked = Join-Path $WorkDir "ffmpeg-$PID.exe"
	try {
		Write-Entry "this machine has no ffmpeg that can encode H.265; downloading ffmpeg $FfmpegVersion, only for this script"
		Save-Ffmpeg $archive $archivePath
		if ((Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash -ne $FfmpegSha256) { throw 'the ffmpeg that was downloaded is not the expected one; run this again' }
		Expand-Ffmpeg $archivePath $unpacked
		if (-not (Test-Encoder $unpacked)) { throw 'the ffmpeg that was downloaded does not run on this machine' }
		Move-Item -LiteralPath $unpacked -Destination $program -Force
	} finally {
		Remove-Item -LiteralPath $archivePath, $unpacked -Force -ErrorAction SilentlyContinue
	}
	return $program
}

function Save-Ffmpeg([string]$Archive, [string]$ArchivePath) {
	$child = Start-Child $Run.Curl @('-fsSL', '--proto', '=https', '--connect-timeout', '20', '--retry', '3', '-o', $Archive, $FfmpegUrl) $WorkDir
	$isShown = -not [Console]::IsOutputRedirected
	try {
		while (-not $child.Process.WaitForExit(500)) {
			$file = New-Object IO.FileInfo $ArchivePath
			if ($isShown -and $file.Exists) { [Console]::Write("`r         " + (Format-Size $file.Length) + '   ') }
		}
		if ($isShown) { [Console]::Write("`r" + (' ' * 24) + "`r") }
		if ($child.Process.ExitCode -ne 0) { throw "could not download ffmpeg: $(Get-LastLine $child.Errors.Result)" }
	} finally { Stop-Child $child }
}

function Expand-Ffmpeg([string]$ArchivePath, [string]$Program) {
	Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem
	$zip = [IO.Compression.ZipFile]::OpenRead($ArchivePath)
	try {
		$entry = $zip.Entries | Where-Object { $_.FullName -like '*/bin/ffmpeg.exe' } | Select-Object -First 1
		if ($null -eq $entry) { throw 'the ffmpeg download holds no ffmpeg.exe' }
		[IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $Program, $true)
	} finally { $zip.Dispose() }
}

function Get-Machine {
	$cores = "$([Environment]::ProcessorCount) cores"
	try { $cpu = [string](Get-ItemProperty -LiteralPath 'HKLM:\HARDWARE\DESCRIPTION\System\CentralProcessor\0' -Name ProcessorNameString).ProcessorNameString } catch { return $cores }
	return "$($cpu.Trim()) $([char]0x00B7) $cores"
}

function Remove-OldLogs {
	Get-ChildItem -LiteralPath $LogDir -File | Where-Object { $_.Name -match '^\d{4}-\d\d-\d\d-\d{6}-\d+\.log$' } | Sort-Object Name -Descending | Select-Object -Skip $LogFilesKept | Remove-Item -Force -ErrorAction SilentlyContinue
}

# Remove-Leftovers clears what an earlier run that was killed left behind; only names this script makes.
function Remove-Leftovers {
	$now = [DateTime]::Now
	Get-ChildItem -LiteralPath $WorkDir -Directory | Where-Object { $_.Name -cmatch '^[A-Z2-7]{26}$' -and $_.LastWriteTime -lt $now.AddDays(-1) } | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue
	Get-ChildItem -LiteralPath $WorkDir -File | Where-Object { $_.Name -match '^((claim|request|session)-\d+\.json|update-\d+\.ps1|ffmpeg-\d+\.(zip|exe))$' -and $_.LastWriteTime -lt $now.AddDays(-1) } | Remove-Item -Force -ErrorAction SilentlyContinue
	Get-ChildItem -LiteralPath (Join-Path $WorkDir 'unsent') -File -Filter '*.mp4' | Where-Object { $_.LastWriteTime -lt $now.AddDays(-7) } | Remove-Item -Force -ErrorAction SilentlyContinue
}

function Add-Native {
	if (-not $OnWindows -or ('UdemyStudio.Native' -as [type])) { return }
	try {
		Add-Type -IgnoreWarnings -WarningAction SilentlyContinue -Namespace UdemyStudio -Name Native -MemberDefinition @'
[DllImport("kernel32.dll")] public static extern uint SetThreadExecutionState(uint flags);
[DllImport("kernel32.dll")] public static extern bool GetSystemTimes(out long idle, out long kernel, out long user);
[DllImport("kernel32.dll")] public static extern IntPtr GetStdHandle(int handle);
[DllImport("kernel32.dll")] public static extern bool GetConsoleMode(IntPtr console, out uint mode);
[DllImport("kernel32.dll")] public static extern bool SetConsoleMode(IntPtr console, uint mode);
[DllImport("ntdll.dll")] public static extern int NtSuspendProcess(IntPtr process);
[DllImport("ntdll.dll")] public static extern int NtResumeProcess(IntPtr process);
struct PowerThrottling { public uint Version; public uint ControlMask; public uint StateMask; }
[DllImport("kernel32.dll")] static extern bool SetProcessInformation(IntPtr process, int informationClass, ref PowerThrottling information, int size);
const int ProcessPowerThrottling = 4;
const uint ThrottlingVersion = 1;
const uint ExecutionSpeed = 1;
public static bool StopPowerThrottling(IntPtr process) {
	PowerThrottling information = new PowerThrottling();
	information.Version = ThrottlingVersion;
	information.ControlMask = ExecutionSpeed;
	return SetProcessInformation(process, ProcessPowerThrottling, ref information, Marshal.SizeOf(typeof(PowerThrottling)));
}
delegate bool ConsoleHandler(int reason);
[DllImport("kernel32.dll")] static extern bool SetConsoleCtrlHandler(ConsoleHandler handler, bool isAdded);
const int WindowClosed = 2;
static ConsoleHandler onClose;
public static void EndSessionOnClose(string url, string token) {
	onClose = delegate(int reason) {
		if (reason >= WindowClosed) { EndSession(url, token); }
		return false;
	};
	SetConsoleCtrlHandler(onClose, true);
}
public static void EndSession(string url, string token) {
	try {
		System.Net.ServicePointManager.SecurityProtocol |= (System.Net.SecurityProtocolType)3072;
		System.Net.HttpWebRequest request = (System.Net.HttpWebRequest)System.Net.WebRequest.Create(url);
		request.Method = "DELETE";
		request.Proxy = null;
		request.Timeout = 4000;
		request.Headers["Authorization"] = "Bearer " + token;
		request.GetResponse().Close();
	} catch (System.Net.WebException) { }
}
'@
	} catch { Write-Entry 'this Windows does not let the script pause an encode or keep the machine awake' }
}

# Set-Awake keeps Windows from sleeping while the script runs; the screen may still turn off.
function Set-Awake([bool]$IsAwake) {
	if (-not ('UdemyStudio.Native' -as [type])) { return }
	$continuous = [uint32]2147483648
	if ($IsAwake) { [void][UdemyStudio.Native]::SetThreadExecutionState($continuous -bor 1) } else { [void][UdemyStudio.Native]::SetThreadExecutionState($continuous) }
}

# Test-Screen tells whether the output is a console that understands colors and cursor movements, turning that on.
function Test-Screen {
	if ($Plain -or [Console]::IsOutputRedirected -or [Console]::IsInputRedirected -or $Host.Name -ne 'ConsoleHost') { return $false }
	if (-not $OnWindows) { return $true }
	if (-not ('UdemyStudio.Native' -as [type])) { return $false }
	$output = [UdemyStudio.Native]::GetStdHandle(-11)
	$mode = [uint32]0
	if (-not [UdemyStudio.Native]::GetConsoleMode($output, [ref]$mode)) { return $false }
	return [UdemyStudio.Native]::SetConsoleMode($output, $mode -bor 4)
}

$Server = $Server.TrimEnd('/')
if ($WorkDir -eq '') { $WorkDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'udemy-studio-worker' }
$WorkDir = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($WorkDir)
[void][IO.Directory]::CreateDirectory((Join-Path $WorkDir 'unsent'))
$LogDir = Join-Path $WorkDir 'logs'
[void][IO.Directory]::CreateDirectory($LogDir)
$LogFile = Join-Path $LogDir ('{0:yyyy-MM-dd-HHmmss}-{1}.log' -f [DateTime]::Now, $PID)
Restore-Run
if ($Run.LogFile -ne '') { $LogFile = $Run.LogFile } else {
	try { [IO.File]::WriteAllText($LogFile, '', $Utf8) } catch { $null = $_ }
}

$exitCode = 0
$encodingBefore = [Console]::OutputEncoding
$finished = $false
try {
	if ($Run.Token -eq '') { throw "run this instead: irm $Server/join | iex" }
	Remove-Leftovers
	Remove-OldLogs
	Find-Curl
	Add-Native
	Open-Session
	Find-Ffmpeg
	Set-Awake $true
	[Console]::OutputEncoding = $Utf8
	if (-not [Console]::IsInputRedirected) {
		# Ctrl+C arrives as a key, so it cannot stop ffmpeg before the videos are given back.
		[Console]::TreatControlCAsInput = $true
		$Run.Keys = $true
	}
	if (Test-Screen) {
		$Run.Screen = $true
		$Run.Machine = Get-Machine
		[Console]::Write("$Escape[?1049h$Escape[?25l")
	}
	Invoke-Work
	$finished = $true
} catch {
	$finished = $true
	$exitCode = 1
	$failure = $_
} finally {
	# Ctrl+C where the input is not a console comes straight here.
	$holdsVideos = $null -ne $Run.Claim
	try { Close-Session } catch { $null = $_ }
	if ($Run.Screen) {
		$Run.Screen = $false
		[Console]::Write("$Escape[?25h$Escape[?1049l")
	}
	if ($Run.Keys) { [Console]::TreatControlCAsInput = $false }
	if ($holdsVideos) { Write-Entry 'gave the unfinished videos back to the server' }
	Remove-Item -LiteralPath (Join-Path $WorkDir "request-$PID.json"), (Join-Path $WorkDir "claim-$PID.json"), (Join-Path $WorkDir "session-$PID.json"), (Join-Path $WorkDir "update-$PID.ps1") -Force -ErrorAction SilentlyContinue
	Set-Awake $false
	if (-not $finished) { [Console]::OutputEncoding = $encodingBefore }
}
if ($Run.IsUpdating) {
	[Console]::OutputEncoding = $encodingBefore
	exit 0
}
if ($exitCode -ne 0) {
	if ("$failure" -eq $Quitting) { $exitCode = 130 } else { Write-Entry "error: $failure" 'problem' }
}
if ($Run.Compressed -gt 0) { Write-Entry (Get-Totals) }
if ($Run.Compressed + $Run.Kept + $Run.Failed -gt 0) { Write-Entry (Get-Tally) }
Write-Entry "the full log is in $LogFile"
[Console]::OutputEncoding = $encodingBefore
exit $exitCode
