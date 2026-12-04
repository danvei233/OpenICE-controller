package application

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
)

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

const echoPackage = "com.example.presentation"
const echoVMPath = "/p/" + echoPackage + "/vms"
const echoPowerPath = echoVMPath + "/:id/power"

func (s *Service) Probe(ctx context.Context, id string) (domain.Node, error) {
	n, err := s.Node(ctx, id)
	if err != nil {
		return n, err
	}
	raw, err := s.remote.Request(ctx, n, http.MethodGet, "/api/v1/status", nil)
	if err == nil {
		var status struct {
			Version  string
			Platform string
			Debug    bool
		}
		if json.Unmarshal(raw, &status) != nil || status.Version == "" || status.Platform == "" {
			err = &RemoteError{Code: "INCOMPATIBLE", Message: "Agent 状态接口缺少版本或平台"}
		} else {
			stamp := s.now()
			n.Status = domain.Online
			n.Version = status.Version
			n.Platform = status.Platform
			n.Debug = status.Debug
			n.LastSeen = &stamp
			n.Error = ""
		}
	}
	if err != nil {
		n.Status = domain.Offline
		n.Error = "Agent 当前不可达"
		var remote *RemoteError
		if errors.As(err, &remote) {
			n.Error = remote.Message
			switch remote.Code {
			case "AUTH_FAILED":
				n.Status = domain.AuthFailed
			case "TLS_ERROR":
				n.Status = domain.TLSFailed
			case "INCOMPATIBLE":
				n.Status = domain.Incompatible
			case "REMOTE_ERROR":
				if remote.Status == 404 || remote.Status == 405 {
					n.Status = domain.Incompatible
				}
			}
		}
	}
	return n, s.repo.Observe(ctx, n)
}

func (s *Service) RemoteRead(ctx context.Context, id, what, pkg string) (json.RawMessage, error) {
	n, err := s.Node(ctx, id)
	if err != nil {
		return nil, err
	}
	var path string
	switch what {
	case "plugins", "routes", "functions", "contracts", "logs":
		path = "/api/v1/" + what
	case "config":
		if !identifier.MatchString(pkg) {
			return nil, domain.ErrInvalid
		}
		path = "/api/v1/plugins/" + pkg + "/config"
	case "vms":
		if err = s.requireEchoRoute(ctx, n, http.MethodGet, echoVMPath, "此 Agent 未开放 Echo 模拟虚拟机列表"); err != nil {
			return nil, err
		}
		path = echoVMPath
	default:
		return nil, domain.ErrInvalid
	}
	return s.remote.Request(ctx, n, http.MethodGet, path, nil)
}

type remoteRoute struct {
	Package, Method, Path string
	Available             bool
}

func (s *Service) remoteRoutes(ctx context.Context, n domain.Node) ([]remoteRoute, error) {
	content, err := s.remote.Request(ctx, n, http.MethodGet, "/api/v1/routes", nil)
	if err != nil {
		return nil, err
	}
	var routes []remoteRoute
	if json.Unmarshal(content, &routes) != nil {
		return nil, &RemoteError{Code: "INCOMPATIBLE", Message: "Agent 路由目录格式不兼容"}
	}
	return routes, nil
}
func hasEchoRoute(routes []remoteRoute, method, path string) bool {
	for _, r := range routes {
		if r.Package == echoPackage && r.Method == method && r.Path == path && r.Available {
			return true
		}
	}
	return false
}
func (s *Service) requireEchoRoute(ctx context.Context, n domain.Node, method, path, unavailable string) error {
	routes, err := s.remoteRoutes(ctx, n)
	if err != nil {
		return err
	}
	if !hasEchoRoute(routes, method, path) {
		return &RemoteError{Code: "CAPABILITY_UNSUPPORTED", Status: 422, Message: unavailable}
	}
	return nil
}

type Operation struct {
	Kind, Target string
	Body         json.RawMessage
}

func (o Operation) target() (string, string, error) {
	if !identifier.MatchString(o.Target) {
		return "", "", domain.ErrInvalid
	}
	var path string
	switch o.Kind {
	case "plugin.state", "plugin.route", "plugin.config":
		if o.Target == "core" {
			return "", "", fmt.Errorf("%w: 内核由 Agent 自身管理", domain.ErrInvalid)
		}
		path = "/api/v1/plugins/" + o.Target + "/" + strings.TrimPrefix(o.Kind, "plugin.")
		return http.MethodPut, path, nil
	case "vm.power":
		return http.MethodPost, echoVMPath + "/" + o.Target + "/power", nil
	default:
		return "", "", domain.ErrInvalid
	}
}

