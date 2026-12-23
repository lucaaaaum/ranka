package nix

import (
	"fmt"
	"regexp"
)

var hostPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9_-]*[A-Za-z0-9])?)*$`)

// Host is the name of a host in nixosConfigurations.
type Host string

// ParseHost accepts only host names, since a host ends up in Nix expressions
// and SSH addresses, where anything else could change their meaning.
func ParseHost(name string) (Host, error) {
	if !hostPattern.MatchString(name) {
		return "", fmt.Errorf("invalid host name %q", name)
	}
	return Host(name), nil
}
