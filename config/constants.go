package config

import (
	"os"
	"path/filepath"
	"time"
)

const (
	Version                  = "v0.2.4"
	OutputFolder             = "Pictures/gowall"
	configFile               = "config.yml"
	OCRSchemaFile            = "schema.yml"
	WallOfTheDayUrl          = "https://wallhaven.cc/api/v1/search"
	WallpaperRequestTimeout  = 30 * time.Second
	WallpaperDownloadTimeout = time.Minute
	HexCodeVisualUrl         = "https://lawlesscreation.github.io/hex-color-visualiser/"
	UpscalerBinaryName       = "realesrgan-ncnn-vulkan"
	PngquantBinaryName       = "pngquant"
	EnvFilePath              = ".gowall/.env"
	OnnxRuntimeVersion       = "1.24.4"
	UploadImageTimeout       = 2 * time.Minute
	// GifPreviewImageID is the kitty image id every gif preview reuses, so each one replaces the previous in kitty's memory
	// instead of piling up frames until kitty's image quota is full and animations stop
	GifPreviewImageID = "7140"
)

var (
	EnableImagePreviewingDefault = true
	InlineImagePreviewDefault    = false
	ImagePreviewBackend          = ""
	ThemesDefault                = []themeWrapper{}
	OnnxRuntimeFolderPath        = OnnxRuntimeFolder()
	OnnxModelFolderPath          = OnnxRuntimeFolder()
	LastRunFilePath              = LastRunFile()
)

func defaultConfig() Options {
	return Options{
		EnableImagePreviewing: EnableImagePreviewingDefault,
		Themes:                ThemesDefault,
		InlineImagePreview:    InlineImagePreviewDefault,
		ImagePreviewBackend:   ImagePreviewBackend,
		EnvFilePath:           EnvFilePath,
		OnnxRuntimeFolderPath: OnnxRuntimeFolderPath,
		OnnxModelFolderPath:   OnnxModelFolderPath,
	}
}

func OnnxRuntimeFolder() string {
	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, ".u2net")
}

func LastRunFile() string {
	cacheDir, _ := os.UserCacheDir()
	return filepath.Join(cacheDir, "gowall", "last-run.json")
}
