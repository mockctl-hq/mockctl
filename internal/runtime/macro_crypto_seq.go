package runtime

import (
	"crypto/hmac"
	"crypto/md5" // #nosec G501 -- MD5 is only exposed as a non-cryptographic template macro
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	mrand "math/rand"
)

// ResetSequenceCounters clears all atomic sequence counters cleanly on state reset.
func ResetSequenceCounters() {
	defaultMacroState.ResetSequences()
}

// GetSequence returns the next value for an atomic named counter.
func GetSequence(name string, start, step int64) int64 {
	return defaultMacroState.NextSequence(name, start, step)
}

// HashSha256 returns hex SHA-256.
func HashSha256(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// HashMd5 returns hex MD5.
func HashMd5(s string) string {
	h := md5.Sum([]byte(s)) // #nosec G401 -- non-cryptographic checksum macro
	return hex.EncodeToString(h[:])
}

// HashHmacSha256 returns hex HMAC SHA-256.
func HashHmacSha256(key, s string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(s))
	return hex.EncodeToString(mac.Sum(nil))
}

// Base64Encode returns standard Base64.
func Base64Encode(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

// SeededUUIDv4 generates a deterministic RFC 4122 UUID v4 derived from the given PRNG seed.
func SeededUUIDv4(seed int64) string {
	rng := mrand.New(mrand.NewSource(seed)) // #nosec G404 -- deterministic seeded PRNG is the intended behavior
	var b [16]byte
	for i := 0; i < 16; i += 4 {
		v := rng.Uint32()
		b[i] = byte(v)         // #nosec G115,G602 -- i is a multiple of 4 in a 16-byte array (max index 15)
		b[i+1] = byte(v >> 8)  // #nosec G115,G602 -- i is a multiple of 4 in a 16-byte array (max index 15)
		b[i+2] = byte(v >> 16) // #nosec G115,G602 -- i is a multiple of 4 in a 16-byte array (max index 15)
		b[i+3] = byte(v >> 24) // #nosec G115,G602 -- i is a multiple of 4 in a 16-byte array (max index 15)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// Base64Decode returns decoded string or raw if error.
func Base64Decode(s string) string {
	data, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return s
	}
	return string(data)
}
