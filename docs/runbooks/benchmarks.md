# Run Tack benchmarks and profiles

Run Go benchmarks locally to measure FoundationDB transaction counts, allocations, and CPU hot paths before changing storage or rendering code.

## Run MCP search rendering benchmarks

MCP rendering benchmarks use in-memory fixtures and do not require FoundationDB.

1. Run the rendering benchmark with allocation reporting:

   ```bash
   go test -tags fdb -run=^$ -bench=BenchmarkRenderSearchPage25 -benchmem ./internal/adapters/mcp/tools
   ```

2. Capture CPU and memory profiles into a temporary directory under `/Volumes/ExternalStorage/tmp`:

   ```bash
   go test -tags fdb -run=^$ -bench=BenchmarkRenderSearchPage25 -benchmem \
     -cpuprofile=/Volumes/ExternalStorage/tmp/search-render.cpu.prof \
     -memprofile=/Volumes/ExternalStorage/tmp/search-render.mem.prof \
     ./internal/adapters/mcp/tools
   ```

3. Inspect the profile with `go tool pprof`:

   ```bash
   go tool pprof -top /Volumes/ExternalStorage/tmp/search-render.cpu.prof
   ```

## Run FoundationDB storage benchmarks

FoundationDB benchmarks connect to a real FoundationDB container through `internal/testenv` and report `fdb_tx/op` from the `tack_fdb_tx_total` expvar counter.

1. Run the FoundationDB benchmark suite inside the Docker test network:

   ```bash
   docker compose -f docker-compose.test.yml run --rm test \
     go test -tags fdb -run=^$ -bench=BenchmarkFDB -benchmem ./internal/test/integration
   ```

2. Clean up any exited test engine containers if a run stops early:

   ```bash
   make test-env-down
   ```
