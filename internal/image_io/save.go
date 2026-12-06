package imageio

import (
	"fmt"
	"image"
	"net/http"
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

// SaveUrlAsImg downloads the image at url into the output folder and returns its path
func SaveUrlAsImg(url string) (string, error) {
	ext, err := utils.GetFileExtensionFromURL(url)
	if err != nil {
		return "", err
	}

	name := fmt.Sprintf("wall-%s%s", time.Now().Format("20060102-150405"), ext)
	path := filepath.Join(config.GowallConfig.OutputFolder, name)

	client := &http.Client{Timeout: config.WallpaperDownloadTimeout}
	if err := utils.DownloadUrl(client, url, path); err != nil {
		return "", err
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
