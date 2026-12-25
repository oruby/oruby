package gosqlmysql

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oruby/oruby/goext/internal/gemtest"
)

// testConfig is a scratch database's configuration as a Ruby Hash literal,
// e.g. { adapter: "gosql_mysql", host: "127.0.0.1", username: "u", database: "scratch" }
func testConfig(t *testing.T) string {
	t.Helper()
	config := os.Getenv("GOSQL_TEST_MYSQL")
	if config == "" {
		t.Skip("GOSQL_TEST_MYSQL is not set")
	}
	return config
}

func TestActiveRecord(t *testing.T) {
	gemtest.ActiveRecord(t, "gosql/mysql", "mysql", testConfig(t))
}

func TestConnection(t *testing.T) {
	gemtest.Connection(t, "gosql/mysql", "mysql", testConfig(t))
}

// an ssl_mode never means less than it says
func TestSSLMode(t *testing.T) {
	for mode, want := range map[string]string{
		"": "", "disabled": "", "SSL_MODE_DISABLED": "", "preferred": "preferred", "REQUIRED": "skip-verify",
		"verify_identity": "true", "verify-identity": "true", "SSL_MODE_VERIFY_IDENTITY": "true",
	} {
		if got, err := configureTLS(map[string]any{"ssl_mode": mode}); err != nil || got != want {
			t.Errorf("ssl_mode %q: %q, %v, want %q", mode, got, err, want)
		}
	}
	for _, mode := range []any{"verify_idenity", int64(5), "on"} {
		if got, err := configureTLS(map[string]any{"ssl_mode": mode}); err == nil {
			t.Errorf("ssl_mode %v is not refused: %q", mode, got)
		}
	}
	if dsn, _ := (mysqlDialect{}).BuildDSN(map[string]any{"host": "::1"}); !strings.Contains(dsn, "tcp([::1]:3306)") {
		t.Error(dsn)
	}
}

func testCA(t *testing.T, name string) (cert *x509.Certificate, der []byte, key *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert = &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: name}, IsCA: true, BasicConstraintsValid: true,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageCertSign,
	}
	if der, err = x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key); err != nil {
		t.Fatal(err)
	}
	return cert, der, key
}

// verify_ca checks who signed the server's certificate, not its host name
func TestVerifyCA(t *testing.T) {
	ca, caDER, caKey := testCA(t, "ours")
	_, otherDER, _ := testCA(t, "another")
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: []string{"elsewhere.example"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
	}, ca, &serverKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	server, err := x509.ParseCertificate(serverDER)
	if err != nil {
		t.Fatal(err)
	}
	state := tls.ConnectionState{PeerCertificates: []*x509.Certificate{server}}
	for _, c := range []struct {
		der []byte
		ok  bool
	}{{caDER, true}, {otherDER, false}} {
		file := filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.der}), 0o600); err != nil {
			t.Fatal(err)
		}
		cfg := map[string]any{"ssl_mode": "verify_ca", "sslca": file}
		name, err := configureTLS(cfg)
		if err != nil || name == "" {
			t.Fatal(name, err)
		}
		if again, _ := configureTLS(cfg); again != name {
			t.Errorf("connecting again registers %q after %q", again, name)
		}
		root, err := x509.ParseCertificate(c.der)
		if err != nil {
			t.Fatal(err)
		}
		roots := x509.NewCertPool()
		roots.AddCert(root)
		if err := verifyChain(roots)(state); (err == nil) != c.ok {
			t.Errorf("chain check: %v, want ok %v", err, c.ok)
		}
	}
}

func TestPool(t *testing.T) {
	gemtest.Pool(t, "gosql/mysql", "mysql", testConfig(t))
}
