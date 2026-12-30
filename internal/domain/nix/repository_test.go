package nix

import (
	"strings"
	"testing"
)

func TestFlakeRepository(t *testing.T) {
	const github = "git@github.com:machado/fleet.git"
	for flake, want := range map[Flake]Repository{
		"github:machado/fleet":                                   {URL: github},
		"github:machado/fleet/feature/casmurro":                  {URL: github, Branch: "feature/casmurro"},
		"github:machado/fleet?dir=nixos&ref=stable":              {URL: github, Branch: "stable", Dir: "nixos"},
		"git+ssh://git@example.org/fleet.git?ref=main":           {URL: "ssh://git@example.org/fleet.git", Branch: "main"},
		"git+https://example.org/fleet?dir=nixos":                {URL: "https://example.org/fleet", Dir: "nixos"},
		"git+file:///srv/fleet.git":                              {URL: "file:///srv/fleet.git"},
		"/etc/nixos":                                             {},
		"path:/etc/nixos":                                        {},
		"github:machado":                                         {},
		"%":                                                      {},
		"git+ssh://example.org/fleet?rev=1":                      {},
		Flake("github:machado/fleet/" + strings.Repeat("a", 40)): {},
	} {
		if got, found := flake.Repository(); got != want || found != (want.URL != "") {
			t.Errorf("the repository of %s is %+v, %v, want %+v", flake, got, found, want)
		}
	}
}
