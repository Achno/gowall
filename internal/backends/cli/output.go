package cli

import (
	"os"
	"path/filepath"
)

// WithOutputFile preserves the previous output if the command fails.
// Keep the extension so tools can infer the format from the temporary path.
func WithOutputFile(path string, run func(string) error) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gowall-*"+filepath.Ext(path))
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := run(tmp.Name()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
