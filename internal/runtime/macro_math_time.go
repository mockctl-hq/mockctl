package runtime

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// SeedMathRandom configures deterministic PRNG state on the default macro
// state when server --seed is specified. Engine-scoped paths use
// MacroState.Seed instead (Batch 4).
func SeedMathRandom(seed int64) {
	defaultMacroState.Seed(seed)
}

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

// MathPct calculates (base * percentage) / 100 rounded to 2 decimals.
func MathPct(base, pct float64) float64 {
	return math.Round(((base*pct)/100.0)*100.0) / 100.0
}

// MathMod calculates a % b with zero-division safety.
func MathMod(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return math.Mod(a, b)
}

// MathAbs returns |val|.
func MathAbs(val float64) float64 {
	return math.Abs(val)
}

// MathAdd returns a + b.
func MathAdd(a, b float64) float64 { return a + b }

// MathSub returns a - b.
func MathSub(a, b float64) float64 { return a - b }

// MathMul returns a * b.
func MathMul(a, b float64) float64 { return a * b }

// MathDiv returns a / b with zero-division safety.
func MathDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

// MathRound rounds val to designated decimal precision.
func MathRound(val float64, precision int) float64 {
	factor := math.Pow(10, float64(precision))
	return math.Round(val*factor) / factor
}

// MathRandomInt returns a pseudo-random integer in [min, max].
func MathRandomInt(min, max int) int {
	return defaultMacroState.RandomInt(min, max)
}

// MathRandomFloat returns a pseudo-random float in [min, max] rounded to precision.
func MathRandomFloat(min, max float64, precision int) float64 {
	return defaultMacroState.RandomFloat(min, max, precision)
}

// TimeNow returns UTC now.
func TimeNow() time.Time {
	return time.Now().UTC()
}

const maxRelativeTimeSpan = 100 * 365 * 24 * time.Hour

func clampFloatDuration(hours float64, unitHours float64, multiplier time.Duration) (time.Duration, error) {
	totalHours := hours * unitHours
	maxHours := float64(maxRelativeTimeSpan / time.Hour)
	if math.IsNaN(totalHours) || math.IsInf(totalHours, 0) || totalHours > maxHours {
		return maxRelativeTimeSpan * multiplier, nil
	}
	if totalHours < -maxHours {
		return -maxRelativeTimeSpan * multiplier, nil
	}
	return time.Duration(totalHours*float64(time.Hour)) * multiplier, nil
}

// ParseRelativeDuration parses strings like "+72h", "-1h", "+7d", "-2w", "+1y", clamped to +/- 100 years.
func ParseRelativeDuration(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	isNeg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "+"), "-")

	multiplier := time.Duration(1)
	if isNeg {
		multiplier = -1
	}

	for _, suf := range []string{"days", "day"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSuffix(s, suf) + "d"
			break
		}
	}
	for _, suf := range []string{"weeks", "week"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSuffix(s, suf) + "w"
			break
		}
	}
	for _, suf := range []string{"years", "year"} {
		if strings.HasSuffix(s, suf) {
			s = strings.TrimSuffix(s, suf) + "y"
			break
		}
	}

	if strings.HasSuffix(s, "d") {
		num, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil {
			return 0, err
		}
		return clampFloatDuration(num, 24, multiplier)
	}
	if strings.HasSuffix(s, "w") {
		num, err := strconv.ParseFloat(strings.TrimSuffix(s, "w"), 64)
		if err != nil {
			return 0, err
		}
		return clampFloatDuration(num, 7*24, multiplier)
	}
	if strings.HasSuffix(s, "y") {
		num, err := strconv.ParseFloat(strings.TrimSuffix(s, "y"), 64)
		if err != nil {
			return 0, err
		}
		return clampFloatDuration(num, 365*24, multiplier)
	}

	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, err
	}
	if d > maxRelativeTimeSpan {
		d = maxRelativeTimeSpan
	} else if d < -maxRelativeTimeSpan {
		d = -maxRelativeTimeSpan
	}
	return d * multiplier, nil
}

// TimeAdd adds relative offset to base (or UTC now if base omitted).
func TimeAdd(offset string, base ...time.Time) time.Time {
	t := TimeNow()
	if len(base) > 0 && !base[0].IsZero() {
		t = base[0]
	}
	dur, err := ParseRelativeDuration(offset)
	if err != nil {
		return t
	}
	return t.Add(dur)
}

// TimeFormat formats t according to layout or known aliases.
func TimeFormat(layout string, t time.Time) string {
	switch layout {
	case "RFC3339", "iso":
		return t.Format(time.RFC3339)
	case "RFC1123":
		return t.Format(time.RFC1123)
	case "DateOnly", "date":
		return t.Format("2006-01-02")
	case "TimeOnly", "time":
		return t.Format("15:04:05")
	default:
		return t.Format(layout)
	}
}

// TimeUnix returns Unix epoch seconds.
func TimeUnix(t time.Time) int64 {
	return t.Unix()
}

// TimeUnixMilli returns Unix epoch milliseconds.
func TimeUnixMilli(t time.Time) int64 {
	return t.UnixMilli()
}

// UUIDv7 generates an RFC 9562 time-ordered UUIDv7.
func UUIDv7() string {
	var uuid [16]byte
	_, _ = rand.Read(uuid[:])

	ms := uint64(time.Now().UnixMilli())
	uuid[0] = byte(ms >> 40) // #nosec G115 -- UUIDv7 timestamp field truncation is defined by RFC 9562
	uuid[1] = byte(ms >> 32) // #nosec G115 -- UUIDv7 timestamp field truncation is defined by RFC 9562
	uuid[2] = byte(ms >> 24) // #nosec G115 -- UUIDv7 timestamp field truncation is defined by RFC 9562
	uuid[3] = byte(ms >> 16) // #nosec G115 -- UUIDv7 timestamp field truncation is defined by RFC 9562
	uuid[4] = byte(ms >> 8)  // #nosec G115 -- UUIDv7 timestamp field truncation is defined by RFC 9562
	uuid[5] = byte(ms)       // #nosec G115 -- UUIDv7 timestamp field truncation is defined by RFC 9562

	uuid[6] = (uuid[6] & 0x0f) | 0x70 // version 7
	uuid[8] = (uuid[8] & 0x3f) | 0x80 // variant 1

	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
}

// UUIDShort generates a 22-character Base58 UUID.
func UUIDShort() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	n := new(big.Int).SetBytes(b[:])

	var res []byte
	zero := big.NewInt(0)
	radix := big.NewInt(58)
	rem := new(big.Int)

	for n.Cmp(zero) > 0 {
		n.DivMod(n, radix, rem)
		res = append(res, base58Alphabet[rem.Int64()])
	}

	for len(res) < 22 {
		res = append(res, base58Alphabet[0])
	}
	if len(res) > 22 {
		res = res[:22]
	}
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return string(res)
}

// UUIDNil returns RFC 4122 nil UUID string.
func UUIDNil() string {
	return "00000000-0000-0000-0000-000000000000"
}
