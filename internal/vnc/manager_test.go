package vnc

import (
	"net"
	"testing"

	"github.com/JeffResc/DisplayLoop/internal/db"
)

// A foreign service on basePort+screenID must not be proxied to: EnsureRunning
// has to refuse rather than start x11vnc (which could not bind the taken port)
// and let the proxy relay to that service.
func TestEnsureRunningRefusesTakenPort(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port

	const screenID = 7
	m := New(port - screenID) // basePort so that basePort+screenID == port
	if _, err := m.EnsureRunning(db.Screen{ID: screenID}); err == nil {
		t.Fatalf("EnsureRunning returned no error for a port already in use")
	}
	if _, ok := m.procs[screenID]; ok {
		t.Errorf("x11vnc was recorded for screen %d despite the busy port", screenID)
	}
}

// portTaken reports a free port as free and a bound port as taken.
func TestPortTaken(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	if !portTaken(port) {
		t.Errorf("portTaken(%d) = false while a listener holds it", port)
	}
	l.Close()
	if portTaken(port) {
		t.Errorf("portTaken(%d) = true after the listener closed", port)
	}
}
