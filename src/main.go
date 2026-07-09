// This file is responsible for process lifecycle. It is the interface, entry and exit point of this application.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.

package main

import (
	"os"
)

var version = Version

func main() {

	err := Flags.Init()
	handleBridgeError(err)

	handled, err := Daemon.Dispatch()
	handleBridgeError(err)
	if handled {
		return
	}

	err = Flags.LoadCommand()
	handleBridgeError(err)

	err = Daemon.Daemonise()
	if err == Daemon.ErrDaemonised {
		handleBridgeError(err)

		return
	}
	handleBridgeError(err)

	Log.Out(Levels.Debug, "entering bridge loop")

	for {
		err = Bridge.Open(Daemon.Context)

		if handleBridgeError(err) {
			return
		}

		err = Bridge.Run()
		Bridge.Close()

		if handleBridgeError(err) {
			return
		}
	}
}

// handleBridgeError logs a bridge error. Returns true if the caller
// should return (shutting down cleanly).
func handleBridgeError(err error) bool {
	if err == nil {
		return false
	}

	if err == Bridge.ErrShuttingDown {
		Log.Out(Levels.Notice, "shutting down")
		return true
	}

	Log.Out(Levels.Error, "%v", err)
	os.Exit(1)

	return false
}
