package runtime

import (
	"bytes"
	"encoding/json"
	"io"
)

// UnmarshalWithUseNumber decodes JSON payloads using json.Decoder.UseNumber() (RFC 6.207)
// to preserve 64-bit integers and Snowflake IDs without float64 precision loss.
func UnmarshalWithUseNumber(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

// DecodeWithUseNumber reads and decodes JSON from an io.Reader using UseNumber().
func DecodeWithUseNumber(r io.Reader, v any) error {
	dec := json.NewDecoder(r)
	dec.UseNumber()
	return dec.Decode(v)
}
