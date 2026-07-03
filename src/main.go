// This file is responsible for process lifecycle. It is the interface, entry and exit point of this application.
// It must have a minimal and abstract  interface so that it can be used with minimal support code.
// Imagine this file is like a class with a constructor and a destructor that uses open/close principals.
// It should have one function to open it, one function to do it's work, and one function to close it.
// You MUST make sure that absolutely no code that is relates to the responsibilities of this file are misplaced outside of this file.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
)

var version = Version

func main() {
	Flags.Register(flag.CommandLine)
	flag.Parse()

	if daemon.Dispatch() {
		return
	}

	// Load defaults from the command binary if it supports --get-stream2cmd-config.
	if err := Flags.Init(Flags.Command.Value().(string), flag.CommandLine); err != nil {
		fmt.Fprintf(os.Stderr, "stream2cmd: %v\n", err)
		os.Exit(1)
	}

	daemon.Daemonise()

	defer daemon.PidFile(Flags.FIFOPath.Value().(string))()

	ctx, cancel := daemon.SignalContext()
	defer cancel()

	var debugWriter io.Writer
	if Flags.Debug.Value().(bool) {
		debugWriter = os.Stdout
	}

	for {
		if err := bridge.Open(ctx, debugWriter); err != nil {
			// Context cancellation or deadline expiry is the clean shutdown.
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				fmt.Fprintln(os.Stderr, "stream2cmd: shutting down")
				return
			}
			fmt.Fprintf(os.Stderr, "stream2cmd: %v\n", err)
			// TODO: NEVER use Sleep and assume. ALWAYS use events or at least polling
			time.Sleep(time.Second)

			continue
		}

		err := bridge.Run()
		bridge.Close()

		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
				fmt.Fprintln(os.Stderr, "stream2cmd: shutting down")
				return
			}
			fmt.Fprintf(os.Stderr, "stream2cmd: %v\n", err)
			time.Sleep(time.Second)
		}

		if ctx.Err() != nil {
			fmt.Fprintln(os.Stderr, "stream2cmd: shutting down")
			return
		}
	}
}
