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

function Get-Port([string]$id) { 7000 + [int]$id.Substring(1) }

# Get-PortOwner returns the process listening on $port, or $null.
function Get-PortOwner([int]$port) {
    $conn = Get-NetTCPConnection -State Listen -LocalPort $port -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($conn) { Get-Process -Id $conn.OwningProcess -ErrorAction SilentlyContinue }
}

# Get-RunningNode returns node $id's keyveed process: the one its pid file
# names, or else the keyveed listening on its port (a node started by hand).
# The name may be keyveed.exe~: go build renames a running binary it replaces.
function Get-RunningNode([string]$id) {
    $pidFile = "data\$id.pid"
    if (Test-Path $pidFile) {
        $proc = Get-Process -Id ([int](Get-Content $pidFile)) -ErrorAction SilentlyContinue
        if ($proc -and $proc.ProcessName -like 'keyveed*') { return $proc }
    }
    $owner = Get-PortOwner (Get-Port $id)
    if ($owner -and $owner.ProcessName -like 'keyveed*') { $owner }
}

# Assert-CanStart throws if node $id is running or another program holds its port.
function Assert-CanStart([string]$id) {
    $running = Get-RunningNode $id
    if ($running) {
        throw "$id is already running (pid $($running.Id)); stop it first: scripts\cluster.ps1 kill $id"
    }
    $port = Get-Port $id
    $owner = Get-PortOwner $port
    if ($owner) {
        throw "port $port, needed by $id, is in use by $($owner.ProcessName) (pid $($owner.Id)); stop that program first"
    }
}

function Start-Node([string]$id) {
    New-Item -ItemType Directory -Force data | Out-Null
    # cmd owns the log redirect, so this PowerShell session doesn't keep the
    # log file open after the node stops.
    $line = "bin\keyveed.exe -id $id -peers $peers -data-dir data/$id 2>> data\$id.log"
    $shell = Start-Process cmd.exe -ArgumentList '/c', $line -WindowStyle Hidden -PassThru
    $port = Get-Port $id
    for ($i = 0; $i -lt 50; $i++) {
        Start-Sleep -Milliseconds 100
        $owner = Get-PortOwner $port
        if ($owner -and $owner.ProcessName -like 'keyveed*') {
            Set-Content "data\$id.pid" $owner.Id
            return "started $id (pid $($owner.Id))"
        }
        if ($shell.HasExited) { # keyveed exited; cmd exits with it
            $last = Get-Content "data\$id.log" -Tail 3 -ErrorAction SilentlyContinue
            throw "$id exited at startup; last lines of data\${id}.log:`n$($last -join "`n")"
        }
    }
    Write-Warning "$id isn't listening on port $port yet; see data\$id.log"
}

function Stop-Node([string]$id) {
    $proc = Get-RunningNode $id
    if (-not $proc) {
        Remove-Item "data\$id.pid" -ErrorAction SilentlyContinue # left by a node that exited
        return "$id isn't running"
    }
    try {
        Stop-Process -Id $proc.Id -Force -ErrorAction Stop
        Wait-Process -Id $proc.Id -Timeout 5 -ErrorAction Stop # until it lets go of its files
    } catch {
        if (Get-Process -Id $proc.Id -ErrorAction SilentlyContinue) {
            Write-Warning "couldn't stop $id (pid $($proc.Id)): $_"
            return
        }
    }
    Remove-Item "data\$id.pid" -ErrorAction SilentlyContinue
    "stopped $id (pid $($proc.Id))"
}

function Get-NodeId {
    if (-not $Node) { throw 'give a node id, e.g. n2' }
    $Node
}

switch ($Command) {
    'start' {
        foreach ($id in $ids) { Assert-CanStart $id }
        go build -o bin/ ./cmd/...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        foreach ($id in $ids) { Start-Node $id }
        'try: bin\keyvee -endpoints localhost:7001,localhost:7002,localhost:7003 status'
    }
    'stop' { foreach ($id in $ids) { Stop-Node $id } }
    'kill' { Stop-Node (Get-NodeId) }
    'restart' {
        $id = Get-NodeId
        Assert-CanStart $id
        Start-Node $id
    }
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
