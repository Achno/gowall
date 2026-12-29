package image

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Achno/gowall/config"
	"github.com/Achno/gowall/internal/backends/video"
	"github.com/Achno/gowall/terminal"
	"golang.org/x/term"
)

// Preview chooses a viewer based on the saved file, including after a format conversion.
func Preview(ctx context.Context, path, override string) error {
	ext := strings.ToLower(filepath.Ext(path))
	mode := config.GowallConfig.PreviewMode(ext, override)
	switch mode {
	case "off":
		return nil
	case "system":
		return openSystemViewer(path)
	case "terminal":
		if !term.IsTerminal(int(os.Stdout.Fd())) {
			return nil
		}
	case "auto":
	default:
		return fmt.Errorf("invalid preview mode %q, use auto, terminal, system or off", mode)
	}

	var cmd *exec.Cmd
	switch {
	case config.SupportedVideoExtensions[ext]:
		return video.Preview(ctx, path)
	case config.SupportedAnimatedImageExtensions[ext]:
		if !terminal.IsKittyTerminalRunning() {
			return nil
		}
		cmd = exec.Command("kitty", "icat", "--image-id", config.GifPreviewImageID, path)
	case config.GowallConfig.ImagePreviewBackend == "chafa":
		if mode == "auto" && !terminal.HasChafa() {
			return fmt.Errorf("ImagePreviewBackend is set to chafa but chafa was not found in PATH")
		}
		cmd = exec.Command("chafa", path)
	case terminal.IsKittyTerminalRunning():
		cmd = exec.Command("kitty", "icat", path)
	case terminal.IsKonsoleTerminalRunning() || terminal.IsGhosttyTerminalRunning() || terminal.IsRexTerminalRunning():
		if config.GowallConfig.InlineImagePreview {
			return terminal.RenderKittyImg(path)
		}
		if terminal.HasIcat() {
			cmd = exec.Command("kitty", "icat", path)
		}
	case terminal.IsWeztermTerminalRunning():
		cmd = exec.Command("wezterm", "imgcat", path)
	}

	if cmd == nil {
		if mode == "auto" {
			return openSystemViewer(path)
		}
		return nil
	}
	cmd.Stdout = os.Stdout
	err := cmd.Run()
	if mode == "terminal" && errors.Is(err, exec.ErrNotFound) {
		return nil
	}
	return err
}

func openSystemViewer(path string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", path).Start()
	case "darwin":
		return exec.Command("open", path).Start()
	case "linux", "freebsd", "openbsd":
		return exec.Command("xdg-open", path).Start()
	default:
		return fmt.Errorf("unsupported platform")
	}
}
