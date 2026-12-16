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

// runtimePackage describes how a release is named upstream and in the local cache.
type runtimePackage struct {
	archive        string
	libraryPattern string
	legacyName     string // Windows ships an unversioned DLL, also used by older gowall releases.
}

var cpuPackages = map[string]runtimePackage{
	"linux": {
		archive:        "onnxruntime-linux-x64-" + onnxRuntimeVersion + ".tgz",
		libraryPattern: "libonnxruntime.so.%s",
	},
	"darwin": {
		archive:        "onnxruntime-osx-arm64-" + onnxRuntimeVersion + ".tgz",
		libraryPattern: "libonnxruntime.%s.dylib",
	},
	"windows": {
		archive:        "onnxruntime-win-x64-" + onnxRuntimeVersion + ".zip",
		libraryPattern: "onnxruntime.%s.dll",
		legacyName:     "onnxruntime.dll",
	},
}

func (p runtimePackage) downloadURL() string {
	return "https://github.com/microsoft/onnxruntime/releases/download/v" + onnxRuntimeVersion + "/" + p.archive
}

func (p runtimePackage) libraryName(version string) string {
	return fmt.Sprintf(p.libraryPattern, version)
}

func (p runtimePackage) archiveMember() string {
	return cmp.Or(p.legacyName, p.libraryName(onnxRuntimeVersion))
}

type runtimeVersion [3]int

func (v runtimeVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
}

func (p runtimePackage) parseVersion(name string) (runtimeVersion, bool) {
	var v runtimeVersion
	_, err := fmt.Sscanf(name, p.libraryName("%d.%d.%d"), &v[0], &v[1], &v[2])
	// Sscanf accepts trailing text. Exclude backups and partial downloads.
	return v, err == nil && name == p.libraryName(v.String())
}

// previousRuntime finds the newest cached version for the upgrade prompt.
func (p runtimePackage) previousRuntime(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read runtime folder: %w", err)
	}

	var newest runtimeVersion
	var found string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if entry.Name() == p.legacyName && found == "" {
			found = "an unversioned ONNX Runtime"
			continue
		}
		if v, ok := p.parseVersion(entry.Name()); ok && slices.Compare(v[:], newest[:]) > 0 {
			newest = v
			found = "ONNX Runtime " + v.String()
		}
	}
	return found, nil
}

// SharedLibraryName returns the versioned filename in gowall's runtime folder.
func SharedLibraryName() string {
	pkg, ok := cpuPackages[runtime.GOOS]
	if !ok {
		return ""
	}
	return pkg.libraryName(onnxRuntimeVersion)
}

