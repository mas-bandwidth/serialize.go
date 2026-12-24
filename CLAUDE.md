<!-- HOT:BEGIN -->
## HOT — read before reasoning about this repo

WHAT: pure Go port of the C++ serialize library (mas-bandwidth/serialize, NORMATIVE).
Module `github.com/mas-bandwidth/serialize.go/v2` since v2.0.0 (format 2.0), package
`serialize`; v1.x releases live at the path without /v2. Not the C++ repo,
not serialize.rs, not serialize.modern.

NAME: the package is `serialize`, not `serializego` — deliberate, for short call sites
and to match the C++ namespace, same pattern as nats.go. **Renamed from `goserialize`
on 2026-07-12 and the old module path is FROZEN**: proxy-cached versions keep working,
new versions publish only under serialize.go. Do not "restore" the old path.

THE ONE THAT WILL BITE YOU: STICKY ERRORS AND LOOP CONTROL
On a READ stream the first error LATCHES; every later serialize call is a no-op that leaves
its value unmodified. So any serialized value that controls a loop — a count, a sentinel
bit — **must have its error checked before use**, or a truncated packet spins the loop
forever. That is a DoS, reachable from the wire, and it looks like ordinary code.
`Continue` (continuation-bit polarity) and `Until` (termination-bit polarity) are the
safe primitives. Both polarities exist because the polarity is part of the wire format —
neither is redundant. See docs/reading_untrusted_data.md.

INVARIANTS
- **The wire format is frozen and bit-identical to the C++ library.**
  `TestGoldenWireFormat` pins the 106 byte whole message STANDARD.md prints (the C++
  golden bytes too), and the
  cppcompat CI job round-trips the `compat/` harness against the real C++ library
  (pinned serialize.h) on every push and PR — both directions must decode each other.
  Never change an encoding without coordinating with C++. New features get ported from
  serialize.h, with its tests mirrored and BOTH halves of the compat harness extended.
- **Malicious packet data never panics.** Reads are bounds-checked and range-validated
  and return errors. Panics are reserved for API misuse on the WRITE and MEASURE streams.
  **Since 2.1.1 (IMPLEMENTING.md U9) ALL write and measure misuse panics — the trap —
  and a write/measure stream records NOTHING (Err is always nil)**: bad declarations,
  values outside range/width, non-finite float/double/compressed_float values (no clamp
  of NaN), string too long/ill-formed/NUL, write past the end, Reject on W/M, BitWriter
  over-wide values. Fail on W/M returns its error and records nothing; a W/M object's
  error is returned, not latched. trap_test.go holds it. Do not reintroduce a write latch. Since 2.1 a
  READ stream never panics at all: the same bad declarations refuse with
  ErrValueOutOfRange there (IMPLEMENTING.md U7, U16; uniform_test.go). The fuzz targets enforce this.
  **min == max is legal, not misuse**: the degenerate range costs zero bits (STANDARD.md),
  and every stream accepts it — only an inverted range panics. int_relative's `previous`
  is caller state, not wire data: outside the domain 0..2147483647 it panics on write and
  measure (`WriteStream`, `MeasureStream`) and refuses with `ErrValueOutOfRange` on read
  (`ReadStream`), so never pass a value you just read off the wire.
- **Zero allocations on every serialization path EXCEPT a read that constructs a string.**
  SerializeString allocates only when the content changed. Everything else allocates
  nothing.
- **STANDARD.md, conformance/ and conformance-controls/ are VENDORED VERBATIM** from
  mas-bandwidth/serialize (tools/revendor.sh <tag>); the spec-sync and corpus-sync CI jobs
  fail on drift. This library implements FORMAT VERSION 2.1: the wire carries only
  integers and bytes, and every value has exactly one encoding. TestConformanceCorpus runs
  every corpus vector through the read stream, requires each refusal's REASON, and never
  computes an expectation of its own; TestConformanceControls holds one sabotaged reader
  per refusal rule to exactly its conformance-controls/<rule>.expected list.
- **Format 2.1 (2026-12-24)**: int_relative's bounded tiers hold exactly 4, 16, 256, 4096
  and 65536 values (2-5, 6-21, 22-277, 278-4373, 4374-69909), one bit less each than
  format 2.0. Nothing else on the wire changed; release v2.2.0 carries it.
  TestIntRelativeTiers holds every width. Do not confuse it with release v2.1.0, which
  carried format 2.0.
