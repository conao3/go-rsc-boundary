# CI execution time

One documented opportunity in `.github/workflows/ci.yml`. The setup-go
step disables caching. The module uses only the standard library, so the
reusable work is compilation, including race instrumentation. To evaluate
a cache on Actions, enable setup-go caching with `cache-dependency-path: go.mod`
because this module has no go.sum.

## Cloud VM comparison

Go 1.27.3 linux/amd64, one sequential pass per condition, Python
perf_counter_ns around each subprocess. Use an empty GOCACHE for cold
and reuse it for warm. The warm run forces race tests to execute and
writes a fresh binary. The directory occupies 115 MiB.

| Command | Cold seconds | Warm seconds |
| --- | ---: | ---: |
| `go vet ./...` | 9.605029667 | 0.079181665 |
| `go test -race ./...` (warm adds `-count=1`) | 15.728245749 | 1.554681118 |
| `go build -o /tmp/t26661/ci .` (warm output ci2) | 0.390183845 | 0.333394399 |
| Total | 25.723459261 | 1.967257182 |

Local gross saving is 23.756202079 seconds per warm pass. Queue time,
setup, cache transfer and archive costs are excluded. Hosted net savings
are unverified. Keep the workflow unchanged pending runner measurements.

The single job has per-ref cancellation and a 15-minute timeout. Formatting,
vet, race tests and the normal executable build cover distinct checks.
No Nix or Cargo steps, forced serial jobs, duplicate builds or tools compiled
from source occur. Both actions use release tags matching actions.lock.

WORKFLOW_ACTIONS_LOCK_NEEDED: no
