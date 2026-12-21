param(
  [int]$Runs = 5
)

$ErrorActionPreference = "Stop"
$v2Root = Split-Path -Parent $PSScriptRoot
$builtExe = Join-Path $v2Root "build\bin\gal-launcher-v2.exe"
if (-not (Test-Path $builtExe)) {
  throw "Built EXE not found: $builtExe"
}

$benchRoot = Join-Path $env:TEMP ("gal-v2-standalone-bench-" + [guid]::NewGuid().ToString("N").Substring(0,8))
New-Item -ItemType Directory -Path $benchRoot -Force | Out-Null
$standaloneExe = Join-Path $benchRoot "gal-launcher-v2.exe"
Copy-Item $builtExe $standaloneExe -Force

$exeBytes = (Get-Item $standaloneExe).Length
$exeMB = [math]::Round($exeBytes / 1MB, 2)

$fixture44 = Join-Path (Split-Path -Parent $v2Root) "scripts\perf\fixtures\current\games.json"
$seedTemplate44 = Join-Path $benchRoot "template-44"
if (Test-Path $fixture44) {
  Push-Location $v2Root
  $env:CGO_ENABLED = "0"
  $env:GOTOOLCHAIN = "local"
  go run ./scripts/seed -fixture $fixture44 -userdata $seedTemplate44 | Write-Host
  if ($LASTEXITCODE -ne 0) { throw "Failed seeding 44-game profile" }
  Pop-Location
}

function Get-TreeMemory([int]$rootPid) {
  $allProcs = Get-CimInstance Win32_Process | Select-Object ProcessId, ParentProcessId
  $ids = New-Object System.Collections.Generic.HashSet[int]
  [void]$ids.Add($rootPid)
  for ($depth = 0; $depth -lt 8; $depth++) {
    $added = $false
    foreach ($proc in $allProcs) {
      if ($ids.Contains([int]$proc.ParentProcessId) -and -not $ids.Contains([int]$proc.ProcessId)) {
        [void]$ids.Add([int]$proc.ProcessId)
        $added = $true
      }
    }
    if (-not $added) { break }
  }
  $ws = [int64]0
  $priv = [int64]0
  $goWs = [int64]0
  foreach ($id in $ids) {
    $p = Get-Process -Id $id -ErrorAction SilentlyContinue
    if ($p) {
      $ws += $p.WorkingSet64
      $priv += $p.PrivateMemorySize64
      if ($id -eq $rootPid) {
        $goWs = $p.WorkingSet64
      }
    }
  }
  return @{
    WorkingSetBytes = $ws
    PrivateBytes = $priv
    GoWorkingSetBytes = $goWs
    PidCount = $ids.Count
  }
}

function Run-Profile([string]$name, [string]$templateDir) {
  $results = @()
  for ($i = 1; $i -le $Runs; $i++) {
    $runDir = Join-Path $benchRoot ("run-$name-$i")
    $userData = Join-Path $runDir "userdata"
    New-Item -ItemType Directory -Path $userData -Force | Out-Null
    if ($templateDir -and (Test-Path $templateDir)) {
      Copy-Item -Path (Join-Path $templateDir "*") -Destination $userData -Recurse -Force
    }
    $perfLog = Join-Path $runDir "perf.log"

    $psi = New-Object System.Diagnostics.ProcessStartInfo
    $psi.FileName = $standaloneExe
    $psi.WorkingDirectory = $benchRoot
    $psi.UseShellExecute = $false
    $psi.EnvironmentVariables["GAL_LAUNCHER_V2_USER_DATA"] = $userData
    $psi.EnvironmentVariables["GAL_LAUNCHER_V2_PERF_LOG"] = $perfLog

    $proc = [System.Diagnostics.Process]::Start($psi)
    $deadline = (Get-Date).AddSeconds(15)
    $marks = @{}

    while ((Get-Date) -lt $deadline) {
      if (Test-Path $perfLog) {
        $lines = Get-Content $perfLog -ErrorAction SilentlyContinue
        foreach ($line in $lines) {
          if ($line -match "^\S+\t([0-9.]+)ms\t(\S+)$") {
            $marks[$matches[2]] = [double]$matches[1]
          }
        }
        if ($marks.ContainsKey("first-paint-ack")) {
          break
        }
      }
      Start-Sleep -Milliseconds 15
    }

    Start-Sleep -Milliseconds 250
    $mem = Get-TreeMemory $proc.Id

    & taskkill /PID $proc.Id /T /F 2>$null | Out-Null
    Start-Sleep -Milliseconds 300

    $results += [PSCustomObject]@{
      Run = $i
      ContainerReadyMs = $marks["container-ready"]
      AppStartupMs = $marks["app-startup"]
      DomReadyMs = $marks["dom-ready"]
      FirstPaintMs = $marks["first-paint-ack"]
      GoWorkingSetMB = [math]::Round($mem.GoWorkingSetBytes / 1MB, 2)
      TreeWorkingSetMB = [math]::Round($mem.WorkingSetBytes / 1MB, 2)
      TreePrivateMB = [math]::Round($mem.PrivateBytes / 1MB, 2)
      TreePids = $mem.PidCount
    }
  }

  $fpSorted = ($results | Where-Object { $null -ne $_.FirstPaintMs } | Select-Object -ExpandProperty FirstPaintMs | Sort-Object)
  $wsSorted = ($results | Select-Object -ExpandProperty TreeWorkingSetMB | Sort-Object)
  $goSorted = ($results | Select-Object -ExpandProperty GoWorkingSetMB | Sort-Object)
  $privSorted = ($results | Select-Object -ExpandProperty TreePrivateMB | Sort-Object)
  $mid = [math]::Floor($Runs / 2)

  return [PSCustomObject]@{
    Profile = $name
    ExeSizeMB = $exeMB
    MedianFirstPaintMs = if ($fpSorted.Count -gt 0) { $fpSorted[[math]::Floor($fpSorted.Count / 2)] } else { $null }
    MedianGoWorkingSetMB = $goSorted[$mid]
    MedianTreeWorkingSetMB = $wsSorted[$mid]
    MedianTreePrivateMB = $privSorted[$mid]
    Runs = $results
  }
}

try {
  $emptyRes = Run-Profile "empty" ""
  $res44 = if (Test-Path $seedTemplate44) { Run-Profile "44games" $seedTemplate44 } else { $null }
  $summary = [PSCustomObject]@{
    ExeSizeMB = $exeMB
    Empty = $emptyRes
    Profile44 = $res44
  }
  $summary | ConvertTo-Json -Depth 5
} finally {
  Remove-Item $benchRoot -Recurse -Force -ErrorAction SilentlyContinue
}