- **Format 2.0 (2026-10-22)**: float/double are finite only (refused on read AND write as
  ErrNonFiniteFloat; -0 and subnormals bit exact); a non-finite compressed float decode is
  refused, and a declaration whose top decodes to inf panics on write; wstring is GONE;
  SerializeEnd refuses ErrTrailingData then ErrNonzeroPadding and a packet reader must
  call it; int_relative's absolute tier refuses a bounded difference as ErrNonCanonical.
  Every error the library returns is a `Refusal` whose String is the STANDARD.md
  spelling. Do not reintroduce NaN transparency or wstring. Each read side rule lives in
  exactly ONE place, because controls_test.go patches that one line: move a rule and its
  needle moves with it.
- **Write buffers must be a multiple of 8 bytes** (the writer stores qwords). The reader
  accepts any length and detects backing-array slack via `cap()` for branchless window
  loads — 8 bytes for the 32-bit path, 12 for the fused 64-bit path; slack bytes are
  loaded but never interpreted.

DECISIONS THAT READ AS BUGS
- errcheck is deliberately excluded from `_test.go` in `.golangci.yml`.
- The golangci-lint version is pinned in ci.yml; bump it deliberately, not incidentally.
<!-- HOT:END -->

# serialize.go

Pure Go port of the C++ serialize library (github.com/mas-bandwidth/serialize).
Module `github.com/mas-bandwidth/serialize.go/v2`, package name `serialize` (deliberate:
short call sites, matches the C++ namespace; no import alias needed, same pattern as
nats.go). Zero dependencies, no cgo, BSD-3. Renamed from goserialize on 2026-07-12;
the old module path is frozen — proxy-cached versions keep working, new versions are
published only under serialize.go.

## Invariants — never break these

1. **The wire format is frozen and bit-identical to the C++ library.**
   `TestGoldenWireFormat` pins the 106 byte whole message STANDARD.md prints, which
   the C++ test suite pins too, and the cppcompat CI job round trips the `compat/` harness
   against the real C++ library (pinned serialize.h) on every push and PR: the Go
   and C++ streams must be byte identical and each side must decode the other's.
   Never change any encoding without
   coordinating with the C++ library. When adding serialization features, port
   them from serialize.h, mirror its tests, and extend the compat harness (both
   halves).
2. **Malicious packet data never panics.** Every stream read is bounds checked and
   range validated and fails with an error. Panics are reserved for API misuse on the
   write and measure streams, and since 2.1.1 every write/measure misuse panics and
   nothing is latched there (IMPLEMENTING.md U9, trap_test.go).
   The fuzz targets enforce this — keep them passing. A degenerate range where
   min == max is **not** misuse: STANDARD.md defines it as costing zero bits, and
   the ranged integer streams accept it on every width, 32, 64 and 128 (see
   degenerate_test.go). The one exception is SerializeCompressedFloat32, which still
   requires a strict min < max — it is not a ranged operation, its quantization divides
   by the range, and STANDARD.md excludes it by name. SerializeIntRelative's `previous`
   is the caller's own state, never wire data, and lives in the int_relative domain
   0..2147483647: outside that domain it panics on write and measure (`WriteStream`,
   `MeasureStream`) and refuses with `ErrValueOutOfRange` on read (`ReadStream`).
3. **Sticky errors and the control flow rule.** On a read stream the first error
   latches; later serialize calls are no-ops that leave values unmodified. That is
   STANDARD.md's terminal-failure rule satisfied by latch, and only Reset clears it
   (terminal_test.go pins all six failure shapes). Non-mutation is per scalar read; a
   caller-owned slice passed to SerializeBytes is unspecified after a refusal. Therefore
   any serialized value that controls a loop (count, sentinel bit) must have its
   error checked before use, or the loop spins forever on truncated packets — a DoS.
   `Continue` (continuation-bit polarity) and `Until` (termination-bit polarity) are
   the safe sentinel loop primitives; both polarities are needed because the polarity
   is part of the wire format. See docs/reading_untrusted_data.md.
4. **Zero allocations on all serialization paths, except a read that constructs a
   string.** `TestSerializeStringReadEqualContentDoesNotAllocate` (serialize_test.go)
   asserts with `testing.AllocsPerRun` that SerializeString allocates nothing when the
   content is unchanged; it allocates one string when the content differs. The README
   says so in the same words.
5. **Write buffers must be multiples of 8 bytes** (the writer stores qwords). The
   reader accepts any length and detects backing-array slack via cap() to use fully
   branchless window loads (8 bytes for the 32-bit path, 12 for the fused 64-bit path);
   slack bytes are loaded but never interpreted.

## Layout

