package bootstrap

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"openice/internal/bundle"
	"openice/internal/media"
	"openice/internal/pluginprocess"
	"openice/internal/runtime"
	"openice/internal/storage"
	"openice/sdk"
)

// Options describes the embedding application's Core metadata.
type Options struct {
	CoreName        string
	CoreDescription string
	CoreRoutes      []sdk.Route
}

// Open wires the runtime to the plugin sandbox and the shared core database.
// After shutdown, close the manager before closing the database.
func Open(root string) (*runtime.Manager, *storage.Store, error) {
	return OpenWithOptions(root, Options{})
}

// OpenWithOptions uses the same runtime wiring with host-specific Core metadata.
func OpenWithOptions(root string, opts Options) (*runtime.Manager, *storage.Store, error) {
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
	core := runtime.CoreManifest
	if opts.CoreName != "" {
		core.Name = opts.CoreName
	}
	if opts.CoreDescription != "" {
		core.Description = opts.CoreDescription
	}
	if opts.CoreRoutes != nil {
		core.Routes = slices.Clone(opts.CoreRoutes)
		if !slices.ContainsFunc(core.Routes, func(route sdk.Route) bool {
			return route.Method == http.MethodGet && route.Path == "/info"
		}) {
			core.Routes = append([]sdk.Route{{Method: http.MethodGet, Path: "/info"}}, core.Routes...)
		}
	}
	manager := runtime.NewWithCore(root, contracts, store, pluginprocess.Launcher{}, runtime.NewLog(filepath.Join(root, "data/log")), core, media.Logos(filepath.Join(root, "data/cache/logos")))
	if err := manager.Scan(); err != nil {
		manager.Close()
		store.Close()
		return nil, nil, err
	}
	return manager, store, nil
}
