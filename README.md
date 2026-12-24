# Introduction

[![CI](https://github.com/mas-bandwidth/serialize.go/actions/workflows/ci.yml/badge.svg)](https://github.com/mas-bandwidth/serialize.go/actions/workflows/ci.yml) [![Go Reference](https://pkg.go.dev/badge/github.com/mas-bandwidth/serialize.go/v2.svg)](https://pkg.go.dev/github.com/mas-bandwidth/serialize.go/v2)

![serialize.go logo with a packed row of colored blocks](images/serialize.png)

**serialize.go** is a simple bitpacking serializer for Go.

It is a pure Go port of the C++ [serialize](https://github.com/mas-bandwidth/serialize) library, with no native code. The two libraries produce bit-for-bit identical output, so streams written by one language can be read by the other. This is pinned down by a golden wire format test whose bytes are the whole message STANDARD.md prints, the same bytes the C++ test suite pins.

If you would rather not write serialize functions by hand, [Schema](https://github.com/mas-bandwidth/schema) generates them for Go and many other languages from one definition of your data. The packet code it generates for Go uses this library as its runtime.

The wire format is specified in [STANDARD.md](STANDARD.md), vendored here verbatim from the [serialize](https://github.com/mas-bandwidth/serialize) repository along with the shared conformance corpus in [conformance/](conformance); CI fails if any copy drifts from upstream. **This library implements format version 2.1**: the wire carries only integers and bytes, and every value has exactly one encoding. Every vector in the corpus runs through the read stream in `TestConformanceCorpus`, which discovers the directory rather than naming its files: a vector whose operation it cannot drive fails the run, and a refused vector must be refused for the reason it states. Vectors marked `writer = canonical` are re-emitted through the write stream and compared byte for byte, vectors carrying `writer_input` hand the writer that input and compare its bytes, and vectors carrying `measure_at_least` are checked against the measure stream's floor. `TestConformanceControls` proves the runner responds: for each refusal rule it runs a reader with that one rule deleted against the corpus, and requires it to fail exactly the vectors [conformance-controls/](conformance-controls) names.

Release 2.2.0 carries format 2.1, which changes one operation on the wire, `int_relative`. Its five bounded tiers now hold exactly 4, 16, 256, 4096 and 65536 values (differences 2 to 5, 6 to 21, 22 to 277, 278 to 4373 and 4374 to 69909), so their payloads are 2, 4, 8, 12 and 16 bits, each one bit less than in format 2.0, and the absolute tier starts at a difference of 69910. **A 2.1 endpoint and a 2.0 endpoint do not interoperate through `int_relative`**: each misreads the other's field, usually accepting a wrong value, and reads what follows from the wrong bit, so upgrade both ends together. Every other operation keeps its exact bytes, and a protocol that never calls `SerializeIntRelative` is unaffected. The Go API is unchanged. (Release 2.1.0 of this module is not format 2.1: it carried format 2.0.)

Format 2.0 is a major version of this module, `github.com/mas-bandwidth/serialize.go/v2`. What changed from 1.1, and what it breaks:

* `float` and `double` carry finite values only. NaN and the infinities are refused on read with `ErrNonFiniteFloat`, and are write misuse on write: since 2.1.1 the writer panics on them. Negative zero and the subnormals travel bit exact.
* A `compressed_float` decode that is not finite is refused with `ErrNonFiniteFloat`, and a declaration whose top decodes to an infinity panics on write.
* `SerializeWideString` is gone. Text travels as `SerializeString`, which is UTF-8.
* `SerializeEnd` is new, on every stream and on the `Stream` interface. A packet reader calls it after the top level object: it refuses a byte left over with `ErrTrailingData` and a set padding bit with `ErrNonzeroPadding`.
* `int_relative`'s absolute tier carrying a difference a bounded tier takes is refused with `ErrNonCanonical`.
* Every refusal names its rule. The errors are values of type `Refusal`, one per reason in STANDARD.md's closed list, and `Refusal.String` spells the reason exactly as the standard does (`past_end`, `value_out_of_range`, `nonzero_padding`, `trailing_data`, `non_finite_float`, `invalid_utf8`, `embedded_nul`, `non_canonical`). `ErrOverflow` is now `ErrPastEnd` and `ErrAlign` is now `ErrNonzeroPadding`; a string with a NUL is `ErrEmbeddedNul` and one that is not UTF-8 is `ErrInvalidUTF8`, where 1.1 said `ErrValueOutOfRange` for both.

Standard 2.1 (still format 2.0, so the wire is unchanged) adds the ninth reason, `rejected` (`ErrRejected`): the caller's own refusal of a value whose bytes were well formed. Call `ReadStream.Reject`, or `serialize.Reject(stream)` from a unified serialize function, to refuse a read; a nested object whose `Serialize` method returns an error with nothing refused inside it latches `ErrRejected` too, wrapping that error so `errors.Is` still finds it. It goes through the same latch as every other refusal, so it is terminal and the first reason wins. `Reject` is read only: on a write or measure stream it is caller misuse and, since 2.1.1, panics; `Fail` is the call that works on every stream.

Standard 2.1 also makes the family's uniform rules normative (IMPLEMENTING.md U1 to U16), and this release keeps them, each proved in `uniform_test.go`:

* A read stream never panics, whatever the caller declares. A bad declaration on read (a bit count outside its range, `min > max`, a fixed point bound outside its Q format, a compressed float declaration or precomputed constants that cannot be derived, a string `bufferSize` below 1, a negative `int_relative` `previous`) refuses with `ErrValueOutOfRange`, and a stream that already refused keeps its first reason. The write and measure streams still panic on the same declarations.
* A writer never sends bytes that differ from the caller's value: `SerializeBits` and `SerializeBits64` catch a value wider than its field instead of masking it, and `SerializeString` catches text with a NUL or that is not well-formed UTF-8, on write and measure. Since 2.1.1 each of these panics (below).
* `SerializeBytes` and `SerializeString` check room for the whole operation before writing any of it, so a write that does not fit leaves no length or align bits behind.
* A compressed float declaration whose `delta` or `delta / resolution` is not finite panics on write and measure, and the measure stream panics on a top decode that is not finite, as the writer already did. Precomputed constants must have `maxIntegerValue` in `[1, 4294967040]`.
* `ReadStream.Fail(reason)`, and `serialize.Fail(stream, reason)` from a unified serialize function, refuse a read with a reason of your choosing; a reason outside the closed list latches `ErrRejected`. `RefusalName(err)` gives the family name of any stream error, `"none"` for nil.

Standard 2.1.1 (still format 2.0, the wire is unchanged) settles write misuse on one mechanism for the whole family, the trap (IMPLEMENTING.md U9). **Write and measure misuse panics at the call**, before any bit of the operation is written, and a write or measure stream records nothing. This breaks callers that checked a write's error for misuse: in 2.1.0 these returned and latched an error, and now they panic:

* a value outside its range (`SerializeInt`, `SerializeInt64`, `SerializeInt128`, `SerializeFixed64`, `SerializeFixed128`) or wider than its bit width (`SerializeBits`, `SerializeBits64`, and `BitWriter.WriteBits`, which used to mask);
* a `float`, `double` or `compressed_float` value that is NaN or an infinity (`compressed_float` used to clamp it into range);
* string text longer than `bufferSize - 1`, holding a NUL, or not well-formed UTF-8;
* an `int_relative` whose `current` is not above `previous`;
* a write that does not fit the room left in the buffer (`ErrPastEnd` is a reader's reason only now);
* `Reject` on a write or measure stream.

Go has no unchecked build, so the trap fires in every run, as the C++ reference's asserts do in a debug build. The read stream is unchanged: it never panics, and every refusal is a value. `WriteStream.Err` and `MeasureStream.Err` always return nil. `Fail` on a write or measure stream returns its error and records nothing, and a nested object whose `Serialize` returns an error on a write or measure makes `SerializeObject` return that error, recorded nowhere. The new `CopyString(source, destSize)` is the reference's `serialize_copy_string`: the longest prefix of `source` that fits a `destSize` byte string buffer without ending inside a character, so you can bound a string before writing it (IMPLEMENTING.md U15).

Release 2.1.2 (still format 2.0, the wire is unchanged; the C++ compatibility gate is pinned to serialize v2.1.4) changes behaviour in three places:

* A flush ends the write (IMPLEMENTING.md U11). After a `WriteStream.Flush` that stored a partial word, any write that carries a bit panics with the overflow trap; after a `BitWriter.FlushBits` that stored a partial word, `WriteBits` and `WriteBytes` panic. A flush on a word boundary, and `Reset`, leave the writer usable.
* `ReadStream.SerializeCompressedFloat32` refuses a declaration whose `delta` or `delta / resolution` is not finite with `ErrValueOutOfRange` before reading any bits, as the write and measure streams already panic on it.
* `serialize.Reject` and `serialize.Fail` reach a read stream wrapped in your own `Stream` type, through its `Reject` and `Fail` methods. Before, `Reject` panicked on such a stream and `Fail` returned the reason without recording it.

It has the following features:

* Serialize a bool with only one bit
* Serialize any integer value from [1,64] bits writing only that number of bits to the buffer
* Serialize signed integer values with [min,max] writing only the required bits to the buffer
* Serialize floats, doubles, compressed floats, strings, byte arrays, and integers relative to another integer, in the non-negative `int32` domain
* Serialize fixed point values with a Q format and [min,max] bounds in whole units, writing only the required bits — round trips are exact, unlike compressed floats. Wide formats like Q112.16 work via the 128 bit pair
* Serialize 128 bit integers: `Uint128` raw at a full 128 bits, `Int128` ranged in only the bits its range needs — and where that range fits 64 bits the bytes are identical to `SerializeInt64`
* Alignment support so you can align your bitstream to a byte boundary whenever you want
* Unified serialization through the `Stream` interface, so you can write one function that handles read, write and measure
* Zero allocations on the concrete stream types (`*WriteStream`, `*ReadStream`, `*MeasureStream`) and when passing fields of a preallocated struct through `Stream` (passing a local variable by pointer through the `Stream` interface escapes to the heap in Go), except a read that constructs a string: `SerializeString` allocates the value it hands back when its content changed
* Every read is bounds checked and range validated, so maliciously crafted packets fail with errors instead of panicking, and every error names the rule that refused the packet. A read stream never panics on a caller's bad declaration either: it refuses it with `ErrValueOutOfRange`

If this library helps you, **[please support it](https://www.patreon.com/MasBandwidth/membership)**

# Usage

The module is published on the Go module proxy under its import path, so it
installs like any other Go dependency:

```
go get github.com/mas-bandwidth/serialize.go/v2
```

That resolves the newest release. Append `@` and a tag to pin a specific one.
The `consumer` CI job builds a fresh module outside this repository, installs
this one from the proxy, and round trips a message through it, so the install
line above is checked on every push and every night rather than claimed.
The package name is `serialize`, so no import alias is needed:

```go
import "github.com/mas-bandwidth/serialize.go/v2"
```

You can use the bitpacker directly:

```go
buffer := make([]byte, 256)

writer := serialize.NewBitWriter(buffer)

writer.WriteBits(0, 1)
writer.WriteBits(1, 1)
writer.WriteBits(10, 8)
writer.WriteBits(255, 8)
writer.WriteBits(1000, 10)
writer.WriteBits(50000, 16)
writer.WriteBits(9999999, 32)
writer.FlushBits()

reader := serialize.NewBitReader(writer.Data())

a := reader.ReadBits(1)
b := reader.ReadBits(1)
c := reader.ReadBits(8)
d := reader.ReadBits(8)
e := reader.ReadBits(10)
f := reader.ReadBits(16)
g := reader.ReadBits(32)
```

Or you can write serialize methods for your types:

```go
type Vector struct {
    X, Y, Z float32
}

func (v *Vector) Serialize(stream serialize.Stream) error {
    stream.SerializeFloat32(&v.X)
    stream.SerializeFloat32(&v.Y)
    stream.SerializeFloat32(&v.Z)
    return stream.Err()
}

type RigidBody struct {
    Position        Vector
    Orientation     Quaternion
    LinearVelocity  Vector
    AngularVelocity Vector
    AtRest          bool
}

func (b *RigidBody) Serialize(stream serialize.Stream) error {
    stream.SerializeObject(&b.Position)
    stream.SerializeObject(&b.Orientation)
    stream.SerializeBool(&b.AtRest)
    if !b.AtRest {
        stream.SerializeObject(&b.LinearVelocity)
        stream.SerializeObject(&b.AngularVelocity)
    } else if stream.IsReading() {
        b.LinearVelocity = Vector{}
        b.AngularVelocity = Vector{}
    }
    return stream.Err()
}
```

One serialize function handles write, read and measure:

```go
// write
writeStream := serialize.NewWriteStream(buffer)
if err := body.Serialize(writeStream); err != nil {
    // handle error
}
writeStream.Flush()
packet := writeStream.Data()

// read: the object, then its end, which refuses trailing bytes and set padding
readStream := serialize.NewReadStream(packet)
if err := body.Serialize(readStream); err != nil {
    // packet is truncated, corrupt or malicious
}
if err := readStream.SerializeEnd(); err != nil {
    // packet carries more than the object
}

// measure
measureStream := serialize.NewMeasureStream()
body.Serialize(measureStream)
bytesRequired := measureStream.BytesProcessed()
```

A packet reader must read the end after the top level object (STANDARD.md, "end"). Without it, trailing bytes and padding go unexamined, and one value no longer has exactly one byte sequence. The end writes nothing and measures nothing, so a unified serialize function for a whole packet can carry it too.

On a read stream errors are sticky: the first failure latches on the stream and every later serialize call returns it without touching the stream. That is why serialize functions can simply call one serialize method per field and return `stream.Err()` at the end — or check every call, if you prefer early exits.

Writes are the caller's responsibility. On a write or measure stream, misuse — a value outside its range or bit width, a non-finite float, text that is too long, ill-formed or holds a NUL, a write that does not fit the buffer — **panics at the call** (IMPLEMENTING.md U9, the trap), and nothing is recorded: `Err` is always nil there. Bound a string with `serialize.CopyString(s, bufferSize)` before writing it if it may be too long.

If you want separate read and write functions instead of unified ones, use the concrete `*ReadStream` and `*WriteStream` types directly: they have the same methods as the `Stream` interface, with no dynamic dispatch.

# Reading untrusted data

Packets come from the network and can be truncated or maliciously crafted. Every read is bounds checked and range validated, and the first failure latches an error on the stream: from then on every serialize call is a no-op that returns the same error and **leaves values unmodified**. The error is a `serialize.Refusal` naming the rule that refused the packet, and the stream keeps the first one: later refusals are its echoes.

A failure is terminal, as the wire format requires: nothing after a failed read has a defined position, so nothing after it is interpretable. Only `Reset` — pointing the stream at a new buffer — clears the latch. The one value a refused read does not promise to leave alone is a caller-owned byte slice passed to `SerializeBytes`: treat its contents as unspecified after a failure.

That last property implies one rule: **a value that controls how much more work your serialize function does — a loop count or a continuation bit — must have its error checked before you use it.** A loop that waits for a serialized value to change will wait forever on a truncated packet, because failed reads never update values. That is a denial of service vector.

For sentinel-driven loops, use `serialize.Continue` (a true bit before each element) or `serialize.Until` (a true bit terminating the sequence), which fold the stream error state into the loop condition in the style of `bufio.Scanner`:

```go
hasNext := len(items) > 0 // when writing: true if there is a first element
i := 0
for serialize.Continue(stream, &hasNext) {
    // ... serialize element i ...
    i++
    if stream.IsWriting() {
        hasNext = i < len(items)
    }
}
if err := stream.Err(); err != nil {
    return err
}
```

For count-driven loops, check the error on the count before looping (passing a field of the preallocated struct, such as `&p.numItems`, avoids escaping a local variable through the `Stream` interface):

```go
if err := stream.SerializeInt(&p.numItems, 0, MaxItems); err != nil {
    return err
}
```

The failure modes, why both sentinel polarities exist, and why loops that follow these rules are always bounded by the packet size are covered in [docs/reading_untrusted_data.md](docs/reading_untrusted_data.md).

# Performance

Calling serialization methods on the concrete stream types (`*WriteStream`, `*ReadStream`, `*MeasureStream`) or passing fields of a preallocated struct through the `Stream` interface performs zero heap allocations (passing a local variable by pointer through the `Stream` interface causes the variable to escape to the heap in Go), with one exception: a read that constructs a string allocates it. `SerializeString` allocates only when the incoming bytes differ from what `*value` already holds, so re-reading stable strings into the same value costs nothing. Everything else — every integer, relative int, float, compressed float, fixed point, 128 bit, byte array and align path, on all three streams — allocates nothing. Benchmarking for the serialize family lives in [mas-bandwidth/schema](https://github.com/mas-bandwidth/schema)'s data-driven bench, which measures the generated codecs across every language on one corpus.

Reads are fastest with at least 12 bytes of slack in the backing array beyond the packet, as when packets are sliced out of one large receive buffer. If another goroutine writes into that buffer while a packet is being read, slice the packet with a three-index slice (`buffer[start:end:end]`): see Limitations.

# Limitations

* Write buffer sizes must be a multiple of 8 bytes, because the bit writer flushes qwords to memory. Bytes past the end of the written data are only ever written as zeros. Buffers do not need any particular alignment.
* Read buffers may be any number of bytes. For the fastest reads, keep at least 12 bytes of slack in the backing array beyond the packet data — for example, read packets into a large buffer and slice the packet out of it. The reader detects the slack via `cap()` and takes one branch per window load, selecting the window source: with slack, every load comes straight from the buffer; without slack, reads near the end of the buffer load their window from a small zero padded tail copied at `Reset`. Slack (or padding) bytes are loaded but never interpreted. (This number is 12 since v1.14.0 and was 7 through v1.13.0, because the 64 bit window load now reaches twelve bytes.)
* The reader loads up to 12 bytes of the backing array past `len(data)`, up to `cap(data)`. Those bytes are never interpreted, but they are read, so if another goroutine may write them while the packet is read (for example, the next packet being received into the same buffer), cap the packet's capacity at its length with a three-index slice, `data[:n:n]`. The reader then sees no slack and loads its final windows from the zero padded tail, touching only the packet's own bytes.
* Buffer sizes are effectively unlimited, because bit counts are stored in 64 bit signed integers.
* `SerializeIntRelative` works in the `int_relative` domain, 0 to 2147483647 (STANDARD.md). `previous` is your own state and never arrives off the wire, so on write and measure a negative `previous`, or a `current` not above it, is API misuse and panics; on read a negative `previous` refuses with `ErrValueOutOfRange`. On read the reconstruction is checked in every tier: a value that leaves the domain, or that does not exceed `previous`, fails with `ErrValueOutOfRange` and leaves the destination unwritten.
* `SerializeIntRelative`'s absolute tier carries only differences above 69909, the last bounded tier's top: one that carries a smaller difference has a second encoding, and fails with `ErrNonCanonical`.
* `SerializeString` carries well-formed UTF-8 with no NUL, and hands a well-formed payload back byte for byte: no normalization, no replacement character, no stripped byte order mark. The writer and the measure check it and panic on a string that breaks the rule (IMPLEMENTING.md U4, U9); a reader refuses one with `ErrEmbeddedNul` or `ErrInvalidUTF8`.

# Author

The author of this library is Glenn Fiedler.

Open source libraries by the same author include: [serialize](https://github.com/mas-bandwidth/serialize), [netcode](https://github.com/mas-bandwidth/netcode), [reliable](https://github.com/mas-bandwidth/reliable) and [yojimbo](https://github.com/mas-bandwidth/yojimbo)

If you find this software useful, please consider [becoming a supporter](https://www.patreon.com/MasBandwidth/membership). Thanks!

# License

[BSD 3-Clause](LICENSE).

## Crediting

Licensed [BSD 3-Clause](LICENSE), which asks only that you keep the copyright
notice. Credit is not required — but if you would like to give it:

> serialize.go by Glenn Fiedler and Rowan Claude

Free to use, source open, credit required. Fair credit keeps open source honest.
