package application

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
)

type GroupChange struct{ Name, ParentID *string }
type NodeChange struct {
	Name, Endpoint, Secret, CAPEM, GroupID *string
	Tags                                   *[]string
}

func withDirectory[T any](ctx context.Context, r Repository, write bool, fn func(DirectoryTx) (T, error)) (T, error) {
	var out T
	err := r.Directory(ctx, write, func(tx DirectoryTx) error { var err error; out, err = fn(tx); return err })
	return out, err
}
func (s *Service) Nodes(ctx context.Context) ([]domain.Node, error) {
	return withDirectory(ctx, s.repo, false, DirectoryTx.Nodes)
}
func (s *Service) Node(ctx context.Context, id string) (domain.Node, error) {
	return withDirectory(ctx, s.repo, false, func(tx DirectoryTx) (domain.Node, error) { return tx.Node(id) })
}
func (s *Service) Groups(ctx context.Context) ([]domain.Group, error) {
	return withDirectory(ctx, s.repo, false, DirectoryTx.Groups)
}
func (s *Service) Tasks(ctx context.Context) ([]domain.Task, error) { return s.repo.Tasks(ctx) }
func (s *Service) Task(ctx context.Context, id string) (domain.Task, error) {
	return s.repo.Task(ctx, id)
}
func (s *Service) AuditTrail(ctx context.Context) ([]domain.Audit, error) {
	return s.repo.AuditTrail(ctx)
}
func (s *Service) Record(ctx context.Context, actor, action, target, outcome string) error {
	return s.repo.Directory(ctx, true, func(tx DirectoryTx) error { return tx.Audit(s.audit(actor, action, target, outcome)) })
}
func (s *Service) audit(actor, action, target, outcome string) domain.Audit {
	return domain.Audit{ID: rand.Text(), Actor: actor, Action: action, Target: target, Outcome: outcome, Time: s.now()}
}

