package runtime

import (
	"strings"

	"github.com/brianvoe/gofakeit/v7"
)

// DispatchFaker executes direct faker macro invocations (RFC 6.299) with optional locale hint.
// Minimal German name pools: gofakeit has no locale datasets, so localized
// name requests are served from these curated lists.
var (
	germanFirstNames = []string{"Lukas", "Anna", "Maximilian", "Sophie", "Felix", "Lea", "Jonas", "Emilia", "Paul", "Mia"}
	germanLastNames  = []string{"Müller", "Schmidt", "Schneider", "Fischer", "Weber", "Meyer", "Wagner", "Becker", "Hoffmann", "Schulz"}
)

func DispatchFaker(path string, args []any) any {
	clean := strings.ToLower(strings.TrimSpace(path))
	locale := ""
	if len(args) > 0 {
		if s, ok := args[0].(string); ok {
			locale = strings.ToLower(strings.TrimSpace(s))
		}
	}
	if locale == "de" || locale == "de_de" {
		switch clean {
		case "address.country", "country":
			return "Deutschland"
		case "address.city", "city":
			return "Berlin"
		case "name.firstname", "firstname":
			return germanFirstNames[gofakeit.IntRange(0, len(germanFirstNames)-1)]
		case "name.lastname", "lastname":
			return germanLastNames[gofakeit.IntRange(0, len(germanLastNames)-1)]
		case "name.fullname", "name.name", "fullname", "name":
			return germanFirstNames[gofakeit.IntRange(0, len(germanFirstNames)-1)] + " " + germanLastNames[gofakeit.IntRange(0, len(germanLastNames)-1)]
		}
	} else if locale == "fr" || locale == "fr_fr" {
		switch clean {
		case "address.country", "country":
			return "France"
		case "address.city", "city":
			return "Paris"
		}
	} else if locale == "ja" || locale == "ja_jp" {
		switch clean {
		case "address.country", "country":
			return "Japan"
		case "address.city", "city":
			return "Tokyo"
		}
	}
	switch clean {
	// Internet
	case "internet.email", "email":
		return gofakeit.Email()
	case "internet.username", "username":
		return gofakeit.Username()
	case "internet.domainname", "domainname", "domain":
		return gofakeit.DomainName()
	case "internet.ipv4address", "ipv4address", "ipv4", "ip":
		return gofakeit.IPv4Address()
	case "internet.url", "url":
		return gofakeit.URL()

	// Name
	case "name.firstname", "firstname":
		return gofakeit.FirstName()
	case "name.lastname", "lastname":
		return gofakeit.LastName()
	case "name.fullname", "name.name", "fullname", "name":
		return gofakeit.Name()
	case "name.prefix", "prefix":
		return gofakeit.NamePrefix()

	// Company
	case "company.name", "company":
		return gofakeit.Company()
	case "company.buzzword", "buzzword":
		return gofakeit.BuzzWord()
	case "company.bs", "bs":
		return gofakeit.BS()

	// Address
	case "address.street", "street":
		return gofakeit.Street()
	case "address.city", "city":
		return gofakeit.City()
	case "address.zip", "zip", "zipcode":
		return gofakeit.Zip()
	case "address.country", "country":
		return gofakeit.Country()

	// Phone
	case "phone.number", "phone":
		return gofakeit.Phone()

	// Finance
	case "finance.creditcardnumber", "creditcardnumber", "creditcard":
		return gofakeit.CreditCardNumber(nil)
	case "finance.currencycode", "currencycode", "currency":
		return gofakeit.CurrencyShort()

	default:
		return gofakeit.Word()
	}
}
