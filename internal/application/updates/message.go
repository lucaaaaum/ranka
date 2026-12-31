package updates

import (
	"encoding/json"
	"errors"
	"fmt"

	"ranka/internal/domain/nix"
)

type kind string

const (
	// kindUpdate asks the builder to update the fleet.
	kindUpdate kind = "update"
	// kindPublish asks the builder to send the fleet what is in the repository.
	kindPublish kind = "publish"
	// kindActivate tells a node to switch to a system it already has.
	kindActivate kind = "activate"
	// kindKeep tells a depot to keep the system of another host.
	kindKeep kind = "keep"
	// kindUndelivered tells a node that its system could not be added to its
	// store.
	kindUndelivered kind = "undelivered"
)

type message struct {
	Kind   kind          `json:"kind"`
	System nix.StorePath `json:"system,omitempty"`
	Host   nix.Host      `json:"host,omitempty"`
}

func (m message) encode() []byte {
	encoded, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return encoded
}

func parseMessage(content []byte) (message, error) {
	var parsed message
	if err := json.Unmarshal(content, &parsed); err != nil {
		return message{}, fmt.Errorf("failed to read the message: %w", err)
	}
	switch parsed.Kind {
	case kindUpdate, kindPublish:
		return parsed, nil
	case kindActivate, kindUndelivered:
		_, err := nix.ParseStorePath(string(parsed.System))
		return parsed, err
	case kindKeep:
		_, pathErr := nix.ParseStorePath(string(parsed.System))
		_, hostErr := nix.ParseHost(string(parsed.Host))
		return parsed, errors.Join(pathErr, hostErr)
	default:
		return message{}, fmt.Errorf("unknown kind of message %q", parsed.Kind)
	}
}