- `serialize.go` — package doc, sentinel errors, panic messages, BitsRequired(64/128), zigzag
- `int128.go` — the Uint128/Int128 two-lane pair (semantics mirror the C++ emulated
  128 bit types: two's complement wrap, documented shift/division edges)
- `bitpacker.go` — BitWriter (64 bit scratch, LE qword stores), BitReader (branchless
  64 bit windows at byte granularity)
- `stream.go` — Stream interface, Serializer, Continue/Until, compressed float params,
  fixed point params, int-relative buckets
- `write_stream.go` / `read_stream.go` / `measure_stream.go` — the three concrete
  streams; methods are implemented per stream (no shared dispatch) for speed; the
  write stream's byte copy is the generic `writeBytesStream[~[]byte|~string]`
- `serialize_test.go` — ported C++ test suite + golden wire test + DoS termination tests
- `int128_test.go` — 128 bit pair known-answer tests + differentials against math/big
- `fixed_test.go` — fixed point + 128 bit stream tests, golden pins derived from STANDARD.md
- `fuzz_test.go`, `example_test.go` (examples ported from example.cpp)
- `format2_test.go` — the format 2.0 rules no corpus read can see: the reason spellings,
  the finite rule on write and measure, the compressed float declaration check, the
  writer's and measure's end
- `controls_test.go` — the negative controls: the unknown operation, and one sabotaged
  reader per refusal rule (a needle and patch over a scratch copy of the package, run
  with `go test -json`), each held to its vendored .expected list; skipped unless
  `SERIALIZE_FUNCTIONAL=1` is set or `-run` names `TestConformanceControls`
- `compat/` — cross language wire compat harness (`main.go` + `cpp/compat.cpp`, kept
  in lockstep), run by the cppcompat CI job
- `docs/` — the full treatment of reading untrusted data; the README keeps a
  condensed version that links here
- `STANDARD.md`, `conformance/`, `conformance-controls/` — vendored verbatim from
  mas-bandwidth/serialize by `tools/revendor.sh <tag>`, kept honest by the spec-sync and
  corpus-sync CI jobs; `conformance_test.go` runs the corpus
- `terminal_test.go` — the terminal-failure latch, one case per failure shape
- `degenerate_test.go` — the zero-bit degenerate range on every width
- `trap_test.go` — the 2.1.1 rulings: U9 write/measure misuse traps and records nothing,
  U6 measure parity, U15 CopyString with the reference test_copy_string vectors

## Commands

- `go test ./...` — the unit suite (includes a 320MB large-buffer test; `-short` skips it)
- `SERIALIZE_FUNCTIONAL=1 go test -run '^TestConformanceControls$' .` — the negative
  controls, which a plain `go test` skips
- `go test -short -race ./...`
- `go test -fuzz=FuzzReadStream -fuzztime=30s .` (also FuzzRoundTrip)
- `go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@latest run` —
  config in `.golangci.yml`; errcheck is deliberately excluded from `_test.go`
  (the documented sticky-error pattern leaves calls unchecked there)
- `go run golang.org/x/tools/gopls/internal/analysis/modernize/cmd/modernize@latest ./...`
- C++ wire compat harness: see the header comment in `compat/cpp/compat.cpp`

## CI (.github/workflows/ci.yml)

Two tiers, one file. **The per-commit tier finishes inside two minutes**; a job
that cannot does not get deleted, it moves to the nightly tier under the same
job name, so every check still runs somewhere.

Per commit (push/PR): test matrix — ubuntu, windows and macOS on stable Go,
race + shuffle + full. macOS is there because it is the only **arm64** leg and
arm64 is real coverage, not a third copy: `contraction_test.go` and
`precomputed_test.go` pin values that only discriminate under the arm64
backend's FMA contraction (see the v1.8.0 retract in go.mod). Plus lint
(golangci-lint — version pinned in ci.yml, bump deliberately — + modernize +
`go mod tidy -diff`), spec-sync and corpus-sync (STANDARD.md and conformance/
against upstream main), vuln (govulncheck), cross (linux/386 full tests — 32
bit `int` coverage for the int64 bit counts — plus s390x, wasm and wasip1 build
checks), cppcompat (Go ↔ C++ byte-identical round trip against the pinned C++
serialize.h), coverage (func table in the job summary), apicompat on PRs.
`actions/setup-go` caching is on, keyed on go.mod — this module has no
dependencies, so what it restores is the build cache. It pays on windows and
macOS; on linux the six `stable` jobs share one key and the first to finish is
the one that saves, so what the rest restore is arbitrary (linux is not the
roof, so this costs nothing today).

Nightly (`23 6 * * *`, and `workflow_dispatch`): every per-commit job except
`apicompat`, which is PR-only, plus
`test (ubuntu-latest, 1.23.x)` — the go.mod floor, a slow-moving failure — and
`fuzz`, 10m per target against a corpus that persists across runs via
actions/cache. Dependabot bumps action versions weekly.

Nightly conformance (`.github/workflows/nightly-conformance.yml`, `47 5 * * *`, and
`workflow_dispatch`): a functional test on a GitHub-hosted runner. It builds the C/C++
reference at mas-bandwidth/serialize main, certifies its corpus with the reference's own
ctest, then runs `^TestConformance` with `SERIALIZE_CONFORMANCE_ROOT` pointed at that
checkout instead of the vendored copy, and fails on any drift. Dispatch with
`negative_control=true` to see it go red on one flipped upstream byte.

## Conventions

- Method names mirror the C++ API (SerializeBits, SerializeInt, SerializeAlign...);
  accessors follow Go stdlib conventions (`Err()` not `Error()`, no Get prefixes);
  single-method interfaces use -er (`Serializer`).
- Errors are the `Refusal` constants, one per STANDARD.md reason (ErrPastEnd,
  ErrValueOutOfRange, ErrNonzeroPadding, ErrTrailingData, ErrNonFiniteFloat,
  ErrInvalidUTF8, ErrEmbeddedNul, ErrNonCanonical, ErrRejected) — comparable values, no allocation
  (the one exception: a read object whose Serialize returns its own error latches a
  wrapper that is ErrRejected and unwraps to that error, allocated on that refusal only).
- On read failure values are left unmodified (matches C++; documented).
- Comment style follows the C++ library's voice; doc comments explain contracts.
- gofmt, not gofumpt: gofumpt was evaluated and rejected because it explodes the
  compact table-test rows that mirror the C++ test suite.
- Security reports: SECURITY.md (GitHub private vulnerability reporting is enabled).

## Releases

Semver tags; the apicompat CI job (gorelease) suggests the next version. New exported
API = minor bump. v1.0.0 is retracted in go.mod (immediate post-release renames).
History: v1.0.1 naming review, v1.0.2 dead code audit, v1.1.0 Continue, v1.2.0 Until,
v1.2.1 C++ comparison, v1.2.2 examples/badge/CLAUDE.md, v1.2.3 docs/ split, v1.3.0
rename to serialize.go, v1.4.0 measure stream 32 bit fix + compat harness/CI
hardening (minor bump: gorelease counts the added compat package), v1.4.1 CI
action bumps, v1.5.0 relicense to the Más Bandwidth Source License (MBSL) plus
crediting/FUNDING, v1.6.0 fixed point + 128 bit integers ported from serialize.h
(new exported API: Uint128/Int128, SerializeFixed64/128) with the read, write and
string fast paths and the vendored STANDARD.md, v1.7.0 relicense back to BSD
3-Clause (license changes are tagged as minor here) + ignore tending/, v1.8.0
the degenerate range (min == max) costs zero bits — nine guards relaxed from
min >= max to min > max + the STANDARD.md int_relative ladder fix. v2.0.0 format 2.0
(the serialize v2.0.0 standard and corpus): a MAJOR version, so the module path gained
/v2 (Go semantic import versioning: a v2 tag on the bare path is not fetchable), the
v1 retractions stay in v1's go.mod, wstring removed, SerializeEnd added to Stream, the
errors became Refusal values. v2.0.1 the reference pin at v2.0.1 + the object-terminal
control. v2.1.0 standard 2.1: the rejected reason, Reject/Fail/RefusalName, and the
uniform rules U1 to U16 (read declarations refuse). v2.1.1 the 2.1.1 rulings: U9 (write
and measure misuse panics, nothing latches), U6, U15 CopyString. v2.1.2 a flush ends the
write (U11: a write after a partial flush panics on WriteStream and BitWriter), the read
side compressed float declaration refusal, Reject/Fail reach a wrapped read stream, the
cppcompat pin at v2.1.4; same wire. v2.2.0 format 2.1: int_relative's bounded tiers one
bit narrower, a wire change, cppcompat pin at v2.3.0. Release order is release-check.yml's: dispatch it on main
at the release commit, green, THEN tag (the tag push is the publish), then prime the proxy. Tags up
to v1.2.3 predate the rename and declare the goserialize module path, so they are
not fetchable as serialize.go — v1.3.0 is the first valid version of the new path
(gorelease/apicompat cannot compare against the pre-rename tags). After
tagging, prime the
module proxy: `curl https://proxy.golang.org/github.com/mas-bandwidth/serialize.go/v2/@v/<tag>.info`.
