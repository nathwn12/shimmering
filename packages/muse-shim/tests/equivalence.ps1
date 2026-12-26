<#
.SYNOPSIS
  Equivalence oracle for the muse-fast shim.

  Capture mode records golden stdout/stderr/exit from the ORIGINAL
  muse.cmd chain. Check mode replays the same cases against a target
  executable (the shim) and requires byte-identical output, plus a
  startup-time budget on --version.

  The shim is only correct if every case matches the original chain
  exactly: same bytes on both streams, same exit code.
#>
param(
  [ValidateSet('Capture','Check')]
  [string]$Mode = 'Check',
  # Check mode: one or more executables to verify (e.g. shim muse.exe and muse2.exe).
  [string[]]$TargetExe = @(),
  [string]$OriginalCmd = "$env:LOCALAPPDATA\Programs\muse\muse.cmd",
  [int]$MaxVersionMs = 250,
  [int]$TimeoutSec = 30
)

$ErrorActionPreference = 'Stop'
$GoldenDir = Join-Path $PSScriptRoot 'golden'
$WsDir = Join-Path $env:TEMP 'muse-fast-test\ws'
New-Item -ItemType Directory -Force -Path $WsDir, $GoldenDir | Out-Null

# Workspace paths differ per machine (and with %TEMP%), so normalize them to a
# stable placeholder in both captured and checked output. Goldens then stay
# portable and never contain a machine-specific temp path.
$script:WorkspacePathVariants = @()
function Initialize-WorkspaceNormalization {
  $candidates = @($WsDir)
  try { $candidates += [IO.Path]::GetFullPath($WsDir) } catch {}
  try {
    if (Test-Path -LiteralPath $WsDir) {
      $item = Get-Item -LiteralPath $WsDir -Force
      if ($item -and $item.PSIsContainer) { $candidates += $item.FullName }
    }
  } catch {}
  $seen = @{}
  $list = @()
  foreach ($p in $candidates) {
    if (-not $p) { continue }
    $trimmed = $p.TrimEnd('\', '/')
    if (-not $trimmed) { continue }
    foreach ($v in @($trimmed, ($trimmed -replace '\\', '/'))) {
      $key = $v.ToLowerInvariant()
      if (-not $seen.ContainsKey($key)) {
        $seen[$key] = $true
        $list += $v
      }
    }
  }
  $script:WorkspacePathVariants = @($list | Sort-Object { $_.Length } -Descending)
}
function Normalize-WorkspacePath([string]$text) {
  if ($null -eq $text) { return $text }
  foreach ($v in $script:WorkspacePathVariants) {
    $text = [regex]::Replace($text, [regex]::Escape($v), '<WORKSPACE>',
      [Text.RegularExpressions.RegexOptions]::IgnoreCase)
  }
  return $text
}
Initialize-WorkspaceNormalization

# Env keys the shim/PS launcher manage. Child env = parent env minus these,
# plus per-case overrides, so capture and check see identical conditions.
$StripKeys = @(
  'MUSE_RELEASE_INFO','MUSE_DEFAULT_SAFE_MODE','MUSE_CHANNEL','MUSE_SYNC_UPDATE',
  'MUSE_UPDATE_INTERVAL_SECONDS','MUSE_INTERNAL_UPDATE','MUSE_LAUNCHER_INSTALL',
  'MUSE_NO_AUTO_UPDATE'
)
# NOTE: strip/override happen per-child via ProcessStartInfo.EnvironmentVariables.
# Mutating this process with [Environment]::SetEnvironmentVariable($k,$null)
# would leave empty-but-present variables behind (PowerShell passes $null as
# "" to .NET string parameters), which changes shim guard behavior.

# Cases: args are literal argv tokens. Env overrides apply to that case only.
$Cases = @(
  @{ Name='version';               Args=@('--version') }
  @{ Name='version-short';         Args=@('-V') }
  @{ Name='version-json';          Args=@('--version','--json') }
  @{ Name='help';                  Args=@('--help') }
  @{ Name='help-short';            Args=@('-h') }
  @{ Name='exec-help';            Args=@('exec','--help') }
  @{ Name='config-help';          Args=@('config','--help') }
  @{ Name='unknown-flag';          Args=@('--definitely-not-a-flag-xyz') }
  @{ Name='exec-missing-prompt';   Args=@('exec') }
  @{ Name='model-missing-value';  Args=@('--model') }
  @{ Name='echo-exec';            Args=@('exec','--provider','echo','hello shim') }
  @{ Name='echo-exec-flags-first';Args=@('--provider','echo','exec','hello shim') }
  @{ Name='echo-yolo-prefix';     Args=@('--yolo','exec','--provider','echo','hello shim') }
  @{ Name='echo-override';        Args=@('exec','--provider','echo','--disable-sandbox','hello shim') }
  @{ Name='echo-dashdash';        Args=@('exec','--provider','echo','--','hello dash dash') }
  @{ Name='help-config-space';    Args=@('-c','foo=bar baz','--help') }
  @{ Name='help-agents-json';     Args=@('--agents','{"x": "a b"}','--help') }
  @{ Name='version-worktree';     Args=@('-w','create','--version') }
  @{ Name='echo-safe-mode';       Args=@('exec','--provider','echo','hello shim'); Env=@{ MUSE_DEFAULT_SAFE_MODE='1' } }
  @{ Name='version-safe-mode';    Args=@('--version'); Env=@{ MUSE_DEFAULT_SAFE_MODE='1' } }
  @{ Name='echo-safe-mode-empty'; Args=@('exec','--provider','echo','hello shim'); Env=@{ MUSE_DEFAULT_SAFE_MODE='' } }
)

function Quote-Arg([string]$a) {
  if ($a -eq '') { return '""' }
  if ($a -notmatch '[\s"]') { return $a }
  $sb = New-Object Text.StringBuilder
  [void]$sb.Append('"')
  $bs = 0
  foreach ($ch in $a.ToCharArray()) {
    if ($ch -eq '\') { $bs++; continue }
    if ($ch -eq '"') {
      [void]$sb.Append('\' * ($bs * 2 + 1)); [void]$sb.Append('"'); $bs = 0; continue
    }
    if ($bs -gt 0) { [void]$sb.Append('\' * $bs); $bs = 0 }
    [void]$sb.Append($ch)
  }
  if ($bs -gt 0) { [void]$sb.Append('\' * ($bs * 2)) }
  [void]$sb.Append('"')
  return $sb.ToString()
}

function Invoke-Case {
  param(
    [string]$FileName,
    [string[]]$PrefixArgs,
    [string[]]$CaseArgs,
    [hashtable]$EnvOverrides
  )
  $psi = New-Object Diagnostics.ProcessStartInfo
  $psi.FileName = $FileName
  $all = @($PrefixArgs) + @($CaseArgs)
  $psi.Arguments = (($all | ForEach-Object { Quote-Arg $_ }) -join ' ')
  $psi.WorkingDirectory = $WsDir
  $psi.RedirectStandardOutput = $true
  $psi.RedirectStandardError = $true
  $psi.RedirectStandardInput = $true
  $psi.UseShellExecute = $false
  foreach ($k in $StripKeys) { $psi.EnvironmentVariables.Remove($k) }
  if ($EnvOverrides) {
    foreach ($k in $EnvOverrides.Keys) {
      $psi.EnvironmentVariables[$k] = [string]$EnvOverrides[$k]
    }
  }
  $psi.StandardOutputEncoding = New-Object Text.UTF8Encoding($false)
  $psi.StandardErrorEncoding = New-Object Text.UTF8Encoding($false)
  $sw = [Diagnostics.Stopwatch]::StartNew()
  $p = [Diagnostics.Process]::Start($psi)
  $p.StandardInput.Close()
  $outTask = $p.StandardOutput.ReadToEndAsync()
  $errTask = $p.StandardError.ReadToEndAsync()
  $done = $p.WaitForExit($TimeoutSec * 1000)
  if (-not $done) {
    try { $p.Kill() } catch {}
    $sw.Stop()
    return @{ Stdout=''; Stderr='<TIMEOUT>'; Exit=-999; Ms=[int]$sw.Elapsed.TotalMilliseconds }
  }
  $p.WaitForExit()  # flush async handlers
  $sw.Stop()
  return @{
    Stdout = $outTask.Result
    Stderr = $errTask.Result
    Exit   = $p.ExitCode
    Ms     = [int]$sw.Elapsed.TotalMilliseconds
  }
}

function Read-Golden([string]$caseName, [string]$ext) {
  $path = Join-Path $GoldenDir "$caseName.$ext.txt"
  if (-not (Test-Path -LiteralPath $path)) { return $null }
  return [Text.Encoding]::UTF8.GetString([IO.File]::ReadAllBytes($path))
}

function Write-Golden([string]$caseName, [string]$ext, [string]$content) {
  $path = Join-Path $GoldenDir "$caseName.$ext.txt"
  [IO.File]::WriteAllText($path, $content, (New-Object Text.UTF8Encoding($false)))
}

function First-Diff([string]$expected, [string]$actual) {
  if ($null -eq $expected) { return 'no golden file' }
  $n = [Math]::Min($expected.Length, $actual.Length)
  for ($i = 0; $i -lt $n; $i++) {
    if ($expected[$i] -ne $actual[$i]) {
      $from = [Math]::Max(0, $i - 40)
      $len = [Math]::Min(120, $expected.Length - $from)
      return ("first diff at char {0}: expected ...{1}... actual ...{2}..." -f $i,
        ($expected.Substring($from,$len) -replace "`r",'\r' -replace "`n",'\n'),
        ($actual.Substring($from,$len) -replace "`r",'\r' -replace "`n",'\n'))
    }
  }
  return ("length differs: golden {0} chars, actual {1} chars" -f $expected.Length, $actual.Length)
}

$overallFail = $false
try {
  if ($Mode -eq 'Capture') {
    if (-not (Test-Path -LiteralPath $OriginalCmd)) { throw "original muse.cmd not found: $OriginalCmd" }
    $cmdExe = Join-Path $env:SystemRoot 'System32\cmd.exe'
    foreach ($case in $Cases) {
      $r = Invoke-Case -FileName $cmdExe -PrefixArgs @('/c', $OriginalCmd) -CaseArgs $case.Args -EnvOverrides $case.Env
      Write-Golden $case.Name 'stdout' (Normalize-WorkspacePath $r.Stdout)
      Write-Golden $case.Name 'stderr' (Normalize-WorkspacePath $r.Stderr)
      Write-Golden $case.Name 'exit' ([string]$r.Exit)
      "{0,-24} exit={1,-5} {2,6} ms" -f $case.Name, $r.Exit, $r.Ms
    }
    Write-Output 'goldens captured from original muse.cmd chain'
  } else {
    if ($TargetExe.Count -eq 0) { throw 'Check mode needs -TargetExe <path> (repeatable)' }
    foreach ($target in $TargetExe) {
      if (-not (Test-Path -LiteralPath $target)) { throw "target not found: $target" }
      Write-Output "=== target: $target ==="
      $targetFail = $false
      foreach ($case in $Cases) {
        $r = Invoke-Case -FileName $target -PrefixArgs @() -CaseArgs $case.Args -EnvOverrides $case.Env
        $actualOut = Normalize-WorkspacePath $r.Stdout
        $actualErr = Normalize-WorkspacePath $r.Stderr
        $gOut = Read-Golden $case.Name 'stdout'
        $gErr = Read-Golden $case.Name 'stderr'
        $gExit = Read-Golden $case.Name 'exit'
        $problems = @()
        if ($null -eq $gOut) { $problems += 'missing golden' }
        else {
          if ($actualOut -cne $gOut) { $problems += 'stdout: ' + (First-Diff $gOut $actualOut) }
          if ($actualErr -cne $gErr) { $problems += 'stderr: ' + (First-Diff $gErr $actualErr) }
          if ([string]$r.Exit -cne $gExit.Trim()) { $problems += "exit: golden=$($gExit.Trim()) actual=$($r.Exit)" }
        }
        if ($problems.Count -gt 0) {
          $targetFail = $true; $overallFail = $true
          "FAIL {0,-24} {1} ms" -f $case.Name, $r.Ms
          foreach ($pr in $problems) { "     $pr" }
        } else {
          "pass {0,-24} exit={1,-5} {2,6} ms" -f $case.Name, $r.Exit, $r.Ms
        }
      }
      # Startup budget: median of 3 --version runs.
      $times = @()
      for ($i = 0; $i -lt 3; $i++) {
        $times += (Invoke-Case -FileName $target -PrefixArgs @() -CaseArgs @('--version') -EnvOverrides $null).Ms
      }
      $sorted = @($times | Sort-Object)
      $median = $sorted[1]
      if ($median -gt $MaxVersionMs) {
        $targetFail = $true; $overallFail = $true
        "FAIL startup-budget median --version {0} ms > {1} ms (runs: {2})" -f $median, $MaxVersionMs, ($times -join ',')
      } else {
        "pass startup-budget median --version {0} ms <= {1} ms (runs: {2})" -f $median, $MaxVersionMs, ($times -join ',')
      }
      if ($targetFail) { Write-Output "RESULT: FAIL $target" } else { Write-Output "RESULT: pass $target" }
    }
  }
} finally {
  # Child env is per-process (ProcessStartInfo); nothing to restore.
}

if ($overallFail) { exit 1 } else { exit 0 }

