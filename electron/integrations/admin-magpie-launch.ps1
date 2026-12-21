param(
  [Parameter(Mandatory=$true)][string]$RequestBase64,
  [Parameter(Mandatory=$true)][string]$ResultFile,
  [switch]$Elevated
)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$OutputEncoding = [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding

function ConvertTo-CompactJson($Value) {
  return ($Value | ConvertTo-Json -Compress -Depth 8)
}

function Write-AtomicResult($Value, [string]$Path) {
  $fullPath = [IO.Path]::GetFullPath($Path)
  $directory = [IO.Path]::GetDirectoryName($fullPath)
  if (!(Test-Path -LiteralPath $directory -PathType Container)) {
    New-Item -ItemType Directory -Path $directory -Force | Out-Null
  }
  $temporaryPath = "$fullPath.$([Guid]::NewGuid().ToString('N')).tmp"
  $json = ConvertTo-CompactJson $Value
  [IO.File]::WriteAllText($temporaryPath, $json, (New-Object System.Text.UTF8Encoding($false)))
  [IO.File]::Move($temporaryPath, $fullPath)
}

function Get-RootException($ErrorRecord) {
  $exception = $ErrorRecord.Exception
  while ($exception.InnerException) { $exception = $exception.InnerException }
  return $exception
}

function Get-PowerShellPath {
  $candidate = Join-Path $PSHOME 'powershell.exe'
  if (Test-Path -LiteralPath $candidate -PathType Leaf) { return $candidate }
  return 'powershell.exe'
}

function Quote-ProcessArgument([string]$Value) {
  # Windows file names cannot contain a double quote, so wrapping a path is
  # sufficient for Start-Process' joined ArgumentList.
  return '"' + $Value + '"'
}

function Get-ResultJson([string]$Executable, [string[]]$Arguments) {
  $lines = @(& $Executable @Arguments 2>$null)
  $exitCode = $LASTEXITCODE
  $text = [string]::Join([Environment]::NewLine, [string[]]$lines).Trim()
  if ([string]::IsNullOrWhiteSpace($text)) {
    throw "启动辅助脚本未返回结果（退出码 $exitCode）"
  }
  try { return ($text | ConvertFrom-Json) }
  catch { throw '启动辅助脚本返回了无效结果' }
}

function Resolve-CompanionScript([string]$Name) {
  $sibling = Join-Path $PSScriptRoot $Name
  if (Test-Path -LiteralPath $sibling -PathType Leaf) { return $sibling }
  $libraryCopy = Join-Path (Join-Path $PSScriptRoot '..\library') $Name
  if (Test-Path -LiteralPath $libraryCopy -PathType Leaf) { return (Resolve-Path -LiteralPath $libraryCopy).Path }
  throw "找不到所需的启动脚本：$Name"
}

function Get-MagpieProcesses([string]$ExpectedPath) {
  $all = @(Get-Process -Name Magpie -ErrorAction SilentlyContinue)
  $matching = @()
  foreach ($process in $all) {
    $processPath = $null
    try { $processPath = $process.Path } catch { }
    if ($processPath -and [string]::Equals([IO.Path]::GetFullPath($processPath), $ExpectedPath, [StringComparison]::OrdinalIgnoreCase)) {
      $matching += $process
    }
  }
  return @{ all=$all; matching=$matching }
}

function Get-LargestVisibleWindow {
  param([int[]]$ProcessIds)
  if (!$script:AdminMagpieWindowTypesLoaded) {
    Add-Type -TypeDefinition @'
using System;
using System.Collections.Generic;
using System.Runtime.InteropServices;
public static class AdminMagpieWindowProbe {
  public delegate bool EnumWindowsProc(IntPtr hWnd, IntPtr lParam);
  [StructLayout(LayoutKind.Sequential)] public struct RECT { public int Left, Top, Right, Bottom; }
  public sealed class WindowDetails {
    public uint ProcessId;
    public IntPtr Handle;
    public int Width;
    public int Height;
    public long Style;
  }
  [DllImport("user32.dll")] static extern bool EnumWindows(EnumWindowsProc callback, IntPtr lParam);
  [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr hWnd);
  [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr hWnd, out RECT rect);
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr hWnd, out uint processId);
  [DllImport("user32.dll", EntryPoint="GetWindowLongPtrW")] static extern IntPtr GetWindowLongPtr64(IntPtr hWnd, int index);
  [DllImport("user32.dll", EntryPoint="GetWindowLongW")] static extern IntPtr GetWindowLongPtr32(IntPtr hWnd, int index);
  static IntPtr GetStyle(IntPtr hWnd) { return IntPtr.Size == 8 ? GetWindowLongPtr64(hWnd, -16) : GetWindowLongPtr32(hWnd, -16); }
  public static WindowDetails FindLargestVisibleWindowOwner(uint[] processIds) {
    var allowed = new HashSet<uint>(processIds);
    WindowDetails best = null;
    long bestArea = 0;
    EnumWindows((hWnd, lParam) => {
      if (!IsWindowVisible(hWnd)) return true;
      uint ownerPid;
      GetWindowThreadProcessId(hWnd, out ownerPid);
      if (!allowed.Contains(ownerPid)) return true;
      RECT rect;
      if (!GetWindowRect(hWnd, out rect)) return true;
      long width = Math.Max(0, rect.Right - rect.Left);
      long height = Math.Max(0, rect.Bottom - rect.Top);
      long area = width * height;
      if (area > bestArea) {
        bestArea = area;
        best = new WindowDetails { ProcessId=ownerPid, Handle=hWnd, Width=(int)width, Height=(int)height, Style=GetStyle(hWnd).ToInt64() };
      }
      return true;
    }, IntPtr.Zero);
    return best;
  }
}
'@ | Out-Null
    $script:AdminMagpieWindowTypesLoaded = $true
  }
  $ids = @($ProcessIds | ForEach-Object { [uint32]$_ })
  if (!$ids.Count) { return $null }
  return [AdminMagpieWindowProbe]::FindLargestVisibleWindowOwner([uint32[]]$ids)
}

