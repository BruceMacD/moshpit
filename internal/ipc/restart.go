package ipc

import (
	"errors"
	"strconv"
	"time"
)

// RestartIfRunning is called by the newly installed binary. Leave a fresh
// install or a stopped server alone, even if a stale socket is still present.
func RestartIfRunning(waitPID int) error {
	dir, err := dataPath()
	if err != nil {
		return err
	}
	conn, err := dialExisting(dir)
	if err != nil || conn == nil {
		return err
	}
	defer conn.Close()
	for {
		// v0.0.1 understands Inspect but ignores the IfIdle field on QuitAll.
		// Keep using the same socket so a different server cannot be stopped.
		info, err := inspect(conn)
		if err != nil {
			return err
		}
		if info.PID == 0 {
			return errors.New("server does not support inspection")
		}
		if waitPID != 0 && waitPID != info.PID {
			return nil
		}
		if info.ActiveAgents == 0 {
			switch err := stop(conn, true); err {
			case nil:
				_, err = Open(dir)
				return err
			case errBusy:
				// Work arrived after inspection or is waiting in a queue.
			default:
				return err
			}
		}
		if waitPID == 0 {
			// Return the terminal immediately. Only wait for this instance;
			// a manual close or restart supersedes the pending update.
			_, err := start(dir, "--restart-if-running", strconv.Itoa(info.PID))
			return err
		}
		time.Sleep(time.Second)
	}
}
