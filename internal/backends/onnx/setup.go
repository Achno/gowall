package onnx

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Achno/gowall/config"
	"github.com/Achno/gowall/internal/logger"
	"github.com/Achno/gowall/utils"
	ort "github.com/yalue/onnxruntime_go"
)

const onnxRuntimeVersion = config.OnnxRuntimeVersion

type runtimePackage struct {
	archive     string
	library     string
	unversioned string // Windows archive member and legacy cache filename
}

var cpuPackages = map[string]runtimePackage{
	"linux":   {archive: "onnxruntime-linux-x64-%s.tgz", library: "libonnxruntime.so.%s"},
	"darwin":  {archive: "onnxruntime-osx-arm64-%s.tgz", library: "libonnxruntime.%s.dylib"},
	"windows": {archive: "onnxruntime-win-x64-%s.zip", library: "onnxruntime.%s.dll", unversioned: "onnxruntime.dll"},
}

// SharedLibraryName returns the versioned filename in gowall's runtime folder.
func SharedLibraryName() string {
	pkg, ok := cpuPackages[runtime.GOOS]
	if !ok {
		return ""
	}
	return fmt.Sprintf(pkg.library, onnxRuntimeVersion)
}

// Look for other releases only when the requested runtime is missing.
func (pkg runtimePackage) previousRuntime(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read runtime folder: %w", err)
	}

	pattern := fmt.Sprintf(pkg.library, "%d.%d.%d")
	var newest [3]int
	var found string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == pkg.unversioned && found == "" {
			found = "an unversioned ONNX Runtime"
			continue
		}
		var v [3]int
		if _, err := fmt.Sscanf(name, pattern, &v[0], &v[1], &v[2]); err != nil {
			continue
		}
		version := fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
		if name == fmt.Sprintf(pkg.library, version) && slices.Compare(v[:], newest[:]) > 0 {
			newest = v
			found = "ONNX Runtime " + version
		}
	}
	return found, nil
}

