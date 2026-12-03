package bootstrap

import (
	"os"
	"path/filepath"

	"openice/internal/bundle"
	"openice/internal/media"
	"openice/internal/pluginprocess"
	"openice/internal/runtime"
	"openice/internal/storage"
)

// Open wires the runtime to the plugin sandbox and the shared core database.
// After shutdown, close the manager before closing the database.
func Open(root string) (*runtime.Manager, *storage.Store, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, nil, err
	}
	for _, dir := range []string{"data/db/core", "plugin", "data/cache", "data/log"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			return nil, nil, err
		}
	}
	contracts, err := bundle.LoadContracts(filepath.Join(root, "Interface"))
	if err != nil {
		return nil, nil, err
	}
	store, err := storage.Open(filepath.Join(root, "data/db/core/main.sqlite"))
	if err != nil {
		return nil, nil, err
	}
	manager := runtime.New(root, contracts, store, pluginprocess.Launcher{}, runtime.NewLog(filepath.Join(root, "data/log")), media.Logos(filepath.Join(root, "data/cache/logos")))
	if err := manager.Scan(); err != nil {
		manager.Close()
		store.Close()
		return nil, nil, err
	}
	return manager, store, nil
}
