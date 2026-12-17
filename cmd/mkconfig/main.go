// mkconfig converts an existing sgcc-go session store into an
// sgcc-power configuration file.
//
// It never prints the session token: the output file is written
// directly, encrypted with the passphrase from SGCC_PASSPHRASE.
//
// Usage:
//
//	mkconfig --src <sgcc-go data dir> --dst <config.enc> [--name 家里] [--only 123456,654321]
package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"sgcc-power/internal/config"
)

type sgccConfig struct {
	AOPToken string `json:"aop_token"`
	UserID   string `json:"user_id"`
	Phone    string `json:"phone"`
	AssocID  string `json:"assoc_id"`
}

func pbkdf2Key(password, salt []byte, iter, keyLen int) []byte {
	k, _ := pbkdf2.Key(sha256.New, string(password), salt, iter, keyLen)
	return k
}

func main() {
	src := flag.String("src", "", "sgcc-go data dir (holds config.enc and .machine-secret)")
	dst := flag.String("dst", "", "output config.enc for sgcc-power")
	name := flag.String("name", "家里", "account display name")
	only := flag.String("only", "", "comma separated 户号 suffixes to keep (empty = all)")
	refresh := flag.Int("refresh", 30, "refresh interval in minutes")
	flag.Parse()

	if *src == "" || *dst == "" {
		fmt.Fprintln(os.Stderr, "usage: mkconfig --src <dir> --dst <file> [--name x] [--only a,b]")
		os.Exit(2)
	}
	pass := os.Getenv("SGCC_PASSPHRASE")
	if pass == "" {
		fmt.Fprintln(os.Stderr, "SGCC_PASSPHRASE must be set (it encrypts the output file)")
		os.Exit(2)
	}

	secret, err := os.ReadFile(filepath.Join(*src, ".machine-secret"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "read machine secret:", err)
		os.Exit(1)
	}
	raw, err := os.ReadFile(filepath.Join(*src, "config.enc"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "read config.enc:", err)
		os.Exit(1)
	}
	var blob struct {
		Salt string `json:"salt"`
		CT   string `json:"ct"`
	}
	if err := json.Unmarshal(raw, &blob); err != nil {
		fmt.Fprintln(os.Stderr, "parse config.enc:", err)
		os.Exit(1)
	}
	salt, err := base64.StdEncoding.DecodeString(blob.Salt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "decode salt:", err)
		os.Exit(1)
	}
	ct, err := base64.StdEncoding.DecodeString(blob.CT)
	if err != nil {
		fmt.Fprintln(os.Stderr, "decode ct:", err)
		os.Exit(1)
	}
	key := pbkdf2Key(secret, salt, 600_000, 32)
	plain, err := config.DecryptAESGCM(key, ct)
	if err != nil {
		fmt.Fprintln(os.Stderr, "decrypt config.enc:", err)
		os.Exit(1)
	}
	var sc sgccConfig
	if err := json.Unmarshal(plain, &sc); err != nil {
		fmt.Fprintln(os.Stderr, "parse config:", err)
		os.Exit(1)
	}
	if sc.AOPToken == "" {
		fmt.Fprintln(os.Stderr, "source config has no session token; log in first")
		os.Exit(1)
	}

	acc := config.Account{
		Name: *name, Token: sc.AOPToken, UserID: sc.UserID,
		Phone: sc.Phone, AssocID: sc.AssocID,
	}
	if *only != "" {
		for _, p := range strings.Split(*only, ",") {
			if p = strings.TrimSpace(p); p != "" {
				acc.Only = append(acc.Only, p)
			}
		}
	}
	pc := config.Config{Accounts: []config.Account{acc}, RefreshMinutes: *refresh}
	body, err := json.Marshal(pc)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	nsalt := make([]byte, 16)
	if _, err := rand.Read(nsalt); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	nkey := pbkdf2Key([]byte(pass), nsalt, 600_000, 32)
	nct, err := config.EncryptAESGCM(nkey, body)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out, err := json.Marshal(map[string]string{
		"format": config.Format,
		"salt":   base64.StdEncoding.EncodeToString(nsalt),
		"ct":     base64.StdEncoding.EncodeToString(nct),
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*dst, out, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, "write:", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s (account %q, %d household filter(s))\n", *dst, acc.Name, len(acc.Only))
}