// CheckOnnxRuntimeInstalled returns the requested library's path if it is installed.
func CheckOnnxRuntimeInstalled() (string, error) {
	name := SharedLibraryName()
	if name == "" {
		return "", fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
	path := filepath.Join(config.GowallConfig.OnnxRuntimeFolderPath, name)
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("check ONNX runtime: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", fmt.Errorf("invalid ONNX runtime library at %s", path)
	}
	return path, nil
}

type runtimeInstaller struct {
	pkg    runtimePackage
	dir    string
	client *http.Client
}

func ensureRuntimeAvailable() (string, error) {
	path, err := CheckOnnxRuntimeInstalled()
	if !errors.Is(err, os.ErrNotExist) {
		return path, err
	}
	if err := SetupOnnxRuntime(); err != nil {
		return "", err
	}
	return CheckOnnxRuntimeInstalled()
}

// SetupOnnxRuntime installs the CPU runtime alongside any previous versions.
func SetupOnnxRuntime() error {
	pkg, ok := cpuPackages[runtime.GOOS]
	if !ok {
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
	installer := runtimeInstaller{
		pkg:    pkg,
		dir:    config.GowallConfig.OnnxRuntimeFolderPath,
		client: http.DefaultClient,
	}
	if err := installer.confirmDownload(); err != nil {
		return err
	}

	logger.Printf("%s ➜ Downloading ONNX Runtime %s%s", utils.BlueColor, onnxRuntimeVersion, utils.ResetColor)
	if err := installer.install(); err != nil {
		return err
	}
	logger.Print(utils.BlueColor + " ➜ Process complete. ONNX Runtime setup" + utils.ResetColor)
	return nil
}

func (i runtimeInstaller) confirmDownload() error {
	if config.GlobalFlags.Yes {
		return nil
	}
	previous, err := i.pkg.previousRuntime(i.dir)
	if err != nil {
		return err
	}
	if previous != "" {
		logger.Printf("Found %s. Your existing runtime and models will be preserved.", previous)
	}
	size := utils.GetRemoteFileSize(i.pkg.downloadURL())
	if size != "" {
		size = " (" + size + ")"
	}
	prompt := fmt.Sprintf("%s ◈ Download ONNX Runtime %s for CPU%s?%s", utils.BlueColor, onnxRuntimeVersion, size, utils.ResetColor)
	if !utils.Confirm(prompt) {
		return fmt.Errorf("onnx runtime download declined")
	}
	return nil
}

func (i runtimeInstaller) install() error {
	if err := os.MkdirAll(i.dir, 0o755); err != nil {
		return fmt.Errorf("create destination folder: %w", err)
	}

	// Extract on the same filesystem so the final rename publishes a complete library.
	tmp, err := os.MkdirTemp(i.dir, ".onnx-*")
	if err != nil {
		return fmt.Errorf("create temporary runtime folder: %w", err)
	}
	defer os.RemoveAll(tmp)

	archive := filepath.Join(tmp, i.pkg.archive)
	if err := utils.DownloadUrl(i.client, i.pkg.downloadURL(), archive); err != nil {
		return fmt.Errorf("download: %w", err)
	}

	name := i.pkg.libraryName(onnxRuntimeVersion)
	library := filepath.Join(tmp, name)
	if err := utils.ExtractSingleFile(archive, library, i.pkg.archiveMember()); err != nil {
		return fmt.Errorf("extract shared library: %w", err)
	}
	if err := os.Rename(library, filepath.Join(i.dir, name)); err != nil {
		return fmt.Errorf("install shared library: %w", err)
	}
	return nil
}

type modelCache struct {
	dir string
}

func ensureModelAvailable(model Model) (string, error) {
	cache := modelCache{dir: config.GowallConfig.OnnxModelFolderPath}
	return cache.ensure(model)
}

func (c modelCache) path(name string) string {
	name = strings.TrimSpace(name)
	if filepath.Ext(name) == "" {
		name += ".onnx"
	}
	return filepath.Join(c.dir, name)
}

func (c modelCache) ensure(model Model) (string, error) {
	name := model.Name()
	path := c.path(name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("check model path %q: %w", path, err)
	}

	prompt := fmt.Sprintf("%s ◈ Model %q is missing. Download it?%s", utils.BlueColor, name, utils.ResetColor)
	if !utils.Confirm(prompt) {
		return "", fmt.Errorf("model download declined for %q", name)
	}

	size := utils.GetRemoteFileSize(model.DownloadURL())
	if size != "" {
		size = " (" + size + ")"
	}
	logger.Printf("%s ➜ Downloading %s%s%s", utils.BlueColor, name, size, utils.ResetColor)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create model directory: %w", err)
	}
	if err := model.Download(DownloadOptions{DestPath: path}); err != nil {
		return "", fmt.Errorf("download model %q: %w", name, err)
	}
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("model %q was not written to %s: %w", name, path, err)
	}

	logger.Printf("%s ➜ Process complete. Model %s downloaded%s", utils.BlueColor, name, utils.ResetColor)
	return path, nil
}

func destroyValues(values []ort.Value) {
	for _, value := range values {
		if value != nil {
			value.Destroy()
		}
	}
}
