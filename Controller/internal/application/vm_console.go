package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
)

const vmConsoleTTL = time.Hour
const maxConsoleLinks = 1024

var ErrConsoleAccess = errors.New("invalid VM console grant")
var ErrConsoleReadOnly = errors.New("VM console grant has no power permission")

type VMConsoleVM struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	OS           string `json:"os"`
	State        string `json:"state"`
	VCPU         int    `json:"vcpu"`
	MemoryGiB    int    `json:"memory_gib"`
	DiskGiB      int    `json:"disk_gib"`
	LastAction   string `json:"last_action,omitempty"`
	LastActionAt string `json:"last_action_at,omitempty"`
}

type VMConsoleSnapshot struct {
	VM           VMConsoleVM `json:"vm"`
	PowerActions []string    `json:"power_actions"`
	Provider     string      `json:"provider"`
	ExpiresAt    *time.Time  `json:"expires_at,omitempty"`
}

func (s *Service) VMConsole(ctx context.Context, nodeID, vmID string) (VMConsoleSnapshot, error) {
	n, err := s.Node(ctx, nodeID)
	if err != nil {
		return VMConsoleSnapshot{}, err
	}
	return s.vmConsole(ctx, n, vmID)
}

func (s *Service) vmConsole(ctx context.Context, n domain.Node, vmID string) (VMConsoleSnapshot, error) {
	if !identifier.MatchString(vmID) {
		return VMConsoleSnapshot{}, domain.ErrInvalid
	}
	routes, err := s.remoteRoutes(ctx, n)
	if err != nil {
		return VMConsoleSnapshot{}, err
	}
	if !hasEchoRoute(routes, http.MethodGet, echoVMPath) {
		return VMConsoleSnapshot{}, &RemoteError{Code: "CAPABILITY_UNSUPPORTED", Message: "此 Agent 未开放 Echo 模拟虚拟机列表"}
	}
	raw, err := s.remote.Request(ctx, n, http.MethodGet, echoVMPath, nil)
	if err != nil {
		return VMConsoleSnapshot{}, err
	}
	var machines []VMConsoleVM
	if json.Unmarshal(raw, &machines) != nil {
		return VMConsoleSnapshot{}, &RemoteError{Code: "INCOMPATIBLE", Message: "Agent 虚拟机清单格式不兼容"}
	}
	i := slices.IndexFunc(machines, func(vm VMConsoleVM) bool { return vm.ID == vmID })
	if i < 0 {
		return VMConsoleSnapshot{}, domain.ErrMissing
	}
	vm := machines[i]
	if slices.ContainsFunc(machines[i+1:], func(other VMConsoleVM) bool { return other.ID == vmID }) {
		return VMConsoleSnapshot{}, &RemoteError{Code: "INCOMPATIBLE", Message: "Agent 返回了重复的虚拟机 ID"}
	}
	actions := []string{}
	if hasEchoRoute(routes, http.MethodPost, echoPowerPath) {
		switch vm.State {
		case "off":
			actions = append(actions, "start")
		case "running":
			actions = append(actions, "shutdown", "restart", "pause", "power_off")
		case "paused":
			actions = append(actions, "resume", "power_off")
		}
	}
	return VMConsoleSnapshot{VM: vm, PowerActions: actions, Provider: "echo-simulator"}, nil
}

type ConsoleLink struct {
	ID        string    `json:"id"`
	Power     bool      `json:"power"`
	ExpiresAt time.Time `json:"expires_at"`
}
type NewConsoleLink struct {
	ConsoleLink
	Token string `json:"token"`
}
type consoleGrant struct {
	ConsoleLink
	nodeID, vmID string
	revision     uint64
	digest       [32]byte
}

func (g consoleGrant) actor() string { return "console:" + g.ID }

type ConsoleAccess struct {
	service *Service
	mu      sync.Mutex
	grants  map[string]consoleGrant
}

