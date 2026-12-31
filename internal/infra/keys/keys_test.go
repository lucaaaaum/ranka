package keys

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "key")

	public, err := Generate(path)
	if err != nil {
		t.Fatal(err)
	}
	private, err := Load(path)
	if err != nil || !public.Equal(private.Public()) {
		t.Errorf("Load gave another key, %v", err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key's file is %v, %v, want 0600", info.Mode(), err)
	}
	if _, err := Generate(path); err == nil {
		t.Error("Generate replaced a key")
	}
}

func TestLoadRefusesOtherFiles(t *testing.T) {
	other, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(other)
	if err != nil {
		t.Fatal(err)
	}
	contents := map[string][]byte{
		"not PEM":      []byte("ada"),
		"broken key":   pem.EncodeToMemory(&pem.Block{Type: pemType, Bytes: []byte("ada")}),
		"another kind": pem.EncodeToMemory(&pem.Block{Type: pemType, Bytes: encoded}),
	}
	for name, content := range contents {
		path := filepath.Join(t.TempDir(), "key")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%s: Load gave no error", name)
		}
	}
	if _, err := Load(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("Load gave no error for a missing file")
	}
}

func TestWriteSigningKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signing")
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	for range 2 {
		if err := WriteSigningKey(path, "ranka-ada", key); err != nil {
			t.Fatal(err)
		}
	}
	content, err := os.ReadFile(path)
	if want := "ranka-ada:" + base64.StdEncoding.EncodeToString(key); err != nil || string(content) != want {
		t.Errorf("wrote %q, %v, want %q", content, err, want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the key's mode is %v, %v", info.Mode(), err)
	}
	if err := WriteSigningKey(filepath.Join(t.TempDir(), "missing", "signing"), "ranka-ada", key); err == nil {
		t.Error("WriteSigningKey gave no error without a directory")
	}
}
