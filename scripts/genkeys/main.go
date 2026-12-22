// Writes the Ed25519 key pair that auth signs tokens with and every other
// service verifies against. A plain Go program, not openssl, so it works on
// any machine's PATH.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
)

const (
	_privatePath = "secrets/auth_ed25519.pem"
	_publicPath  = "secrets/auth_ed25519.pub.pem"
)

func main() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fatal("generate key", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		fatal("marshal private key", err)
	}
	pubDER, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		fatal("marshal public key", err)
	}
	if err := os.WriteFile(_privatePath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}), 0o600); err != nil {
		fatal("write "+_privatePath, err)
	}
	if err := os.WriteFile(_publicPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}), 0o644); err != nil {
		fatal("write "+_publicPath, err)
	}
	fmt.Printf("wrote %s and %s\n", _privatePath, _publicPath)
}

func fatal(what string, err error) {
	fmt.Fprintf(os.Stderr, "%s: %v\n", what, err)
	os.Exit(1)
}
