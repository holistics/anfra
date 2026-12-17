package port

import (
	"net"
	"testing"
)

// A taken address is told apart from other failures on every OS: serve moves
// aside only for it.
func TestInUse(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	_, err = net.Listen("tcp", taken.Addr().String())
	if !InUse(err) {
		t.Errorf("InUse(%v) = false, want true", err)
	}
	if _, err := net.Listen("tcp", "127.0.0.1:99999"); InUse(err) {
		t.Errorf("InUse(%v) = true, want false", err)
	}
}
