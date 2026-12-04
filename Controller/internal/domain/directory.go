package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrMissing  = errors.New("record not found")
	ErrConflict = errors.New("record conflict")
	ErrInvalid  = errors.New("invalid input")
)

const (
	Unchecked    = "unchecked"
	Online       = "online"
	Offline      = "offline"
	AuthFailed   = "auth_failed"
	Incompatible = "incompatible"
	TLSFailed    = "tls_error"
	Queued       = "queued"
	Running      = "running"
	Succeeded    = "succeeded"
	Failed       = "failed"
	Unknown      = "unknown"
)

type Node struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Endpoint string     `json:"endpoint"`
	GroupID  string     `json:"group_id"`
	Tags     []string   `json:"tags"`
	Status   string     `json:"status"`
	Version  string     `json:"version,omitempty"`
	Platform string     `json:"platform,omitempty"`
	Debug    bool       `json:"debug"`
	LastSeen *time.Time `json:"last_seen,omitempty"`
	Error    string     `json:"error,omitempty"`
	Secret   string     `json:"-"`
	CAPEM    string     `json:"-"`
	Revision uint64     `json:"-"`
}

type Group struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	ParentID string `json:"parent_id"`
}

type Audit struct {
	ID      string    `json:"id"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Target  string    `json:"target"`
	Outcome string    `json:"outcome"`
	Time    time.Time `json:"time"`
}

type Task struct {
	ID        string          `json:"id"`
	AgentID   string          `json:"agent_id"`
	Kind      string          `json:"kind"`
	Target    string          `json:"target,omitempty"`
	Status    string          `json:"status"`
	Code      string          `json:"code,omitempty"`
	Error     string          `json:"error,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	Actor     string          `json:"-"`
	Revision  uint64          `json:"-"`
	Payload   json.RawMessage `json:"-"`
}

func ValidateGroup(candidate Group, groups []Group) error {
	parents := map[string]string{}
	for _, g := range groups {
		parents[g.ID] = g.ParentID
		if g.ID != candidate.ID && g.ParentID == candidate.ParentID && strings.EqualFold(g.Name, candidate.Name) {
			return fmt.Errorf("%w: 同一层级已有此分组名", ErrConflict)
		}
	}
	visited := map[string]bool{candidate.ID: true}
	for parent := candidate.ParentID; parent != ""; {
		if visited[parent] {
			return fmt.Errorf("%w: 分组不能移动到自身或其子分组", ErrConflict)
		}
		visited[parent] = true
		next, ok := parents[parent]
		if !ok {
			return fmt.Errorf("%w: 上级分组不存在", ErrInvalid)
		}
		parent = next
	}
	return nil
}

func CanDeleteGroup(id string, groups []Group, nodes []Node) error {
	for _, g := range groups {
		if g.ParentID == id {
			return fmt.Errorf("%w: 请先移动此分组的子分组", ErrConflict)
		}
	}
	for _, n := range nodes {
		if n.GroupID == id {
			return fmt.Errorf("%w: 请先将分组内的节点移出", ErrConflict)
		}
	}
	return nil
}
