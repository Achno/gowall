package imageio

import (
	"fmt"
	"image"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Achno/gowall/config"
	types "github.com/Achno/gowall/internal/types"
	"github.com/Achno/gowall/utils"
)

func SaveImage(img image.Image, output ImageWriter, format string, metadata types.ImageMetadata) error {

	//? This is to bypass the default encoders for compression as well as a very hacky solution
	//? to allow Composite() to work with gifs and save them.
	if metadata.EncoderFunction != nil {
		file, err := output.Create()
		if err != nil {
			return err
		}
		defer file.Close()
		return metadata.EncoderFunction(file, img)
	}

	encoder, ok := encoders[strings.ToLower(format)]
	if !ok {
		return fmt.Errorf("unsupported format: %s", format)
	}

	if img == nil {
		return nil
	}

	file, err := output.Create()
	if err != nil {
		return err
	}
	defer file.Close()

	return encoder(file, img)
}

func SaveUrlAsImg(url string) (string, error) {
	return saveURLAsImg(url, &http.Client{Timeout: config.WallpaperDownloadTimeout})
}

func saveURLAsImg(url string, client *http.Client) (string, error) {
	extension, err := utils.GetFileExtensionFromURL(url)
	if err != nil {
		return "", err
	}

	if !config.SupportedImageExtensions[strings.ToLower(extension)] {
		return "", fmt.Errorf("unsupported image URL extension: %s", extension)
	}

	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("could not fetch the URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to fetch image: status code %d", resp.StatusCode)
	}

	if contentType := resp.Header.Get("Content-Type"); contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || (!strings.HasPrefix(mediaType, "image/") && mediaType != "application/octet-stream") {
			return "", fmt.Errorf("expected an image response, got Content-Type %q", contentType)
		}
	}

	// Only publish a completed download, and remove temporary files on every failure.
	file, err := os.CreateTemp(config.GowallConfig.OutputFolder, ".wall-*")
	if err != nil {
		return "", fmt.Errorf("could not create file: %w", err)
	}
	defer func() {
		file.Close()
		os.Remove(file.Name())
	}()

	_, err = io.Copy(file, resp.Body)
	if err != nil {
		return "", fmt.Errorf("could not write to file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("could not close image: %w", err)
	}

	timestamp := time.Now().Format("20060102-150405")
	fileName := fmt.Sprintf("wall-%s%s", timestamp, extension)
	path := filepath.Join(config.GowallConfig.OutputFolder, fileName)
	if err := os.Rename(file.Name(), path); err != nil {
		return "", fmt.Errorf("could not save image: %w", err)
	}

	return path, nil
}

func SaveText(text string, output ImageWriter) error {
	if text == "" {
		return nil
	}

	file, err := output.Create()
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	defer file.Close()

	_, err = file.WriteString(text)
	if err != nil {
		return fmt.Errorf("failed to write text to file: %w", err)
	}

	return nil
}
