//go:build !windows

package harness

import (
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	procWriterAddressEnv          = "DISPAT_IT_PROC_WRITER_ADDRESS"
	procWriterDirectoryEnv        = "DISPAT_IT_PROC_WRITER_DIRECTORY"
	procWriterLoopbackAddress     = "127.0.0.1:0"
	procWriterNetwork             = "tcp"
	procWriterRoleEnv             = "DISPAT_IT_PROC_WRITER_ROLE"
	procWriterGroupEnv            = "DISPAT_IT_PROC_WRITER_GROUP"
	procWriterLeaderRole          = "leader"
	procWriterDescendantRole      = "writer"
	procWriterInheritedGroup      = "inherited"
	procWriterSeparateGroup       = "separate"
	procWriterTestFlag            = "-test.run=^TestProcKillWaitsForDescendantWriters$"
	procWriterObjectsName         = "objects"
	procWriterFirstObjectName     = "first-object"
	procWriterLateObjectName      = "late-object"
	procWriterObjectContents      = "object"
	procWriterDirectoryMode       = 0o700
	procWriterObjectMode          = 0o600
	procWriterReadyMessage        = "ready"
	procWriterWriteMessage        = "write"
	procWriterWaitLimit           = 5 * time.Second
	procWriterObjectError         = "the killed process group kept writing to its objects directory"
	procWriterResponseErrorFormat = "waiting for descendant writer: %v"
)

func TestProcKillWaitsForDescendantWriters(t *testing.T) {
	switch os.Getenv(procWriterRoleEnv) {
	case procWriterLeaderRole:
		startProcDescendantWriter(t)
	case procWriterDescendantRole:
		runProcDescendantWriter(t, os.Getenv(procWriterAddressEnv))
	default:
		for _, group := range []string{procWriterInheritedGroup, procWriterSeparateGroup} {
			t.Run(group, func(t *testing.T) { checkProcDescendantCleanup(t, group) })
		}
	}
}

func checkProcDescendantCleanup(t *testing.T, group string) {
	t.Helper()
	root := t.TempDir()
	objects := filepath.Join(root, procWriterObjectsName)
	require.NoError(t, os.Mkdir(objects, procWriterDirectoryMode))
	address, err := net.ResolveTCPAddr(procWriterNetwork, procWriterLoopbackAddress)
	require.NoError(t, err)
	listener, err := net.ListenTCP(procWriterNetwork, address)
	require.NoError(t, err)
	defer listener.Close()
	require.NoError(t, listener.SetDeadline(time.Now().Add(procWriterWaitLimit)))

	binary, err := os.Executable()
	require.NoError(t, err)
	repo := &Repo{T: t, Root: root}
	leader := repo.StartCommandBinEnv(binary, []string{
		procWriterRoleEnv + "=" + procWriterLeaderRole,
		procWriterGroupEnv + "=" + group,
		procWriterAddressEnv + "=" + listener.Addr().String(),
		procWriterDirectoryEnv + "=" + objects,
	}, procWriterTestFlag)
	var waited bool
	t.Cleanup(func() {
		if !waited {
			leader.KillForDiagnostic(procWriterWaitLimit)
		}
	})

	connection, err := listener.AcceptTCP()
	require.NoError(t, err)
	defer connection.Close()
	require.NoError(t, connection.SetDeadline(time.Now().Add(procWriterWaitLimit)))
	ready := make([]byte, len(procWriterReadyMessage))
	_, err = io.ReadFull(connection, ready)
	require.NoError(t, err)
	require.Equal(t, procWriterReadyMessage, string(ready))
	require.NoError(t, os.Remove(filepath.Join(objects, procWriterFirstObjectName)))

	waited = true
	result := leader.KillForDiagnostic(procWriterWaitLimit)
	require.Equal(t, signaledChildExitCode, result.Code)

	// Place a surviving writer between RemoveAll's directory walk and rmdir.
	// The EOF acknowledges completion of any requested late write.
	_, err = io.WriteString(connection, procWriterWriteMessage)
	if err == nil {
		_, err = io.Copy(io.Discard, connection)
	}
	require.True(t, err == nil || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET),
		procWriterResponseErrorFormat, err)
	require.NoError(t, os.Remove(objects), procWriterObjectError)
}

func startProcDescendantWriter(t *testing.T) {
	t.Helper()
	binary, err := os.Executable()
	require.NoError(t, err)
	writer := exec.Command(binary, procWriterTestFlag)
	writer.Env = append(os.Environ(), procWriterRoleEnv+"="+procWriterDescendantRole)
	if os.Getenv(procWriterGroupEnv) == procWriterSeparateGroup {
		writer.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	require.NoError(t, writer.Run())
}

func runProcDescendantWriter(t *testing.T, address string) {
	t.Helper()
	connection, err := net.DialTimeout(procWriterNetwork, address, procWriterWaitLimit)
	require.NoError(t, err)
	defer connection.Close()
	require.NoError(t, connection.SetDeadline(time.Now().Add(procWriterWaitLimit)))
	objects := os.Getenv(procWriterDirectoryEnv)
	require.NoError(t, os.WriteFile(filepath.Join(objects, procWriterFirstObjectName), []byte(procWriterObjectContents), procWriterObjectMode))
	_, err = io.WriteString(connection, procWriterReadyMessage)
	require.NoError(t, err)
	request := make([]byte, len(procWriterWriteMessage))
	_, err = io.ReadFull(connection, request)
	if errors.Is(err, io.EOF) {
		return
	}
	require.NoError(t, err)
	require.Equal(t, procWriterWriteMessage, string(request))
	require.NoError(t, os.WriteFile(filepath.Join(objects, procWriterLateObjectName), []byte(procWriterObjectContents), procWriterObjectMode))
}
