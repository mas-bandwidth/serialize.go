package serialize

import (
	"math"
	"strings"
	"unicode/utf8"
)

// Stream is the unified serialization interface implemented by WriteStream, ReadStream
// and MeasureStream. It is the Go equivalent of the templated stream parameter in the
// C++ serialize library: write one serialize function against Stream and it handles
// write, read and measure.
//
// All serialize methods take pointers so the same call reads or writes the value
// depending on the stream. Use IsWriting and IsReading inside serialize functions for
// logic that differs between the two, such as initializing fields that are not sent.
//
// On a read stream errors are sticky: the first failure latches on the stream and every
// later serialize call returns it without touching the stream, so you can either check
// every call or serialize a whole object and check Err once at the end. A failure is
// terminal, which is what the wire format requires of a reader, and only ReadStream.Reset
// clears it. The one rule: a value that controls a loop must have its error checked
// before the loop runs, because after an error the value is never updated again. See
// Continue and the Serializer documentation.
//
// On a write or measure stream, misuse is not an error: a value outside its range or bit
// width, a non-finite float, double or compressed float value, a bad declaration, string
// text that is too long, ill-formed or holds a NUL, or a write that does not fit the room
// left panics at the call, before any of the operation is written (IMPLEMENTING.md U9,
// the trap; Go has no unchecked build, so it traps in every run). A write or measure
// stream records nothing, and its Err is always nil.
type Stream interface {
	// IsWriting returns true if the stream writes or measures values (WriteStream and
	// MeasureStream), and false if it reads them.
	IsWriting() bool

	// IsReading returns true if the stream reads values (ReadStream).
	IsReading() bool

	// SerializeBits serializes the low order bits of an unsigned integer. bits must be
	// in [1,32]. A value in [0,31] can be serialized with just 5 bits and so on.
	SerializeBits(value *uint32, bits int) error

	// SerializeBits64 serializes the low order bits of a 64 bit unsigned integer.
	// bits must be in [1,64].
	SerializeBits64(value *uint64, bits int) error

	// SerializeInt serializes a signed integer in [min,max], writing only the number of
	// bits required to represent the range. On read the value is guaranteed to be in
	// [min,max] if the call succeeds.
	SerializeInt(value *int32, min, max int32) error

	// SerializeInt64 serializes a signed 64 bit integer in [min,max], writing only the
	// number of bits required to represent the range. The full 64 bit range is supported.
	SerializeInt64(value *int64, min, max int64) error

	// SerializeInt128 serializes a signed 128 bit integer in [min,max], writing only
	// the number of bits required to represent the range. The full 128 bit range is
	// supported: the offset from min is computed in the unsigned domain, so ranges
	// wider than 2^127 are exact. Where the range fits 64 bits or fewer the bytes are
	// identical to SerializeInt64 over the same bounds, so a field may be widened from
	// 64 to 128 bits without changing the wire, provided the bounds do not change.
	SerializeInt128(value *Int128, min, max Int128) error

	// SerializeUint128 serializes an unsigned 128 bit integer. Unlike SerializeInt128
	// it is not ranged: the wire format is 128 bits raw, the low 64 bit half first,
	// then the high half, following the lo-then-hi convention of SerializeBits64.
	SerializeUint128(value *Uint128) error

	// SerializeFixed64 serializes a fixed point value held in an int64 in [min,max]
	// whole units, writing only the bits required for the raw (scaled) range. *value
	// is the raw fixed point integer: the real value scaled by 2^fractionBits. The Q
	// format has integerBits whole unit bits — the sign bit counts toward them for
	// signed formats — and fractionBits fractional bits, together at most 64. The
	// bounds are whole units and are part of the wire format, exactly like a ranged
	// integer's bounds. Round trips are exact: fixed point values are integers
	// underneath, so unlike compressed floats there is no quantization step. The wire
	// format is byte identical to SerializeInt64 of the raw value over the raw bounds.
	SerializeFixed64(value *int64, integerBits, fractionBits int, min, max int64) error

	// SerializeFixed128 serializes a fixed point value held in an Int128, for wide Q
	// formats like Q112.16 and Q64.64: integerBits plus fractionBits must equal 128.
	// Everything else matches SerializeFixed64: bounds in whole units, an offset
	// encoding over the raw (scaled) bounds in the minimal number of bits, and exact
	// round trips.
	SerializeFixed128(value *Int128, integerBits, fractionBits int, min, max int64) error

	// SerializeUint8 serializes an unsigned 8 bit integer.
	SerializeUint8(value *uint8) error

	// SerializeUint16 serializes an unsigned 16 bit integer.
	SerializeUint16(value *uint16) error

	// SerializeUint32 serializes an unsigned 32 bit integer.
	SerializeUint32(value *uint32) error

	// SerializeUint64 serializes an unsigned 64 bit integer.
	SerializeUint64(value *uint64) error

	// SerializeBool serializes a boolean value with one bit.
	SerializeBool(value *bool) error

	// SerializeFloat32 serializes an uncompressed 32 bit floating point value. The
	// format carries finite values only: NaN and the infinities fail with
	// ErrNonFiniteFloat on read, and are write misuse, a panic, on write and measure. Negative zero and the subnormals travel
	// bit exact.
	SerializeFloat32(value *float32) error

	// SerializeFloat64 serializes an uncompressed 64 bit floating point value, finite
	// only, exactly as SerializeFloat32.
	SerializeFloat64(value *float64) error

	// SerializeCompressedFloat32 serializes a floating point value in [min,max] with the
	// given resolution, writing only the bits required for the quantized range. On write
	// a finite value is clamped into [min,max]; NaN and the infinities are write misuse
	// and panic, never clamped (IMPLEMENTING.md U9). On read a successful decode is finite and lies
	// in [min, min + delta], where delta is max - min rounded in float32 (see
	// CompressedFloatParams): delta can round up, so the top integer can decode a little
	// above max, and a reader keeps those exact bits, never clamping them
	// (STANDARD.md compressed_float; TestCompressedFloatDecodeIsMinPlusDelta).
	SerializeCompressedFloat32(value *float32, min, max, resolution float32) error

	// SerializeCompressedFloat32Precomputed is deliberately NOT part of this
	// interface. WriteStream, ReadStream and MeasureStream all carry it, so a
	// concrete-typed serialize function — which is what generated code uses — reaches
	// it directly, and a unified function that wants it can declare its own one method
	// interface over the signature. Adding a method to a published Go interface breaks
	// every outside implementer of it, which would make an additive change a major
	// version event; the C++ implementation pays no such cost because its stream parameter
	// is a template, not an interface. See CompressedFloatParams.

	// SerializeBytes serializes an array of bytes. The stream aligns to a byte boundary
	// first, then block copies the data. Both sides must know the length: it is not sent.
	SerializeBytes(data []byte) error

	// SerializeString serializes a string of fewer than bufferSize bytes: the length is
	// serialized in [0,bufferSize-1], the stream aligns to a byte boundary, then the
	// string bytes are block copied. bufferSize mirrors the C++ API, where a string with
	// its terminating null character must fit into the buffer, keeping streams
	// compatible between the two languages. The payload is well-formed UTF-8 with no
	// interior NUL: the writer's contract (STANDARD.md string), a panic on write and
	// measure when broken, as is text longer than bufferSize-1 (U9; see CopyString),
	// and enforced on read —
	// a read of a payload holding a zero byte fails with ErrEmbeddedNul, and one that
	// is not well-formed UTF-8 with ErrInvalidUTF8. Arbitrary byte payloads belong to
	// SerializeBytes.
	SerializeString(value *string, bufferSize int) error

	// SerializeAlign pads the stream with zero bits to the next byte boundary. On read
	// the padding is verified to be zero.
	SerializeAlign() error

	// SerializeEnd serializes the end of the object. A writer's end emits nothing and a
	// measure's costs nothing; a reader's end refuses a whole byte or more after the
	// object with ErrTrailingData, and a set bit in the final byte's padding with
	// ErrNonzeroPadding. A packet reader must call it after the last field of the
	// packet's top level object, with the stream holding exactly the packet bytes.
	SerializeEnd() error

	// SerializeObject serializes an object that implements Serializer.
	SerializeObject(object Serializer) error

	// SerializeIntRelative serializes an integer relative to a previous integer, using
	// fewer bits the closer the two values are. Both values live in the int_relative
	// domain, 0 to 2147483647. A previous outside it panics on WriteStream and
	// MeasureStream; ReadStream refuses it with ErrValueOutOfRange. A read also
	// refuses a reconstructed current outside the domain or not greater than previous.
	SerializeIntRelative(previous int32, current *int32) error

	// AlignBits returns the number of bits required to align the stream to the next byte
	// boundary, in [0,7]. MeasureStream always returns the conservative worst case 7.
	AlignBits() int

	// BitsProcessed returns the number of bits written to, read from or measured on
	// the stream.
	BitsProcessed() int64

	// BytesProcessed returns the number of bits processed rounded up to the next byte.
	// After writing, this is effectively the packet size.
	BytesProcessed() int64

	// Err returns the first error latched on the stream, or nil.
	Err() error

	// SetContext sets a context value on the stream. The context lets you pass data
	// through to your serialize functions, for example lookup tables or min/max ranges
	// needed to read and write values. It mirrors the context pointer in the C++
	// library and is unrelated to context.Context.
	SetContext(context any)

	// Context returns the context value set on the stream. It may be nil.
	Context() any
}

