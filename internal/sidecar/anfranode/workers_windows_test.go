//go:build windows

package anfranode

import (
	"context"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/holistics/anfra/internal/sidecar"
	"github.com/holistics/anfra/internal/sidecar/sidecartest"
)

var ntSuspendProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtSuspendProcess")

// A worker that anfra-node was using when it crashed ends before anfra-node
// starts again. Suspended, it can't see that anfra-node is gone, as one in the
// middle of a compile can't. It needs anfra-node's binary, and is skipped
// without it.
func TestRestartEndsBusyWorkersAgainstRealBinary(t *testing.T) {
	sidecartest.NeedNode(t)
	var spawned sidecartest.Spawned
	node := New(sidecar.Config{Logger: spawned.Logger(), Restart: sidecar.DefaultRestartPolicy}, Config{})
	if err := node.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer node.Close(context.Background())
	first := spawned.PID()

	var workers []windows.Handle
	for deadline := time.Now().Add(20 * time.Second); len(workers) == 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			info, err := node.Client().Info(t.Context())
			t.Fatalf("anfra-node has no worker after 20s: pool %+v, %v", info.Pool, err)
		}
		workers = openWorkers(t, uint32(first)) //nolint:gosec // G115: a pid fits a DWORD
	}
	for _, w := range workers {
		defer windows.CloseHandle(w) //nolint:errcheck // a test
		if status, _, _ := ntSuspendProcess.Call(uintptr(w)); status != 0 {
			t.Fatalf("suspend a worker: NTSTATUS %#x", status)
		}
	}

	spawned.Kill(t)
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := node.Client().Ping(t.Context()); err == nil && spawned.PID() != first {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("anfra-node isn't back 20s after the kill")
		}
	}
	for _, w := range workers {
		if ev, _ := windows.WaitForSingleObject(w, 1000); ev != windows.WAIT_OBJECT_0 {
			t.Error("a worker of the anfra-node that was killed is still running")
			_ = windows.TerminateProcess(w, 1)
		}
	}
}

// openWorkers opens the processes that anfra-node, whose id is parent, started
// from its own program: not the console that Windows starts beside it.
func openWorkers(t *testing.T, parent uint32) []windows.Handle {
	t.Helper()
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snapshot) //nolint:errcheck // a test
	var program string
	children := map[uint32]string{}
	entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err := windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		name := windows.UTF16ToString(entry.ExeFile[:])
		if entry.ProcessID == parent {
			program = name
		}
		if entry.ParentProcessID == parent {
			children[entry.ProcessID] = name
		}
	}
	var workers []windows.Handle
	for pid, name := range children {
		if name != program {
			continue
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_SUSPEND_RESUME|windows.PROCESS_TERMINATE, false, pid)
		if err != nil {
			t.Fatalf("open worker %d: %v", pid, err)
		}
		workers = append(workers, h)
	}
	return workers
}
