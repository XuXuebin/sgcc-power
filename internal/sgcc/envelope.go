package sgcc

// Native app channel (csc-service) envelope protocol.
//
// Wire format of every request:
//   skey = hex(SM2-C1C3C2(RSI 34 chars, SGCC_SM2_PUBLIC))
//   data = hex(SM4-ECB-PKCS7(key=RSI[:16], plaintext JSON))
//   sign = SM3(skey + data + timestampMillis)
// Response {encryptData, respKey, timestamp}:
//   respKey     = SM2-C1C3C2 ciphertext -> decrypt with SGCC_SM2_PRIVATE
//                 -> 32-char hex string
//   encryptData = hex SM4-ECB(key=respKey[:16]) -> plaintext JSON
//
// Authenticated data calls carry the hosted token in header "t".

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tjfoc/gmsm/sm2"
	"github.com/tjfoc/gmsm/sm3"
	"github.com/tjfoc/gmsm/sm4"
)

const rsiAlphabet = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

//go:embed ca.pem
var caBundle []byte

// RandomKey returns an n-char alphanumeric string for session keys and device ids.
func RandomKey(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := make([]byte, n)
	for i, v := range b {
		out[i] = rsiAlphabet[int(v)%len(rsiAlphabet)]
	}
	return string(out)
}

func sm4Key(rsi string) []byte {
	b := []byte(rsi)
	if len(b) >= 16 {
		return b[:16]
	}
	out := make([]byte, 16)
	copy(out, b)
	return out
}

func signData(s string) string {
	h := sm3.Sm3Sum([]byte(s))
	return hex.EncodeToString(h)
}

// rootCAs loads the system root pool and appends the embedded public CA
// bundle as a fallback for minimal containers without /etc/ssl.
func rootCAs() *x509.CertPool {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	pool.AppendCertsFromPEM(caBundle)
	return pool
}

func nativePublicKey() (*sm2.PublicKey, error) {
	pubHex := nativeSM2PublicKeyHex()
	if pubHex == "" {
		return nil, errors.New("未配置 SGCC_SM2_PUBLIC 环境变量")
	}
	raw, err := hex.DecodeString(pubHex)
	if err != nil || len(raw) != 65 {
		return nil, fmt.Errorf("SGCC_SM2_PUBLIC 格式无效")
	}
	return &sm2.PublicKey{
		Curve: sm2.P256Sm2(),
		X:     new(big.Int).SetBytes(raw[1:33]),
		Y:     new(big.Int).SetBytes(raw[33:65]),
	}, nil
}

func sm4ECBEncryptHex(key string, plaintext []byte) (string, error) {
	block, err := sm4.NewCipher(sm4Key(key))
	if err != nil {
		return "", err
	}
	pad := 16 - len(plaintext)%16
	buf := make([]byte, len(plaintext)+pad)
	copy(buf, plaintext)
	for i := len(plaintext); i < len(buf); i++ {
		buf[i] = byte(pad)
	}
	out := make([]byte, len(buf))
	for i := 0; i < len(buf); i += 16 {
		block.Encrypt(out[i:i+16], buf[i:i+16])
	}
	return hex.EncodeToString(out), nil
}

func sm4ECBDecryptHex(key, hexCt string) ([]byte, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(hexCt))
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw)%16 != 0 {
		return nil, fmt.Errorf("ciphertext length %d", len(raw))
	}
	block, err := sm4.NewCipher(sm4Key(key))
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(raw))
	for i := 0; i < len(raw); i += 16 {
		block.Decrypt(out[i:i+16], raw[i:i+16])
	}
	pad := int(out[len(out)-1])
	if pad < 1 || pad > 16 || pad > len(out) {
		return nil, fmt.Errorf("invalid padding")
	}
	return out[:len(out)-pad], nil
}

func (c *Client) nativeAPI(path string, plain map[string]any, signHeaders bool) (map[string]any, error) {
	return c.nativeAPIH(path, plain, signHeaders, "")
}