// Serializer is the interface implemented by objects that serialize themselves to a
// stream. Write one Serialize method per type and it works for write, read and measure.
//
// Return an error to abort serialization: the standard pattern is to call serialize
// methods for each field and return stream.Err() at the end, adding your own
// validation errors where needed. On a read stream SerializeObject latches the error as
// ErrRejected (STANDARD.md 2.1); on a write or measure stream it returns it and records
// nothing (IMPLEMENTING.md U9).
//
// IMPORTANT: A value that controls how much more work your serialize function does —
// a loop count or a continuation bit — must have its error checked before you use it.
// Once an error latches, serialize calls are no-ops that leave values unmodified, so a
// loop waiting for a serialized value to change spins forever on a truncated or
// malicious packet. Use Continue or Until for sentinel-driven loops.
type Serializer interface {
	Serialize(stream Stream) error
}

// Continue serializes *more as a single continuation bit and reports whether a
// sentinel-driven loop should proceed, folding the stream error state into the loop
// condition in the style of bufio.Scanner: it returns false as soon as the stream has
// an error, so loops of this form always terminate on truncated or malicious data,
// bounded by the size of the packet.
//
//	hasNext := ... // when writing: true if there is a first element
//	for serialize.Continue(stream, &hasNext) {
//	    // serialize one element
//	    // when writing: set hasNext = true if there is another element
//	}
//	if err := stream.Err(); err != nil {
//	    return err
//	}
//
// Never write the loop as `for hasNext { stream.SerializeBool(&hasNext); ... }`: once
// the stream has an error the failed read leaves hasNext unmodified and the loop never
// exits. For wire formats with the opposite bit polarity — a termination bit rather
// than a continuation bit — use Until. See the README section on reading untrusted data.
func Continue(stream Stream, more *bool) bool {
	if stream.SerializeBool(more) != nil {
		return false
	}
	return *more
}

