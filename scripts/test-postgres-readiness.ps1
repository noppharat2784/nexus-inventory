param(
    [Parameter(Mandatory)]
    [string] $PostgresBin,
    [ValidateRange(0, 100)]
    [int] $ConcurrencyRuns = 0
)

$ErrorActionPreference = 'Stop'
$initdb = Join-Path $PostgresBin 'initdb.exe'
$postgres = Join-Path $PostgresBin 'postgres.exe'
$pgCtl = Join-Path $PostgresBin 'pg_ctl.exe'
foreach ($binary in @($initdb, $postgres, $pgCtl)) {
    if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) {
        throw "PostgreSQL binary missing: $binary"
    }
}

$owner = [Guid]::NewGuid().ToString('N')
$password = [Guid]::NewGuid().ToString('N')
$runId = [Guid]::NewGuid().ToString('N')
$tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath())
$clusterRoot = Join-Path $tempRoot "nexus-g02-$runId"
$data = Join-Path $clusterRoot 'data'
$passwordFile = Join-Path $clusterRoot 'init-password'
$previousUrl = $env:TEST_DATABASE_URL
$previousOwner = $env:TEST_DATABASE_OWNER
$listener = [Net.Sockets.TcpListener]::new([Net.IPAddress]::Loopback, 0)
$listener.Start()
try {
    $port = $listener.LocalEndpoint.Port
} finally {
    $listener.Stop()
}

New-Item -ItemType Directory -Path $clusterRoot | Out-Null
Push-Location (Join-Path $PSScriptRoot '..')
try {
    & $postgres --version
    Set-Content -LiteralPath $passwordFile -Value $password -Encoding ascii
    & $initdb -D $data --username=nexus_g02_test --auth=scram-sha-256 --encoding=UTF8 --locale=C "--pwfile=$passwordFile"
    if ($LASTEXITCODE -ne 0) { throw "initdb failed (exit $LASTEXITCODE)" }
    Remove-Item -LiteralPath $passwordFile

    # Single-user mode targets only the newly initialized data directory, before
    # opening any TCP listener. The Go harness independently verifies the marker.
    @(
        'CREATE DATABASE nexus_g02_test;'
        "COMMENT ON DATABASE nexus_g02_test IS 'nexus-g02:$owner';"
    ) | & $postgres --single -D $data postgres | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "single-user bootstrap failed (exit $LASTEXITCODE)" }

    & $pgCtl start -D $data -l (Join-Path $clusterRoot 'postgres.log') -o "-h 127.0.0.1 -p $port" -w -t 20
    if ($LASTEXITCODE -ne 0) { throw "pg_ctl start failed (exit $LASTEXITCODE)" }

    $env:TEST_DATABASE_OWNER = $owner
    $env:TEST_DATABASE_URL = "postgresql://nexus_g02_test:${password}@127.0.0.1:$port/nexus_g02_test?sslmode=disable"
    foreach ($run in 1..2) {
        Write-Output "Readiness run $run"
        go test -tags=integration -race -count=1 -v ./cmd/... ./internal/...
        if ($LASTEXITCODE -ne 0) { throw "integration run $run failed (exit $LASTEXITCODE)" }
        Write-Output "Integration run $run exited 0"
    }

    if ($ConcurrencyRuns -gt 0) {
        $concurrentTests = '^(TestPostgresConcurrentReservationCapacity|TestPostgresConcurrentReservationTransitions|TestPostgresConcurrentCrossOperations)$'
        Write-Output "Concurrency repetitions: $ConcurrencyRuns"
        go test -tags=integration -race "-count=$ConcurrencyRuns" -v -run $concurrentTests ./cmd/web
        if ($LASTEXITCODE -ne 0) { throw "concurrency repetitions failed (exit $LASTEXITCODE)" }
        Write-Output 'Concurrency repetitions exited 0'
    }

    $env:TEST_DATABASE_OWNER = [Guid]::NewGuid().ToString('N')
    $wrongOwnerResult = go test -tags=integration -count=1 -v ./cmd/web -run '^TestPostgresReadiness$'
    $wrongOwnerExit = $LASTEXITCODE
    $wrongOwnerResult | Write-Output
    if ($wrongOwnerExit -ne 1 -or -not ($wrongOwnerResult -match 'identity or ownership marker did not match')) {
        throw "ownership guard did not reject the mismatched marker as expected (exit $wrongOwnerExit)"
    }
} finally {
    $env:TEST_DATABASE_URL = $previousUrl
    $env:TEST_DATABASE_OWNER = $previousOwner
    Pop-Location

    $resolvedRoot = (Resolve-Path -LiteralPath $clusterRoot).ProviderPath
    if ($resolvedRoot -ne [IO.Path]::GetFullPath((Join-Path $tempRoot "nexus-g02-$runId"))) {
        throw 'Refused cleanup because the temporary cluster path did not match'
    }
    $pidFile = Join-Path $data 'postmaster.pid'
    if (Test-Path -LiteralPath $pidFile) {
        $instance = Get-Content -LiteralPath $pidFile
        if ($instance.Count -lt 4 -or [IO.Path]::GetFullPath($instance[1]) -ne $data -or $instance[3] -ne [string] $port) {
            throw 'Refused cleanup because the PostgreSQL data directory or port did not match'
        }
        & $pgCtl stop -D $data -m fast -w -t 20
        if ($LASTEXITCODE -ne 0) { throw "pg_ctl stop failed (exit $LASTEXITCODE)" }
    }
    Remove-Item -LiteralPath $resolvedRoot -Recurse -Force
}
