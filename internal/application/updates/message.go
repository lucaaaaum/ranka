package updates

import (
	"encoding/json"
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
)

type message struct {
	Kind   kind          `json:"kind"`
	System nix.StorePath `json:"system,omitempty"`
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
	case kindActivate:
		_, err := nix.ParseStorePath(string(parsed.System))
		return parsed, err
	default:
		return message{}, fmt.Errorf("unknown kind of message %q", parsed.Kind)
	}
}