func cleanName(value string, max int) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > max || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%w: 名称为空、过长或含控制字符", domain.ErrInvalid)
	}
	return value, nil
}
func (s *Service) SaveGroup(ctx context.Context, actor, id string, q GroupChange) (domain.Group, error) {
	return withDirectory(ctx, s.repo, true, func(tx DirectoryTx) (domain.Group, error) {
		groups, err := tx.Groups()
		if err != nil {
			return domain.Group{}, err
		}
		g := domain.Group{ID: id}
		action := "group.create"
		if id != "" {
			index := slices.IndexFunc(groups, func(group domain.Group) bool { return group.ID == id })
			if index < 0 {
				return domain.Group{}, domain.ErrMissing
			}
			g = groups[index]
			action = "group.update"
		} else {
			g.ID = rand.Text()
		}
		if q.Name != nil {
			g.Name = *q.Name
		}
		if g.Name, err = cleanName(g.Name, 70); err != nil {
			return domain.Group{}, err
		}
		if q.ParentID != nil {
			g.ParentID = *q.ParentID
		}
		if err = domain.ValidateGroup(g, groups); err != nil {
			return domain.Group{}, err
		}
		if err = tx.PutGroup(g); err != nil {
			return domain.Group{}, err
		}
		return g, tx.Audit(s.audit(actor, action, g.ID, domain.Succeeded))
	})
}
func existsGroup(id string, groups []domain.Group) bool {
	for _, g := range groups {
		if g.ID == id {
			return true
		}
	}
	return false
}
func (s *Service) DeleteGroup(ctx context.Context, actor, id string) error {
	return s.repo.Directory(ctx, true, func(tx DirectoryTx) error {
		groups, err := tx.Groups()
		if err != nil {
			return err
		}
		if !existsGroup(id, groups) {
			return domain.ErrMissing
		}
		nodes, err := tx.Nodes()
		if err != nil {
			return err
		}
		if err = domain.CanDeleteGroup(id, groups, nodes); err != nil {
			return err
		}
		if err = tx.DeleteGroup(id); err != nil {
			return err
		}
		return tx.Audit(s.audit(actor, "group.delete", id, domain.Succeeded))
	})
}
func (s *Service) SaveNode(ctx context.Context, actor, id string, q NodeChange) (domain.Node, error) {
	return withDirectory(ctx, s.repo, true, func(tx DirectoryTx) (domain.Node, error) {
		n := domain.Node{ID: rand.Text(), Status: domain.Unchecked, Tags: []string{}, Revision: 1}
		action := "agent.create"
		var err error
		if id != "" {
			n, err = tx.Node(id)
			if err != nil {
				return domain.Node{}, err
			}
			action = "agent.update"
		}
		priorEndpoint, priorSecret, priorCA := n.Endpoint, n.Secret, n.CAPEM
		if q.Name != nil {
			n.Name = *q.Name
		}
		n.Name, err = cleanName(n.Name, 100)
		if err != nil {
			return domain.Node{}, err
		}
		if q.Endpoint != nil {
			n.Endpoint = strings.TrimRight(strings.TrimSpace(*q.Endpoint), "/")
		}
		if q.Secret != nil && strings.TrimSpace(*q.Secret) != "" {
			n.Secret = strings.TrimSpace(*q.Secret)
		}
		if q.CAPEM != nil {
			n.CAPEM = strings.TrimSpace(*q.CAPEM)
		}
		if q.GroupID != nil {
			n.GroupID = *q.GroupID
			if n.GroupID != "" {
				groups, e := tx.Groups()
				if e != nil {
					return domain.Node{}, e
				}
				if !existsGroup(n.GroupID, groups) {
					return domain.Node{}, fmt.Errorf("%w: 分组不存在", domain.ErrInvalid)
				}
			}
		}
		if q.Tags != nil {
			if len(*q.Tags) > 24 {
				return domain.Node{}, fmt.Errorf("%w: 每台节点最多 24 个标签", domain.ErrInvalid)
			}
			n.Tags = []string{}
			seen := map[string]bool{}
			for _, tag := range *q.Tags {
				tag, e := cleanName(tag, 40)
				if e != nil {
					return domain.Node{}, e
				}
				key := strings.ToLower(tag)
				if !seen[key] {
					seen[key] = true
					n.Tags = append(n.Tags, tag)
				}
			}
		}
		if len(n.Endpoint) > 500 || len(n.CAPEM) > 64<<10 || len(n.Secret) > 128 {
			return domain.Node{}, fmt.Errorf("%w: 连接参数过长", domain.ErrInvalid)
		}
		if err = s.remote.Validate(n); err != nil {
			return domain.Node{}, err
		}
		wanted, _ := url.Parse(n.Endpoint)
		others, err := tx.Nodes()
		if err != nil {
			return domain.Node{}, err
		}
		for _, other := range others {
			old, _ := url.Parse(other.Endpoint)
			if other.ID != n.ID && wanted != nil && old != nil && strings.EqualFold(wanted.Host, old.Host) && wanted.Path == old.Path {
				return domain.Node{}, fmt.Errorf("%w: 已登记此 Agent 地址", domain.ErrConflict)
			}
		}
		if id != "" && (n.Endpoint != priorEndpoint || n.Secret != priorSecret || n.CAPEM != priorCA) {
			n.Revision++
			n.Status = domain.Unchecked
			n.Version = ""
			n.Platform = ""
			n.LastSeen = nil
			n.Debug = false
			n.Error = ""
		}
		if err = tx.PutNode(n); err != nil {
			return domain.Node{}, err
		}
		return n, tx.Audit(s.audit(actor, action, n.ID, domain.Succeeded))
	})
}
func (s *Service) DeleteNode(ctx context.Context, actor, id string) error {
	return s.repo.Directory(ctx, true, func(tx DirectoryTx) error {
		if _, err := tx.Node(id); err != nil {
			return err
		}
		if err := tx.DeleteNode(id); err != nil {
			return err
		}
		return tx.Audit(s.audit(actor, "agent.delete", id, domain.Succeeded))
	})
}
