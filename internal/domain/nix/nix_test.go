package nix

import (
	"strings"
	"testing"
)

func TestParseFlake(t *testing.T) {
	check(t, ParseFlake, map[string]bool{
		".": true, "github:machado/fleet": true, "/etc/nixos": true,
		"": false, "--impure": false, ".#ada": false,
	})
}

func TestParseHost(t *testing.T) {
	check(t, ParseHost, map[string]bool{
		"ada": true, "a": true, "ada-lovelace": true, "ada_1": true, "ada.example.org": true,
		"": false, "-oProxyCommand=x": false, "ada-": false, `ada"`: false, "ada lovelace": false, "ada..org": false, "ada\n": false,
	})
}

func TestParseStorePath(t *testing.T) {
	hash := strings.Repeat("a", 32)
	check(t, ParseStorePath, map[string]bool{
		"/nix/store/" + hash + "-nixos-system-ada-26.11": true,
		"":                                       false,
		"/tmp/" + hash + "-system":               false,
		"/nix/store/" + hash:                     false,
		"/nix/store/" + hash[1:] + "-system":     false,
		"/nix/store/" + hash + "-system/bin":     false,
		"/nix/store/" + hash + "-a\n/nix/store/": false,
	})
}

func check[T ~string](t *testing.T, parse func(string) (T, error), valid map[string]bool) {
	t.Helper()
	for input, want := range valid {
		got, err := parse(input)
		if (err == nil) != want {
			t.Errorf("parsing %q failed with %v, want valid %v", input, err, want)
		}
		if want && string(got) != input {
			t.Errorf("parsing %q = %q", input, got)
		}
	}
}