function Get-LaunchProcessTree([int]$RootProcessId) {
  $processes = @(Get-CimInstance -ClassName Win32_Process -ErrorAction Stop)
  $ids = New-Object 'System.Collections.Generic.HashSet[int]'
  [void]$ids.Add($RootProcessId)
  $changed = $true
  while ($changed) {
    $changed = $false
    foreach ($process in $processes) {
      $processId = [int]$process.ProcessId
      if (!$ids.Contains($processId) -and $ids.Contains([int]$process.ParentProcessId)) {
        [void]$ids.Add($processId)
        $changed = $true
      }
    }
  }
  return @{ ids=@($ids); processes=$processes }
}

function Wait-ForRealGameWindow([int]$RootProcessId, [int]$TimeoutMilliseconds) {
  $deadline = [DateTime]::UtcNow.AddMilliseconds($TimeoutMilliseconds)
  do {
    $tree = Get-LaunchProcessTree $RootProcessId
    $window = Get-LargestVisibleWindow -ProcessIds $tree.ids
    if ($null -ne $window) { return $window }
    Start-Sleep -Milliseconds 200
  } while ([DateTime]::UtcNow -lt $deadline)
  return $null
}

function Wait-ForLaunchTreeExit([int]$RootProcessId) {
  # Keep learning descendants while the game is alive. This lets BAT/CMD
  # launchers exit without making the game look finished to Magpie cleanup.
  $knownIds = New-Object 'System.Collections.Generic.HashSet[int]'
  [void]$knownIds.Add($RootProcessId)
  $deadline = [DateTime]::UtcNow.AddDays(14)
  while ([DateTime]::UtcNow -lt $deadline) {
    $processes = @(Get-CimInstance -ClassName Win32_Process -ErrorAction SilentlyContinue)
    $changed = $true
    while ($changed) {
      $changed = $false
      foreach ($process in $processes) {
        $processId = [int]$process.ProcessId
        if (!$knownIds.Contains($processId) -and $knownIds.Contains([int]$process.ParentProcessId)) {
          [void]$knownIds.Add($processId)
          $changed = $true
        }
      }
    }
    $liveKnown = @($processes | Where-Object { $knownIds.Contains([int]$_.ProcessId) })
    if (!$liveKnown.Count) { return }
    Start-Sleep -Seconds 2
  }
}

function Close-OwnedMagpieWhenUnused([int]$OwnedMagpieProcessId, [string]$MagpiePath, [string]$InspectScript, [string]$PowerShellPath) {
  if ($OwnedMagpieProcessId -le 0) { return }
  $owned = Get-Process -Id $OwnedMagpieProcessId -ErrorAction SilentlyContinue
  if (!$owned) { return }
  try {
    $probe = Get-ResultJson $PowerShellPath @(
      '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',$InspectScript,
      '-MagpiePath',$MagpiePath,'-InspectOnly'
    )
    if (!$probe.ok -or $probe.activeScaling -ne $false) { return }
    if (!$owned.CloseMainWindow()) { return }
    [void]$owned.WaitForExit(5000)
  } catch {
    # If inspection or graceful close is uncertain, leave the owned process
    # alone. Never turn cleanup uncertainty into a force kill.
    return
  }
}

