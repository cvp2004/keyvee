# Runs a local 3-node keyvee cluster for trying things out (Windows PowerShell).
# The same commands as scripts/cluster.sh:
#
#   scripts\cluster.ps1 start        build, then start n1..n3 on ports 7001..7003
#   scripts\cluster.ps1 stop         stop every node
#   scripts\cluster.ps1 kill n2      stop one node (simulate a crash)
#   scripts\cluster.ps1 restart n2   start it again from its data directory
#   scripts\cluster.ps1 wipe         stop everything and delete .\data
#
# Logs: data\<id>.log. Data: data\<id>\.
param(
    [Parameter(Position = 0)][string]$Command,
    [Parameter(Position = 1)][string]$Node
)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot -Parent)

$ids = 'n1', 'n2', 'n3'
$peers = 'n1=localhost:7001,n2=localhost:7002,n3=localhost:7003'

function Start-Node([string]$id) {
    New-Item -ItemType Directory -Force data | Out-Null
    # cmd owns the log redirect, so this PowerShell session doesn't keep the
    # log file open after the node stops.
    $line = "bin\keyveed.exe -id $id -peers $peers -data-dir data/$id 2>> data\$id.log"
    $shell = Start-Process cmd.exe -ArgumentList '/c', $line -WindowStyle Hidden -PassThru
    $node = $null
    for ($i = 0; $i -lt 50 -and -not $node; $i++) {
        Start-Sleep -Milliseconds 100
        $node = Get-CimInstance Win32_Process -Filter "ParentProcessId=$($shell.Id) AND Name='keyveed.exe'"
    }
    if (-not $node) { throw "$id didn't start; see data\$id.log" }
    Set-Content "data\$id.pid" $node.ProcessId
    Wait-Port $id
    "started $id (pid $($node.ProcessId))"
}

# Wait-Port waits up to 5s for the node's port to accept connections.
function Wait-Port([string]$id) {
    $port = 7000 + [int]$id.Substring(1)
    for ($i = 0; $i -lt 50; $i++) {
        $c = [System.Net.Sockets.TcpClient]::new()
        try { $c.Connect('localhost', $port); return }
        catch { Start-Sleep -Milliseconds 100 }
        finally { $c.Dispose() }
    }
    Write-Warning "$id isn't listening on port $port yet; see data\$id.log"
}

function Stop-Node([string]$id) {
    $pidFile = "data\$id.pid"
    if (-not (Test-Path $pidFile)) { return }
    $procId = [int](Get-Content $pidFile)
    try {
        Stop-Process -Id $procId -Force -ErrorAction Stop
        Wait-Process -Id $procId -Timeout 5 -ErrorAction Stop # until it lets go of its files
    } catch {
        if (Get-Process -Id $procId -ErrorAction SilentlyContinue) {
            Write-Warning "couldn't stop $id (pid $procId): $_"
        }
    }
    Remove-Item $pidFile
    "stopped $id"
}

function Get-NodeId {
    if (-not $Node) { throw 'give a node id, e.g. n2' }
    $Node
}

switch ($Command) {
    'start' {
        go build -o bin/ ./cmd/...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        foreach ($id in $ids) { Start-Node $id }
        'try: bin\keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status'
    }
    'stop' { foreach ($id in $ids) { Stop-Node $id } }
    'kill' { Stop-Node (Get-NodeId) }
    'restart' { Start-Node (Get-NodeId) }
    'wipe' {
        foreach ($id in $ids) { Stop-Node $id }
        Start-Sleep -Milliseconds 300 # cmd exits just after its keyveed does
        if (Test-Path data) { Remove-Item -Recurse -Force data }
    }
    default {
        Get-Content $PSCommandPath | Select-Object -Skip 1 -First 8 | ForEach-Object { $_ -replace '^# ?', '' }
        exit 2
    }
}
