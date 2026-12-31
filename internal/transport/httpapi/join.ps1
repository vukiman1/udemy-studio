& {
	Set-StrictMode -Off
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue'

	$Server = '__SERVER_URL__'
	$SessionPath = '/api/compression/session'
	$ApprovalPollSeconds = 3
	$RequestSeconds = 600
	$OnWindows = [Environment]::OSVersion.Platform -eq 'Win32NT'

	function Invoke-Session([string]$Method, [string]$Token, [string]$Json) {
		$request = @{ Uri = $Server + $SessionPath; Method = $Method; TimeoutSec = 20; UseBasicParsing = $true; Headers = @{ Authorization = "Bearer $Token" } }
		if ($Json -ne '') {
			$request.Body = [Text.Encoding]::UTF8.GetBytes($Json)
			$request.ContentType = 'application/json'
		}
		try {
			return @{ Status = 200; Answer = (Invoke-RestMethod @request); Detail = '' }
		} catch {
			$status = 0
			$detail = ''
			if ($null -ne $_.Exception.Response) { $status = [int]$_.Exception.Response.StatusCode }
			if ($null -ne $_.ErrorDetails) {
				try { $detail = [string](ConvertFrom-Json $_.ErrorDetails.Message).detail } catch { $detail = '' }
			}
			return @{ Status = $status; Answer = $null; Detail = $detail }
		}
	}

	function Get-Computer {
		$computer = @{ name = [Environment]::MachineName; os = 'Windows'; cores = [Environment]::ProcessorCount }
		try {
			$system = Get-CimInstance Win32_OperatingSystem
			$processors = @(Get-CimInstance Win32_Processor)
			$computer.os = ([string]$system.Caption -replace '^Microsoft ', '').Trim()
			$computer.cpu = ([string]$processors[0].Name).Trim()
			$computer.memoryBytes = [long]$system.TotalVisibleMemorySize * 1KB
			$computer.freeMemoryBytes = [long]$system.FreePhysicalMemory * 1KB
			$load = ($processors | Measure-Object -Property LoadPercentage -Average).Average
			if ($null -ne $load) { $computer.cpuPercent = [Math]::Round($load) }
		} catch { $null = $_ }
		return $computer
	}

	function Show-Sent($Computer) {
		$parts = @($Computer.name, $Computer.os, $Computer.cpu, "$($Computer.cores) cores")
		if ($Computer.memoryBytes) { $parts += '{0:0} of {1:0} GB free' -f ($Computer.freeMemoryBytes / 1GB), ($Computer.memoryBytes / 1GB) }
		if ($null -ne $Computer.cpuPercent) { $parts += "CPU $($Computer.cpuPercent)% busy" }
		Write-Host "Sent to ${Server}: $(($parts | Where-Object { $_ }) -join ', ')"
	}

	function Request-Session($Computer) {
		$result = Invoke-Session 'POST' '' ($Computer | ConvertTo-Json -Compress)
		if ($result.Answer.token) { return [string]$result.Answer.token }
		if ($result.Detail) { throw "Studio said: $($result.Detail)." }
		if ($result.Status -eq 0) { throw "Cannot reach $Server." }
		if ($result.Status -eq 200 -or $result.Status -eq 403) { throw "$Server asks for a login; its proxy must let $SessionPath through." }
		throw "Studio answered $($result.Status)."
	}

	function Wait-Approval([string]$Token) {
		Write-Host 'Waiting for approval in Studio...'
		$started = [DateTime]::UtcNow
		$tick = 0
		try {
			while ($true) {
				$left = [Math]::Max(0, $RequestSeconds - [int]([DateTime]::UtcNow - $started).TotalSeconds)
				Write-Host -NoNewline ("`r{0}:{1:00} left, Ctrl+C to stop   " -f [Math]::Floor($left / 60), ($left % 60))
				if ($tick % $ApprovalPollSeconds -eq 0) {
					$result = Invoke-Session 'GET' $Token ''
					if ($result.Answer.state -eq 'approved') { return }
					if ($result.Answer.state -eq 'rejected') { throw 'Rejected.' }
					if ($result.Status -eq 401) { throw 'Nobody answered in time. Run the command again.' }
				}
				$tick++
				Start-Sleep -Seconds 1
			}
		} finally { Write-Host -NoNewline ("`r" + (' ' * 40) + "`r") }
	}

	function Start-Worker([string]$Token) {
		$shell = 'pwsh'
		if ($OnWindows) { $shell = 'powershell.exe' }
		$command = '"& ([scriptblock]::Create((irm ' + $Server + '/api/compression/worker.ps1)))"'
		$update = Join-Path ([IO.Path]::GetTempPath()) "udemy-studio-$PID.ps1"
		$files = @($update, "$update.json", "$update.running")
		Remove-Item -LiteralPath $files -Force -ErrorAction SilentlyContinue
		$env:UDEMY_STUDIO_WORKER_TOKEN = $Token
		$env:UDEMY_STUDIO_WORKER_UPDATE = $update
		$env:UDEMY_STUDIO_WORKER_SCRIPT = "$update.running"
		try {
			do {
				Start-Process $shell -ArgumentList '-NoProfile', '-ExecutionPolicy', 'Bypass', '-Command', $command -NoNewWindow -Wait
				$isUpdated = Test-Path -LiteralPath $update
				if ($isUpdated) {
					Move-Item -LiteralPath $update -Destination "$update.running" -Force
					$command = '"& ([scriptblock]::Create([IO.File]::ReadAllText($env:UDEMY_STUDIO_WORKER_SCRIPT)))"'
				}
			} while ($isUpdated)
		} finally {
			Remove-Item Env:UDEMY_STUDIO_WORKER_TOKEN, Env:UDEMY_STUDIO_WORKER_UPDATE, Env:UDEMY_STUDIO_WORKER_SCRIPT -ErrorAction SilentlyContinue
			Remove-Item -LiteralPath $files -Force -ErrorAction SilentlyContinue
		}
	}

	$token = ''
	try {
		Write-Host 'Udemy Studio'
		$computer = Get-Computer
		$token = Request-Session $computer
		Show-Sent $computer
		Wait-Approval $token
		Write-Host 'Approved.' -ForegroundColor Green
		Start-Worker $token
	} catch {
		Write-Host "$_" -ForegroundColor Red
	} finally {
		if ($token -ne '') { [void](Invoke-Session 'DELETE' $token '') }
	}
}
