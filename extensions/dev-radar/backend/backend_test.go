package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSSHConfig(t *testing.T) {
	cfg := `
# comment
Host *
    ServerAliveInterval 60

Host prod web-1
    HostName 10.0.0.1
    User deploy
    Port 2222

Host staging
    HostName=stage.example.com
`
	hosts := parseSSHConfig(cfg, t.TempDir(), map[string]bool{})
	if len(hosts) != 3 {
		t.Fatalf("expected 3 hosts, got %d: %+v", len(hosts), hosts)
	}
	if hosts[0].Alias != "prod" || hosts[0].User != "deploy" || hosts[0].Port != "2222" {
		t.Fatalf("unexpected first host: %+v", hosts[0])
	}
	if hosts[2].Alias != "staging" || hosts[2].HostName != "stage.example.com" {
		t.Fatalf("unexpected staging host: %+v", hosts[2])
	}
}

func TestScanRepos(t *testing.T) {
	root := t.TempDir()
	r1 := filepath.Join(root, "alpha")
	r2 := filepath.Join(root, "group", "beta")
	nested := filepath.Join(r1, "node_modules", "ignored")
	for _, d := range []string{filepath.Join(r1, ".git"), filepath.Join(r2, ".git"), filepath.Join(nested, ".git")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	repos := scanRepos([]string{root}, true)
	if len(repos) != 2 {
		t.Fatalf("expected 2 repos, got %d: %+v", len(repos), repos)
	}
	if repos[0].Name != "alpha" || repos[1].Name != "beta" {
		t.Fatalf("unexpected repos: %+v", repos)
	}
}