// Until serializes *done as a single termination bit and reports whether a
// sentinel-driven loop should proceed. It is the inverse of Continue, for wire formats
// that mark the end of a sequence with a true bit instead of marking each element with
// a continuation bit — the polarity cannot be flipped without changing the wire format,
// so both helpers exist. Like Continue, it returns false as soon as the stream has an
// error, so loops of this form always terminate on truncated or malicious data, bounded
// by the size of the packet.
//
//	done := ... // when writing: true if the sequence is empty
//	for serialize.Until(stream, &done) {
//	    // serialize one element
//	    // when writing: set done = true after the last element
//	}
//	if err := stream.Err(); err != nil {
//	    return err
//	}
//
// Never write the loop as `for !done { stream.SerializeBool(&done); ... }`: once the
// stream has an error the failed read leaves done unmodified and the loop never exits.
func Until(stream Stream, done *bool) bool {
	if stream.SerializeBool(done) != nil {
		return false
	}
	return !*done
}

// Interface conformance.
var (
	_ Stream = (*WriteStream)(nil)
	_ Stream = (*ReadStream)(nil)
	_ Stream = (*MeasureStream)(nil)
)

// The int_relative domain is the non-negative int32 range (STANDARD.md int_relative).
// Both previous and current lie in it: previous is the caller's own state, checked as
// API misuse, and current is checked against the domain on every read in every tier.
const (
	intRelativeMin = 0
	intRelativeMax = math.MaxInt32
)

