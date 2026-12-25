package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func keygen(t *testing.T, path string) string {
	t.Helper()
	var public strings.Builder
	if err := run(t.Context(), []string{"keygen", path}, &public, io.Discard, fakeNix); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(public.String())
}

func writeConfig(t *testing.T, keyFile, publicKey, listen string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "ranka.toml")
	content := fmt.Sprintf("node = \"ada\"\nflake = \"git+file:///fleet\"\nstate_dir = %q\nsocket = %q\nstatus_socket = %q\nkey_file = %q\nlisten = %q\n[[nodes]]\nname = \"ada\"\naddress = \"127.0.0.1:1\"\npublic_key = %q\nroles = [\"builder\"]\n", filepath.Join(dir, "state"), filepath.Join(dir, "socket"), filepath.Join(dir, "status"), keyFile, listen, publicKey)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNodeRunsUntilItsContextEnds(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	path := writeConfig(t, key, keygen(t, key), "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	if err := run(ctx, []string{"node", "--config", path}, io.Discard, io.Discard, fakeNix); err != nil {
		t.Errorf("node = %v, want nil", err)
	}
	if ctx.Err() == nil {
		t.Error("the node stopped before its context")
	}
}

func TestNodeRefusesToStart(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	key, other := filepath.Join(t.TempDir(), "key"), filepath.Join(t.TempDir(), "other")
	public, otherPublic := keygen(t, key), keygen(t, other)

	for name, path := range map[string]string{
		"no configuration": filepath.Join(t.TempDir(), "missing"),
		"no key":           writeConfig(t, "/missing/key", public, "127.0.0.1:0"),
		"another key":      writeConfig(t, key, otherPublic, "127.0.0.1:0"),
		"address taken":    writeConfig(t, key, public, taken.Addr().String()),
	} {
		if err := run(t.Context(), []string{"node", "--config", path}, io.Discard, io.Discard, fakeNix); err == nil {
			t.Errorf("%s: the node started", name)
		}
	}

	for _, blocked := range []string{"state", "socket", "status"} {
		path := writeConfig(t, key, public, "127.0.0.1:0")
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), blocked), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := run(t.Context(), []string{"node", "--config", path}, io.Discard, io.Discard, fakeNix); err == nil {
			t.Errorf("the node started with a file in place of its %s", blocked)
		}
	}
}

func TestKeygenKeepsAnExistingFile(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key")
	keygen(t, key)

	if err := run(t.Context(), []string{"keygen", key}, io.Discard, io.Discard, fakeNix); err == nil {
		t.Error("keygen replaced a key")
	}
}
