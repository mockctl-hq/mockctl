package runtime

import (
	"regexp"
	"sync"
	"sync/atomic"

	mrand "math/rand"
)

// MacroState holds per-engine macro-evaluation state (Batch 4): the seeded
// PRNG, named sequence counters, and the regex compile cache. Previously
// these were process-global, so concurrent servers leaked deterministic
// sequences/counters into each other. A package-level default instance
// backs the legacy free-function entry points (EvaluateMacros,
// MathRandomInt, GetSequence, ...) used outside an engine request.
type MacroState struct {
	randMu    sync.Mutex
	rand      *mrand.Rand // nil = unseeded (math/rand top-level functions)
	seed      atomic.Int64
	seqMu     sync.Mutex
	sequences map[string]int64

	regexMu    sync.Mutex
	regexCache map[string]*regexp.Regexp
	regexOrder []string
}

// NewMacroState creates an empty macro state.
func NewMacroState() *MacroState {
	return &MacroState{
		sequences:  make(map[string]int64),
		regexCache: make(map[string]*regexp.Regexp),
	}
}

// defaultMacroState backs the legacy free-function macro entry points.
var defaultMacroState = NewMacroState()

func stateOrDefault(s *MacroState) *MacroState {
	if s != nil {
		return s
	}
	return defaultMacroState
}

// Seed configures deterministic PRNG state (0 = unseeded).
func (s *MacroState) Seed(seed int64) {
	s.seed.Store(seed)
	s.randMu.Lock()
	if seed != 0 {
		s.rand = mrand.New(mrand.NewSource(seed)) // #nosec G404 -- deterministic seeded PRNG is intended
	} else {
		s.rand = nil
	}
	s.randMu.Unlock()
}

// SeedValue returns the configured deterministic seed (0 = unseeded).
func (s *MacroState) SeedValue() int64 {
	if s == nil {
		return 0
	}
	return s.seed.Load()
}

// RandomInt returns a pseudo-random integer in [min, max] from this state's PRNG.
func (s *MacroState) RandomInt(min, max int) int {
	if min > max {
		min, max = max, min
	}
	if min == max {
		return min
	}
	s = stateOrDefault(s)
	s.randMu.Lock()
	if s.rand != nil {
		v := min + s.rand.Intn(max-min+1)
		s.randMu.Unlock()
		return v
	}
	s.randMu.Unlock()
	return min + mrand.Intn(max-min+1) // #nosec G404 -- non-cryptographic mock data generation
}

// RandomFloat returns a pseudo-random float in [min, max] rounded to precision.
func (s *MacroState) RandomFloat(min, max float64, precision int) float64 {
	if min > max {
		min, max = max, min
	}
	if precision < 0 {
		precision = 2
	}
	s = stateOrDefault(s)
	var f float64
	s.randMu.Lock()
	if s.rand != nil {
		f = s.rand.Float64()
	} else {
		f = mrand.Float64() // #nosec G404 -- non-cryptographic mock data generation
	}
	s.randMu.Unlock()
	val := min + f*(max-min)
	return MathRound(val, precision)
}

// NextSequence returns the next value for a named counter in this state.
func (s *MacroState) NextSequence(name string, start, step int64) int64 {
	s = stateOrDefault(s)
	s.seqMu.Lock()
	defer s.seqMu.Unlock()
	if s.sequences == nil {
		s.sequences = make(map[string]int64)
	}
	current, exists := s.sequences[name]
	if !exists {
		current = start
		s.sequences[name] = current + step
		return current
	}
	val := current
	s.sequences[name] = current + step
	return val
}

// ResetSequences clears this state's sequence counters.
func (s *MacroState) ResetSequences() {
	s = stateOrDefault(s)
	s.seqMu.Lock()
	defer s.seqMu.Unlock()
	s.sequences = make(map[string]int64)
}

// compiledRegex returns a cached compiled regexp from this state's cache (LRU-order eviction).
func (s *MacroState) compiledRegex(pattern string) (*regexp.Regexp, error) {
	s = stateOrDefault(s)
	s.regexMu.Lock()
	if s.regexCache == nil {
		s.regexCache = make(map[string]*regexp.Regexp)
	}
	if re, ok := s.regexCache[pattern]; ok {
		for i, k := range s.regexOrder {
			if k == pattern {
				s.regexOrder = append(append(s.regexOrder[:i], s.regexOrder[i+1:]...), pattern)
				break
			}
		}
		s.regexMu.Unlock()
		return re, nil
	}
	s.regexMu.Unlock()

	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}

	s.regexMu.Lock()
	if _, exists := s.regexCache[pattern]; !exists {
		if len(s.regexOrder) >= maxRegexCacheEntries {
			evict := s.regexOrder[0]
			s.regexOrder = s.regexOrder[1:]
			delete(s.regexCache, evict)
		}
		s.regexCache[pattern] = re
		s.regexOrder = append(s.regexOrder, pattern)
	}
	s.regexMu.Unlock()
	return re, nil
}
