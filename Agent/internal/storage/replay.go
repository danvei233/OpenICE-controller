package storage

import "gorm.io/gorm"

type replayRecord struct {
	ID  string `gorm:"primaryKey"`
	Exp int64  `gorm:"index"`
}

func (replayRecord) TableName() string { return "useds" }

type ReplayStore struct {
	db *gorm.DB
}

func NewReplayStore(db *gorm.DB) (*ReplayStore, error) {
	if err := db.AutoMigrate(&replayRecord{}); err != nil {
		return nil, err
	}
	return &ReplayStore{db: db}, nil
}

func (s *ReplayStore) Consume(key string, expiresAt int64) error {
	return s.db.Create(&replayRecord{ID: key, Exp: expiresAt}).Error
}

func (s *ReplayStore) Prune(expiredThrough int64) error {
	return s.db.Where("exp <= ?", expiredThrough).Delete(&replayRecord{}).Error
}
