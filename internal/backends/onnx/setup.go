package onnx

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Achno/gowall/config"
	"github.com/Achno/gowall/internal/hardware"
	"github.com/Achno/gowall/internal/logger"
	"github.com/Achno/gowall/utils"
	ort "github.com/yalue/onnxruntime_go"
)

const (
	onnxRuntimeVersion = config.OnnxRuntimeVersion
	cudaManifest       = ".onnxruntime-cuda13"
)

// runtimePackage describes how a release is named upstream and in the local cache.
type runtimePackage struct {
	archive        string
	libraryPattern string
	archiveCore    string // Only set when the core has a different name in the archive.
	providers      []string
}

var cpuPackages = map[string]runtimePackage{
	"linux": {
		archive:        "onnxruntime-linux-x64-" + onnxRuntimeVersion + ".tgz",
		libraryPattern: "libonnxruntime.so.%s",
	},
	"freebsd": {
		libraryPattern: "libonnxruntime.so",
	},
	"darwin": {
		archive:        "onnxruntime-osx-arm64-" + onnxRuntimeVersion + ".tgz",
		libraryPattern: "libonnxruntime.%s.dylib",
	},
	"windows": {
		archive:        "onnxruntime-win-x64-" + onnxRuntimeVersion + ".zip",
		libraryPattern: "onnxruntime.%s.dll",
		archiveCore:    "onnxruntime.dll",
	},
}

var cudaPackages = map[string]runtimePackage{
	"linux": {
		archive:        "onnxruntime-linux-x64-gpu_cuda13-" + onnxRuntimeVersion + ".tgz",
		libraryPattern: "libonnxruntime-cuda13.so.%s",
		archiveCore:    "libonnxruntime.so." + onnxRuntimeVersion,
		providers:      []string{"libonnxruntime_providers_shared.so", "libonnxruntime_providers_cuda.so"},
	},
	"windows": {
		archive:        "onnxruntime-win-x64-gpu_cuda13-" + onnxRuntimeVersion + ".zip",
		libraryPattern: "onnxruntime-cuda13.%s.dll",
		archiveCore:    "onnxruntime.dll",
		providers:      []string{"onnxruntime_providers_shared.dll", "onnxruntime_providers_cuda.dll"},
	},
}

func (p runtimePackage) downloadURL() string {
	return "https://github.com/microsoft/onnxruntime/releases/download/v" + onnxRuntimeVersion + "/" + p.archive
}