function Invoke-ElevatedLaunch($Request) {
  $launchPlan = $Request.launchPlan
  $magpiePath = [IO.Path]::GetFullPath([string]$Request.magpiePath)
  if (!(Test-Path -LiteralPath $magpiePath -PathType Leaf) -or [IO.Path]::GetFileName($magpiePath) -ine 'Magpie.exe') {
    throw '找不到配置的 Magpie.exe'
  }
  $launchScript = Resolve-CompanionScript 'launch-game.ps1'
  $inspectScript = Resolve-CompanionScript 'invoke-magpie.ps1'
  $powerShellPath = Get-PowerShellPath
  $expectedPath = [IO.Path]::GetFullPath($magpiePath)
  $probe = Get-ResultJson $powerShellPath @(
    '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',$inspectScript,
    '-MagpiePath',$expectedPath,'-InspectOnly'
  )
  if (!$probe.ok) { throw ($probe.error | ForEach-Object { [string]$_ }) }

  $running = Get-MagpieProcesses $expectedPath
  $ownedMagpieProcessId = 0
  if ([bool]$Request.restartIncompatibleMagpie) {
    if ($probe.activeScaling -eq $true) {
      throw 'Magpie 正在缩放其他窗口；为避免中断该窗口，本次不会重启 Magpie 或启动游戏'
    }
    if ($running.all.Count -and !$running.matching.Count) {
      throw '检测到另一份 Magpie 正在运行，无法安全切换到配置的版本；请先退出现有 Magpie'
    }
    if ($running.all.Count -gt $running.matching.Count) {
      throw '检测到其他路径的 Magpie 正在运行；为避免关闭错误实例，本次不会重启或启动游戏'
    }
    if ($running.matching.Count) {
      $restartProbe = Get-ResultJson $powerShellPath @(
        '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',$inspectScript,
        '-MagpiePath',$expectedPath,'-InspectOnly'
      )
      if (!$restartProbe.ok -or $restartProbe.activeScaling -ne $false) {
        throw '无法确认 Magpie 当前没有缩放其他窗口；本次不会重启 Magpie 或启动游戏'
      }
    }
    foreach ($process in $running.matching) {
      if (!$process.CloseMainWindow()) { throw 'Magpie 无法正常关闭；本次不会强制结束进程，也不会启动游戏' }
    }
    foreach ($process in $running.matching) {
      try { [void]$process.WaitForExit(8000) } catch { }
      if (Get-Process -Id $process.Id -ErrorAction SilentlyContinue) {
        throw 'Magpie 未能在 8 秒内正常退出；本次不会强制结束进程，也不会启动游戏'
      }
    }
    $running = Get-MagpieProcesses $expectedPath
  }
  if (!$running.matching.Count) {
    if ($running.all.Count) { throw '另一份 Magpie 正在运行；请退出它或选择当前 Magpie.exe' }
    $magpie = Start-Process -FilePath $expectedPath -ArgumentList '-t' -WorkingDirectory ([IO.Path]::GetDirectoryName($expectedPath)) -WindowStyle Hidden -PassThru
    $ownedMagpieProcessId = [int]$magpie.Id
  }

  if ([string]::IsNullOrWhiteSpace([string]$launchPlan.filePath)) { throw '游戏启动文件为空' }
  $launchPlan.filePath = [string]$launchPlan.filePath
  $launchPlan.arguments = [string]$launchPlan.arguments
  $launchPlan.workingDirectory = [string]$launchPlan.workingDirectory
  $launchPlan.runAsAdministrator = $false
  $launchRequest = ConvertTo-CompactJson $launchPlan
  $launchRequestBase64 = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($launchRequest))
  try {
    $launchResult = Get-ResultJson $powerShellPath @(
      '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',$launchScript,
      '-RequestBase64',$launchRequestBase64
    )
    if (!$launchResult.ok -or [int]$launchResult.processId -le 0) {
      throw ($launchResult.error | ForEach-Object { if ([string]::IsNullOrWhiteSpace([string]$_)) { '游戏启动助手没有返回有效进程 ID' } else { [string]$_ } })
    }
  } catch {
    Close-OwnedMagpieWhenUnused $ownedMagpieProcessId $expectedPath $inspectScript $powerShellPath
    throw
  }

  $rootProcessId = [int]$launchResult.processId
  $gameWindowProcessId = 0
  $scalingResult = $null
  $scalingError = $null
  try {
    $gameWindow = Wait-ForRealGameWindow $rootProcessId 12000
    if ($null -eq $gameWindow) {
      $scalingError = '游戏已启动，但暂未找到启动进程树中的可见游戏窗口，无法确认超分目标'
    } else {
      $gameWindowProcessId = [int]$gameWindow.ProcessId
      Add-Type -AssemblyName System.Windows.Forms
      $monitorBounds = [System.Windows.Forms.Screen]::FromHandle([IntPtr]$gameWindow.Handle).Bounds
      $windowed = !(($gameWindow.Width -ge $monitorBounds.Width) -and ($gameWindow.Height -ge $monitorBounds.Height) -and (($gameWindow.Style -band 0x80000000L) -ne 0))
      if (!$windowed) {
        $scalingError = '游戏当前以全屏模式运行，Magpie 超分需要先切换为窗口模式'
      } else {
        $scalingResult = Get-ResultJson $powerShellPath @(
          '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',$inspectScript,
          '-MagpiePath',$expectedPath,'-GameProcessId',[string]$gameWindowProcessId
        )
        if (!$scalingResult.scaled -or [int]$scalingResult.processId -ne $gameWindowProcessId) {
          $scalingError = [string]$scalingResult.error
          if ([string]::IsNullOrWhiteSpace($scalingError)) { $scalingError = '游戏已启动，但 Magpie 没有确认对应的缩放画面' }
        }
      }
    }
  } catch {
    $scalingError = (Get-RootException $_).Message
  }

  $reportedProcessId = if ($gameWindowProcessId -gt 0) { $gameWindowProcessId } else { $rootProcessId }
  $response = @{
    ok=$true
    processId=$reportedProcessId
    rootProcessId=$rootProcessId
    scaled=($null -ne $scalingResult -and $scalingResult.scaled -eq $true -and $scalingError -eq $null)
  }
  if ($response.scaled) {
    $response.magpieProcessId = $scalingResult.magpieProcessId
  } else {
    $response.error = $scalingError
  }
  return @{
    response=$response
    rootProcessId=$rootProcessId
    ownedMagpieProcessId=$ownedMagpieProcessId
    magpiePath=$expectedPath
    inspectScript=$inspectScript
    powerShellPath=$powerShellPath
  }
}

