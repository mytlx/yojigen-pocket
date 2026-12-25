package providers

import (
	"testing"
)

func TestFilterPortItems(t *testing.T) {
	entries := []portEntry{
		{Port: 3000, Addr: "127.0.0.1:3000", PID: 1234, Process: "node.exe"},
		{Port: 8080, Addr: "0.0.0.0:8080", PID: 5678, Process: "go-server"},
		{Port: 33060, Addr: "127.0.0.1:33060", PID: 9012, Process: "mysqld"},
	}

	all := filterPortItems(entries, "")
	if len(all) != 3 {
		t.Fatalf("expected 3 items, got %d", len(all))
	}

	byPort := filterPortItems(entries, "3000")
	if len(byPort) != 1 || byPort[0].ID != "ports:3000-1234" {
		t.Fatalf("expected exact port match 3000, got %+v", byPort)
	}

	byProc := filterPortItems(entries, "mysql")
	if len(byProc) != 1 || byProc[0].ID != "ports:33060-9012" {
		t.Fatalf("expected process match mysql, got %+v", byProc)
	}

	byPID := filterPortItems(entries, "5678")
	if len(byPID) != 1 || byPID[0].ID != "ports:8080-5678" {
		t.Fatalf("expected PID match 5678, got %+v", byPID)
	}
}
