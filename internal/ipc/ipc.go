// Package ipc connects Moshpit clients to the local server for a data directory.
package ipc

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"moshpit/internal/session"
)

func dataPath() (string, error) {
	dir := os.Getenv("PIT_DATA_DIR")
	if dir == "" {
		config, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("locate application-data directory: %w", err)
		}
		dir = filepath.Join(config, "pit")
	}
	return filepath.Abs(dir)
}

func DataDir() (string, error) {
	dir, err := dataPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create data directory: %w", err)
	}
	return filepath.EvalSymlinks(dir)
}

// A Unix socket path must fit in 104 bytes on macOS. Use the directory's
// identity, not its spelling, so long paths and symlink aliases work alike.
func socketPath(dir string) (string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a data directory: %s", dir)
	}
	id := info.Sys().(*syscall.Stat_t)
	uid := os.Geteuid()
	root := fmt.Sprintf("/tmp/pit-%d", uid)
	if err := os.Mkdir(root, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	private, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !private.IsDir() || private.Mode().Perm() != 0o700 || int(private.Sys().(*syscall.Stat_t).Uid) != uid {
		return "", fmt.Errorf("%s must be a private directory owned by user %d (mode 0700)", root, uid)
	}
	return filepath.Join(root, fmt.Sprintf("%x-%x.sock", id.Dev, id.Ino)), nil
}

type listener struct {
	net.Listener
	lock *os.File
}

func (l *listener) Close() error {
	// UnixListener unlinks its socket on Close, before the next server can bind.
	err := l.Listener.Close()
	return errors.Join(err, l.lock.Close())
}

// Listen takes the lifetime lock before recovering a socket left by a crash.
func Listen(dir string) (net.Listener, error) {
	lock, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("a Moshpit server is already running for %s", dir)
		}
		return nil, fmt.Errorf("lock %s: %w", dir, err)
	}
	ln, err := bind(dir)
	if err != nil {
		lock.Close()
		return nil, err
	}
	return &listener{ln, lock}, nil
}

func bind(dir string) (net.Listener, error) {
	path, err := socketPath(dir)
	if err != nil {
		return nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("refusing to replace non-socket %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

const attachRequired = "attach with an absolute project path first"

// Open starts or reuses the server and waits for its event loop to respond.
// Older servers can confirm they're running but don't report a PID or counts.
func Open(dir string) (session.ServerInfo, error) {
	conn, err := Connect(dir)
	if err != nil {
		return session.ServerInfo{}, err
	}
	defer conn.Close()
	return inspect(conn)
}

func inspect(conn net.Conn) (session.ServerInfo, error) {
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return session.ServerInfo{}, err
	}
	if err := json.NewEncoder(conn).Encode(session.Command{Kind: session.Inspect}); err != nil {
		return session.ServerInfo{}, err
	}
	var e session.Event
	if err := json.NewDecoder(conn).Decode(&e); err != nil {
		return session.ServerInfo{}, fmt.Errorf("read server information: %w", err)
	}
	if e.Kind == session.Failure {
		if e.Notice == attachRequired {
			return session.ServerInfo{}, nil
		}
		return session.ServerInfo{}, errors.New(e.Notice)
	}
	if e.Kind != session.Inspect || e.Server == nil {
		return session.ServerInfo{}, fmt.Errorf("unexpected server response %q", e.Kind)
	}
	return *e.Server, nil
}

// dialExisting never launches a server. A missing data directory or stale
// socket is normal for the installer and for an explicit close.
func dialExisting(dir string) (net.Conn, error) {
	path, err := socketPath(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout("unix", path, 5*time.Second)
	if offline(err) {
		return nil, nil
	}
	return conn, err
}

// Stop asks only the server for this data directory to shut down. Stopped
// arrives after the server has checkpointed its state and released its lock.
func Stop(dir string) error {
	conn, err := dialExisting(dir)
	if err != nil || conn == nil {
		return err
	}
	defer conn.Close()
	return stop(conn, false)
}

var errBusy = errors.New("server is busy")

func stop(conn net.Conn, ifIdle bool) error {
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	out := json.NewEncoder(conn)
	quit := session.Command{Kind: session.QuitAll, IfIdle: ifIdle}
	if err := out.Encode(quit); err != nil {
		return err
	}
	in := json.NewDecoder(conn)
	attached := false
	for {
		var event struct{ Kind, Notice string }
		if err := in.Decode(&event); err != nil {
			return err
		}
		switch event.Kind {
		case session.Stopped:
			return nil
		case session.Busy:
			return errBusy
		case session.Failure:
			// Servers built before --restart-server require a UI handshake.
			if ifIdle || attached || event.Notice != attachRequired {
				return errors.New(event.Notice)
			}
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			if err := out.Encode(session.Command{Kind: session.Attach, Path: cwd}); err != nil {
				return err
			}
			attached = true
			if err := out.Encode(quit); err != nil {
				return err
			}
		}
	}
}

// Connect starts a detached server only when the endpoint is absent or stale.
func Connect(dir string) (net.Conn, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	path, err := socketPath(dir)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(5 * time.Second)
	conn, err := net.DialTimeout("unix", path, time.Until(deadline))
	if !offline(err) {
		return conn, err
	}

	// Serialize launches separately from the server's lifetime lock. Always
	// dial again after winning, in case another client just started a server.
	gate, err := os.OpenFile(filepath.Join(dir, "pit.start.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	defer gate.Close()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var exited <-chan error
	for {
		launch := false
		if exited == nil {
			err := syscall.Flock(int(gate.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			if err != nil && !errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, fmt.Errorf("lock server startup: %w", err)
			}
			launch = err == nil
		}
		conn, err := net.DialTimeout("unix", path, time.Until(deadline))
		if !offline(err) {
			return conn, err
		}
		if !time.Now().Before(deadline) {
			return nil, fmt.Errorf("timed out starting Moshpit server: %w", err)
		}
		if launch {
			exited, err = start(dir, "serve")
			if err != nil {
				return nil, err
			}
		}
		select {
		case err := <-exited:
			return nil, fmt.Errorf("pit serve exited during startup (%v); run pit serve in the foreground for details", err)
		case <-tick.C:
		}
	}
}

func offline(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

func start(dir string, args ...string) (<-chan error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "PIT_DATA_DIR="+dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start Moshpit %s: %w", args[0], err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return exited, nil
}
