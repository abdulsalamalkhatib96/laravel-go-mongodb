# Benchmark procedure

Run against a disposable MongoDB database, never production. The integration
benchmark seeds 100 and 1000 parents with two children each and creates a
foreign-key index. It compares batched loading with one lookup per parent.
Connection creation, setup and cleanup are excluded from measured time.

```sh
MONGODB_TEST_URI=mongodb://localhost:27017 go test -run '^$' \
  -bench 'Benchmark(QueryBuild|BatchedRelations)' -benchmem -count=3
```

The CI smoke benchmark uses three iterations per subtest. Use a longer run
with repeat counts and representative document sizes, indexes and network
latency for production decisions. Report ns/op, B/op and allocs/op along with
MongoDB version, topology and hardware. Do not interpret local benchmark
results as production throughput. Check explain("executionStats") for the
foreign-key index before deploying large relationship workloads.

The command monitor integration test separately verifies the actual number
of find commands for a batched relation.


## Bounded streaming reads

```sh
MONGODB_TEST_URI=mongodb://localhost:27017 go test -run '^$' -bench BenchmarkBoundedRead -benchtime=10x -benchmem -count=3 .
```

The benchmark compares Get (materializes 1000 typed rows), ForEach (visitor-based decoding with batch size 100) and the equivalent official-driver cursor. All use the same _id sort and row count. ForEach honors the normal default/max result limit, not an unbounded collection traversal; use keyset pages for more than one bounded result set. The concurrent real-database test runs 16 callers against a shared immutable query. These are bounded regression/smoke results, not a production workload certification.
