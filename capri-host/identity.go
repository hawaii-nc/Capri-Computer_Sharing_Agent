package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

func fingerprint(der []byte) string { s := sha256.Sum256(der); return hex.EncodeToString(s[:]) }

// loadIdentity returns this computer's device key and self-signed certificate,
// creating them on first run. Trust comes from pairing, not from a certificate authority.
func loadIdentity(dir string) (tls.Certificate, string, error) {
	kp, cp := filepath.Join(dir, "device.key"), filepath.Join(dir, "device.crt")
	if c, err := tls.LoadX509KeyPair(cp, kp); err == nil {
		return c, fingerprint(c.Certificate[0]), nil
	} else if _, e := os.Stat(kp); e == nil {
		return c, "", err // never silently replace a damaged identity
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	t := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "capri-host"}, NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(20, 0, 0),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	kb, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	if err := os.WriteFile(kp, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kb}), 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	if err := os.WriteFile(cp, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		return tls.Certificate{}, "", err
	}
	c, err := tls.LoadX509KeyPair(cp, kp)
	return c, fingerprint(der), err
}

// Config is the small amount of state the host remembers.
type Config struct {
	Trusted   map[string]Device `json:"trusted"`   // by certificate fingerprint
	Addresses []string          `json:"addresses"` // manually entered Pi addresses
	ModelURL  string            `json:"model_url"`
	Away      *Away             `json:"away,omitempty"`
	path      string
}
type Device struct {
	Name     string `json:"name"`
	PairedAt string `json:"paired_at"`
	Rules    *Rules `json:"rules,omitempty"`
}

func loadConfig(dir string) (*Config, error) {
	c := &Config{Trusted: map[string]Device{}, ModelURL: "http://127.0.0.1:11434", path: filepath.Join(dir, "config.json")}
	b, err := os.ReadFile(c.path)
	if os.IsNotExist(err) {
		return c, nil
	} else if err != nil {
		return nil, err
	}
	err = json.Unmarshal(b, c)
	if c.Trusted == nil {
		c.Trusted = map[string]Device{}
	}
	return c, err
}
func (c *Config) save() error {
	b, _ := json.MarshalIndent(c, "", "  ")
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}
