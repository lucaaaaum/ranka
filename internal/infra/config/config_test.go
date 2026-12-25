package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ranka/internal/domain/nix"
)

const nodes = `
[[nodes]]
name = "ada"
address = "ada.example.org:7265"
public_key = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

[[nodes]]
name = "machado"
address = "[::1]:7265"
public_key = "AQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
`

func write(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ranka.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad(t *testing.T) {
	defaults, err := Load(write(t, "node = \"ada\"\nkey_file = \"/run/key\"\n"+nodes))
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Self.Name != "ada" || len(defaults.Fleet) != 2 || defaults.KeyFile != "/run/key" || defaults.Listen != DefaultListen || defaults.HeartbeatInterval != DefaultHeartbeatInterval || defaults.StateDir != DefaultStateDir || defaults.Socket != DefaultSocket || defaults.StatusSocket != DefaultStatusSocket || defaults.StatusGroup != "" || !defaults.PushLock {
		t.Errorf("Load = %+v", defaults)
	}

	changed, err := Load(write(t, "node = \"ada\"\nkey_file = \"/run/key\"\nlisten = \"127.0.0.1:1\"\nheartbeat_interval = \"5s\"\nflake = \"git+file:///fleet\"\npush_lock = false\nstate_dir = \"/state\"\nsocket = \"/socket\"\nstatus_socket = \"/status\"\nstatus_group = \"wheel\"\n"+nodes+"roles = [\"builder\"]\n"))
	builder, _ := changed.Fleet.Builder()
	if err != nil || changed.Flake != "git+file:///fleet" || changed.PushLock || changed.StateDir != "/state" || changed.Socket != "/socket" || changed.StatusSocket != "/status" || changed.StatusGroup != "wheel" || builder.Name != "machado" || changed.Listen != "127.0.0.1:1" || changed.HeartbeatInterval != 5*time.Second {
		t.Errorf("Load = %+v, %v", changed, err)
	}
}

func TestLoadReportsEveryMistake(t *testing.T) {
	broken := write(t, `
node = "ada"
heartbeat_interval = "1ms"
hearbeat = "5s"
flake = "--impure"

[[nodes]]
name = "-ada"
address = "ada"
public_key = "ada"
roles = ["emperor"]
`)
	_, err := Load(broken)
	if err == nil {
		t.Fatal("Load gave no error")
	}
	for _, want := range []string{"hearbeat", "key_file", "at least 1s", `host name "-ada"`, "public key", "missing port", "--impure", "emperor"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error leaves %q out:\n%v", want, err)
		}
	}

	for name, path := range map[string]string{
		"missing file":      filepath.Join(t.TempDir(), "missing"),
		"node not in list":  write(t, "node = \"capitu\"\nkey_file = \"/run/key\"\n"+nodes),
		"no flake to build": write(t, "node = \"machado\"\nkey_file = \"/run/key\"\n"+nodes+"roles = [\"builder\"]\n"),
		"no repository":     write(t, "node = \"machado\"\nkey_file = \"/run/key\"\nflake = \"/fleet\"\n"+nodes+"roles = [\"builder\"]\n"),
		"repeated nodes":    write(t, "node = \"ada\"\nkey_file = \"/run/key\"\n"+nodes+nodes),
	} {
		if _, err := Load(path); err == nil {
			t.Errorf("%s: Load gave no error", name)
		}
	}
}

func TestRepository(t *testing.T) {
	const github = "flake = \"github:machado/fleet/main\"\n"
	for settings, want := range map[string]nix.Repository{
		"":                     {},
		"flake = \"/fleet\"\n": {},
		github:                 {URL: "git@github.com:machado/fleet.git", Branch: "main"},
		github + "repository = \"ssh://machado\"\n": {URL: "ssh://machado", Branch: "main"},
	} {
		got, err := Load(write(t, "node = \"ada\"\nkey_file = \"/run/key\"\n"+settings+nodes))
		if err != nil || got.Repository != want {
			t.Errorf("with %q, the repository is %+v, %v, want %+v", settings, got.Repository, err, want)
		}
	}
}
