#requires -Version 7.0
[CmdletBinding()]
param([Parameter(Mandatory)][string]$Archive)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$previousHome = $env:NOCLIP_HOME
$scratch = Join-Path ([IO.Path]::GetTempPath()) ("cnm-portable-" + [guid]::NewGuid())
[IO.Compression.ZipFile]::ExtractToDirectory((Resolve-Path -LiteralPath $Archive).Path,$scratch)
$binary = Join-Path $scratch 'codex-noclip.exe'
$brokerProcess = $null
$env:NOCLIP_HOME = Join-Path $scratch 'smoke-state'
function Invoke-Mesh { (& $binary @args) | ConvertFrom-Json }
function Start-TestBroker {
    $script:brokerProcess = Start-Process -FilePath $binary -ArgumentList @('start','--port','0','--stale','3') -WindowStyle Hidden -PassThru
    for ($i=0;$i -lt 60;$i++) {
        if ($brokerProcess.HasExited){throw 'Portable broker exited during startup'}
        try { $null=Invoke-Mesh status; return } catch { Start-Sleep -Milliseconds 100 }
    }
    throw 'Portable broker startup timeout'
}
function Stop-TestBroker {
    if ($brokerProcess -and !$brokerProcess.HasExited) {
        $null=Invoke-Mesh stop
        if (!$brokerProcess.WaitForExit(6000)){throw 'Portable broker did not exit'}
    }
}
try {
    Start-TestBroker
    $a=Invoke-Mesh join --profile A --cwd $scratch --mission 'Portable lease holder'
    $c=Invoke-Mesh claim emulator test-device --profile A
    $lease=Invoke-Mesh reserve port 48191 8 'Crash recovery smoke' --profile A
    $b=Invoke-Mesh join --profile B --cwd $scratch --mission 'Portable observer'
    $limit=[DateTime]::UtcNow.AddSeconds(6)
    do {
        $null=Invoke-Mesh heartbeat --profile B
        $s=Invoke-Mesh status
        $peer=$s.agents | Where-Object agent_id -eq $a.agent_id
        if ($peer.health -eq 'STALE'){break}
        Start-Sleep -Milliseconds 250
    } while ([DateTime]::UtcNow -lt $limit)
    if ($peer.health -ne 'STALE' -or ($s.claims | Where-Object id -eq $c.id).state -ne 'STALE') {throw 'Silent client did not expire'}
    if ($s.reservations.id -notcontains $lease.id){throw 'Lease ended before its deadline'}
    do {
        Start-Sleep -Milliseconds 300
        $null=Invoke-Mesh heartbeat --profile B
        $s=Invoke-Mesh status
    } while ($s.reservations.id -contains $lease.id -and [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() -lt $lease.expires+4000)
    $next=Invoke-Mesh reserve port 48191 30 'Reacquired after expiry' --profile B
    if ($next.owner -ne $b.agent_id){throw 'Lease recovery failed'}
    $null=Invoke-Mesh release $next.id --profile B
    Stop-TestBroker
    Start-TestBroker
    $s=Invoke-Mesh status
    if ($s.agents.Count -ne 2 -or @($s.agents|Where-Object health -ne STALE).Count -or $s.reservations.Count){throw 'Restart state inconsistent'}
    [ordered]@{passed=$true;version=(& $binary version);exe_sha256=(Get-FileHash $binary).Hash.ToLowerInvariant();silent_timeout=$true;soft_claim_stale=$true;dead_owner_lease_honored=$true;expired_lease_reacquired=$true;restart_marked_live_peer_stale=$true} | ConvertTo-Json
} finally {
    try { Stop-TestBroker } finally { $env:NOCLIP_HOME=$previousHome }
}