func (p runtimePackage) libraryName(version string) string {
	return fmt.Sprintf(p.libraryPattern, version)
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
		if len(p.providers) == 0 && entry.Name() == p.archiveCore && found == "" {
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
	var path string
	if runtime.GOOS == "freebsd" {
		path = filepath.Join("/usr/local", "lib", "libonnxruntime.so")
	} else {
		path = filepath.Join(config.GowallConfig.OnnxRuntimeFolderPath, name)
	}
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

// Only an explicit CUDA request can trigger GPU detection or a GPU download.
func ensureCUDARuntimeAvailable() (string, error) {
	pkg, ok := cudaPackages[runtime.GOOS]
	if !ok || runtime.GOARCH != "amd64" {
		return "", fmt.Errorf("ONNX Runtime for CUDA 13 is unavailable on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	installer := runtimeInstaller{
		pkg:    pkg,
		dir:    config.GowallConfig.OnnxRuntimeFolderPath,
		client: http.DefaultClient,
	}
	path, err := installer.cudaPath()
	if !errors.Is(err, os.ErrNotExist) {
		return path, err
	}

	gpu, err := hardware.DetectGPU()
	if err != nil {
		return "", err
	}
	var major int
	if _, err := fmt.Sscanf(gpu.MaxCUDAVersion, "%d", &major); err != nil || major < 13 {
		return "", fmt.Errorf("%s driver supports CUDA %s, ONNX Runtime requires CUDA 13", gpu.Name, gpu.MaxCUDAVersion)
	}
	logger.Printf("Detected %s (driver supports CUDA %s). CUDA 13 and cuDNN 9 must be installed separately.", gpu.Name, gpu.MaxCUDAVersion)
	if err := installer.setup("CUDA 13"); err != nil {
		return "", err
	}
	return installer.cudaPath()
}

// ONNX loads providers by their unversioned names. Record which archive supplied
// the three files and detect replacements without hashing the entire CUDA library.
func (p runtimePackage) cudaFileSet(dir string) (string, error) {
	var files strings.Builder
	fmt.Fprintln(&files, p.archive)
	for _, name := range append([]string{p.libraryName(onnxRuntimeVersion)}, p.providers...) {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("invalid ONNX runtime library: %s", name)
		}
		if info.Size() == 0 {
			return "", fmt.Errorf("empty library %s: %w", name, os.ErrNotExist)
		}
		fmt.Fprintf(&files, "%s %d %d\n", name, info.Size(), info.ModTime().UnixNano())
	}
	return files.String(), nil
}

func (i runtimeInstaller) cudaPath() (string, error) {
	saved, err := os.ReadFile(filepath.Join(i.dir, cudaManifest))
	if err != nil {
		return "", fmt.Errorf("read CUDA manifest: %w", err)
	}
	current, err := i.pkg.cudaFileSet(i.dir)
	if err != nil {
		return "", fmt.Errorf("check CUDA runtime: %w", err)
	}
	if current != string(saved) {
		return "", fmt.Errorf("matching CUDA providers for ONNX Runtime %s: %w", onnxRuntimeVersion, os.ErrNotExist)
	}
	return filepath.Join(i.dir, i.pkg.libraryName(onnxRuntimeVersion)), nil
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
	return installer.setup("CPU")
}

func (i runtimeInstaller) setup(device string) error {
	if err := i.confirmDownload(device); err != nil {
		return err
	}

	logger.Printf("%s ➜ Downloading ONNX Runtime %s for %s%s", utils.BlueColor, onnxRuntimeVersion, device, utils.ResetColor)
	if err := i.install(); err != nil {
		return err
	}
	logger.Print(utils.BlueColor + " ➜ Process complete. ONNX Runtime setup" + utils.ResetColor)
	return nil
}

func (i runtimeInstaller) confirmDownload(device string) error {
	if config.GlobalFlags.Yes {
		return nil
	}
	if config.GlobalFlags.Piped {
		return fmt.Errorf("ONNX Runtime %s for %s is missing, use --yes to allow the download", onnxRuntimeVersion, device)
	}
	previous, err := i.pkg.previousRuntime(i.dir)
	if err != nil {
		return err
	}
	if previous != "" && len(i.pkg.providers) != 0 {
		logger.Printf("Found %s for CUDA. The active CUDA providers will be replaced. CPU runtimes and models will be preserved.", previous)
	} else if previous != "" {
		logger.Printf("Found %s. Your existing runtime and models will be preserved.", previous)
	}
	size := utils.GetRemoteFileSize(i.pkg.downloadURL())
	if size != "" {
		size = " (" + size + ")"
	}
	prompt := fmt.Sprintf("%s ◈ Download ONNX Runtime %s for %s%s?%s", utils.BlueColor, onnxRuntimeVersion, device, size, utils.ResetColor)
	if !utils.Confirm(prompt) {
		return fmt.Errorf("onnx runtime download declined")
	}
	return nil
}

func (i runtimeInstaller) install() error {
	if err := os.MkdirAll(i.dir, 0o755); err != nil {
		return fmt.Errorf("create destination folder: %w", err)
	}

	// Stage all libraries on the same filesystem before changing the cache.
	tmp, err := os.MkdirTemp(i.dir, ".onnx-*")
	if err != nil {
		return fmt.Errorf("create temporary runtime folder: %w", err)
	}
	defer os.RemoveAll(tmp)

	archive := filepath.Join(tmp, i.pkg.archive)
	if err := utils.DownloadUrl(i.client, i.pkg.downloadURL(), archive); err != nil {
		return fmt.Errorf("download: %w", err)
	}

	if len(i.pkg.providers) != 0 {
		return i.installCUDA(archive, tmp)
	}

	name := i.pkg.libraryName(onnxRuntimeVersion)
	library := filepath.Join(tmp, name)
	if err := utils.ExtractSingleFile(archive, library, cmp.Or(i.pkg.archiveCore, name)); err != nil {
		return fmt.Errorf("extract shared library: %w", err)
	}
	if err := os.Rename(library, filepath.Join(i.dir, name)); err != nil {
		return fmt.Errorf("install shared library: %w", err)
	}
	return nil
}

// Extract the Linux tarball once. On Windows, skip the large debug symbols in the ZIP.
func (p runtimePackage) extractCUDA(archive, tmp string) (string, error) {
	root, lib := tmp, tmp
	if strings.HasSuffix(p.archive, ".tgz") {
		if err := utils.ExtractTgz(archive, tmp); err != nil {
			return "", err
		}
		root = filepath.Join(tmp, strings.TrimSuffix(p.archive, ".tgz"))
		lib = filepath.Join(root, "lib")
	} else {
		for _, name := range append([]string{"VERSION_NUMBER", p.archiveCore}, p.providers...) {
			if err := utils.ExtractSingleFile(archive, filepath.Join(tmp, name), name); err != nil {
				return "", err
			}
		}
	}
	version, err := os.ReadFile(filepath.Join(root, "VERSION_NUMBER"))
	if err != nil {
		return "", err
	}
	if got := strings.TrimSpace(string(version)); got != onnxRuntimeVersion {
		return "", fmt.Errorf("expected ONNX Runtime %s, archive contains %q", onnxRuntimeVersion, got)
	}
	return lib, nil
}

func (i runtimeInstaller) installCUDA(archive, tmp string) error {
	lib, err := i.pkg.extractCUDA(archive, tmp)
	if err != nil {
		return fmt.Errorf("extract CUDA runtime: %w", err)
	}
	core := i.pkg.libraryName(onnxRuntimeVersion)
	if err := os.Rename(filepath.Join(lib, i.pkg.archiveCore), filepath.Join(lib, core)); err != nil {
		return fmt.Errorf("rename CUDA core: %w", err)
	}
	manifest, err := i.pkg.cudaFileSet(lib)
	if err != nil {
		return fmt.Errorf("check extracted CUDA libraries: %w", err)
	}
	if err := os.WriteFile(filepath.Join(lib, cudaManifest), []byte(manifest), 0o644); err != nil {
		return fmt.Errorf("write CUDA manifest: %w", err)
	}

	// Publish the manifest last so an interrupted update cannot validate a mixed pair.
	files := append([]string{core}, i.pkg.providers...)
	for _, name := range append(files, cudaManifest) {
		if err := os.Rename(filepath.Join(lib, name), filepath.Join(i.dir, name)); err != nil {
			return fmt.Errorf("install %s: %w", name, err)
		}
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
		if err := verifyModel(model, path); err != nil {
			return "", fmt.Errorf("%w (remove %q to download again)", err, path)
		}
		return path, nil
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("check model path %q: %w", path, err)
	}

	if config.GlobalFlags.Piped && !config.GlobalFlags.Yes {
		return "", fmt.Errorf("model %q is missing, use --yes to allow the download", name)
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
	if err := verifyModel(model, path); err != nil {
		os.Remove(path)
		return "", err
	}

	logger.Printf("%s ➜ Process complete. Model %s downloaded%s", utils.BlueColor, name, utils.ResetColor)
	return path, nil
}

// Check pinned models on every load, including files already in the cache.
func verifyModel(model Model, path string) error {
	pinned, ok := model.(interface{ SHA256() string })
	if !ok {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open model for verification: %w", err)
	}
	defer file.Close()

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fmt.Errorf("hash model: %w", err)
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != pinned.SHA256() {
		return fmt.Errorf("SHA-256 mismatch for model %q", model.Name())
	}
	return nil
}

func destroyValues(values []ort.Value) {
	for _, value := range values {
		if value != nil {
			value.Destroy()
		}
	}
}
