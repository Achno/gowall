// Package cli runs external tools with ordered arguments and optional streamed output.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

type Command struct {
	name   string
	args   []string
	stdin  io.Reader
	onLine func(string)
}

func New(name string) *Command {
	return &Command{name: name}
}

// Args appends arguments in order, including repeated flags for different inputs.
func (c *Command) Args(args ...string) *Command {
	c.args = append(c.args, args...)
	return c
}

func (c *Command) Stdin(r io.Reader) *Command {
	c.stdin = r
	return c
}

// OnStdout receives each line of stdout as the command runs.
func (c *Command) OnStdout(fn func(string)) *Command {
	c.onLine = fn
	return c
}

func (c *Command) Run(ctx context.Context) error {
	return c.run(ctx, nil)
}

// RunInteractive gives the child the terminal and time to clean up on cancellation.
func (c *Command) RunInteractive(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, c.name, c.args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// Ctrl+C already sends SIGINT to the entire foreground process group.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}

func (c *Command) Output(ctx context.Context) ([]byte, error) {
	var out bytes.Buffer
	err := c.run(ctx, &out)
	return out.Bytes(), err
}

func (c *Command) run(ctx context.Context, stdout io.Writer) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, c.name, c.args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = c.stdin, stdout, &stderr

	var err error
	if c.onLine == nil {
		err = cmd.Run()
	} else {
		err = c.stream(cmd)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil && stderr.Len() > 0 {
		return fmt.Errorf("%s: %w: %s", c.name, err, strings.TrimSpace(stderr.String()))
	}
	return err
}

func (c *Command) stream(cmd *exec.Cmd) error {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	scanner := bufio.NewScanner(out)
	for scanner.Scan() {
		c.onLine(scanner.Text())
	}
	out.Close()
	if err := cmd.Wait(); err != nil {
		return err
	}
	return scanner.Err()
}