if (!$Elevated) {
  $temporaryResult = [IO.Path]::GetFullPath($ResultFile)
  $powerShellPath = Get-PowerShellPath
  $arguments = @(
    '-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',(Quote-ProcessArgument $PSCommandPath),
    '-Elevated','-RequestBase64',$RequestBase64,'-ResultFile',(Quote-ProcessArgument $temporaryResult)
  ) -join ' '
  try {
    $elevatedProcess = Start-Process -FilePath $powerShellPath -Verb RunAs -ArgumentList $arguments -PassThru -WindowStyle Hidden -ErrorAction Stop
  } catch {
    $rootException = Get-RootException $_
    if ($rootException -is [ComponentModel.Win32Exception] -and $rootException.NativeErrorCode -eq 1223) {
      Write-Output (ConvertTo-CompactJson @{ok=$false;nativeCode=1223;error='已取消管理员授权，游戏未启动'})
      exit 0
    }
    Write-Output (ConvertTo-CompactJson @{ok=$false;nativeCode=0;error=$rootException.Message})
    exit 1
  }
  $deadline = [DateTime]::UtcNow.AddSeconds(90)
  while ([DateTime]::UtcNow -lt $deadline) {
    if (Test-Path -LiteralPath $temporaryResult -PathType Leaf) {
      try {
        $json = [IO.File]::ReadAllText($temporaryResult, [Text.Encoding]::UTF8)
        $null = $json | ConvertFrom-Json
        Write-Output $json
        exit 0
      } catch { }
    }
    $elevatedProcess.Refresh()
    if ($elevatedProcess.HasExited) { break }
    Start-Sleep -Milliseconds 150
  }
  Write-Output (ConvertTo-CompactJson @{ok=$false;nativeCode=0;error='管理员启动辅助进程没有及时返回结果'})
  exit 1
}

try {
  $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
  $principal = New-Object Security.Principal.WindowsPrincipal($identity)
  if (!$principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw '管理员辅助进程没有取得提升权限'
  }
  $requestJson = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($RequestBase64))
  $request = $requestJson | ConvertFrom-Json
  $launchState = Invoke-ElevatedLaunch $request
  Write-AtomicResult $launchState.response $ResultFile
  Wait-ForLaunchTreeExit ([int]$launchState.rootProcessId)
  Close-OwnedMagpieWhenUnused ([int]$launchState.ownedMagpieProcessId) $launchState.magpiePath $launchState.inspectScript $launchState.powerShellPath
} catch {
  $exception = Get-RootException $_
  $nativeCode = if ($exception -is [ComponentModel.Win32Exception]) { [int]$exception.NativeErrorCode } else { 0 }
  try { Write-AtomicResult @{ok=$false;nativeCode=$nativeCode;error=$exception.Message} $ResultFile } catch { }
  exit 1
}
