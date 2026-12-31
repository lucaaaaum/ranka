package fleet

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"

	"ranka/internal/domain/nix"
)

// Node is a machine of the fleet, named after its host in nixosConfigurations.
type Node struct {
	Name nix.Host
	// Address is the host and port where the other nodes reach it.
	Address   string
	PublicKey ed25519.PublicKey
	Roles     []Role
}

// NodeId identifies a node for as long as it keeps its key, whatever its name
// or address.
type NodeId string

func (n Node) Id() NodeId {
	return IdOf(n.PublicKey)
}

// SigningKeyName is the name under which Nix knows the node's key, when the
// node signs what it builds.
func (n Node) SigningKeyName() string {
	return "ranka-" + string(n.Name)
}

func IdOf(key ed25519.PublicKey) NodeId {
	hash := sha256.Sum256(key)
	return NodeId(hex.EncodeToString(hash[:]))
}

// ParsePublicKey reads a key as FormatPublicKey writes it.
func ParsePublicKey(text string) (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid public key %q", text)
	}
	return key, nil
}

func FormatPublicKey(key ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(key)
}
