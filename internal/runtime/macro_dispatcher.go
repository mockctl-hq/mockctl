package runtime

import (
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// DispatchMacro executes the macro function by name.
// DispatchMacro dispatches a macro on the default macro state (legacy).
func DispatchMacro(name string, args []any, reqData map[string]any) any {
	return dispatchMacroState(defaultMacroState, name, args, reqData)
}

func dispatchMacroState(state *MacroState, name string, args []any, reqData map[string]any) any {
	state = stateOrDefault(state)
	cleanName := strings.TrimPrefix(name, "$")
	if strings.HasPrefix(cleanName, "faker.") {
		return DispatchFaker(strings.TrimPrefix(cleanName, "faker."), args)
	}

	switch cleanName {
	case "math.pct":
		return MathPct(toNum(getArg(args, 0)), toNum(getArg(args, 1)))
	case "math.mod":
		return MathMod(toNum(getArg(args, 0)), toNum(getArg(args, 1)))
	case "math.abs":
		return MathAbs(toNum(getArg(args, 0)))
	case "math.add":
		return MathAdd(toNum(getArg(args, 0)), toNum(getArg(args, 1)))
	case "math.sub":
		return MathSub(toNum(getArg(args, 0)), toNum(getArg(args, 1)))
	case "math.mul":
		return MathMul(toNum(getArg(args, 0)), toNum(getArg(args, 1)))
	case "math.div":
		return MathDiv(toNum(getArg(args, 0)), toNum(getArg(args, 1)))
	case "math.round":
		return MathRound(toNum(getArg(args, 0)), toInt(getArg(args, 1)))
	case "calc":
		if len(args) == 3 {
			a, op, b := toNum(args[0]), fmt.Sprintf("%v", args[1]), toNum(args[2])
			switch op {
			case "+":
				return MathAdd(a, b)
			case "-":
				return MathSub(a, b)
			case "*":
				return MathMul(a, b)
			case "/":
				return MathDiv(a, b)
			}
		}
		if len(args) == 1 {
			return evalSimpleInfix(fmt.Sprintf("%v", args[0]))
		}
		return 0.0
	case "math.randomInt", "randomInt":
		minVal := toInt(getArg(args, 0))
		maxVal := toInt(getArg(args, 1))
		if minVal == 0 && maxVal == 0 {
			minVal, maxVal = 1, 10000
		}
		if s, ok := reqData["$seed"].(int64); ok {
			if minVal > maxVal {
				minVal, maxVal = maxVal, minVal
			}
			if minVal == maxVal {
				return minVal
			}
			rng := mrand.New(mrand.NewSource(s)) // #nosec G404 -- deterministic per-request seeded PRNG is intended
			return minVal + rng.Intn(maxVal-minVal+1)
		}
		return state.RandomInt(minVal, maxVal)
	case "math.randomFloat":
		prec := 2
		if len(args) > 2 {
			prec = toInt(args[2])
		}
		minF := toNum(getArg(args, 0))
		maxF := toNum(getArg(args, 1))
		if s, ok := reqData["$seed"].(int64); ok {
			if minF > maxF {
				minF, maxF = maxF, minF
			}
			rng := mrand.New(mrand.NewSource(s)) // #nosec G404 -- deterministic per-request seeded PRNG is intended
			val := minF + rng.Float64()*(maxF-minF)
			return MathRound(val, prec)
		}
		return state.RandomFloat(minF, maxF, prec)
	case "uuid", "uuid.v4", "guid":
		if s, ok := reqData["$seed"].(int64); ok {
			return SeededUUIDv4(s)
		}
		if defSeed := state.SeedValue(); defSeed != 0 {
			return SeededUUIDv4(defSeed)
		}
		return uuid.NewString()
	case "uuid.v7":
		return UUIDv7()
	case "uuid.short":
		return UUIDShort()
	case "uuid.nil":
		return UUIDNil()
	case "string.slugify":
		return StringSlugify(fmt.Sprint(getArg(args, 0)))
	case "string.truncate":
		if len(args) >= 3 {
			return StringTruncate(fmt.Sprint(args[2]), toInt(args[0]), fmt.Sprint(args[1]))
		}
		if len(args) == 2 {
			return StringTruncate(fmt.Sprint(args[1]), toInt(args[0]), "...")
		}
		return fmt.Sprint(getArg(args, 0))
	case "string.kebab":
		return StringKebab(fmt.Sprint(getArg(args, 0)))
	case "string.snake":
		return StringSnake(fmt.Sprint(getArg(args, 0)))
	case "string.camel":
		return StringCamel(fmt.Sprint(getArg(args, 0)))
	case "string.title":
		return StringTitle(fmt.Sprint(getArg(args, 0)))
	case "string.lower":
		return strings.ToLower(fmt.Sprint(getArg(args, 0)))
	case "string.upper":
		return strings.ToUpper(fmt.Sprint(getArg(args, 0)))
	case "regex.replace":
		return state.RegexReplace(fmt.Sprint(getArg(args, 0)), fmt.Sprint(getArg(args, 1)), fmt.Sprint(getArg(args, 2)))
	case "regex.match":
		return state.RegexMatch(fmt.Sprint(getArg(args, 0)), fmt.Sprint(getArg(args, 1)))
	case "regex.find":
		return state.RegexFind(fmt.Sprint(getArg(args, 0)), toInt(getArg(args, 1)), fmt.Sprint(getArg(args, 2)))
	case "url.encode":
		return URLEncode(fmt.Sprint(getArg(args, 0)))
	case "url.decode":
		return URLDecode(fmt.Sprint(getArg(args, 0)))
	case "url.param":
		return URLParam(fmt.Sprint(getArg(args, 0)), fmt.Sprint(getArg(args, 1)))
	case "time.add":
		offset := fmt.Sprint(getArg(args, 0))
		baseTime := parseTimeArg(getArg(args, 1))
		return TimeAdd(offset, baseTime).Format(time.RFC3339)
	case "time.format":
		layout := fmt.Sprint(getArg(args, 0))
		baseTime := parseTimeArg(getArg(args, 1))
		return TimeFormat(layout, baseTime)
	case "time.unix":
		return TimeUnix(parseTimeArg(getArg(args, 0)))
	case "time.unixMilli":
		return TimeUnixMilli(parseTimeArg(getArg(args, 0)))
	case "isoTimestamp", "timestamp", "time.now", "now":
		return TimeNow().Format(time.RFC3339)
	case "timestamp.now":
		return TimeNow().Unix()
	case "array.join":
		return ArrayJoin(fmt.Sprint(getArg(args, 0)), getArg(args, 1))
	case "array.contains":
		return ArrayContains(getArg(args, 0), getArg(args, 1))
	case "array.reverse":
		return ArrayReverse(getArg(args, 0))
	case "array.slice":
		return ArraySlice(toInt(getArg(args, 0)), toInt(getArg(args, 1)), getArg(args, 2))
	case "array.length":
		return ArrayLength(getArg(args, 0))
	case "object.merge":
		return ObjectMerge(args...)
	case "object.keys":
		return ObjectKeys(getArg(args, 0))
	case "object.hasKey":
		return ObjectHasKey(fmt.Sprint(getArg(args, 0)), getArg(args, 1))
	case "bool.and":
		return BoolAnd(args...)
	case "bool.or":
		return BoolOr(args...)
	case "bool.not":
		return BoolNot(getArg(args, 0))
	case "if":
		if IsTruthy(getArg(args, 0)) {
			return getArg(args, 1)
		}
		return getArg(args, 2)
	case "eq":
		return fmt.Sprint(getArg(args, 0)) == fmt.Sprint(getArg(args, 1))
	case "ne":
		return fmt.Sprint(getArg(args, 0)) != fmt.Sprint(getArg(args, 1))
	case "gt":
		return toNum(getArg(args, 0)) > toNum(getArg(args, 1))
	case "gte":
		return toNum(getArg(args, 0)) >= toNum(getArg(args, 1))
	case "lt":
		return toNum(getArg(args, 0)) < toNum(getArg(args, 1))
	case "lte":
		return toNum(getArg(args, 0)) <= toNum(getArg(args, 1))
	case "contains":
		return strings.Contains(fmt.Sprint(getArg(args, 0)), fmt.Sprint(getArg(args, 1)))
	case "seq":
		seqName := "global"
		start := int64(1)
		step := int64(1)
		if len(args) >= 3 {
			seqName = fmt.Sprint(args[0])
			start = int64(toInt(args[1]))
			step = int64(toInt(args[2]))
		} else if len(args) == 2 {
			seqName = fmt.Sprint(args[0])
			start = int64(toInt(args[1]))
		} else if len(args) >= 1 {
			seqName = fmt.Sprint(args[0])
		}
		return state.NextSequence(seqName, start, step)
	case "hash.sha256":
		return HashSha256(fmt.Sprint(getArg(args, 0)))
	case "hash.md5":
		return HashMd5(fmt.Sprint(getArg(args, 0)))
	case "hash.hmac_sha256":
		return HashHmacSha256(fmt.Sprint(getArg(args, 1)), fmt.Sprint(getArg(args, 0)))
	case "base64.encode":
		return Base64Encode(fmt.Sprint(getArg(args, 0)))
	case "base64.decode":
		return Base64Decode(fmt.Sprint(getArg(args, 0)))
	default:
		return name
	}
}

func getArg(args []any, idx int) any {
	if idx >= 0 && idx < len(args) {
		return args[idx]
	}
	return nil
}

func toNum(v any) float64 {
	if v == nil {
		return 0
	}
	switch val := v.(type) {
	case json.Number:
		if f, err := val.Float64(); err == nil {
			return f
		}
	case float64:
		return val
	case int:
		return float64(val)
	case int64:
		return float64(val)
	case string:
		if f, err := strconv.ParseFloat(val, 64); err == nil {
			return f
		}
	}
	return 0
}

func toInt(v any) int {
	return int(toNum(v))
}

func parseTimeArg(v any) time.Time {
	if v == nil {
		return TimeNow()
	}
	if t, ok := v.(time.Time); ok {
		return t
	}
	s := fmt.Sprint(v)
	if s == "" {
		return TimeNow()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t
	}
	return TimeAdd(s)
}

func evalSimpleInfix(expr string) float64 {
	expr = strings.TrimSpace(expr)
	for _, op := range []string{"+", "-", "*", "/"} {
		if idx := strings.Index(expr, " "+op+" "); idx > 0 {
			a := toNum(strings.TrimSpace(expr[:idx]))
			b := toNum(strings.TrimSpace(expr[idx+3:]))
			switch op {
			case "+":
				return MathAdd(a, b)
			case "-":
				return MathSub(a, b)
			case "*":
				return MathMul(a, b)
			case "/":
				return MathDiv(a, b)
			}
		}
	}
	return toNum(expr)
}
