package repository

import (
	"context"
	"time"

	"kun-galgame-patch-api/internal/infrastructure/database"
	"kun-galgame-patch-api/internal/platform/auth/model"
	"kun-galgame-patch-api/internal/platform/auth/repository/sqlcgen"
)

type AuthRepository struct {
	q *sqlcgen.Queries
}

func New(db database.Conn) *AuthRepository {
	return &AuthRepository{q: sqlcgen.New(db)}
}

func (r *AuthRepository) FindUserByID(ctx context.Context, id int) (*model.User, error) {
	u, err := r.q.GetUser(ctx, id)
	if err != nil {
		return nil, err
	}
	user := model.User(u)
	return &user, nil
}

// CreateUser leaves an existing row alone.
func (r *AuthRepository) CreateUser(ctx context.Context, u *model.User) error {
	return r.q.CreateUser(ctx, sqlcgen.CreateUserParams{
		ID: u.ID, IP: u.IP, Moemoepoint: u.Moemoepoint, LastLoginTime: u.LastLoginTime,
	})
}

func (r *AuthRepository) RecordLogin(ctx context.Context, id int, ip string, at time.Time) error {
	return r.q.RecordLogin(ctx, sqlcgen.RecordLoginParams{ID: id, IP: ip, LastLoginTime: at.Format(time.RFC3339)})
}

// SetMoemoepoint keeps the cached balance at what OAuth last answered.
func (r *AuthRepository) SetMoemoepoint(ctx context.Context, id, balance int) error {
	return r.q.SetMoemoepoint(ctx, sqlcgen.SetMoemoepointParams{ID: id, Balance: balance})
}

// ResetDaily starts a new day for the check-in and the upload quotas.
func (r *AuthRepository) ResetDaily(ctx context.Context) (int64, error) {
	return r.q.ResetDaily(ctx)
}