// intRelativeBuckets are the difference buckets used by SerializeIntRelative. Each bucket
// costs one signal bit plus the bits required for its [min,max] range; differences past
// the last bucket fall back to an absolute 32 bit value.
// Each holds exactly a power of two values, so its payload wastes no bit (format 2.1).
var intRelativeBuckets = [...]struct{ min, max uint32 }{
	{2, 5},
	{6, 21},
	{22, 277},
	{278, 4373},
	{4374, intRelativeBoundedMax},
}

// intRelativeBoundedMax is the largest difference a bounded int_relative tier carries.
// The absolute tier carries only differences above it: an absolute tier carrying one at
// or below it is non canonical, and the reader refuses it.
const intRelativeBoundedMax = 69909

// float32BitsAreFinite reports whether a float32 bit pattern is a finite value: its
// exponent field is not all ones, which is what NaN with any payload and both
// infinities share. The test is on the raw bits, never a converted value.
func float32BitsAreFinite(bits uint32) bool {
	return bits&0x7F800000 != 0x7F800000
}

// float64BitsAreFinite is float32BitsAreFinite for a float64 bit pattern.
func float64BitsAreFinite(bits uint64) bool {
	return bits&0x7FF0000000000000 != 0x7FF0000000000000
}

// CompressedFloatParams derives the compressed float wire constants from a
// (min,max,resolution) declaration. This is the derivation SerializeCompressedFloat32
// performs on every call, exposed so it can be paid once instead: the constants depend
// only on the declaration, never on the value, so a schema compiler runs the same
// derivation at code generation time and passes the results to
// SerializeCompressedFloat32Precomputed at every call site. SerializeCompressedFloat32
// itself derives with exactly this function and forwards to exactly that entry point,
// so the two entry points are wire identical by construction.
//
// maxIntegerValue is the quantization step count ceil((max-min)/resolution), clamped to
// [1,4294967040]: values quantize to integers in [0,maxIntegerValue]. bits is the wire
// width BitsRequired(0, maxIntegerValue), the number of bits a quantized value occupies
// on the wire, in [1,32]. delta is the range width max - min, computed in float32: the
// quantization arithmetic is pinned to float32 (STANDARD.md), so the wire depends on
// this exact value, not on the real-number difference.
//
// The quantized range is clamped so it always fits in a uint32, even for pathological
// delta / resolution ratios; the !>= form of the clamp also catches NaN. A declaration
// with min >= max or resolution <= 0 is API misuse and panics; a declaration whose
// delta, delta / resolution, or top decode (min + delta, rounded once) is not finite in
// float32 is non-conforming (STANDARD.md) and has no wire meaning. The write stream
// panics on a top decode that is not finite; the read stream refuses any decode that
// is not finite with ErrNonFiniteFloat.
func CompressedFloatParams(min, max, resolution float32) (maxIntegerValue uint32, bits int, delta float32) {
	if !compressedFloatDeclarationValid(min, max, resolution) {
		panic(panicFloatParams)
	}
	return compressedFloatParams(min, max, resolution)
}

// compressedFloatDeclarationValid reports whether a (min,max,resolution) declaration
// can be derived at all: min < max and resolution > 0, NaN failing both. The write and
// measure streams panic on a declaration that is not (API misuse); the read stream
// refuses it as ErrValueOutOfRange (IMPLEMENTING.md U7, U16).
func compressedFloatDeclarationValid(min, max, resolution float32) bool {
	return min < max && resolution > 0
}

// checkCompressedFloatDeclarationFinite panics unless a declaration's delta,
// delta / resolution and top decode min + delta are finite in float32: the writer's
// check model (IMPLEMENTING.md, "The check model"), applied on write and measure only.
// A reader with such a declaration refuses its non-finite decode at runtime.
func checkCompressedFloatDeclarationFinite(min, max, resolution float32) {
	delta := max - min
	if !float32BitsAreFinite(math.Float32bits(delta)) ||
		!float32BitsAreFinite(math.Float32bits(delta/resolution)) ||
		!float32BitsAreFinite(math.Float32bits(min+delta)) {
		panic(panicCompressedFloatDecode)
	}
}

