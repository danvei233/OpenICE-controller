package store

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/danvei233/OpenICE-controller/Controller/internal/domain"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type nodeRow struct {
	ID       string `gorm:"primaryKey;size:40"`
	Name     string
	Endpoint string
	GroupID  string   `gorm:"index;size:40"`
	Tags     []string `gorm:"serializer:json;type:text"`
	Status   string
	Version  string
	Platform string
	Debug    bool
	LastSeen *time.Time
	Error    string
	Secret   []byte
	CAPEM    string `gorm:"type:text"`
	Revision uint64
}

type groupRow domain.Group

type auditRow domain.Audit

type taskRow struct {
	ID        string `gorm:"primaryKey;size:40"`
	AgentID   string `gorm:"index:idx_task_node_status;size:40"`
	Kind      string
	Target    string
	Status    string `gorm:"index:idx_task_node_status;index;size:24"`
	Code      string
	Error     string
	Actor     string
	Revision  uint64
	Payload   []byte
	CreatedAt time.Time `gorm:"index;autoCreateTime:false"`
	UpdatedAt time.Time `gorm:"autoUpdateTime:false"`
}

func (nodeRow) TableName() string  { return "agents" }
func (groupRow) TableName() string { return "agent_groups" }
func (auditRow) TableName() string { return "audit_logs" }
func (taskRow) TableName() string  { return "tasks" }

type Store struct {
	db     *gorm.DB
	sql    *sql.DB
	cipher cipher.AEAD
	writes sync.Mutex
}

func Open(path string, key []byte) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("controller encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	db, err := gorm.Open(sqlite.Open(filepath.ToSlash(path)), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, err
	}
	raw, err := db.DB()
	if err != nil {
		return nil, err
	}
	raw.SetMaxOpenConns(1)
	for _, q := range []string{"PRAGMA busy_timeout = 5000", "PRAGMA foreign_keys = ON", "PRAGMA journal_mode = WAL"} {
		if err = db.Exec(q).Error; err != nil {
			raw.Close()
			return nil, err
		}
	}
	if err = db.AutoMigrate(&nodeRow{}, &groupRow{}, &auditRow{}, &taskRow{}); err != nil {
		raw.Close()
		return nil, err
	}
	return &Store{db: db, sql: raw, cipher: aead}, nil
}
func (s *Store) Close() error { return s.sql.Close() }
func (s *Store) seal(scope, id string, data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	return s.cipher.Seal(nil, nil, data, []byte(scope+":"+id))
}
func (s *Store) unseal(scope, id string, data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, nil
	}
	return s.cipher.Open(nil, nil, data, []byte(scope+":"+id))
}
func missing(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrMissing
	}
	return err
}
func (s *Store) write(ctx context.Context, fn func(*gorm.DB) error) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	return s.db.WithContext(ctx).Transaction(fn)
}

type directory struct {
	db    *gorm.DB
	store *Store
}

func (s *Store) Directory(ctx context.Context, write bool, fn func(application.DirectoryTx) error) error {
	run := func(db *gorm.DB) error { return fn(directory{db, s}) }
	if write {
		return s.write(ctx, run)
	}
	return s.db.WithContext(ctx).Transaction(run)
}
func (r nodeRow) public() domain.Node {
	tags := r.Tags
	if tags == nil {
		tags = []string{}
	}
	return domain.Node{ID: r.ID, Name: r.Name, Endpoint: r.Endpoint, GroupID: r.GroupID, Tags: tags, Status: r.Status, Version: r.Version, Platform: r.Platform, Debug: r.Debug, LastSeen: r.LastSeen, Error: r.Error, Revision: r.Revision}
}
func (d directory) Nodes() ([]domain.Node, error) {
	rows := []nodeRow{}
	if err := d.db.Omit("secret", "ca_pem").Order("name, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.Node, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.public())
	}
	return out, nil
}
func (d directory) Node(id string) (domain.Node, error) {
	var r nodeRow
	if err := d.db.First(&r, "id = ?", id).Error; err != nil {
		return domain.Node{}, missing(err)
	}
	secret, err := d.store.unseal("agent", r.ID, r.Secret)
	if err != nil {
		return domain.Node{}, fmt.Errorf("decrypt agent credentials: %w", err)
	}
	n := r.public()
	n.Secret = string(secret)
	n.CAPEM = r.CAPEM
	return n, nil
}
func (d directory) PutNode(n domain.Node) error {
	r := nodeRow{ID: n.ID, Name: n.Name, Endpoint: n.Endpoint, GroupID: n.GroupID, Tags: n.Tags, Status: n.Status, Version: n.Version, Platform: n.Platform, Debug: n.Debug, LastSeen: n.LastSeen, Error: n.Error, Secret: d.store.seal("agent", n.ID, []byte(n.Secret)), CAPEM: n.CAPEM, Revision: n.Revision}
	return d.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&r).Error
}
func (d directory) DeleteNode(id string) error {
	var active int64
	if err := d.db.Model(&taskRow{}).Where("agent_id = ? AND status IN ?", id, []string{domain.Queued, domain.Running}).Count(&active).Error; err != nil {
		return err
	}
	if active != 0 {
		return fmt.Errorf("%w: 节点仍有待处理任务", domain.ErrConflict)
	}
	return d.db.Delete(&nodeRow{}, "id = ?", id).Error
}
func (d directory) Groups() ([]domain.Group, error) {
	rows := []groupRow{}
	if err := d.db.Order("name, id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.Group, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.Group(r))
	}
	return out, nil
}
func (d directory) PutGroup(g domain.Group) error {
	r := groupRow(g)
	return d.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&r).Error
}
func (d directory) DeleteGroup(id string) error { return d.db.Delete(&groupRow{}, "id = ?", id).Error }
func (d directory) Audit(a domain.Audit) error  { r := auditRow(a); return d.db.Create(&r).Error }
func (s *Store) Observe(ctx context.Context, n domain.Node) error {
	out := s.db.WithContext(ctx).Model(&nodeRow{}).Where("id = ? AND revision = ?", n.ID, n.Revision).Updates(map[string]any{"status": n.Status, "version": n.Version, "platform": n.Platform, "debug": n.Debug, "last_seen": n.LastSeen, "error": n.Error})
	if out.Error != nil {
		return out.Error
	}
	if out.RowsAffected == 0 {
		return domain.ErrConflict
	}
	return nil
}

