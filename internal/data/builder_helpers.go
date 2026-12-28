package data

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"sync"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

// FakeValueProvider synthesizes fake values. When constructed with a non-zero
// seed it owns a dedicated deterministic faker so generated UUIDs are
// reproducible across runs without depending on global PRNG state.
type FakeValueProvider struct {
	mu       sync.Mutex
	faker    *gofakeit.Faker
	fallback *gofakeit.Faker // instance-owned unseeded faker (Batch 4: never gofakeit.GlobalFaker)
}

func NewFakeValueProvider() *FakeValueProvider { return &FakeValueProvider{} }

// NewSeededFakeValueProvider returns a provider whose UUID sequence is derived
// from seed. A zero seed preserves the default non-deterministic behavior.
func NewSeededFakeValueProvider(seed int64) *FakeValueProvider {
	if seed == 0 {
		return &FakeValueProvider{}
	}
	return &FakeValueProvider{faker: gofakeit.New(uint64(seed))} // #nosec G115 -- seed conversion is intentional two's complement
}

// fakerFor returns the faker to use plus a release function. A seeded provider
// uses its own isolated faker so concurrent servers never share PRNG state.
func (p *FakeValueProvider) fakerFor() (*gofakeit.Faker, func()) {
	if p == nil {
		return gofakeit.New(uint64(randomSeed())), func() {}
	}
	p.mu.Lock()
	if p.faker != nil {
		return p.faker, p.mu.Unlock
	}
	if p.fallback == nil {
		p.fallback = gofakeit.New(uint64(randomSeed()))
	}
	return p.fallback, p.mu.Unlock
}

// randomSeed returns a crypto-random uint64 used to seed an unseeded
// provider's private fallback faker.
func randomSeed() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return int64(binary.LittleEndian.Uint64(b[:]))
	}
	return int64(binary.LittleEndian.Uint64(b[:]))
}

func (p *FakeValueProvider) GenerateUUID(ctx context.Context) string {
	f, release := p.fakerFor()
	defer release()
	return f.UUID()
}

func (p *FakeValueProvider) GenerateString(ctx context.Context, format string) string {
	f, release := p.fakerFor()
	defer release()
	switch format {
	case "uuid":
		return f.UUID()
	case "email":
		return f.Email()
	case "date":
		return f.Date().UTC().Format("2006-01-02")
	case "date-time":
		return f.Date().UTC().Format("2006-01-02T15:04:05Z")
	case "ipv4":
		return f.IPv4Address()
	case "password":
		return f.Password(true, true, true, true, false, 12)
	default:
		return f.Word()
	}
}

func (p *FakeValueProvider) GenerateInt(ctx context.Context, min, max int) int {
	if min >= max {
		return min
	}
	f, release := p.fakerFor()
	defer release()
	return f.Number(min, max)
}

func (p *FakeValueProvider) GenerateBoolean(ctx context.Context) bool {
	f, release := p.fakerFor()
	defer release()
	return f.Bool()
}

func deepMergeMaps(dst, src map[string]any) {
	for k, sv := range src {
		if dv, exists := dst[k]; exists {
			dMap, dOk := dv.(map[string]any)
			sMap, sOk := sv.(map[string]any)
			if dOk && sOk {
				deepMergeMaps(dMap, sMap)
				continue
			}
		}
		dst[k] = sv
	}
}

func injectOneOfDiscriminator(s *spec.NormalizedSchema, val any) any {
	if s == nil || s.DiscriminatorProperty == "" {
		return val
	}
	m, ok := val.(map[string]any)
	if !ok {
		return val
	}
	discVal := ""
	if len(s.DiscriminatorVariants) > 0 {
		discVal = s.DiscriminatorVariants[0]
	} else if len(s.OneOf) > 0 && s.OneOf[0] != nil && s.OneOf[0].Title != "" {
		discVal = s.OneOf[0].Title
	}
	for k, target := range s.DiscriminatorMapping {
		if k != "*" && len(s.OneOf) > 0 && s.OneOf[0] != nil && s.OneOf[0].Title == target {
			discVal = k
			break
		}
	}
	if discVal != "" {
		m[s.DiscriminatorProperty] = discVal
	}
	return m
}

func encodeContentSchemaValue(builtInner any, encoding string) string {
	rawJSON, err := json.Marshal(builtInner)
	if err != nil {
		rawJSON = []byte(`{"status":"ok"}`)
	}
	if encoding == "base64" {
		return base64.StdEncoding.EncodeToString(rawJSON)
	}
	return string(rawJSON)
}