func ensureRuntimeAvailable() (string, error) {
	runtimePath, err := CheckOnnxRuntimeInstalled()
	if err == nil {
		return runtimePath, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	if err := SetupOnnxRuntime(); err != nil {
		return "", err
	}

	return CheckOnnxRuntimeInstalled()
}

func ensureEnvironment(libraryPath string) error {
	ort.SetSharedLibraryPath(libraryPath)
	if err := ort.InitializeEnvironment(); err != nil {
		return fmt.Errorf("initialize onnxruntime: %w", err)
	}

	return nil
}

func ensureModelAvailable(model Model) (string, error) {
	baseDir := config.GowallConfig.OnnxModelFolderPath
	modelPath := modelCachePath(baseDir, model)

	if _, err := os.Stat(modelPath); err == nil {
		return modelPath, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("check model path %q: %w", modelPath, err)
	}

	prompt := fmt.Sprintf("%s ◈ Model %q is missing. Download it?%s", utils.BlueColor, model.Name(), utils.ResetColor)
	if !utils.Confirm(prompt) {
		return "", fmt.Errorf("model download declined for %q", model.Name())
	}

	// Get file size for progress info
	size := utils.GetRemoteFileSize(model.DownloadURL())
	sizeInfo := ""
	if size != "" {
		sizeInfo = fmt.Sprintf(" size: %s,", size)
	}

	logger.Print(fmt.Sprintf("%s ➜ Downloading %s,%s sit back and relax%s", utils.BlueColor, model.Name(), sizeInfo, utils.ResetColor))

	if err := os.MkdirAll(filepath.Dir(modelPath), 0o755); err != nil {
		return "", fmt.Errorf("create model directory: %w", err)
	}

	if err := model.Download(DownloadOptions{DestPath: modelPath}); err != nil {
		return "", fmt.Errorf("download model %q: %w", model.Name(), err)
	}

	if _, err := os.Stat(modelPath); err != nil {
		return "", fmt.Errorf("model %q was not written to %s: %w", model.Name(), modelPath, err)
	}

	logger.Print(fmt.Sprintf("%s ➜ Process complete. Model %s downloaded%s", utils.BlueColor, model.Name(), utils.ResetColor))

	return modelPath, nil
}

// SetupOnnxRuntime installs the CPU runtime alongside any previous versions.
func SetupOnnxRuntime() error {
	destFolder := config.GowallConfig.OnnxRuntimeFolderPath
	pkg, ok := cpuPackages[runtime.GOOS]
	if !ok {
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}

	archiveName := fmt.Sprintf(pkg.archive, onnxRuntimeVersion)
	url := fmt.Sprintf("https://github.com/microsoft/onnxruntime/releases/download/v%s/%s", onnxRuntimeVersion, archiveName)
	if !config.GlobalFlags.Yes {
		previous, err := pkg.previousRuntime(destFolder)
		if err != nil {
			return err
		}
		if previous != "" {
			logger.Printf("Found %s. Your existing runtime and models will be preserved.", previous)
		}
		sizeInfo := ""
		if size := utils.GetRemoteFileSize(url); size != "" {
			sizeInfo = " (" + size + ")"
		}
		prompt := fmt.Sprintf("%s ◈ Download ONNX Runtime %s for CPU%s?%s", utils.BlueColor, onnxRuntimeVersion, sizeInfo, utils.ResetColor)
		if !utils.Confirm(prompt) {
			return fmt.Errorf("onnx runtime download declined")
		}
	}

	if err := os.MkdirAll(destFolder, 0755); err != nil {
		return fmt.Errorf("create destination folder: %w", err)
	}

	// Only publish the versioned library after extraction has completed.
	tmp, err := os.MkdirTemp(destFolder, ".onnx-*")
	if err != nil {
		return fmt.Errorf("create temporary runtime folder: %w", err)
	}
	defer os.RemoveAll(tmp)

	logger.Printf("%s ➜ Downloading ONNX Runtime %s%s", utils.BlueColor, onnxRuntimeVersion, utils.ResetColor)
	archivePath := filepath.Join(tmp, archiveName)
	if err := utils.DownloadUrl(http.DefaultClient, url, archivePath); err != nil {
		return fmt.Errorf("download: %w", err)
	}

	libName := SharedLibraryName()
	member := cmp.Or(pkg.unversioned, libName)
	libPath := filepath.Join(tmp, libName)
	if err := utils.ExtractSingleFile(archivePath, libPath, member); err != nil {
		return fmt.Errorf("extract shared library: %w", err)
	}
	if err := os.Rename(libPath, filepath.Join(destFolder, libName)); err != nil {
		return fmt.Errorf("install shared library: %w", err)
	}

	logger.Print(utils.BlueColor + " ➜ Process complete. ONNX Runtime setup" + utils.ResetColor)
	return nil
}

// CheckOnnxRuntimeInstalled checks if the ONNX runtime shared library is available
func CheckOnnxRuntimeInstalled() (string, error) {
	destFolder := config.GowallConfig.OnnxRuntimeFolderPath
	libName := SharedLibraryName()

	if libName == "" {
		return "", fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}

	libPath := filepath.Join(destFolder, libName)
	info, err := os.Stat(libPath)
	if err != nil {
		return "", fmt.Errorf("check ONNX runtime: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", fmt.Errorf("invalid ONNX runtime library at %s", libPath)
	}

	return libPath, nil
}

// modelCachePath returns ~/.u2net/<model>.onnx
func modelCachePath(baseDir string, model Model) string {
	name := strings.TrimSpace(model.Name())
	fileName := name
	if filepath.Ext(fileName) == "" {
		fileName += ".onnx"
	}
	return filepath.Join(baseDir, fileName)
}

func destroyValues(values []ort.Value) {
	for _, value := range values {
		if value == nil {
			continue
		}
		value.Destroy()
	}
}
