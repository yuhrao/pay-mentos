package mtls

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
	"path/filepath"
)

// Config is a service's credentials: its certificate and private key, and
// the CA that every certificate it accepts must come from.
type Config struct {
	cert tls.Certificate
	cas  *x509.CertPool
}

// Load reads the files in dir: ca.pem, cert.pem and key.pem.
func Load(dir string) (*Config, error) {
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem"))
	if err != nil {
		return nil, fmt.Errorf("mtls: %w", err)
	}

	ca, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	if err != nil {
		return nil, fmt.Errorf("mtls: %w", err)
	}
	cas := x509.NewCertPool()
	if !cas.AppendCertsFromPEM(ca) {
		return nil, fmt.Errorf("mtls: no certificate in %s", filepath.Join(dir, "ca.pem"))
	}
	return &Config{cert: cert, cas: cas}, nil
}

func (c *Config) Server() *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{c.cert},
		// HTTP/2 over TLS, so gRPC clients can call our RPCs too. A TLS listener
		// must advertise it up front: a plain net/http server never negotiates it.
		NextProtos: []string{"h2", "http/1.1"},
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs:  c.cas,
	}
}

func (c *Config) Client(serverName string) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{c.cert},
		RootCAs:      c.cas,
		ServerName:   serverName,
	}
}
