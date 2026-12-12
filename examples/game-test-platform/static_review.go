package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Static checks are deterministic and do not invoke a model. The paths come
// from Git and each source is passed as a separate argument or stdin.
func staticReview(ctx context.Context, output string) (result, error) {
	name := "static"
	logPath := filepath.Join(output, "static.log")
	log, err := os.Create(logPath)
	if err != nil {
		return result{}, err
	}
	defer log.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	run := func(input io.Reader, name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdin = input
		cmd.Stdout = log
		cmd.Stderr = log
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s %v: %w", name, args, err)
		}
		return nil
	}
	format := exec.CommandContext(ctx, "gofmt", "-l", "examples/game-test-platform")
	var unformatted bytes.Buffer
	format.Stdout = &unformatted
	format.Stderr = log
	if err := format.Run(); err != nil {
		fmt.Fprintln(log, err)
		return result{name, "failed", logPath}, nil
	}
	if unformatted.Len() > 0 {
		fmt.Fprintln(log, "Unformatted Go files:", unformatted.String())
		return result{name, "failed", logPath}, nil
	}
	if err := run(nil, "go", "vet", "./examples/game-test-platform"); err != nil {
		fmt.Fprintln(log, err)
		return result{name, "failed", logPath}, nil
	}
	args := append([]string{"ls-files", "-z", "--"}, mainFlowPaths...)
	cmd := exec.CommandContext(ctx, "git", args...)
	files, err := cmd.Output()
	if err != nil {
		return result{}, err
	}
	count := 0
	for _, file := range strings.Split(string(files), "\x00") {
		ext := filepath.Ext(file)
		if ext != ".js" && ext != ".mjs" && ext != ".cjs" {
			continue
		}
		if ext == ".js" {
			f, err := os.Open(file)
			if err != nil {
				return result{}, err
			}
			checkErr := run(f, "node", "--input-type=module", "--check")
			closeErr := f.Close()
			if err = errors.Join(checkErr, closeErr); err != nil {
				fmt.Fprintf(log, "%s: %v\n", file, err)
				return result{name, "failed", logPath}, nil
			}
		} else if err := run(nil, "node", "--check", file); err != nil {
			fmt.Fprintln(log, err)
			return result{name, "failed", logPath}, nil
		}
		count++
	}
	if count == 0 {
		fmt.Fprintln(log, "No JavaScript source files found")
		return result{name, "failed", logPath}, nil
	}
	fmt.Fprintf(log, "Test-platform Go formatting and go vet, and syntax of %d main-flow JavaScript files passed.\n", count)
	return result{name, "passed", logPath}, nil
}
