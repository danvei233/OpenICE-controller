// Package pluginhost embeds the OPENICE plugin runtime in another application.
package pluginhost

import (
	"encoding/json"
	"net/http"
	"sync"

	"openice/internal/bootstrap"
	"openice/internal/runtime"
	"openice/internal/storage"
	"openice/sdk"
)

// Core is the package name of the built-in host plugin.
const Core = runtime.Core

// ErrMissing identifies a plugin package absent from the host's catalog.
var ErrMissing = runtime.ErrMissing

// Options customizes the built-in Core manifest. Empty names and descriptions
// use OPENICE Agent defaults.
type Options struct {
	CoreName        string
	CoreDescription string
	// CoreRoutes describes the management routes provided by the embedding
	// application. A nil slice uses the Agent routes. GET /info is built in.
	CoreRoutes []sdk.Route
}

// Host owns the plugin processes and state database opened by Open.
type Host struct {
	manager  *runtime.Manager
	store    *storage.Store
	close    sync.Once
	closeErr error
}

// Open scans the bundles and loads contracts and state under home. Give each
// running host a dedicated home. Call Restore to start previously enabled
// plugins, and Close to release the runtime and database.
func Open(home string, opts Options) (*Host, error) {
	manager, store, err := bootstrap.OpenWithOptions(home, bootstrap.Options{
		CoreName:        opts.CoreName,
		CoreDescription: opts.CoreDescription,
		CoreRoutes:      opts.CoreRoutes,
	})
	if err != nil {
		return nil, err
	}
	return &Host{manager: manager, store: store}, nil
}

// Cancel interrupts pending lifecycle operations and stops plugin processes.
func (h *Host) Cancel() { h.manager.Cancel() }

// Close stops the runtime before closing its database.
func (h *Host) Close() error {
	h.close.Do(func() {
		h.manager.Close()
		h.closeErr = h.store.Close()
	})
	return h.closeErr
}

// Restore tries all previously enabled plugins and reports any failures.
func (h *Host) Restore() error { return h.manager.Restore() }

// Scan refreshes the catalog from the home directory's plugin/*.zip files.
func (h *Host) Scan() error { return h.manager.Scan() }

// Catalog returns the catalog in the Agent management API's JSON shape.
func (h *Host) Catalog() any { return h.manager.Catalog() }

// Get returns one entry in the same shape as Catalog, or ErrMissing.
func (h *Host) Get(pkg string) (any, error) { return h.manager.Get(pkg) }

// Routes returns the catalog of routes and their availability.
func (h *Host) Routes() any { return h.manager.Routes() }

// Functions returns the catalog of functions and their availability.
func (h *Host) Functions() any { return h.manager.Functions() }

// Contracts returns the loaded contracts and their providers.
func (h *Host) Contracts() any { return h.manager.Contracts() }

// Logs returns recent events, including events from earlier host runs.
func (h *Host) Logs() any { return h.manager.Log.Tail() }

// Enable approves the installed archive and starts the plugin and dependencies.
func (h *Host) Enable(pkg string) error { return h.manager.Enable(pkg) }

// Disable stops a plugin. With cascade, it also stops plugins that depend on it.
func (h *Host) Disable(pkg string, cascade bool) error { return h.manager.Disable(pkg, cascade) }

// Config returns the plugin's current effective JSON configuration.
func (h *Host) Config(pkg string) (json.RawMessage, error) { return h.manager.Config(pkg) }

// SetConfig validates and stores the JSON configuration for the plugin.
func (h *Host) SetConfig(pkg string, data json.RawMessage) error {
	return h.manager.SetConfig(pkg, data)
}

// SetRoute changes a declared route's switch. Pass the plugin-local path from
// its manifest, including any path parameters.
func (h *Host) SetRoute(pkg, method, path string, enabled bool) error {
	return h.manager.SetRoute(pkg, method, path, enabled)
}

// Serve dispatches an authorized request to a plugin. The embedding application
// must set the URL path to its plugin-local path and remove any credentials
// specific to the application before calling Serve.
func (h *Host) Serve(pkg string, w http.ResponseWriter, r *http.Request) {
	h.manager.Serve(pkg, w, r)
}

// ServeContract dispatches an authorized request with its original /c/... path.
func (h *Host) ServeContract(w http.ResponseWriter, r *http.Request) {
	h.manager.ServeContract(w, r)
}
