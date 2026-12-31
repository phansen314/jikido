// Package program runs other programs: never through a shell, and never for
// longer than a time limit.
package program

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/phansen314/jikido/internal/fault"
)

type Command struct {
	Name      string // found on ExtraPath, then on Env's PATH, unless it's a path
	Args      []string
	Env       []string
	ExtraPath []string // also put before PATH for the program itself
	Timeout   time.Duration
}

type Output struct {
	Stdout []byte
	Stderr []byte
	Exit   int // -1 when a signal ended it
}

// Run runs c to its end. A program that ran and failed isn't an error here:
// its Output says how it exited.
func Run(c Command) (Output, error) {
	env := withPath(c.Env, c.ExtraPath)
	path, ok := find(c.Name, env)
	if !ok {
		return Output{}, fault.New("program-missing", fault.Details{"program": c.Name}, "can't find the program %s", c.Name)
	}

	ctx, cancel := context.WithTimeout(context.Background(), c.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, c.Args...)
	cmd.Env = env
	// Give up on output held open by something the program started.
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	if ctx.Err() != nil {
		return Output{}, fault.New("timeout", fault.Details{"program": c.Name},
			"%s didn't finish within %v, so jikido stopped it: the outcome is unknown", c.Name, c.Timeout)
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return Output{}, fault.New("program-failed", fault.Details{"program": c.Name}, "can't run %s: %v", c.Name, err)
	}
	return Output{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), Exit: cmd.ProcessState.ExitCode()}, nil
}

// withPath is env with the extra directories before its PATH.
func withPath(env, extra []string) []string {
	if len(extra) == 0 {
		return env
	}
	path := strings.Join(extra, ":")
	var out []string
	for _, v := range env {
		if old, ok := strings.CutPrefix(v, "PATH="); ok {
			if old != "" {
				path += ":" + old
			}
			continue
		}
		out = append(out, v)
	}
	return append(out, "PATH="+path)
}

func find(name string, env []string) (string, bool) {
	if strings.Contains(name, "/") {
		return name, runnable(name)
	}
	for _, v := range env {
		path, ok := strings.CutPrefix(v, "PATH=")
		if !ok {
			continue
		}
		for _, dir := range filepath.SplitList(path) {
			if file := filepath.Join(dir, name); filepath.IsAbs(dir) && runnable(file) {
				return file, true
			}
		}
	}
	return "", false
}

func runnable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0
}