func (s *Store) CreateTask(ctx context.Context, t domain.Task, a domain.Audit) error {
	return s.write(ctx, func(db *gorm.DB) error {
		var n nodeRow
		if err := db.Select("id", "revision").First(&n, "id = ?", t.AgentID).Error; err != nil {
			return missing(err)
		}
		if n.Revision != t.Revision {
			return domain.ErrConflict
		}
		active := []string{domain.Queued, domain.Running}
		if t.Kind == "vm.power" {
			var pending int64
			if err := db.Model(&taskRow{}).Where("agent_id = ? AND kind = ? AND target = ? AND status IN ?", t.AgentID, t.Kind, t.Target, active).Count(&pending).Error; err != nil {
				return err
			}
			if pending > 0 {
				return fmt.Errorf("%w: 此虚拟机已有电源任务在执行或排队", domain.ErrConflict)
			}
		}
		var queued int64
		if err := db.Model(&taskRow{}).Where("status IN ?", active).Count(&queued).Error; err != nil {
			return err
		}
		if queued >= 512 || (strings.HasPrefix(t.Actor, "console:") && queued >= 384) {
			return fmt.Errorf("%w: 任务队列繁忙，请稍后再试", domain.ErrConflict)
		}
		r := taskRow{ID: t.ID, AgentID: t.AgentID, Kind: t.Kind, Target: t.Target, Status: t.Status, CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, Actor: t.Actor, Revision: t.Revision, Payload: s.seal("task", t.ID, t.Payload)}
		if err := db.Create(&r).Error; err != nil {
			return err
		}
		return directory{db, s}.Audit(a)
	})
}
func (r taskRow) task() domain.Task {
	return domain.Task{ID: r.ID, AgentID: r.AgentID, Kind: r.Kind, Target: r.Target, Status: r.Status, Code: r.Code, Error: r.Error, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Actor: r.Actor, Revision: r.Revision}
}
func (s *Store) ClaimTask(ctx context.Context) (domain.Task, error) {
	var out domain.Task
	err := s.write(ctx, func(db *gorm.DB) error {
		var r taskRow
		pending := db.Model(&taskRow{}).Select("agent_id").Where("status = ?", domain.Running)
		if err := db.Where("status = ? AND agent_id NOT IN (?)", domain.Queued, pending).Order("created_at, id").First(&r).Error; err != nil {
			return missing(err)
		}
		r.Status = domain.Running
		r.UpdatedAt = time.Now().UTC()
		out = r.task()
		payload, err := s.unseal("task", r.ID, r.Payload)
		if err != nil {
			out.Code = "TASK_PAYLOAD_UNAVAILABLE"
		} else {
			out.Payload = json.RawMessage(payload)
		}
		return db.Model(&taskRow{}).Where("id = ?", r.ID).Updates(map[string]any{"status": out.Status, "updated_at": out.UpdatedAt}).Error
	})
	return out, err
}
func (s *Store) FinishTask(ctx context.Context, t domain.Task, a domain.Audit) error {
	return s.write(ctx, func(db *gorm.DB) error {
		res := db.Model(&taskRow{}).Where("id = ? AND status = ?", t.ID, domain.Running).Updates(map[string]any{"status": t.Status, "code": t.Code, "error": t.Error, "updated_at": t.UpdatedAt, "payload": nil})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domain.ErrConflict
		}
		return directory{db, s}.Audit(a)
	})
}
func (s *Store) RecoverTasks(ctx context.Context) error {
	return s.write(ctx, func(db *gorm.DB) error {
		var rows []taskRow
		if err := db.Omit("payload").Where("status = ?", domain.Running).Find(&rows).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		for _, r := range rows {
			if err := db.Model(&taskRow{}).Where("id = ?", r.ID).Updates(map[string]any{"status": domain.Unknown, "code": "INTERRUPTED", "error": "主控重启前操作结果尚未确认，请检查 Agent 实际状态", "updated_at": now, "payload": nil}).Error; err != nil {
				return err
			}
			if err := (directory{db, s}).Audit(domain.Audit{ID: "recover-" + r.ID, Actor: r.Actor, Action: r.Kind, Target: r.AgentID, Outcome: domain.Unknown, Time: now}); err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *Store) Tasks(ctx context.Context) ([]domain.Task, error) {
	rows := []taskRow{}
	if err := s.db.WithContext(ctx).Omit("payload").Order("created_at DESC, id DESC").Limit(250).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.Task, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.task())
	}
	return out, nil
}
func (s *Store) Task(ctx context.Context, id string) (domain.Task, error) {
	var r taskRow
	if err := s.db.WithContext(ctx).Omit("payload").First(&r, "id = ?", id).Error; err != nil {
		return domain.Task{}, missing(err)
	}
	return r.task(), nil
}
func (s *Store) AuditTrail(ctx context.Context) ([]domain.Audit, error) {
	rows := []auditRow{}
	if err := s.db.WithContext(ctx).Order("time DESC, id DESC").Limit(250).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.Audit, 0, len(rows))
	for _, r := range rows {
		out = append(out, domain.Audit(r))
	}
	return out, nil
}
