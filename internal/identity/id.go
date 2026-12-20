package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"os"
	"regexp"
	"syscall"
	"time"
)

var Pin = regexp.MustCompile("^[a-f0-9]{64}$")

func Finger(c *x509.Certificate) string {
	return fmt.Sprintf("%x", sha256.Sum256(c.RawSubjectPublicKeyInfo))
}
func Private(path string, dir bool) error {
	f, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if int(f.Sys().(*syscall.Stat_t).Uid) != os.Getuid() || !(dir && f.IsDir() && f.Mode().Perm() == 0700 || !dir && f.Mode().IsRegular() && f.Mode().Perm() == 0600) {
		return errors.New("unsafe permissions")
	}
	return nil
}
func Create(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	return f.Sync()
}
func Init(d string) (string, error) {
	if e := os.MkdirAll(d, 0700); e != nil {
		return "", e
	}
	if e := Private(d, true); e != nil {
		return "", e
	}
	pub, k, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		return "", e
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature}
	b, e := x509.CreateCertificate(rand.Reader, t, t, pub, k)
	if e != nil {
		return "", e
	}
	if e = Create(d+"/key", k.Seed()); e != nil {
		return "", e
	}
	if e = Create(d+"/cert", b); e != nil {
		return "", e
	}
	c, e := Load(d)
	if e != nil {
		return "", e
	}
	return Finger(c.Leaf), nil
}
func Load(d string) (tls.Certificate, error) {
	var c tls.Certificate
	for _, p := range []string{"", "/key", "/cert"} {
		if e := Private(d+p, p == ""); e != nil {
			return c, e
		}
	}
	b, e := os.ReadFile(d + "/cert")
	if e != nil {
		return c, e
	}
	x, e := x509.ParseCertificate(b)
	if e != nil {
		return c, e
	}
	seed, e := os.ReadFile(d + "/key")
	if e != nil || len(seed) != 32 {
		return c, errors.New("invalid key")
	}
	k := ed25519.NewKeyFromSeed(seed)
	if !k.Public().(ed25519.PublicKey).Equal(x.PublicKey) {
		return c, errors.New("key mismatch")
	}
	return tls.Certificate{Certificate: [][]byte{b}, Leaf: x, PrivateKey: k}, nil
}
