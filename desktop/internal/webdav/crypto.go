package webdav

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
)

const fileVersion = 1

// iterations is PBKDF2's work factor in the settings file and the
// fingerprints; the tests lower it where the format does not matter.
var iterations = 600000

func deriveKey(passphrase string, salt []byte) []byte {
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, iterations, 32)
	if err != nil {
		panic(err) // only for key lengths out of range
	}
	return key
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func encodeBase64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func decodeBase64(s string) ([]byte, error) {
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
}

// marshal writes JSON as JSON.stringify does: no HTML escaping.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// normalize turns v into the plain values JSON reads back as: nil, bool,
// float64, string, []any and map[string]any.
func normalize(v any) any {
	data, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(data, &out)
	return out
}

// encryptSettings writes the settings file: {version, salt, iv, data},
// with the snapshot's JSON sealed by AES-256-GCM under a PBKDF2 key.
func encryptSettings(settings map[string]any, passphrase string) (string, error) {
	plain, err := marshal(settings)
	if err != nil {
		return "", err
	}
	salt, iv := randomBytes(16), randomBytes(12)
	block, _ := aes.NewCipher(deriveKey(passphrase, salt))
	gcm, _ := cipher.NewGCM(block)
	data := gcm.Seal(nil, iv, plain, nil)
	// The fields in the order JSON.stringify writes them in the Tauri app.
	out, err := marshal(struct {
		Version int    `json:"version"`
		Salt    string `json:"salt"`
		IV      string `json:"iv"`
		Data    string `json:"data"`
	}{fileVersion, encodeBase64(salt), encodeBase64(iv), encodeBase64(data)})
	return string(out), err
}

func decryptSettings(body, passphrase string) (map[string]any, error) {
	settings, err := func() (map[string]any, error) {
		var file struct {
			Version *float64 `json:"version"`
			Salt    *string  `json:"salt"`
			IV      *string  `json:"iv"`
			Data    *string  `json:"data"`
		}
		if err := json.Unmarshal([]byte(body), &file); err != nil {
			return nil, err
		}
		if file.Version == nil || *file.Version != fileVersion || file.Salt == nil || file.IV == nil || file.Data == nil {
			return nil, errors.New("not a settings file")
		}
		salt, err1 := decodeBase64(*file.Salt)
		iv, err2 := decodeBase64(*file.IV)
		data, err3 := decodeBase64(*file.Data)
		if err := errors.Join(err1, err2, err3); err != nil || len(salt) != 16 || len(iv) != 12 {
			return nil, errors.New("not a settings file")
		}
		block, _ := aes.NewCipher(deriveKey(passphrase, salt))
		gcm, _ := cipher.NewGCM(block)
		plain, err := gcm.Open(nil, iv, data, nil)
		if err != nil {
			return nil, err
		}
		var settings map[string]any
		if err := json.Unmarshal([]byte(strings.ToValidUTF8(string(plain), "�")), &settings); err != nil || settings == nil {
			return nil, errors.New("not a settings record")
		}
		return settings, nil
	}()
	if err != nil {
		return nil, &Error{Code: CodeFile}
	}
	return settings, nil
}

// fingerprinter keys an HMAC-SHA256 with the passphrase and the baseline's
// salt, and returns what it gives a value's canonical JSON, in base64.
func fingerprinter(passphrase, salt string) (func(any) string, error) {
	raw, err := decodeBase64(salt)
	if err != nil {
		return nil, err
	}
	key := deriveKey(passphrase, raw)
	return func(v any) string {
		var b strings.Builder
		canonical(&b, normalize(v))
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(b.String()))
		return encodeBase64(mac.Sum(nil))
	}, nil
}

// canonical writes v as JSON.stringify writes it, with every object's
// keys sorted.
func canonical(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			b.WriteString("null")
			return
		}
		data, _ := json.Marshal(x)
		b.Write(data)
	case string:
		quote(b, x)
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			canonical(b, item)
		}
		b.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			quote(b, k)
			b.WriteByte(':')
			canonical(b, x[k])
		}
		b.WriteByte('}')
	default:
		canonical(b, normalize(x))
	}
}

func quote(b *strings.Builder, s string) {
	const hex = "0123456789abcdef"
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				b.WriteString(`\u00`)
				b.WriteByte(hex[r>>4])
				b.WriteByte(hex[r&0xf])
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}
