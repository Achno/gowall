package video

import (
	"context"
	"os"
	"os/exec"

	"github.com/Achno/gowall/internal/backends/cli"
	"github.com/Achno/gowall/terminal"
	"golang.org/x/term"
)

// Preview plays a single video when mpv and an interactive Kitty-compatible terminal are available.
func Preview(ctx context.Context, path string) error {
	if !terminal.SupportsKittyGraphics() || !term.IsTerminal(int(os.Stdout.Fd())) {
		return nil
	}
	mpv, err := exec.LookPath("mpv")
	if err != nil {
		return nil
	}
	fd := int(os.Stdin.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return nil
	}
	defer term.Restore(fd, state)

	// mpv before 0.42.0 leaves its final Kitty command unterminated.
	// https://github.com/mpv-player/mpv/issues/17311
	// Finish it, leave the alternate screen, disable mouse tracking and restore the cursor and keypad.
	// TODO: Remove this workaround once all supported OSes and distros ship mpv 0.42.0 or newer as stable.
	defer os.Stdout.WriteString("\x1b\\\x1b[?1049l\x1b[?1003l\x1b[?25h\x1b>")

	cmd := cli.New(mpv).Args("--profile=sw-fast", "--vo=kitty")
	if terminal.IsKittyTerminalRunning() && os.Getenv("SSH_CONNECTION") == "" {
		cmd.Args("--vo-kitty-use-shm=yes")
	}
	err = cmd.Args("--really-quiet", "--", path).RunInteractive(ctx)
	if ctx.Err() != nil {
		return nil
	}
	return err
}
