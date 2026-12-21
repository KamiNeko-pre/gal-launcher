param(
  [Parameter(Mandatory=$true)][string]$RequestBase64
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$OutputEncoding = [Console]::OutputEncoding = New-Object System.Text.UTF8Encoding

function Emit-Result($value) { [Console]::WriteLine(($value | ConvertTo-Json -Compress -Depth 5)) }

function Escape-CmdArguments([string]$value) {
  # The argument value is expanded by cmd.exe before its metacharacter parser
  # runs. Escape every parser token in the expanded value so user parameters
  # stay data, including URLs and composite command-line values.
  $escaped = [string]$value
  $escaped = $escaped.Replace('^', '^^')
  foreach ($token in @('%', '&', '|', '<', '>', '(', ')')) {
    $escaped = $escaped.Replace($token, "^$token")
  }
  return $escaped
}

try {
  $request = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($RequestBase64)) | ConvertFrom-Json
  $file = [string]$request.filePath
  $directory = [string]$request.workingDirectory
  if (!(Test-Path -LiteralPath $file -PathType Leaf)) { throw '找不到启动文件' }
  if (!(Test-Path -LiteralPath $directory -PathType Container)) { throw '工作目录不存在，请在游戏设置中重新选择' }
  $extension = [IO.Path]::GetExtension($file).ToLowerInvariant()
  if ($extension -notin @('.exe', '.bat', '.cmd', '.lnk')) { throw '不支持的启动文件类型' }
  $start = New-Object Diagnostics.ProcessStartInfo
  $start.WorkingDirectory = $directory
  $start.UseShellExecute = $true
  $start.WindowStyle = [Diagnostics.ProcessWindowStyle]::Normal
  if ([bool]$request.runAsAdministrator) { $start.Verb = 'runas' }
  if ($extension -in @('.bat', '.cmd')) {
    # cmd expands this variable once. The path is never inserted into command
    # source, so spaces, &, parentheses, percent names and ! remain literal.
    $env:GAL_LAUNCH_FILE = $file
    $start.FileName = Join-Path $env:SystemRoot 'System32\cmd.exe'
    $batchArguments = [string]$request.arguments
    if ([string]::IsNullOrWhiteSpace($batchArguments)) {
      $start.Arguments = '/d /s /v:off /c ""%GAL_LAUNCH_FILE%""'
    } else {
      $env:GAL_LAUNCH_ARGS = Escape-CmdArguments $batchArguments
      $start.Arguments = '/d /s /v:off /c ""%GAL_LAUNCH_FILE%" %GAL_LAUNCH_ARGS%"'
    }
  } else {
    $start.FileName = $file
    $start.Arguments = [string]$request.arguments
  }
  # ShellExecute lets Windows honor the target EXE manifest, compatibility
  # settings, and shortcut flags without elevating the launcher itself.
  $process = [Diagnostics.Process]::Start($start)
  if ($null -eq $process) {
    Emit-Result @{ ok=$true; processId=$null; exited=$false }
  } else {
    $processId = $process.Id
    $exited = $process.WaitForExit(700)
    $exitCode = if ($exited) { $process.ExitCode } else { $null }
    Emit-Result @{ ok=$true; processId=$processId; exited=$exited; exitCode=$exitCode }
    $process.Dispose()
  }
} catch {
  $exception = $_.Exception
  while ($exception.InnerException) { $exception = $exception.InnerException }
  $nativeCode = if ($exception -is [ComponentModel.Win32Exception]) { $exception.NativeErrorCode } else { 0 }
  Emit-Result @{ ok=$false; nativeCode=$nativeCode; error=$exception.Message }
}
