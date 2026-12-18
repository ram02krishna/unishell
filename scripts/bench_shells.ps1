param(
    [int]$Lines = 40000,
    [int]$Iterations = 5
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $repoRoot

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("unishell-bench-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null

try {
    $binPath = Join-Path $tmpDir "unishell.exe"
    & go build -o $binPath ./cmd/unishell
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }

    $dataFile = Join-Path $tmpDir "input.txt"
    $sb = New-Object System.Text.StringBuilder
    for ($i = 0; $i -lt $Lines; $i++) {
        if ($i % 20 -eq 0) {
            [void]$sb.AppendLine("2026-12-18 ERROR worker timeout on shard-04 retry=3")
        } else {
            [void]$sb.AppendLine("2026-12-18 INFO request completed status=200 latency=12ms")
        }
    }
    [System.IO.File]::WriteAllText($dataFile, $sb.ToString(), [System.Text.UTF8Encoding]::new($false))
    $sizeMB = [math]::Round((Get-Item $dataFile).Length / 1MB, 2)

    $startupScript = Join-Path $tmpDir "startup.ush"
    [System.IO.File]::WriteAllText($startupScript, "exit 0`n", [System.Text.UTF8Encoding]::new($false))

    $pipeScript = Join-Path $tmpDir "pipeline.ush"
    $fwdData = $dataFile -replace '\\', '/'
    [System.IO.File]::WriteAllText($pipeScript, "cat $fwdData | grep ERROR | wc -l`n", [System.Text.UTF8Encoding]::new($false))

    function Measure-AvgMs([scriptblock]$fn, [int]$iters) {
        # Warm up OS page cache / AV scan on first launch before measuring.
        & $fn | Out-Null
        $total = 0.0
        for ($i = 0; $i -lt $iters; $i++) {
            $sw = [System.Diagnostics.Stopwatch]::StartNew()
            & $fn | Out-Null
            $sw.Stop()
            $total += $sw.Elapsed.TotalMilliseconds
        }
        return [math]::Round($total / $iters, 2)
    }

    Write-Output "Dataset: $Lines lines ($sizeMB MB), $Iterations iterations"
    Write-Output "| Shell | Startup (ms) | Large Pipeline (ms) |"
    Write-Output "| :--- | ---: | ---: |"

    $uniStart = Measure-AvgMs { & $binPath $startupScript | Out-Null } $Iterations
    $uniPipe = Measure-AvgMs { & $binPath $pipeScript | Out-Null } $Iterations
    Write-Output "| unishell | $uniStart | $uniPipe |"

    $psExe = $null
    if (Get-Command powershell -ErrorAction SilentlyContinue) {
        $psExe = "powershell"
    } elseif (Get-Command pwsh -ErrorAction SilentlyContinue) {
        $psExe = "pwsh"
    }
    if ($psExe) {
        try {
            $psStart = Measure-AvgMs { & $psExe -NoProfile -Command "exit 0" | Out-Null } $Iterations
            $psPipe = Measure-AvgMs { & $psExe -NoProfile -Command "(Select-String -Path '$dataFile' -Pattern 'ERROR' -SimpleMatch).Count" | Out-Null } $Iterations
            Write-Output "| $psExe | $psStart | $psPipe |"
        } catch {
            Write-Output "| $psExe | unavailable | unavailable |"
        }
    }

    if (Get-Command cmd -ErrorAction SilentlyContinue) {
        try {
            $cmdStart = Measure-AvgMs { cmd /c exit 0 | Out-Null } $Iterations
            $cmdPipe = Measure-AvgMs { cmd /c "findstr ERROR `"$dataFile`" | find /c /v `"`"" | Out-Null } $Iterations
            Write-Output "| cmd | $cmdStart | $cmdPipe |"
        } catch {
            Write-Output "| cmd | unavailable | unavailable |"
        }
    }

    if ((Get-Command bash -ErrorAction SilentlyContinue) -and ($env:UNISHELL_BENCH_BASH -eq "1")) {
        try {
            $bashStart = Measure-AvgMs { bash -c "true" | Out-Null } $Iterations
            $bashPipe = Measure-AvgMs { bash -c "cat '$fwdData' | grep ERROR | wc -l" | Out-Null } $Iterations
            Write-Output "| bash | $bashStart | $bashPipe |"
        } catch {
            Write-Output "| bash | unavailable | unavailable |"
        }
    }
}
finally {
    if (Test-Path $tmpDir) {
        Remove-Item $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
