package utils

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// opens a URL in your default browser of your operating system
func OpenURL(url string) error {

	var cmd *exec.Cmd

	switch runtime.GOOS {

	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux", "freebsd", "openbsd":
		cmd = exec.Command("xdg-open", url)

	default:
		return fmt.Errorf("unsupported platform")
	}

	return cmd.Start()

}

// DownloadUrl downloads a file from a url and places it in dest.
// The file is written to a temp file first, so a failed download never leaves a partial file at dest.
func DownloadUrl(client *http.Client, url, dest string) (err error) {
	res, err := client.Get(url)
	if err != nil {
		return fmt.Errorf("failed to download file: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("failed to download file: status code %d", res.StatusCode)
	}

	tmp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return fmt.Errorf("failed to create file: %w", err)
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()

	if _, err = io.Copy(tmp, res.Body); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err = tmp.Chmod(0644); err != nil {
		return fmt.Errorf("failed to set file permissions: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("failed to write file: %w", err)
	}
	if err = os.Rename(tmp.Name(), dest); err != nil {
		return fmt.Errorf("failed to save file: %w", err)
	}
	return nil
}

func GetFileExtensionFromURL(rawurl string) (string, error) {
	parsedURL, err := url.Parse(rawurl)
	if err != nil {
		return "", fmt.Errorf("could not parse URL: %w", err)
	}

	filePath := parsedURL.Path

	// Extract filename
	fileName := path.Base(filePath)

	// Remove query parameters, if any
	if idx := strings.Index(fileName, "?"); idx != -1 {
		fileName = fileName[:idx]
	}

	// Get the file extension
	extension := filepath.Ext(fileName)
	return extension, nil
}