// compressedFloatParams is CompressedFloatParams for a declaration already known to be
// valid: the derivation itself, with no check.
func compressedFloatParams(min, max, resolution float32) (maxIntegerValue uint32, bits int, delta float32) {
	delta = max - min

	values := delta / resolution

	if !(values >= 1.0) {
		values = 1.0
	} else if values > 4294967040.0 { // largest float32 below 2^32
		values = 4294967040.0
	}

	maxIntegerValue = uint32(math.Ceil(float64(values)))

	bits = BitsRequired(0, maxIntegerValue)

	return maxIntegerValue, bits, delta
}

// validateCompressedFloatConstants panics unless the precomputed compressed float
// constants are exactly what CompressedFloatParams derives for a conforming
// declaration. Anything else is a caller bug — the field would not occupy the width
// every other conforming implementation of the declaration expects — so it panics
// like the debug asserts in the C++ library, per the writer-trusted model. The
// delta-delta term catches a non-finite delta (Inf - Inf is NaN); !(delta > 0)
// catches NaN, zero and negative deltas. maxIntegerValue must lie in [1,4294967040],
// the range CompressedFloatParams clamps to (IMPLEMENTING.md U16): a value above the
// clamp is underivable from any declaration.
func validateCompressedFloatConstants(maxIntegerValue uint32, bits int, delta float32) {
	if !compressedFloatConstantsValid(maxIntegerValue, bits, delta) {
		panic(panicPrecomputedFloat)
	}
}

// compressedFloatConstantsValid is the predicate validateCompressedFloatConstants
// panics on; the read stream refuses on it instead (IMPLEMENTING.md U7, U16).
func compressedFloatConstantsValid(maxIntegerValue uint32, bits int, delta float32) bool {
	return maxIntegerValue != 0 && maxIntegerValue <= 4294967040 &&
		bits == BitsRequired(0, maxIntegerValue) && delta > 0 && delta-delta == 0
}

// validateBufferSize panics if a string buffer size cannot express a valid length
// range. The floor is 1: bufferSize 1 gives the degenerate length range [0,0] — only
// the empty string travels, at zero length bits — exactly as the C++ library treats
// buffer_size 1 (the old floor of 2 was this port's invention, removed per the
// 2026-08-16 check-model audit, issue #35). The upper bound is the language boundary:
// the wire's length field is a 32 bit int, and Go's int is wider. The read stream
// refuses on bufferSizeValid instead (IMPLEMENTING.md U7).
func validateBufferSize(bufferSize int) {
	if !bufferSizeValid(bufferSize) {
		panic(panicBufferSize)
	}
}

// bufferSizeValid is the predicate validateBufferSize panics on.
func bufferSizeValid(bufferSize int) bool {
	return bufferSize >= 1 && int64(bufferSize) <= math.MaxInt32
}

// fixedPointCapacity returns the whole unit bounds a Q format with the given number
// of integer bits can represent, clamped to the int64 domain the bounds live in. The
// signedness of the format follows the bounds: a format with a negative min is
// signed, with the sign bit counting toward integerBits; a format with min >= 0 is
// unsigned. This mirrors the C++ library, where the signedness comes from the storage
// type and unsigned storage requires non negative bounds.
func fixedPointCapacity(integerBits int, signed bool) (minRepresentable, maxRepresentable int64) {
	if signed {
		if integerBits >= 65 {
			return math.MinInt64, math.MaxInt64
		}
		minRepresentable = int64(-(uint64(1) << (integerBits - 1)))
		if integerBits >= 64 {
			return minRepresentable, math.MaxInt64
		}
		return minRepresentable, int64(uint64(1)<<(integerBits-1) - 1)
	}
	if integerBits >= 63 {
		return 0, math.MaxInt64
	}
	return 0, int64(uint64(1)<<integerBits - 1)
}

