package keys

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const pemType = "PRIVATE KEY"

// Generate writes a new private key to path and gives its public key. It
// never replaces a file, since a lost key takes the node out of the fleet.
func Generate(path string) (ed25519.PublicKey, error) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return nil, err
	}
	encoded, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(pem.Encode(file, &pem.Block{Type: pemType, Bytes: encoded}), file.Close()); err != nil {
		return nil, err
	}
	return public, nil
}

// Load reads a private key in PKCS #8, the format Generate and OpenSSL write.
func Load(path string) (ed25519.PrivateKey, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(content)
	if block == nil || block.Type != pemType {
		return nil, fmt.Errorf("%s holds no private key", path)
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("failed to read the private key in %s: %w", path, err)
	}
	private, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("the private key in %s is not an Ed25519 one", path)
	}
	return private, nil
}

// WriteSigningKey writes the key as Nix reads a key to sign store paths with,
// under name, so a builder signs with the key the fleet already declares, and
// the nodes trust it as name:publicKey. It replaces the file at once, and only
// its owner may read it.
func WriteSigningKey(path, name string, key ed25519.PrivateKey) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	_, err = temporary.WriteString(name + ":" + base64.StdEncoding.EncodeToString(key))
	if err := errors.Join(err, temporary.Close()); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
