package application

import (
	"context"
	"encoding/json"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
)

type DirectoryTx interface {
	Nodes() ([]domain.Node, error)
	Node(id string) (domain.Node, error)
	PutNode(domain.Node) error
	DeleteNode(id string) error
	Groups() ([]domain.Group, error)
	PutGroup(domain.Group) error
	DeleteGroup(id string) error
	Audit(domain.Audit) error
}

type Repository interface {
	Directory(ctx context.Context, write bool, fn func(DirectoryTx) error) error
	Observe(ctx context.Context, node domain.Node) error
	CreateTask(context.Context, domain.Task, domain.Audit) error
	ClaimTask(context.Context) (domain.Task, error)
	FinishTask(context.Context, domain.Task, domain.Audit) error
	RecoverTasks(context.Context) error
	Tasks(context.Context) ([]domain.Task, error)
	Task(context.Context, string) (domain.Task, error)
	AuditTrail(context.Context) ([]domain.Audit, error)
}

type Remote interface {
	Validate(domain.Node) error
	Request(context.Context, domain.Node, string, string, json.RawMessage) (json.RawMessage, error)
}

type RemoteError struct {
	Code, Message string
	Status        int
	Uncertain     bool
}

func (e *RemoteError) Error() string { return e.Message }

type Service struct {
	repo   Repository
	remote Remote
	wake   chan struct{}
	now    func() time.Time
}

func New(repo Repository, remote Remote) *Service {
	return &Service{repo: repo, remote: remote, wake: make(chan struct{}, 1), now: func() time.Time { return time.Now().UTC() }}
}
