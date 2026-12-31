package nodes

import (
	"encoding/json"
	"errors"

	"ranka/internal/domain/fleet"
	"ranka/internal/domain/nix"
)

const kindReport = "report"

// report is what a node tells the others about itself.
type report struct {
	Kind string `json:"kind"`
	// System is the one the node runs, empty when it could not tell.
	System   nix.StorePath  `json:"system,omitempty"`
	Activity fleet.Activity `json:"activity,omitempty"`
	// Failed is the last system the node failed to switch to.
	Failed nix.StorePath `json:"failed,omitempty"`
	// Connected is missing from the reports of the versions that do not tell it.
	Connected []fleet.NodeId `json:"connected"`
	// Latest is what the last update built, which only the builder knows.
	Latest fleet.Systems `json:"latest,omitempty"`
}

func (r report) encode() []byte {
	r.Kind = kindReport
	encoded, err := json.Marshal(r)
	if err != nil {
		panic(err)
	}
	return encoded
}

// parseReport tells whether the message is a report at all.
func parseReport(content []byte) (parsed report, isReport bool, err error) {
	var header struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(content, &header) != nil || header.Kind != kindReport {
		return report{}, false, nil
	}
	if err := json.Unmarshal(content, &parsed); err != nil {
		return report{}, true, err
	}
	for _, path := range []nix.StorePath{parsed.System, parsed.Failed} {
		if path != "" {
			_, pathErr := nix.ParseStorePath(string(path))
			err = errors.Join(err, pathErr)
		}
	}
	_, activityErr := fleet.ParseActivity(string(parsed.Activity))
	return parsed, true, errors.Join(err, activityErr)
}
