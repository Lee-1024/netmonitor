param([Parameter(Mandatory)][string]$Target)
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$log = 'bin/linux-check.log'
$amd = (Get-FileHash bin/collector-amd64.test).Hash.ToLowerInvariant()
$arm = (Get-FileHash bin/collector-arm64.test).Hash.ToLowerInvariant()
$queueAMD = (Get-FileHash bin/pipeline-amd64.test).Hash.ToLowerInvariant()
$queueARM = (Get-FileHash bin/pipeline-arm64.test).Hash.ToLowerInvariant()
$updaterAMD = (Get-FileHash bin/updater-amd64.test).Hash.ToLowerInvariant()
$updaterARM = (Get-FileHash bin/updater-arm64.test).Hash.ToLowerInvariant()
$archive = 'bin/linux-check.tar.gz'
tar.exe -czf $archive -C bin collector-amd64.test collector-arm64.test pipeline-amd64.test pipeline-arm64.test updater-amd64.test updater-arm64.test
if ($LASTEXITCODE) { throw 'archive failed' }
$script = @'
set -eu
umask 077
work=$(mktemp -d /tmp/netmonitor-test.XXXXXXXX)
cd "$work"
trap 'rm -f collector-amd64.test collector-arm64.test pipeline-amd64.test pipeline-arm64.test updater-amd64.test updater-arm64.test; rmdir "$work"' EXIT
tar -xzf - collector-amd64.test collector-arm64.test pipeline-amd64.test pipeline-arm64.test updater-amd64.test updater-arm64.test
uname -srmo
grep '^PRETTY_NAME=' /etc/os-release
case $(uname -m) in
  x86_64) file=collector-amd64.test; digest=AMD_HASH; queue=pipeline-amd64.test; qhash=QAMD; updater=updater-amd64.test; uhash=UAMD ;;
  aarch64) file=collector-arm64.test; digest=ARM_HASH; queue=pipeline-arm64.test; qhash=QARM; updater=updater-arm64.test; uhash=UARM ;;
  *) exit 2 ;;
esac
echo "$digest  $file" | sha256sum -c -
echo "$qhash  $queue" | sha256sum -c -
echo "$uhash  $updater" | sha256sum -c -
chmod 700 "$file" "$queue" "$updater"
"./$updater" -test.v -test.timeout=45s 2>&1
"./$queue" -test.v -test.timeout=30s -test.run '^Test(SpoolSelfCheck|QueueCrashRecovery|PriorityReserveAndReplay|DurableRetry)$' 2>&1
NETMONITOR_PRIVILEGED=1 "./$file" -test.v -test.timeout=40s -test.run '^(TestDNSStream|TestDNSProtocolIsolationAndTimeout|TestDuplicateTaskLayouts|TestPrivileged(Process|TCP|UDP|Config)Lifecycle)$' 2>&1
'@
$command = $script.Replace('AMD_HASH',$amd).Replace('ARM_HASH',$arm).Replace('QAMD',$queueAMD).Replace('QARM',$queueARM).Replace('UAMD',$updaterAMD).Replace('UARM',$updaterARM).Replace("`r",'')
$info = [Diagnostics.ProcessStartInfo]::new()
$info.FileName = "$env:WINDIR\System32\OpenSSH\ssh.exe"
$info.UseShellExecute = $false
$info.RedirectStandardInput = $true
$info.RedirectStandardOutput = $true
$info.StandardOutputEncoding = [Text.Encoding]::UTF8
foreach ($arg in @('-T','-o','StrictHostKeyChecking=yes','-o','ConnectTimeout=10','--',$Target,$command)) { $info.ArgumentList.Add($arg) }
'Starting SSH' | Set-Content $log
$proc = [Diagnostics.Process]::Start($info)
$read = $proc.StandardOutput.ReadToEndAsync()
$stream = [IO.File]::OpenRead((Resolve-Path $archive).Path)
try { $stream.CopyTo($proc.StandardInput.BaseStream) }
catch { Write-Warning $_ }
finally { $stream.Dispose(); $proc.StandardInput.Close() }
$proc.WaitForExit()
$read.Result | Tee-Object -FilePath $log -Append
"Exit code $($proc.ExitCode)" | Tee-Object -FilePath $log -Append
exit $proc.ExitCode
