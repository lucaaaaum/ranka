package fleet

import (
	"testing"

	"ranka/internal/domain/nix"
)

func TestStateOf(t *testing.T) {
	systems := Systems{"ada": "/nix/store/new"}
	tests := []struct {
		name    string
		systems Systems
		running nix.StorePath
		failed  nix.StorePath
		want    UpdateState
	}{
		{"the last system", systems, "/nix/store/new", "", Updated},
		{"another system", systems, "/nix/store/old", "", Outdated},
		{"a failed switch to the last system", systems, "/nix/store/old", "/nix/store/new", Failed},
		{"a failed switch to an older system", systems, "/nix/store/old", "/nix/store/older", Outdated},
		{"a system nobody told", systems, "", "", Unknown},
		{"no update yet", nil, "/nix/store/old", "", Unknown},
	}
	for _, test := range tests {
		if got := test.systems.StateOf("ada", test.running, test.failed); got != test.want {
			t.Errorf("%s: StateOf = %q, want %q", test.name, got, test.want)
		}
	}
}

func TestParseActivity(t *testing.T) {
	for _, activity := range []Activity{Idle, Building, Sending, Receiving, Switching} {
		if got, err := ParseActivity(string(activity)); err != nil || got != activity {
			t.Errorf("ParseActivity(%q) = %q, %v", activity, got, err)
		}
	}
	if _, err := ParseActivity("conquering"); err == nil {
		t.Error("ParseActivity accepted an unknown activity")
	}
}
