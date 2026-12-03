package runtime

import (
	"context"
	"encoding/json"
)

func (m *Manager) CallbackForTest(ctx context.Context, pkg, op string, b json.RawMessage) (any, error) {
	return m.callback(ctx, pkg, op, b)
}

func (m *Manager) StopProcessForTest(pkg string) {
	m.mu.RLock()
	proc := m.items[pkg].active.proc
	m.mu.RUnlock()
	proc.Close()
}
