package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type userUpstreamRouteRepository struct{ db *sql.DB }

func NewUserUpstreamRouteRepository(db *sql.DB) service.UserUpstreamRouteRepository {
	return &userUpstreamRouteRepository{db: db}
}

const userUpstreamRouteColumns = `id,group_id,user_id,account_ids,enabled,revision,updated_at,allow_paused_accounts`

type userUpstreamRowScanner interface{ Scan(...any) error }

func scanUserUpstreamRoute(row userUpstreamRowScanner) (*service.UserUpstreamRoute, error) {
	r := &service.UserUpstreamRoute{}
	var ids []byte
	if err := row.Scan(&r.ID, &r.GroupID, &r.UserID, &ids, &r.Enabled, &r.Revision, &r.UpdatedAt, &r.AllowPausedAccounts); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(ids, &r.AccountIDs); err != nil {
		return nil, err
	}
	return r, nil
}
func (r *userUpstreamRouteRepository) ListByGroup(ctx context.Context, id int64) ([]service.UserUpstreamRoute, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT r.id,r.group_id,r.user_id,r.account_ids,r.enabled,r.revision,r.updated_at,COALESCE(u.email,''),r.allow_paused_accounts FROM hongai_user_upstream_routes r LEFT JOIN users u ON u.id=r.user_id WHERE r.group_id=$1 AND r.deleted_at IS NULL ORDER BY r.user_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []service.UserUpstreamRoute{}
	for rows.Next() {
		rule := &service.UserUpstreamRoute{}
		var ids []byte
		if err := rows.Scan(&rule.ID, &rule.GroupID, &rule.UserID, &ids, &rule.Enabled, &rule.Revision, &rule.UpdatedAt, &rule.UserEmail, &rule.AllowPausedAccounts); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(ids, &rule.AccountIDs); err != nil {
			return nil, err
		}
		result = append(result, *rule)
	}
	return result, rows.Err()
}
func (r *userUpstreamRouteRepository) Put(ctx context.Context, rule *service.UserUpstreamRoute, expected int64) (*service.UserUpstreamRoute, error) {
	ids, err := json.Marshal(rule.AccountIDs)
	if err != nil {
		return nil, err
	}
	var row *sql.Row
	if expected == 0 {
		row = r.db.QueryRowContext(ctx, `INSERT INTO hongai_user_upstream_routes (group_id,user_id,account_ids,enabled,allow_paused_accounts) VALUES($1,$2,$3::jsonb,$4,$5)
            ON CONFLICT(group_id,user_id) DO UPDATE SET account_ids=EXCLUDED.account_ids,enabled=EXCLUDED.enabled,allow_paused_accounts=EXCLUDED.allow_paused_accounts,deleted_at=NULL,revision=hongai_user_upstream_routes.revision+1,updated_at=NOW()
            WHERE hongai_user_upstream_routes.deleted_at IS NOT NULL RETURNING `+userUpstreamRouteColumns, rule.GroupID, rule.UserID, string(ids), rule.Enabled, rule.AllowPausedAccounts)
	} else {
		row = r.db.QueryRowContext(ctx, `UPDATE hongai_user_upstream_routes SET account_ids=$3::jsonb,enabled=$4,allow_paused_accounts=$6,revision=revision+1,updated_at=NOW()
            WHERE group_id=$1 AND user_id=$2 AND revision=$5 AND deleted_at IS NULL RETURNING `+userUpstreamRouteColumns, rule.GroupID, rule.UserID, string(ids), rule.Enabled, expected, rule.AllowPausedAccounts)
	}
	result, err := scanUserUpstreamRoute(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrUserUpstreamRouteConflict
	}
	return result, err
}
func (r *userUpstreamRouteRepository) Delete(ctx context.Context, groupID, userID, revision int64) error {
	result, err := r.db.ExecContext(ctx, `UPDATE hongai_user_upstream_routes SET deleted_at=NOW(),enabled=FALSE,revision=revision+1,updated_at=NOW() WHERE group_id=$1 AND user_id=$2 AND revision=$3 AND deleted_at IS NULL`, groupID, userID, revision)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return service.ErrUserUpstreamRouteConflict
	}
	return err
}
