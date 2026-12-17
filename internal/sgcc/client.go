package sgcc

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"sgcc-power/internal/config"
)

const defaultNativeBaseURL = "https://csc-service.sgcc.com.cn:28630"

// Shanghai is the fixed UTC+8 zone used for SGCC date/time formatting.
var Shanghai = time.FixedZone("Asia/Shanghai", 8*3600)

// ErrLoginExpired marks upstream business errors indicating the session token
// is no longer valid and requires SMS re-login.
var ErrLoginExpired = errors.New("登录已过期，请重新登录")

func nativeBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("SGCC_BASE_URL")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultNativeBaseURL
}

// Default SGCC app envelope SM2 keys (shared app-channel parameters, not personal credentials).
// Reference: https://github.com/elvin-li/unihome/blob/main/unihome/platforms/sgcc/app_client.py
// Override with SGCC_SM2_PUBLIC / SGCC_SM2_PRIVATE environment variables if needed.
const (
	defaultNativeSM2PublicKeyHex  = "04D54900D0B810444F98F4ECBA5DE20CACE10BF02635F3B4358EE24367519148B34CC4EB8421B220BA112BCA0CA6A43EAB10B96DD35A61E27921F09E81E622F10C"
	defaultNativeSM2PrivateKeyHex = "7915640AAC310B269B0EB6A6D1978113F41DD56E3F2C6368D4696E9C90BE82F4"
)

func nativeSM2PublicKeyHex() string {
	if v := strings.TrimSpace(os.Getenv("SGCC_SM2_PUBLIC")); v != "" {
		return v
	}
	return defaultNativeSM2PublicKeyHex
}

func nativeSM2PrivateKeyHex() string {
	if v := strings.TrimSpace(os.Getenv("SGCC_SM2_PRIVATE")); v != "" {
		return v
	}
	return defaultNativeSM2PrivateKeyHex
}

// Client talks to the native app gateway (csc-service) for one account.
type Client struct {
	http *http.Client
	acc  *config.Account
}

// NewClient constructs a Client bound to acc.
func NewClient(acc *config.Account) *Client {
	return &Client{http: newHTTPClient(), acc: acc}
}

// Account returns the underlying Account pointer.
func (c *Client) Account() *config.Account {
	return c.acc
}

// AssocID returns the persistent device id of the account, generating one on first use.
func (c *Client) AssocID() string {
	if c.acc.AssocID != "" {
		return c.acc.AssocID
	}
	id := RandomKey(32)
	c.acc.AssocID = id
	return id
}

// Str converts a dynamic JSON value into its string representation.
func Str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// Num parses a dynamic JSON value as float64, returning 0 on failure.
func Num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	default:
		return 0
	}
}

// FirstNonEmpty returns the first non-empty string in vals.
func FirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// SanitizeForLog strips URLs and long digit/alnum runs (tokens, phone numbers,
// household numbers) from messages before persisting or returning them.
func SanitizeForLog(s string) string {
	fields := strings.Fields(s)
	for i, f := range fields {
		if strings.Contains(f, "://") || strings.Contains(f, "rsi=") {
			fields[i] = "[url]"
			continue
		}
		digits := 0
		for _, r := range f {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 8 && len(f) >= 8 {
			fields[i] = "[redacted]"
		}
	}
	return strings.Join(fields, " ")
}

func stripURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func isLoginExpiredCode(rc string) bool {
	switch rc {
	case "0201", "10010", "-200", "-201":
		return true
	}
	return false
}