func NewConsoleAccess(s *Service) *ConsoleAccess {
	return &ConsoleAccess{service: s, grants: make(map[string]consoleGrant)}
}
func (a *ConsoleAccess) prune(now time.Time) {
	for id, g := range a.grants {
		if !g.ExpiresAt.After(now) {
			delete(a.grants, id)
		}
	}
}
func (a *ConsoleAccess) Issue(ctx context.Context, actor, nodeID, vmID string, power bool) (NewConsoleLink, error) {
	n, err := a.service.Node(ctx, nodeID)
	if err != nil {
		return NewConsoleLink{}, err
	}
	if _, err = a.service.vmConsole(ctx, n, vmID); err != nil {
		return NewConsoleLink{}, err
	}
	now := a.service.now()
	secret := rand.Text()
	entry := consoleGrant{ConsoleLink: ConsoleLink{ID: rand.Text(), Power: power, ExpiresAt: now.Add(vmConsoleTTL)}, nodeID: nodeID, vmID: vmID, revision: n.Revision, digest: sha256.Sum256([]byte(secret))}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(now)
	if len(a.grants) >= maxConsoleLinks {
		return NewConsoleLink{}, fmt.Errorf("%w: 控制台链接数量已达上限", domain.ErrConflict)
	}
	if err := a.service.Record(ctx, actor, "console.link.issue", nodeID+"/"+vmID, domain.Succeeded); err != nil {
		return NewConsoleLink{}, err
	}
	a.grants[entry.ID] = entry
	return NewConsoleLink{ConsoleLink: entry.ConsoleLink, Token: entry.ID + "." + secret}, nil
}
func (a *ConsoleAccess) Links(ctx context.Context, nodeID, vmID string) ([]ConsoleLink, error) {
	n, err := a.service.Node(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prune(a.service.now())
	links := []ConsoleLink{}
	for _, g := range a.grants {
		if g.nodeID == nodeID && g.vmID == vmID && g.revision == n.Revision {
			links = append(links, g.ConsoleLink)
		}
	}
	slices.SortFunc(links, func(x, y ConsoleLink) int { return y.ExpiresAt.Compare(x.ExpiresAt) })
	return links, nil
}
func (a *ConsoleAccess) Revoke(ctx context.Context, actor, nodeID, vmID, id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	g, ok := a.grants[id]
	if !ok || g.nodeID != nodeID || g.vmID != vmID || !g.ExpiresAt.After(a.service.now()) {
		return domain.ErrMissing
	}
	if err := a.service.Record(ctx, actor, "console.link.revoke", nodeID+"/"+vmID, domain.Succeeded); err != nil {
		return err
	}
	delete(a.grants, id)
	return nil
}
func (a *ConsoleAccess) authorize(ctx context.Context, token string) (consoleGrant, domain.Node, error) {
	id, secret, ok := strings.Cut(token, ".")
	if !ok || len(id) != 26 || len(secret) != 26 {
		return consoleGrant{}, domain.Node{}, ErrConsoleAccess
	}
	a.mu.Lock()
	g, found := a.grants[id]
	a.mu.Unlock()
	digest := sha256.Sum256([]byte(secret))
	if !found || !g.ExpiresAt.After(a.service.now()) || subtle.ConstantTimeCompare(g.digest[:], digest[:]) != 1 {
		return consoleGrant{}, domain.Node{}, ErrConsoleAccess
	}
	n, err := a.service.Node(ctx, g.nodeID)
	if errors.Is(err, domain.ErrMissing) || err == nil && n.Revision != g.revision {
		return consoleGrant{}, domain.Node{}, ErrConsoleAccess
	}
	return g, n, err
}
func (a *ConsoleAccess) Snapshot(ctx context.Context, token string) (VMConsoleSnapshot, error) {
	g, n, err := a.authorize(ctx, token)
	if err != nil {
		return VMConsoleSnapshot{}, err
	}
	snapshot, err := a.service.vmConsole(ctx, n, g.vmID)
	if err != nil {
		return VMConsoleSnapshot{}, err
	}
	if _, _, err = a.authorize(ctx, token); err != nil {
		return VMConsoleSnapshot{}, err
	}
	if !g.Power {
		snapshot.PowerActions = []string{}
	}
	snapshot.ExpiresAt = &g.ExpiresAt
	return snapshot, nil
}

type ConsoleTask struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

func (a *ConsoleAccess) Power(ctx context.Context, token, action string) (ConsoleTask, error) {
	g, n, err := a.authorize(ctx, token)
	if err != nil {
		return ConsoleTask{}, err
	}
	if !g.Power {
		return ConsoleTask{}, ErrConsoleReadOnly
	}
	snapshot, err := a.service.vmConsole(ctx, n, g.vmID)
	if err != nil {
		return ConsoleTask{}, err
	}
	if !slices.Contains(snapshot.PowerActions, action) {
		return ConsoleTask{}, fmt.Errorf("%w: 当前状态或 Agent 能力不支持此电源操作", domain.ErrConflict)
	}
	payload, _ := json.Marshal(map[string]string{"action": action})
	// Recheck after the Agent round trip so expired or revoked links cannot enqueue fresh work.
	a.mu.Lock()
	defer a.mu.Unlock()
	active, ok := a.grants[g.ID]
	if !ok || !active.ExpiresAt.After(a.service.now()) {
		return ConsoleTask{}, ErrConsoleAccess
	}
	t, err := a.service.submit(ctx, g.actor(), n.ID, Operation{Kind: "vm.power", Target: g.vmID, Body: payload}, &g.revision)
	return ConsoleTask{ID: t.ID, Status: t.Status}, err
}
func (a *ConsoleAccess) Task(ctx context.Context, token, id string) (ConsoleTask, error) {
	g, _, err := a.authorize(ctx, token)
	if err != nil {
		return ConsoleTask{}, err
	}
	if !g.Power || !identifier.MatchString(id) {
		return ConsoleTask{}, domain.ErrMissing
	}
	t, err := a.service.Task(ctx, id)
	if err != nil {
		return ConsoleTask{}, err
	}
	if t.Actor != g.actor() || t.AgentID != g.nodeID || t.Target != g.vmID || t.Revision != g.revision || t.Kind != "vm.power" {
		return ConsoleTask{}, domain.ErrMissing
	}
	return ConsoleTask{ID: t.ID, Status: t.Status}, nil
}
