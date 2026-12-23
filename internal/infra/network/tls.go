package network

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math/big"
	"slices"
	"strings"

	"ranka/internal/domain/fleet"
)

// protocol changes whenever nodes of two versions could not understand each
// other, so they refuse the connection instead.
const protocol = "ranka/1"

// A stream's protocol tells who wanted it: the node that dials it, or the one
// that asked that node to.
const (
	protocolOpen      = "ranka-open/1"
	protocolRequested = "ranka-requested/1"
)

// certificateOf wraps the key in a certificate only because TLS asks for one:
// nodes trust the keys the fleet declares, and nothing else it says.
func certificateOf(key ed25519.PrivateKey) (tls.Certificate, error) {
	template := &x509.Certificate{SerialNumber: big.NewInt(1)}
	encoded, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{encoded}, PrivateKey: key}, nil
}

// tlsConfig replaces the verification by certificate authorities, which the
// fleet doesn't have, with the keys it declares.
func tlsConfig(certificate tls.Certificate, trusted func(fleet.NodeId) bool, protocols ...string) *tls.Config {
	return &tls.Config{
		MinVersion:         tls.VersionTLS13,
		Certificates:       []tls.Certificate{certificate},
		NextProtos:         protocols,
		ClientAuth:         tls.RequireAnyClientCert,
		InsecureSkipVerify: true,
		VerifyConnection: func(state tls.ConnectionState) error {
			if !slices.Contains(protocols, state.NegotiatedProtocol) {
				return errors.New("the other side does not speak " + strings.Join(protocols, " or "))
			}
			if !trusted(peerId(state)) {
				return errors.New("the other side's key is not the one of a node expected here")
			}
			return nil
		},
	}
}

// peerId gives no node's id for a certificate with another kind of key.
func peerId(state tls.ConnectionState) fleet.NodeId {
	if len(state.PeerCertificates) == 0 {
		return ""
	}
	key, ok := state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok {
		return ""
	}
	return fleet.IdOf(key)
}
