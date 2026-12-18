# UniShell Benchmarks & Performance Profiling

This document summarizes Go microbenchmarks (`testing.B`), `pprof` CPU/memory bottleneck fixes, and cross-shell comparison timings collected in Week 11.

## Machine & Environment Specs

- **CPU:** 11th Gen Intel(R) Core(TM) i5-1135G7 @ 2.40GHz (8 logical processors)
- **OS:** Microsoft Windows NT 10.0.26300.0 (`windows/amd64`)
- **Go:** `go version go1.27.5 windows/amd64`
- **Large-File Dataset:** `40,000` lines (`~2.24 MB`, 1 matching `ERROR` line per 20 lines)

---

## Go Microbenchmarks (Before vs. After `pprof` Optimizations)

| Benchmark | Before (`ns/op` / MB/s / allocs) | After (`ns/op` / MB/s / allocs) | Improvement |
| :--- | :--- | :--- | :--- |
| `BenchmarkLex-8` (`internal/lexer`) | `6,080 ns/op` · `32.73 MB/s` · `10,952 B/op` · `78 allocs` | — *(baseline)* | — |
| `BenchmarkParse-8` (`internal/parser`) | `11,033 ns/op` · `18.04 MB/s` · `15,568 B/op` · `135 allocs` | — *(baseline)* | — |
| `BenchmarkBuiltinCatLargeFile-8` | `1,197,869 ns/op` · `1926.76 MB/s` · `4,621,945 B/op` · `8 allocs` | `507,924 ns/op` · `4543.99 MB/s` · `467 B/op` · `3 allocs` | **2.36x faster**, **99.99% less memory** |
| `BenchmarkBuiltinGrepLargeFile-8` | `4,185,868 ns/op` · `551.38 MB/s` · `5,443,080 B/op` · `10,024 allocs` | `2,662,874 ns/op` · `866.73 MB/s` · `135,125 B/op` · `30 allocs` | **1.57x faster**, **97.5% less memory**, **99.7% fewer allocs** |
| `BenchmarkBuiltinWCLargeFile-8` | `7,515,979 ns/op` · `307.08 MB/s` · `8,498,499 B/op` · `21 allocs` | `3,884,451 ns/op` · `594.16 MB/s` · `895 B/op` · `11 allocs` | **1.93x faster**, **99.99% less memory** |
| `BenchmarkPipelineThroughput-8` (`cat \| grep \| wc`) | `8,324,230 ns/op` · `91.78 MB/s` · `4,810,263 B/op` · `4,200 allocs` | `1,809,744 ns/op` · `422.16 MB/s` · `150,880 B/op` · `136 allocs` | **4.60x faster**, **96.9% less memory**, **96.8% fewer allocs** |

---

## `pprof` Bottleneck Analysis & Fixes

1. **Full-file reads (`os.readFileContents`, 43.45% allocs) + eager `\r\n` string normalization (`normalizeLines`, 33.59% allocs)**
   - **Before (`2s` memprofile = `16,114.70 MB` total alloc_space):** `cat`, `wc`, and `grep` read the entire file via `os.ReadFile` and allocated a second full `string` copy via `strings.ReplaceAll(string(data), "\r\n", "\n")`.
   - **Fix (`internal/builtins/help.go`, `internal/builtins/fs.go`, `internal/builtins/text.go`):** Replaced whole-file buffering in `cat`, `wc`, and `grep` with `streamInputSources`, a pooled 64 KB buffer (`sync.Pool`), and chunked CRLF stripping (`streamNormalized` with zero-copy fast path when `\r` is absent).
   - **After (`2s` memprofile = `170.16 MB` total alloc_space):** **94.7x** drop in total allocated memory.

2. **`wc` word-slice allocation (`strings.Fields`, 19.48% CPU) + `grep` full-line slice allocation (`splitLines` / `matchLines`, 13.21% allocs)**
   - **Before:** `wc` allocated a `[]string` slice containing every whitespace-separated word in the file just to compute `len(strings.Fields(norm))`, while `grep` split the entire input into `[]string` lines and formatted matched lines via `strings.Builder` + `fmt.Fprintf`.
   - **Fix (`internal/builtins/text.go`):** Replaced `wc` with a single-pass streaming counter (`countStreamWC`) using an `[256]bool` ASCII whitespace lookup table, and replaced `grep` with `matchReader` using `bufio.Reader.ReadSlice('\n')`, zero-copy `re.Match(line)`, and a reusable scratch buffer flushed through `bufio.Writer`.

---

## Shell Comparison (Startup & Large-Text Pipeline)

Reproduce locally via `scripts/bench_shells.ps1` (Windows) or `scripts/bench_shells.sh` (Linux/macOS):

- **Startup task:** run `exit 0` (`true` on POSIX)
- **Large pipeline task (`40,000` lines / `2.24 MB`):** `cat <file> | grep ERROR | wc -l` (`Select-String` on PowerShell, `findstr | find /c /v ""` on `cmd`)
- **Methodology:** 1 warmup launch + 5 timed iterations (averaged)

| Shell | Startup (ms) | Large Pipeline (ms) |
| :--- | ---: | ---: |
| `unishell` | `16.91` | `21.51` |
| `cmd` | `16.83` | `41.07` |
| `powershell` (Windows PowerShell 5.1) | `209.03` | `480.85` |

> On Linux/macOS machines where `bash`, `zsh`, or `pwsh` are installed, run `./scripts/bench_shells.sh` to append POSIX shell rows.
