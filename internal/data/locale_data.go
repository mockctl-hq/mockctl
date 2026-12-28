package data

import (
	"context"
	"fmt"
	"strings"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/mockctl-hq/mockctl/internal/shared"
	"github.com/mockctl-hq/mockctl/internal/spec"
)

type localeCtxKey struct{}

var LocaleKey = localeCtxKey{}

// ContextWithLocale attaches the negotiated language code to the context.
func ContextWithLocale(ctx context.Context, loc string) context.Context {
	return context.WithValue(ctx, LocaleKey, strings.ToLower(strings.TrimSpace(loc)))
}

// GetLocale extracts the negotiated language code from context, defaulting to "en".
func GetLocale(ctx context.Context) string {
	if ctx == nil {
		return "en"
	}
	if v, ok := ctx.Value(LocaleKey).(string); ok && v != "" {
		return v
	}
	return "en"
}

// Localized property dictionaries for RFC 6.233 multi-locale testing
var localizedData = map[string]map[string][]string{
	"de": {
		"name":     {"Hans Schmidt", "Greta Müller", "Lukas Weber", "Anna Becker"},
		"city":     {"Berlin", "München", "Frankfurt", "Hamburg", "Köln"},
		"country":  {"Deutschland", "Österreich", "Schweiz"},
		"street":   {"Hauptstraße 42", "Bahnhofstraße 12", "Goethestraße 7"},
		"phone":    {"+49 30 1234567", "+49 89 9876543", "+49 69 4567890"},
		"greeting": {"Guten Tag", "Willkommen", "Hallo"},
	},
	"fr": {
		"name":     {"Pierre Dubois", "Amélie Laurent", "Jean Martin", "Camille Bernard"},
		"city":     {"Paris", "Lyon", "Marseille", "Bordeaux", "Toulouse"},
		"country":  {"France", "Belgique", "Suisse"},
		"street":   {"Rue de la Paix 15", "Avenue des Champs-Élysées 42", "Boulevard Saint-Germain 8"},
		"phone":    {"+33 1 42 68 55 00", "+33 4 72 10 30 30", "+33 5 61 22 29 22"},
		"greeting": {"Bonjour", "Bienvenue", "Salut"},
	},
	"es": {
		"name":     {"Carlos García", "Sofía Rodríguez", "Mateo Fernández", "Lucía Gómez"},
		"city":     {"Madrid", "Barcelona", "Valencia", "Sevilla", "Zaragoza"},
		"country":  {"España", "México", "Argentina", "Colombia"},
		"street":   {"Calle Mayor 10", "Avenida de la Constitución 5", "Paseo de Gracia 25"},
		"phone":    {"+34 91 123 4567", "+34 93 987 6543", "+34 96 345 6789"},
		"greeting": {"Hola", "Bienvenido", "Buenos días"},
	},
	"it": {
		"name":     {"Marco Rossi", "Giulia Bianchi", "Alessandro Ferrari", "Sofia Romano"},
		"city":     {"Roma", "Milano", "Napoli", "Torino", "Firenze"},
		"country":  {"Italia", "Svizzera", "San Marino"},
		"street":   {"Via Roma 1", "Corso Vittorio Emanuele 15", "Via Dante 8"},
		"phone":    {"+39 06 698745", "+39 02 123456", "+39 081 765432"},
		"greeting": {"Ciao", "Benvenuto", "Buongiorno"},
	},
	"ja": {
		"name":     {"Kenji Sato", "Yuki Tanaka", "Haruto Suzuki", "Aoi Takahashi"},
		"city":     {"Tokyo", "Osaka", "Kyoto", "Yokohama", "Nagoya"},
		"country":  {"Japan"},
		"street":   {"1-1 Chiyoda", "2-3-4 Namba", "5-6-7 Gion"},
		"phone":    {"+81 3 1234 5678", "+81 6 9876 5432", "+81 75 345 6789"},
		"greeting": {"Konnichiwa", "Yokoso", "Ohayo"},
	},
}

// GenerateLocalizedProperty generates a localized value if the field name matches a supported locale attribute.
func GenerateLocalizedProperty(ctx context.Context, propName string) (string, bool) {
	loc := GetLocale(ctx)
	if loc == "en" || loc == "" {
		// English falls back to semantic faker mapping by property name.
		return generateSemanticFaker(propName)
	}
	dataset, ok := localizedData[loc]
	if !ok {
		return "", false
	}
	lower := strings.ToLower(propName)
	var category string
	switch {
	case strings.Contains(lower, "city") || strings.Contains(lower, "town"):
		category = "city"
	case strings.Contains(lower, "country") || strings.Contains(lower, "nation"):
		category = "country"
	case strings.Contains(lower, "street") || strings.Contains(lower, "address"):
		category = "street"
	case strings.Contains(lower, "phone") || strings.Contains(lower, "tel") || strings.Contains(lower, "mobile"):
		category = "phone"
	case strings.Contains(lower, "name") || strings.Contains(lower, "author") || strings.Contains(lower, "user"):
		category = "name"
	case strings.Contains(lower, "greeting") || strings.Contains(lower, "message") || strings.Contains(lower, "title"):
		category = "greeting"
	default:
		return "", false
	}

	vals, exists := dataset[category]
	if !exists || len(vals) == 0 {
		return "", false
	}
	// Return first deterministic entry
	return vals[0], true
}