func (s *Service) Submit(ctx context.Context, actor, id string, op Operation) (domain.Task, error) {
	return s.submit(ctx, actor, id, op, nil)
}

func (s *Service) submit(ctx context.Context, actor, id string, op Operation, revision *uint64) (domain.Task, error) {
	if _, _, err := op.target(); err != nil {
		return domain.Task{}, err
	}
	if len(op.Body) > 65536 || !json.Valid(op.Body) {
		return domain.Task{}, domain.ErrInvalid
	}
	n, err := s.Node(ctx, id)
	if err != nil {
		return domain.Task{}, err
	}
	if revision != nil && n.Revision != *revision {
		return domain.Task{}, ErrConsoleAccess
	}
	now := s.now()
	t := domain.Task{ID: rand.Text(), AgentID: id, Kind: op.Kind, Target: op.Target, Actor: actor, Revision: n.Revision, Payload: op.Body, Status: domain.Queued, CreatedAt: now, UpdatedAt: now}
	if err = s.repo.CreateTask(ctx, t, s.audit(actor, op.Kind, id+"/"+op.Target, domain.Queued)); err != nil {
		return domain.Task{}, err
	}
	s.signal()
	return t, nil
}
func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) Start(ctx context.Context, interval time.Duration, report func(error)) (func(), error) {
	if err := s.repo.RecoverTasks(ctx); err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			timer := time.NewTicker(time.Second)
			defer timer.Stop()
			for ctx.Err() == nil {
				job, err := s.repo.ClaimTask(ctx)
				if err == nil {
					s.signal()
					if err = s.execute(ctx, job); err != nil {
						report(err)
					}
					continue
				}
				if !errors.Is(err, domain.ErrMissing) && ctx.Err() == nil {
					report(err)
				}
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				case <-s.wake:
				}
			}
		})
	}
	if interval > 0 {
		workers.Go(func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					s.probeAll(ctx, report)
				}
			}
		})
	}
	return func() { stop(); workers.Wait() }, nil
}
func (s *Service) probeAll(ctx context.Context, report func(error)) {
	nodes, err := s.Nodes(ctx)
	if err != nil {
		if ctx.Err() == nil {
			report(err)
		}
		return
	}
	semaphore := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, n := range nodes {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case semaphore <- struct{}{}:
		}
		wg.Go(func() {
			defer func() { <-semaphore }()
			if _, err := s.Probe(ctx, n.ID); err != nil && ctx.Err() == nil && !errors.Is(err, domain.ErrMissing) && !errors.Is(err, domain.ErrConflict) {
				report(err)
			}
		})
	}
	wg.Wait()
}
func (s *Service) execute(ctx context.Context, t domain.Task) error {
	n, err := s.Node(ctx, t.AgentID)
	if err == nil && n.Revision != t.Revision {
		err = &RemoteError{Code: "CONNECTION_CHANGED", Message: "Agent 连接设置已更改，请重新提交操作"}
	}
	if err == nil && t.Code != "" {
		err = &RemoteError{Code: t.Code, Message: "任务参数无法读取"}
	}
	if err == nil {
		op := Operation{Kind: t.Kind, Target: t.Target, Body: t.Payload}
		var method, path string
		method, path, err = op.target()
		if err == nil && t.Kind == "vm.power" {
			err = s.requireEchoRoute(ctx, n, http.MethodPost, echoPowerPath, "此 Agent 未开放 Echo 模拟电源操作")
		}
		if err == nil {
			_, err = s.remote.Request(ctx, n, method, path, op.Body)
		}
	}
	t.Status = domain.Succeeded
	if err != nil {
		t.Status = domain.Failed
		t.Code = "TASK_FAILED"
		t.Error = "操作执行失败，请查看 Agent 状态"
		var remote *RemoteError
		if errors.As(err, &remote) {
			t.Code, t.Error = remote.Code, remote.Message
			if remote.Uncertain {
				t.Status = domain.Unknown
			}
		}
	}
	t.UpdatedAt = s.now()
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	return s.repo.FinishTask(finish, t, s.audit(t.Actor, t.Kind, t.AgentID+"/"+t.Target, t.Status))
}
