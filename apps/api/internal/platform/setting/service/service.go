package service

import (
	"context"
	"errors"
	"sync"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/setting/sqlcgen"

	"github.com/jackc/pgx/v5"
)

const (
	KeyCreatorOnly        = "creator_only"
	KeyDlsiteLinkTemplate = "dlsite_link_template"
	KeyDlsiteCouponURL    = "dlsite_coupon_url"
)

// stringTTL bounds how long another instance keeps serving a value after an
// admin changes it; the writing instance sees it at once.
const stringTTL = 30 * time.Second

type cachedString struct {
	value string
	at    time.Time
}

type Service struct {
	q *sqlcgen.Queries

	mu      sync.Mutex
	strings map[string]cachedString
}

func New(db database.Conn) *Service {
	return &Service{q: sqlcgen.New(db), strings: map[string]cachedString{}}
}

func (s *Service) GetBool(ctx context.Context, key string) bool {
	value, err := s.q.GetSetting(ctx, key)
	return err == nil && value == "true"
}

func (s *Service) SetBool(ctx context.Context, key string, enabled bool, updatedBy int) error {
	val := "false"
	if enabled {
		val = "true"
	}
	return s.set(ctx, key, val, updatedBy)
}

// GetString is read on render paths (every game page asks for the DLsite
// template), so it is served from a short cache. A failed read keeps the last
// value rather than turning the feature off.
func (s *Service) GetString(ctx context.Context, key string) string {
	s.mu.Lock()
	c, ok := s.strings[key]
	s.mu.Unlock()
	if ok && time.Since(c.at) < stringTTL {
		return c.value
	}
	value, err := s.q.GetSetting(ctx, key)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return c.value
	}
	s.remember(key, value)
	return value
}

func (s *Service) SetString(ctx context.Context, key, value string, updatedBy int) error {
	if err := s.set(ctx, key, value, updatedBy); err != nil {
		return err
	}
	s.remember(key, value)
	return nil
}

func (s *Service) remember(key, value string) {
	s.mu.Lock()
	s.strings[key] = cachedString{value: value, at: time.Now()}
	s.mu.Unlock()
}

func (s *Service) set(ctx context.Context, key, value string, updatedBy int) error {
	return s.q.SetSetting(ctx, sqlcgen.SetSettingParams{Key: key, Value: value, UpdatedBy: &updatedBy})
}
