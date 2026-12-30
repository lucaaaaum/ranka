package fleet

import (
	"crypto/ed25519"
	"slices"
	"strings"
	"testing"
)

func key(seed string) ed25519.PublicKey {
	return ed25519.NewKeyFromSeed([]byte(strings.Repeat(seed, ed25519.SeedSize))).Public().(ed25519.PublicKey)
}

func TestNewFleet(t *testing.T) {
	ada := Node{Name: "ada", PublicKey: key("a"), Roles: []Role{Builder}}
	tests := []struct {
		name  string
		other Node
		fails bool
	}{
		{name: "distinct", other: Node{Name: "machado", PublicKey: key("m")}},
		{name: "same name", other: Node{Name: "ada", PublicKey: key("m")}, fails: true},
		{name: "same key", other: Node{Name: "machado", PublicKey: key("a")}, fails: true},
		{name: "two builders", other: Node{Name: "machado", PublicKey: key("m"), Roles: []Role{Builder}}, fails: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewFleet([]Node{ada, test.other}); (err != nil) != test.fails {
				t.Errorf("NewFleet = %v, want failure %v", err, test.fails)
			}
		})
	}
}

func TestFleetLookups(t *testing.T) {
	ada, machado := Node{Name: "ada", PublicKey: key("a")}, Node{Name: "machado", PublicKey: key("m"), Roles: []Role{Builder}}
	members := Fleet{ada, machado}

	if got, ok := members.Named("machado"); !ok || got.Id() != machado.Id() {
		t.Errorf("Named(machado) = %v, %v", got, ok)
	}
	if _, ok := members.Named("capitu"); ok {
		t.Error("Named found a node that is not in the fleet")
	}
	if got, ok := members.Builder(); !ok || got.Name != "machado" {
		t.Errorf("Builder = %v, %v", got, ok)
	}
	if _, ok := (Fleet{ada}).Builder(); ok {
		t.Error("Builder found one in a fleet without it")
	}
	if got := members.Except(ada.Id()); len(got) != 1 || got[0].Name != "machado" {
		t.Errorf("Except(ada) = %v", got)
	}
}

func TestParsePublicKey(t *testing.T) {
	want := key("a")
	if got, err := ParsePublicKey(FormatPublicKey(want)); err != nil || !got.Equal(want) {
		t.Errorf("ParsePublicKey = %v, %v", got, err)
	}
	for _, text := range []string{"", "ada", "YWRh"} {
		if _, err := ParsePublicKey(text); err == nil {
			t.Errorf("ParsePublicKey(%q) gave no error", text)
		}
	}
}

func TestSuppliers(t *testing.T) {
	ada := Node{Name: "ada", PublicKey: key("a"), Roles: []Role{Depot}}
	machado := Node{Name: "machado", PublicKey: key("m"), Roles: []Role{Builder, Depot}}
	grace := Node{Name: "grace", PublicKey: key("g")}
	capitu := Node{Name: "capitu", PublicKey: key("c"), Roles: []Role{Depot}}
	members := Fleet{ada, machado, grace, capitu}
	var names []string
	for _, node := range members.Suppliers() {
		names = append(names, string(node.Name))
	}
	if want := []string{"machado", "ada", "capitu"}; !slices.Equal(names, want) {
		t.Errorf("Suppliers = %q, want %q", names, want)
	}
	if !members.Supplies(ada.Id()) || members.Supplies(grace.Id()) {
		t.Error("Supplies mistook a node")
	}
	if role, err := ParseRole("depot"); err != nil || role != Depot {
		t.Errorf("ParseRole(depot) = %q, %v", role, err)
	}
}
