package systems

import (
	"context"
	"errors"
	"slices"
	"testing"

	"ranka/internal/domain/nix"
)

type fakeFlakes struct {
	nix.FlakeService
	hosts    []nix.Host
	hostsErr error
	broken   nix.Host
}

func (f fakeFlakes) Hosts(context.Context, nix.Flake, string) ([]nix.Host, error) {
	return f.hosts, f.hostsErr
}

func (f fakeFlakes) BuildSystems(_ context.Context, _ nix.Flake, _ string, hosts []nix.Host) ([]nix.StorePath, error) {
	var paths []nix.StorePath
	for _, host := range hosts {
		if host == f.broken {
			return nil, errors.New("broken")
		}
		paths = append(paths, nix.StorePath("system-"+host))
	}
	return paths, nil
}

func TestBuild(t *testing.T) {
	tests := []struct {
		name   string
		flakes fakeFlakes
		want   []System
		fails  bool
	}{
		{name: "every host", flakes: fakeFlakes{hosts: []nix.Host{"ada", "machado"}}, want: []System{{"ada", "system-ada"}, {"machado", "system-machado"}}},
		{name: "no hosts", fails: true},
		{name: "hosts unknown", flakes: fakeFlakes{hostsErr: errors.New("no flake")}, fails: true},
		{name: "one host fails", flakes: fakeFlakes{hosts: []nix.Host{"ada", "machado"}, broken: "machado"}, fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := Build(t.Context(), test.flakes, ".", "")

			if (err != nil) != test.fails || !slices.Equal(got, test.want) {
				t.Errorf("Build = %v, %v, want %v, failure %v", got, err, test.want, test.fails)
			}
		})
	}
}