// LocalizeResponseBody recursively updates response map fields with localized mock values.
func LocalizeResponseBody(ctx context.Context, body any) any {
	loc := GetLocale(ctx)
	if loc == "en" || loc == "" || body == nil {
		return body
	}

	switch v := body.(type) {
	case map[string]any:
		copyMap := make(map[string]any, len(v))
		for k, val := range v {
			if locVal, ok := GenerateLocalizedProperty(ctx, k); ok {
				copyMap[k] = locVal
			} else {
				copyMap[k] = LocalizeResponseBody(ctx, val)
			}
		}
		return copyMap
	case []any:
		copySlice := make([]any, len(v))
		for i, item := range v {
			copySlice[i] = LocalizeResponseBody(ctx, item)
		}
		return copySlice
	case []map[string]any:
		copySlice := make([]map[string]any, len(v))
		for i, item := range v {
			if m, ok := LocalizeResponseBody(ctx, item).(map[string]any); ok {
				copySlice[i] = m
			} else {
				copySlice[i] = item
			}
		}
		return copySlice
	default:
		return body
	}
}

func generateFromPattern(pattern string) (out string) {
	out = "val"
	defer func() {
		if recover() != nil {
			out = "val"
		}
	}()
	cleaned := strings.TrimPrefix(pattern, "^")
	cleaned = strings.TrimSuffix(cleaned, "$")
	if val := gofakeit.Regex(cleaned); val != "" {
		return val
	}
	return "val"
}

func generateFromFaker(method string) string {
	if val, ok := generateSemanticFaker(method); ok {
		return val
	}
	return gofakeit.Word()
}

// generateSemanticFaker maps a property/method name to a realistic faker value.
// Returns false when the name carries no recognizable semantic hint.
func generateSemanticFaker(method string) (val string, ok bool) {
	defer func() {
		if recover() != nil {
			val, ok = "", false
		}
	}()
	low := strings.ToLower(strings.TrimSpace(method))
	switch {
	case strings.Contains(low, "phone") || strings.Contains(low, "mobile"):
		return gofakeit.Phone(), true
	case strings.Contains(low, "avatar") || strings.Contains(low, "image"):
		return fmt.Sprintf("https://images.example.com/avatar/%s.png", gofakeit.UUID()), true
	case strings.Contains(low, "email"):
		return gofakeit.Email(), true
	case strings.Contains(low, "company"):
		return gofakeit.Company(), true
	case strings.Contains(low, "credit") || strings.Contains(low, "card"):
		return gofakeit.CreditCardNumber(nil), true
	case strings.Contains(low, "iban") || strings.Contains(low, "account"):
		return gofakeit.AchAccount(), true
	case strings.Contains(low, "country") || strings.Contains(low, "nation"):
		return gofakeit.Country(), true
	case strings.Contains(low, "city") || strings.Contains(low, "town"):
		return gofakeit.City(), true
	case strings.Contains(low, "street") || strings.Contains(low, "address"):
		return gofakeit.Street(), true
	case strings.Contains(low, "name") || strings.Contains(low, "author") || strings.Contains(low, "user"):
		return gofakeit.Name(), true
	default:
		return "", false
	}
}

func enforceStringLengthBounds(val string, minLen uint64, maxLen *uint64) string {
	for uint64(len(val)) < minLen {
		val += "a"
	}
	if maxLen != nil && uint64(len(val)) > *maxLen {
		val = val[:*maxLen]
	}
	return val
}

func synthesizeContainsItem(ctx context.Context, prov shared.ValueProvider, c *spec.ContainsConstraint) any {
	if c == nil {
		return "item"
	}
	if c.Const != nil {
		return c.Const
	}
	if c.Pattern != "" {
		return generateFromPattern(c.Pattern)
	}
	switch c.Type {
	case "integer", "number":
		lo := 1
		if c.Minimum != nil {
			lo = int(*c.Minimum)
		}
		return lo
	case "boolean":
		return true
	case "object":
		obj := make(map[string]any)
		for _, r := range c.Required {
			obj[r] = "required"
		}
		return obj
	default:
		return prov.GenerateString(ctx, "")
	}
}
