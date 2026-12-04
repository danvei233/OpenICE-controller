package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openice/examples/presentation/lookupv1"
)

type virtualMachine struct {
	ID           string     `json:"id" gorm:"primaryKey"`
	Name         string     `json:"name"`
	OS           string     `json:"os"`
	State        string     `json:"state"`
	VCPU         int        `json:"vcpu"`
	MemoryGiB    int        `json:"memory_gib"`
	DiskGiB      int        `json:"disk_gib"`
	CPUPercent   int        `json:"cpu_percent"`
	LastAction   string     `json:"last_action"`
	LastActionAt *time.Time `json:"last_action_at"`
}

type vmLab struct{ db *gorm.DB }

func openLab(ctx context.Context, db *gorm.DB) (*vmLab, error) {
	dbCtx := db.WithContext(ctx)
	if err := dbCtx.AutoMigrate(&virtualMachine{}); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	seeds := []virtualMachine{
		{ID: "win-build", Name: "WIN-BUILD-01", OS: "Windows Server 2025", State: "running", VCPU: 8, MemoryGiB: 16, DiskGiB: 160, CPUPercent: 24, LastAction: "start", LastActionAt: &now},
		{ID: "ubuntu-web", Name: "UBUNTU-WEB-01", OS: "Ubuntu 24.04 LTS", State: "running", VCPU: 4, MemoryGiB: 8, DiskGiB: 80, CPUPercent: 12, LastAction: "start", LastActionAt: &now},
		{ID: "debian-db", Name: "DEBIAN-DB-01", OS: "Debian 12", State: "running", VCPU: 4, MemoryGiB: 8, DiskGiB: 120, CPUPercent: 18, LastAction: "start", LastActionAt: &now},
		{ID: "qa-client", Name: "QA-WIN11-02", OS: "Windows 11", State: "paused", VCPU: 4, MemoryGiB: 8, DiskGiB: 100, CPUPercent: 11, LastAction: "pause", LastActionAt: &now},
		{ID: "backup-node", Name: "BACKUP-NODE-01", OS: "Windows Server 2022", State: "off", VCPU: 4, MemoryGiB: 8, DiskGiB: 160, CPUPercent: 7},
		{ID: "dev-sandbox", Name: "DEV-SANDBOX-01", OS: "Ubuntu 24.04 LTS", State: "off", VCPU: 2, MemoryGiB: 4, DiskGiB: 64, CPUPercent: 9},
	}
	if err := dbCtx.Clauses(clause.OnConflict{DoNothing: true}).Create(&seeds).Error; err != nil {
		return nil, err
	}
	return &vmLab{db: db}, nil
}

func (l *vmLab) list(ctx context.Context) ([]virtualMachine, error) {
	list := []virtualMachine{}
	err := l.db.WithContext(ctx).Order("name").Find(&list).Error
	return list, err
}

func (l *vmLab) lookup(ctx context.Context, req *lookupv1.LookupRequest) (*lookupv1.LookupResponse, error) {
	var vm virtualMachine
	if err := l.db.WithContext(ctx).First(&vm, "id = ?", req.GetVmId()).Error; err != nil {
		return nil, err
	}
	return &lookupv1.LookupResponse{VmId: vm.ID, Name: vm.Name, State: vm.State, RequestId: req.GetRequestId()}, nil
}

func powerTransition(state, op string) (string, bool) {
	switch op {
	case "start":
		return "running", state == "off"
	case "shutdown":
		return "off", state == "running"
	case "power_off":
		return "off", state == "running" || state == "paused"
	case "pause":
		return "paused", state == "running"
	case "resume":
		return "running", state == "paused"
	case "restart":
		return "running", state == "running"
	default:
		return "", false
	}
}

func (l *vmLab) power(ctx context.Context, id, op string) error {
	return l.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var vm virtualMachine
		if err := tx.First(&vm, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("未找到虚拟机")
			}
			return err
		}
		next, ok := powerTransition(vm.State, op)
		if !ok {
			return fmt.Errorf("操作 %s 与虚拟机当前状态不匹配", op)
		}
		return tx.Model(&vm).Updates(map[string]any{"state": next, "last_action": op, "last_action_at": time.Now().UTC()}).Error
	})
}

func (l *vmLab) powerCall(ctx context.Context, input json.RawMessage) (any, error) {
	var req struct {
		ID     string `json:"id"`
		Action string `json:"action"`
	}
	if err := json.Unmarshal(input, &req); err != nil || req.ID == "" || req.Action == "" {
		return nil, errors.New("请提供虚拟机 ID 和电源操作")
	}
	if err := l.power(ctx, req.ID, req.Action); err != nil {
		return nil, err
	}
	return l.list(ctx)
}
