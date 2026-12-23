package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	if defaults.Self.Name != "ada" || len(defaults.Fleet) != 2 || defaults.KeyFile != "/run/key" || defaults.Listen != DefaultListen || defaults.HeartbeatInterval != DefaultHeartbeatInterval {
		t.Errorf("Load = %+v", defaults)
	}

	changed, err := Load(write(t, "node = \"ada\"\nkey_file = \"/run/key\"\nlisten = \"127.0.0.1:1\"\nheartbeat_interval = \"5s\"\n"+nodes))
	if err != nil || changed.Listen != "127.0.0.1:1" || changed.HeartbeatInterval != 5*time.Second {
		t.Errorf("Load = %+v, %v", changed, err)
	}
}

func TestLoadReportsEveryMistake(t *testing.T) {
	broken := write(t, `
node = "ada"
heartbeat_interval = "1ms"
hearbeat = "5s"

[[nodes]]
name = "-ada"
address = "ada"
public_key = "ada"
`)
	_, err := Load(broken)
	if err == nil {
		t.Fatal("Load gave no error")
	}
	for _, want := range []string{"hearbeat", "key_file", "at least 1s", `host name "-ada"`, "public key", "missing port"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error leaves %q out:\n%v", want, err)
		}
	}

	for name, path := range map[string]string{
		"missing file":     filepath.Join(t.TempDir(), "missing"),
		"node not in list": write(t, "node = \"capitu\"\nkey_file = \"/run/key\"\n"+nodes),
		"repeated nodes":   write(t, "node = \"ada\"\nkey_file = \"/run/key\"\n"+nodes+nodes),
	} {
		if _, err := Load(path); err == nil {
			t.Errorf("%s: Load gave no error", name)
		}
	}
}
