package app

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// SignWebhook computes vendor-specific cryptographic signature headers for outbound simulated webhooks.
func SignWebhook(format string, secret string, timestamp time.Time, body []byte) (string, string) {
	if secret == "" {
		secret = "mockctl_webhook_secret_key" // #nosec G101 -- default mock signing key, not a real credential
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "stripe":
		// Stripe-Signature: t=1614555000,v1=<hex_sig>
		// Signed payload is "<timestamp>.<payload>"
		ts := timestamp.Unix()
		signedPayload := fmt.Sprintf("%d.%s", ts, string(body))
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(signedPayload))
		sigHex := hex.EncodeToString(mac.Sum(nil))
		return "Stripe-Signature", fmt.Sprintf("t=%d,v1=%s", ts, sigHex)

	case "shopify":
		// X-Shopify-Hmac-Sha256: <base64_sig>
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		sigB64 := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		return "X-Shopify-Hmac-Sha256", sigB64

	case "twilio":
		// X-Twilio-Signature: <base64_sig>
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		sigB64 := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		return "X-Twilio-Signature", sigB64

	case "github", "":
		fallthrough
	default:
		// X-Hub-Signature-256: sha256=<hex_sig>
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		sigHex := hex.EncodeToString(mac.Sum(nil))
		return "X-Hub-Signature-256", "sha256=" + sigHex
	}
}

// SignWebhookDual computes dual signatures using both active and retiring secrets during rotation (RFC 6.279).
func SignWebhookDual(format string, secret, oldSecret string, timestamp time.Time, body []byte) (string, string) {
	if secret == "" {
		secret = "mockctl_webhook_secret_key" // #nosec G101 -- default mock signing key, not a real credential
	}
	if oldSecret == "" {
		return SignWebhook(format, secret, timestamp, body)
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "stripe":
		ts := timestamp.Unix()
		signedPayload := fmt.Sprintf("%d.%s", ts, string(body))
		macNew := hmac.New(sha256.New, []byte(secret))
		macNew.Write([]byte(signedPayload))
		sigNew := hex.EncodeToString(macNew.Sum(nil))

		macOld := hmac.New(sha256.New, []byte(oldSecret))
		macOld.Write([]byte(signedPayload))
		sigOld := hex.EncodeToString(macOld.Sum(nil))
		return "Stripe-Signature", fmt.Sprintf("t=%d,v1=%s,v1=%s", ts, sigNew, sigOld)

	case "shopify":
		macNew := hmac.New(sha256.New, []byte(secret))
		macNew.Write(body)
		sigNew := base64.StdEncoding.EncodeToString(macNew.Sum(nil))

		macOld := hmac.New(sha256.New, []byte(oldSecret))
		macOld.Write(body)
		sigOld := base64.StdEncoding.EncodeToString(macOld.Sum(nil))
		return "X-Shopify-Hmac-Sha256", fmt.Sprintf("%s, %s", sigNew, sigOld)

	case "twilio":
		macNew := hmac.New(sha256.New, []byte(secret))
		macNew.Write(body)
		sigNew := base64.StdEncoding.EncodeToString(macNew.Sum(nil))

		macOld := hmac.New(sha256.New, []byte(oldSecret))
		macOld.Write(body)
		sigOld := base64.StdEncoding.EncodeToString(macOld.Sum(nil))
		return "X-Twilio-Signature", fmt.Sprintf("%s, %s", sigNew, sigOld)

	default:
		macNew := hmac.New(sha256.New, []byte(secret))
		macNew.Write(body)
		sigNew := hex.EncodeToString(macNew.Sum(nil))

		macOld := hmac.New(sha256.New, []byte(oldSecret))
		macOld.Write(body)
		sigOld := hex.EncodeToString(macOld.Sum(nil))
		return "X-Hub-Signature-256", fmt.Sprintf("sha256=%s, sha256=%s", sigNew, sigOld)
	}
}

// SetSecretOld configures the retiring HMAC secret for dual-signing during secret rotation.
func (wd *WebhookDispatcher) SetSecretOld(oldSec string) {
	wd.mu.Lock()
	defer wd.mu.Unlock()
	wd.secretOld = oldSec
}
