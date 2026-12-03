//go:build unit

package service

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type balanceOnlyUserRepo struct {
	UserRepository
	balance float64
	err     error
	called  bool
}

func (r *balanceOnlyUserRepo) GetBalanceByID(context.Context, int64) (float64, error) {
	r.called = true
	return r.balance, r.err
}

func TestGetBalanceByIDUsesNarrowReader(t *testing.T) {
	repo := &balanceOnlyUserRepo{balance: 12.34}
	service := NewUserService(repo, nil, nil, nil)

	balance, err := service.GetBalanceByID(context.Background(), 42)

	require.NoError(t, err)
	require.Equal(t, 12.34, balance)
	require.True(t, repo.called)
}

func TestGetBalanceByIDPreservesUnderlyingError(t *testing.T) {
	want := errors.New("database read failed")
	repo := &balanceOnlyUserRepo{err: want}
	service := NewUserService(repo, nil, nil, nil)

	_, err := service.GetBalanceByID(context.Background(), 42)

	require.ErrorIs(t, err, want)
	require.True(t, repo.called)
}

func TestGetBalanceByIDFallsBackForLegacyRepository(t *testing.T) {
	repo := &mockUserRepo{getByIDUser: &User{Balance: 56.78}}
	service := NewUserService(repo, nil, nil, nil)

	balance, err := service.GetBalanceByID(context.Background(), 42)

	require.NoError(t, err)
	require.Equal(t, 56.78, balance)
}