func (c *Client) nativeAPIH(path string, plain map[string]any, signHeaders bool, headerToken string) (map[string]any, error) {
	rsi := RandomKey(34)
	pub, err := nativePublicKey()
	if err != nil {
		return nil, err
	}
	ct, err := sm2.Encrypt(pub, []byte(rsi), rand.Reader, sm2.C1C3C2)
	if err != nil {
		return nil, err
	}
	skey := hex.EncodeToString(ct)
	plainJSON, _ := json.Marshal(plain)
	data, err := sm4ECBEncryptHex(rsi, plainJSON)
	if err != nil {
		return nil, err
	}
	ts := time.Now().UnixMilli()
	wire, _ := json.Marshal(map[string]any{
		"client_id": "WSGW-SG1001-APP",
		"skey":      skey,
		"data":      data,
		"sign":      signData(skey + data + strconv.FormatInt(ts, 10)),
		"timestamp": ts,
	})
	req, err := http.NewRequest(http.MethodPost, nativeBaseURL()+path, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	h := req.Header
	h.Set("Content-Type", "application/json")
	h.Set("wsgwType", "android")
	h.Set("version", "3.2.5")
	if headerToken != "" {
		h.Set("t", headerToken)
	} else {
		h.Set("t", "wsgwToken")
	}
	h.Set("UserId", "0")
	h.Set("AppGuid", c.AssocID())
	h.Set("AppGuidNew", c.AssocID())
	h.Set("security", "android")
	h.Set("appcode", "WSGW-SG1001-APP")
	h.Set("datacenter", "99")
	h.Set("AccessMethod", "App")
	// 网关默认路由省码请求头（实际业务查询以参数中的 proCode/provinceId 为准）。
	h.Set("province", "410000")
	h.Set("deviceTokenTX", "")
	h.Set("User-Agent", "okhttp/4.9.0")
	if signHeaders {
		keys := make([]string, 0, len(plain))
		for k := range plain {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var sb strings.Builder
		for _, k := range keys {
			v, _ := json.Marshal(plain[k])
			sb.WriteString(k + string(v))
		}
		sum := md5.Sum([]byte(sb.String()))
		h.Set("timeStamp", time.Now().Format("20060102150405"))
		h.Set("md5", hex.EncodeToString(sum[:]))
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, stripURLError(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("国网服务暂时不可用（HTTP %d）", resp.StatusCode)
	}
	var outer map[string]any
	if err := json.Unmarshal(raw, &outer); err != nil {
		return nil, fmt.Errorf("国网服务返回异常")
	}
	enc, _ := outer["encryptData"].(string)
	respKey, _ := outer["respKey"].(string)
	if enc == "" || respKey == "" {
		if msg := Str(outer["message"]); msg != "" {
			return nil, fmt.Errorf("国网服务返回异常：%s", msg)
		}
		return nil, fmt.Errorf("国网服务暂时不可用")
	}
	keyPlain, err := nativeDecryptRespKey(respKey)
	if err != nil {
		return nil, fmt.Errorf("国网服务返回异常")
	}
	dec, err := sm4ECBDecryptHex(keyPlain, enc)
	if err != nil {
		return nil, fmt.Errorf("国网服务返回异常")
	}
	var out map[string]any
	if err := json.Unmarshal(dec, &out); err != nil {
		return nil, fmt.Errorf("国网服务返回异常")
	}
	return out, nil
}

func nativeDecryptRespKey(respKeyHex string) (string, error) {
	privHex := nativeSM2PrivateKeyHex()
	if privHex == "" {
		return "", errors.New("未配置 SGCC_SM2_PRIVATE 环境变量")
	}
	ct, err := hex.DecodeString(strings.TrimSpace(respKeyHex))
	if err != nil {
		return "", err
	}
	d, ok := new(big.Int).SetString(privHex, 16)
	if !ok {
		return "", fmt.Errorf("SGCC_SM2_PRIVATE 格式无效")
	}
	priv := &sm2.PrivateKey{PublicKey: sm2.PublicKey{Curve: sm2.P256Sm2()}, D: d}
	priv.PublicKey.X, priv.PublicKey.Y = priv.Curve.ScalarBaseMult(d.Bytes())
	plain, err := sm2.Decrypt(priv, ct, sm2.C1C3C2)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func nativeUSC(devID, devIP string) map[string]any {
	return map[string]any{
		"isEncrypt": "0", "devciceIp": devIP, "devciceId": devID,
		"tenant": "state_grid", "member": "2202",
	}
}

func nativeBiz(resp map[string]any) (rc, msg string, biz map[string]any) {
	data, _ := resp["data"].(map[string]any)
	if data == nil {
		return "", Str(resp["message"]), nil
	}
	srv, _ := data["srvrt"].(map[string]any)
	biz, _ = data["bizrt"].(map[string]any)
	return Str(srv["resultCode"]), Str(srv["resultMessage"]), biz
}

func friendlyBizError(rc, msg string) error {
	switch rc {
	case "RK007", "RK1003":
		return fmt.Errorf("国网要求安全验证，请稍等一会儿再试，或先在官方 App 登录一次")
	case "0200":
		return fmt.Errorf("请求过于频繁或被国网拦截，请等一分钟再试")
	case "2022", "4002":
		return fmt.Errorf("这个手机号看起来不对，请检查后重新输入")
	case "4003":
		return fmt.Errorf("验证码不对或已过期，请重新获取")
	}
	if msg != "" {
		return fmt.Errorf("%s", msg)
	}
	return fmt.Errorf("国网服务暂时不可用")
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:     &tls.Config{RootCAs: rootCAs(), MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 15 * time.Second,
		},
	}
}
