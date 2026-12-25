package gosqlmysql

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/pem"
	"fmt"
	"maps"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oruby/oruby/goext/internal/gemtest"
)

func writePEM(t *testing.T, path, kind string, der []byte) string {
	t.Helper()
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// issue writes a certificate signed by ca, and its key, to dir.
func issue(t *testing.T, dir, name string, template *x509.Certificate, ca *x509.Certificate, caKey *ecdsa.PrivateKey) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template.SerialNumber = big.NewInt(time.Now().UnixNano())
	template.Subject = pkix.Name{CommonName: name}
	template.NotBefore, template.NotAfter = time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	der, err := x509.CreateCertificate(rand.Reader, template, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return writePEM(t, filepath.Join(dir, name+".pem"), "CERTIFICATE", der),
		writePEM(t, filepath.Join(dir, name+".key"), "EC PRIVATE KEY", keyDER)
}

// startServer runs a private MariaDB on a free port of 127.0.0.1 until the
// test ends. GOSQL_TEST_MARIADBD is the server's program; mariadb-install-db
// is beside it or on PATH.
func startServer(t *testing.T, args ...string) (port int) {
	t.Helper()
	server := os.Getenv("GOSQL_TEST_MARIADBD")
	if server == "" {
		t.Skip("GOSQL_TEST_MARIADBD is not set")
	}
	install := filepath.Join(filepath.Dir(server), "mariadb-install-db")
	if _, err := os.Stat(install); err != nil {
		if install, err = exec.LookPath("mariadb-install-db"); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := os.MkdirTemp("", "gosqltls") // short: a socket's path is limited
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	data := filepath.Join(dir, "d")
	if out, err := exec.Command(install, "--no-defaults", "--datadir="+data, "--auth-root-authentication-method=normal").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	setup := filepath.Join(dir, "init.sql")
	if err := os.WriteFile(setup, []byte(strings.Join([]string{
		"CREATE DATABASE IF NOT EXISTS r;",
		"CREATE USER 'u'@'%' IDENTIFIED BY 'p';",
		"GRANT ALL ON *.* TO 'u'@'%';",
		"CREATE USER 'certified'@'%' IDENTIFIED BY 'p' REQUIRE X509;",
		"GRANT ALL ON *.* TO 'certified'@'%';",
		"",
	}, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	log, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd := exec.Command(server, append([]string{
		"--no-defaults", "--datadir=" + data, "--socket=" + filepath.Join(dir, "s"), "--skip-name-resolve",
		fmt.Sprintf("--port=%d", port), "--bind-address=127.0.0.1", "--init-file=" + setup,
	}, args...)...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	t.Cleanup(func() { cmd.Process.Kill(); <-exited })
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if _, err := cipher(map[string]any{"host": "127.0.0.1", "port": port}); err == nil {
			return port
		}
		select {
		case <-exited:
			deadline = time.Time{}
		default:
		}
	}
	out, _ := os.ReadFile(log.Name())
	t.Fatalf("the server did not start:\n%s", out)
	return 0
}

// cipher connects with cfg and gives the cipher the server says the connection
// uses, "" for a plain one.
func cipher(cfg map[string]any) (string, error) {
	full := map[string]any{"username": "u", "password": "p", "database": "r", "connect_timeout": 5}
	maps.Copy(full, cfg)
	dsn, err := (mysqlDialect{}).BuildDSN(full)
	if err != nil {
		return "", err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var name, value string
	err = db.QueryRow("SHOW SESSION STATUS LIKE 'Ssl_cipher'").Scan(&name, &value)
	return value, err
}

type tlsCase struct {
	name string
	cfg  map[string]any
	want string // "tls", "plain" or a part of the error
}

func checkTLS(t *testing.T, port int, cases []tlsCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := map[string]any{"host": "127.0.0.1", "port": port}
			maps.Copy(cfg, c.cfg)
			got, err := cipher(cfg)
			switch {
			case c.want == "tls" && (err != nil || got == ""):
				t.Errorf("cipher %q, %v, want a TLS connection", got, err)
			case c.want == "plain" && (err != nil || got != ""):
				t.Errorf("cipher %q, %v, want a plain connection", got, err)
			case c.want != "tls" && c.want != "plain" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Errorf("cipher %q, %v, want an error with %q", got, err, c.want)
			}
		})
	}
}

// TestLiveTLS connects with each ssl_mode to a server whose certificate is for
// localhost only: 127.0.0.1 is a wrong host name for it.
func TestLiveTLS(t *testing.T) {
	dir := t.TempDir()
	ca, caDER, caKey := testCA(t, "ours")
	_, otherDER, _ := testCA(t, "another")
	right := writePEM(t, filepath.Join(dir, "ca.pem"), "CERTIFICATE", caDER)
	wrong := writePEM(t, filepath.Join(dir, "other.pem"), "CERTIFICATE", otherDER)
	cert, key := issue(t, dir, "server", &x509.Certificate{
		DNSNames: []string{"localhost"}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}, ca, caKey)
	clientCert, clientKey := issue(t, dir, "client", &x509.Certificate{
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}, ca, caKey)
	port := startServer(t, "--ssl-ca="+right, "--ssl-cert="+cert, "--ssl-key="+key)

	// what the system's own check says differs by platform
	const unknownCA, untrusted, wrongHost = "certificate signed by unknown authority", "certificate", "x509: cannot validate certificate for 127.0.0.1"
	checkTLS(t, port, []tlsCase{
		{"default", nil, "plain"},
		{"disabled", map[string]any{"ssl_mode": "disabled"}, "plain"},
		{"preferred", map[string]any{"ssl_mode": "preferred"}, "tls"},
		{"required", map[string]any{"ssl_mode": "required"}, "tls"},
		{"verify_ca right CA", map[string]any{"ssl_mode": "verify_ca", "sslca": right}, "tls"},
		{"verify_ca wrong CA", map[string]any{"ssl_mode": "verify_ca", "sslca": wrong}, unknownCA},
		{"verify_ca system CAs", map[string]any{"ssl_mode": "verify_ca"}, untrusted},
		{"right CA alone", map[string]any{"sslca": right}, "tls"},
		{"wrong CA alone", map[string]any{"sslca": wrong}, unknownCA},
		{"verify_identity", map[string]any{"ssl_mode": "verify_identity", "sslca": right, "host": "localhost"}, "tls"},
		{"verify_identity wrong host", map[string]any{"ssl_mode": "verify_identity", "sslca": right}, wrongHost},
		{"verify_identity wrong CA", map[string]any{"ssl_mode": "verify_identity", "sslca": wrong, "host": "localhost"}, unknownCA},
		{"verify_identity system CAs", map[string]any{"ssl_mode": "verify_identity", "host": "localhost"}, untrusted},
		{"client certificate", map[string]any{"username": "certified", "sslca": right, "sslcert": clientCert, "sslkey": clientKey}, "tls"},
		{"client certificate missing", map[string]any{"username": "certified", "sslca": right}, "Access denied"},
	})

	t.Run("ruby", func(t *testing.T) {
		gemtest.Connection(t, "gosql/mysql", "mysql", fmt.Sprintf(
			`{ adapter: "gosql_mysql", host: "localhost", port: %d, username: "u", password: "p", database: "r", ssl_mode: :verify_identity, sslca: %q }`, port, right))
	})
}

// TestLiveNoTLS: only preferred settles for a plain connection.
func TestLiveNoTLS(t *testing.T) {
	_, caDER, _ := testCA(t, "ours")
	ca := writePEM(t, filepath.Join(t.TempDir(), "ca.pem"), "CERTIFICATE", caDER)
	port := startServer(t, "--skip-ssl")
	const refused = "TLS requested but server does not support TLS"
	checkTLS(t, port, []tlsCase{
		{"preferred", map[string]any{"ssl_mode": "preferred"}, "plain"},
		{"required", map[string]any{"ssl_mode": "required"}, refused},
		{"verify_ca", map[string]any{"ssl_mode": "verify_ca", "sslca": ca}, refused},
		{"verify_identity", map[string]any{"ssl_mode": "verify_identity", "sslca": ca}, refused},
		{"CA alone", map[string]any{"sslca": ca}, refused},
	})
}
