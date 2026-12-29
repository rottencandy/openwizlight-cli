package wiz

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Error codes devices reply with.
const (
	CodeMethodNotFound = -32601 // e.g. getModelConfig before firmware 1.22
	CodeInvalidParams  = -32602 // also an unsigned write to firmware that requires signing
	CodeSecurity       = -32605 // bad signature, or sigTs too far from the device's clock
)

// DeviceError is an error reply from a device.
type DeviceError struct {
	Method  string `json:"-"`
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *DeviceError) Error() string {
	return fmt.Sprintf("%s failed: %s (%d)", e.Method, e.Message, e.Code)
}

// Params are a request's parameters.
type Params map[string]any

// envelope is any message a device sends: a reply to a request, or a syncPilot push.
type envelope struct {
	Method string          `json:"method"`
	Result json.RawMessage `json:"result"`
	Params json.RawMessage `json:"params"`
	Error  *DeviceError    `json:"error"`
}

// encodeRequest serializes a request, signed if key isn't nil.
//
// The signature is the base64 HMAC-SHA256 of the params JSON including the time in sigTs.
// The params are embedded as the exact bytes that were signed, so the device can verify them.
func encodeRequest(method string, params Params, key []byte, now time.Time) ([]byte, error) {
	params = maps.Clone(params)
	if params == nil {
		params = Params{}
	}
	if key == nil {
		return json.Marshal(struct {
			Method string `json:"method"`
			Params Params `json:"params"`
		}{method, params})
	}
	params["sigTs"] = now.Unix()
	signed, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Method string          `json:"method"`
		Env    string          `json:"env"`
		Params json.RawMessage `json:"params"`
		HMAC   string          `json:"hmac"`
	}{method, "pro", signed, Sign(key, signed)})
}

// Sign returns the hmac field for a request whose params serialize to params.
func Sign(key, params []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(params)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// ParseKey decodes a udp_signing_key: 32 hex characters, generated in the WiZ app.
func ParseKey(s string) ([]byte, error) {
	key, err := hex.DecodeString(strings.TrimSpace(s))
	if err != nil || len(key) != 16 {
		return nil, errors.New("a signing key is 32 hex characters")
	}
	return key, nil
}

// FindKeys returns the distinct, valid udp_signing_key values in a WiZ app export, in
// lowercase. The export's layout isn't documented, so it searches every nested value.
func FindKeys(export []byte) ([]string, error) {
	var root any
	if err := json.Unmarshal(export, &root); err != nil {
		return nil, fmt.Errorf("not a JSON file: %w", err)
	}
	keys := keysIn(root)
	slices.Sort(keys)
	return slices.Compact(keys), nil
}

func keysIn(value any) []string {
	var keys []string
	switch value := value.(type) {
	case map[string]any:
		for name, child := range value {
			s, isString := child.(string)
			if name != "udp_signing_key" || !isString {
				keys = append(keys, keysIn(child)...)
			} else if key, err := ParseKey(s); err == nil {
				keys = append(keys, hex.EncodeToString(key))
			}
		}
	case []any:
		for _, child := range value {
			keys = append(keys, keysIn(child)...)
		}
	}
	return keys
}

func normalizeMAC(mac string) string { return strings.ToLower(mac) }

// validMAC reports whether mac is 12 lowercase hex digits. Device replies are checked with
// it because MACs end up in file names.
func validMAC(mac string) bool {
	return len(mac) == 12 && strings.Trim(mac, "0123456789abcdef") == ""
}