// fixedMisuseParams and fixedMisuseBounds are the negative bit counts the fixed point
// parameter functions return for a declaration that is API misuse: a Q format that does
// not fit its storage or an inverted range, and whole unit bounds outside the Q format
// (IMPLEMENTING.md U16). The write and measure streams panic on them through
// checkFixedPointParams; the read stream refuses any negative count as
// ErrValueOutOfRange (U7).
const (
	fixedMisuseParams = -1
	fixedMisuseBounds = -2
)

// checkFixedPointParams panics on a misuse bit count from the fixed point parameter
// functions: the write and measure streams' mechanism for a bad declaration.
func checkFixedPointParams(numBits int) {
	switch numBits {
	case fixedMisuseParams:
		panic(panicFixedParams)
	case fixedMisuseBounds:
		panic(panicFixedBounds)
	}
}

// fixedPointParams64 validates a fixed point configuration with storage of 64 bits
// or fewer and computes the wire parameters shared by the write, read and measure
// implementations of SerializeFixed64: the raw (scaled) bounds are exact integers —
// the whole unit bounds shifted left by fractionBits in the unsigned domain, where
// negative bounds wrap two's complement — and the bit count is the bit length of the
// raw range, exactly as for a ranged integer over the raw bounds.
func fixedPointParams64(integerBits, fractionBits int, min, max int64) (rawMin, rawRange uint64, numBits int) {
	if integerBits < 1 || fractionBits < 0 || integerBits+fractionBits > 64 || min > max {
		return 0, 0, fixedMisuseParams
	}
	minRepresentable, maxRepresentable := fixedPointCapacity(integerBits, min < 0)
	if min < minRepresentable || max > maxRepresentable {
		return 0, 0, fixedMisuseBounds
	}
	rawMin = uint64(min) << fractionBits
	rawMax := uint64(max) << fractionBits
	rawRange = rawMax - rawMin
	numBits = BitsRequired64(rawMin, rawMax)
	return rawMin, rawRange, numBits
}

// fixedPointParams128 is the wide counterpart of fixedPointParams64, for 128 bit
// storage: integerBits plus fractionBits must equal 128. The raw offset math runs in
// the unsigned 128 bit domain, and the bit count is the bit length of the whole unit
// range plus fractionBits — shifting the range left by fractionBits adds exactly that
// many bits to its length — except when the range is DEGENERATE. A degenerate range
// (min == max) costs zero bits on every storage width, per STANDARD.md: adding
// fractionBits to the zero-wide unit range would emit fractionBits of zeros here
// while fixedPointParams64 writes nothing, the exact 64/128 self-disagreement
// serialize#54 pins on this port.
func fixedPointParams128(integerBits, fractionBits int, min, max int64) (rawMin, rawRange Uint128, numBits int) {
	if integerBits < 1 || fractionBits < 0 || integerBits+fractionBits != 128 || min > max {
		return Uint128{}, Uint128{}, fixedMisuseParams
	}
	minRepresentable, maxRepresentable := fixedPointCapacity(integerBits, min < 0)
	if min < minRepresentable || max > maxRepresentable {
		return Uint128{}, Uint128{}, fixedMisuseBounds
	}
	rawMin = Int128From64(min).Uint128().Lsh(uint(fractionBits))
	rawMax := Int128From64(max).Uint128().Lsh(uint(fractionBits))
	rawRange = rawMax.Sub(rawMin)
	if min == max {
		numBits = 0
	} else {
		numBits = BitsRequired64(uint64(min), uint64(max)) + fractionBits
	}
	return rawMin, rawRange, numBits
}

// checkStringText is the writer's and the measure's string text check (IMPLEMENTING.md
// U3, U4 and U9): text holding a NUL, or not well-formed UTF-8, is write misuse and
// panics, NUL first, as a reader refuses it first. A Go string may hold any bytes, so
// the check is the only thing standing between a caller's malformed text and a payload
// every conforming reader refuses: text is sent byte for byte or not at all, never
// replaced.
func checkStringText(text string) {
	if strings.IndexByte(text, 0) >= 0 {
		panic(panicEmbeddedNul)
	}
	if !utf8.ValidString(text) {
		panic(panicInvalidUTF8)
	}
}
