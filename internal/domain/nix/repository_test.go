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

func TestFlakeAt(t *testing.T) {
	for flake, want := range map[Flake]Flake{
		"github:machado/fleet":                         "github:machado/fleet/abc",
		"github:machado/fleet/feature/casmurro":        "github:machado/fleet/abc",
		"github:machado/fleet?dir=nixos&ref=stable":    "github:machado/fleet/abc?dir=nixos",
		"git+ssh://git@example.org/fleet.git?ref=main": "git+ssh://git@example.org/fleet.git?ref=main&rev=abc",
		"git+file:///srv/fleet.git":                    "git+file:///srv/fleet.git?rev=abc",
		"/etc/nixos":                                   "",
	} {
		if got, err := flake.At("abc"); got != want || (err != nil) != (want == "") {
			t.Errorf("%s at a commit is %s, %v, want %s", flake, got, err, want)
		}
	}
}
