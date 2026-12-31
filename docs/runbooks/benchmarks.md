# Run Tack benchmarks and profiles

Run Go benchmarks locally to measure FoundationDB transaction counts, allocations, and CPU hot paths before changing storage or rendering code.

Prepare the Docker test runner from the repository root.

```bash
export TACK_TEST_ROOT="$PWD"
docker compose -f docker-compose.test.yml --profile runner build tests
```

## Run MCP search rendering benchmarks

MCP rendering benchmarks use in-memory fixtures and do not require FoundationDB.

1. Run the rendering benchmark with allocation reporting:

   ```bash
   docker compose -f docker-compose.test.yml --profile runner run --rm tests -C adapters/mcp test -run=^$ -bench=BenchmarkRenderSearchPage25 -benchmem ./tools
   ```

2. Choose a temporary directory and export its path as `PROFILE_DIR`. Capture CPU and memory profiles in that directory.

   ```bash
   docker compose -f docker-compose.test.yml --profile runner run --rm \
     -v "$PROFILE_DIR:/profiles" tests -C adapters/mcp test -run=^$ \
     -bench=BenchmarkRenderSearchPage25 -benchmem -outputdir=/profiles \
     -cpuprofile=/profiles/search-render.cpu.prof \
     -memprofile=/profiles/search-render.mem.prof \
     ./tools
   ```

3. Inspect the profile with `go tool pprof`:

   ```bash
   go tool pprof -top "$PROFILE_DIR/search-render.cpu.prof"
   ```

## Run FoundationDB storage benchmarks

FoundationDB benchmarks connect to a real FoundationDB container through `testenv` and report `fdb_tx/op` from the `tack_fdb_tx_total` expvar counter.

1. Run the FoundationDB benchmark suite inside the Docker test network:

   ```bash
   docker compose -f docker-compose.test.yml --profile runner run --rm tests \
     -C server test -tags fdb -run=^$ -bench=BenchmarkFDB -benchmem ./internal/test/integration
   ```

2. Clean up any exited test engine containers if a run stops early:

   ```bash
   make -C ops build BINARY=testenv CMD=./cmd/testenv
   ./ops/dist/testenv down
   ```
