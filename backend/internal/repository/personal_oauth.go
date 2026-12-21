package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type personalOAuthRepository struct{ db *sql.DB }

func NewPersonalOAuthRepository(db *sql.DB) service.PersonalOAuthRepository {
	return &personalOAuthRepository{db: db}
}

// Profile creation is not idempotent upstream. Hold only this customer's row
// while registering, so simultaneous tabs cannot create competing profiles.
func (r *personalOAuthRepository) ClaudeProfile(ctx context.Context, uid int64, clientID string, create func() (string, error)) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `INSERT INTO supplier_claude_customers (user_id,client_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, uid, clientID); err != nil {
		return "", err
	}
	var profile string
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(profile_id,'') FROM supplier_claude_customers
	  WHERE user_id=$1 AND client_id=$2 FOR UPDATE`, uid, clientID).Scan(&profile); err != nil {
		return "", err
	}
	if profile == "" {
		profile, err = create()
		if err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE supplier_claude_customers SET profile_id=$3 WHERE user_id=$1 AND client_id=$2`, uid, clientID, profile); err != nil {
			return "", err
		}
	}
	return profile, tx.Commit()
}

func linkError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrPersonalLinkChanged
	}
	return err
}

func (r *personalOAuthRepository) AddLink(ctx context.Context, l *service.PersonalOAuthLink) error {
	// Only acknowledge the same active identity. Never recreate a disconnected link.
	if l.ID != 0 && l.Mode == "identity" && l.Status == "identity" {
		return linkError(r.db.QueryRowContext(ctx, "UPDATE supplier_oauth_links SET last_used_at=NOW() WHERE id=$1 AND user_id=$2 AND platform=$3 AND binding=$4 AND mode='identity' AND status='identity' RETURNING created_at,last_used_at",
			l.ID, l.UserID, l.Platform, l.Binding).Scan(&l.CreatedAt, &l.LastUsedAt))
	}
	return linkError(r.db.QueryRowContext(ctx, `INSERT INTO supplier_oauth_links
		(user_id,platform,mode,status,binding,sealed) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT DO NOTHING RETURNING id,created_at`, l.UserID, l.Platform, l.Mode, l.Status, l.Binding, l.Sealed).Scan(&l.ID, &l.CreatedAt))
}

func (r *personalOAuthRepository) ListLinks(ctx context.Context, owner int64, status string, limit, offset int) ([]service.PersonalOAuthLink, int, error) {
	// No secret columns in either owner or administrator lists.
	const filter = ` FROM supplier_oauth_links WHERE ($1::bigint=0 OR user_id=$1) AND
		($2::text='' OR status=$2 OR ($2='mine' AND status <> 'disconnected') OR
		($2='active' AND status IN ('identity','approved','pending')))`
	var total int
	if err := r.db.QueryRowContext(ctx, `SELECT count(*)`+filter, owner, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,user_id,platform,mode,status,created_at,last_used_at,requests,input_tokens,output_tokens`+filter+`
		ORDER BY CASE WHEN status IN ('identity','pending','approved') THEN 0 ELSE 1 END,id DESC LIMIT $3 OFFSET $4`, owner, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	links := []service.PersonalOAuthLink{}
	for rows.Next() {
		var l service.PersonalOAuthLink
		if err = rows.Scan(&l.ID, &l.UserID, &l.Platform, &l.Mode, &l.Status, &l.CreatedAt, &l.LastUsedAt, &l.Requests, &l.InputTokens, &l.OutputTokens); err != nil {
			return nil, 0, err
		}
		links = append(links, l)
	}
	return links, total, rows.Err()
}

func scanPersonalGrant(row *sql.Row) (*service.PersonalOAuthLink, error) {
	var l service.PersonalOAuthLink
	err := row.Scan(&l.ID, &l.UserID, &l.Platform, &l.Mode, &l.Status, &l.Binding, &l.Sealed)
	if err != nil {
		return nil, linkError(err)
	}
	return &l, nil
}

func (r *personalOAuthRepository) ReviewLink(ctx context.Context, id, reviewerID int64, approve bool) (*service.PersonalOAuthLink, error) {
	if approve {
		err := r.db.QueryRowContext(ctx, `UPDATE supplier_oauth_links SET status='approved',reviewer_id=$2,
		  reviewed_at=NOW() WHERE id=$1 AND status='pending' AND user_id<>$2 RETURNING id`, id, reviewerID).Scan(&id)
		return nil, linkError(err)
	}
	// Return the former grant for provider revocation only to the service.
	return scanPersonalGrant(r.db.QueryRowContext(ctx, `WITH old AS (
	    SELECT * FROM supplier_oauth_links WHERE id=$1 AND user_id<>$2 AND status='pending' FOR UPDATE
	  ) UPDATE supplier_oauth_links l SET status='rejected',reviewer_id=$2,reviewed_at=NOW(),sealed=''
	    FROM old WHERE l.id=old.id RETURNING old.id,old.user_id,old.platform,old.mode,old.status,old.binding,old.sealed`, id, reviewerID))
}

func (r *personalOAuthRepository) RemoveLink(ctx context.Context, id, userID int64) (*service.PersonalOAuthLink, error) {
	return scanPersonalGrant(r.db.QueryRowContext(ctx, `WITH old AS (
	    SELECT * FROM supplier_oauth_links WHERE id=$1 AND user_id=$2 AND status<>'disconnected' FOR UPDATE
	  ) UPDATE supplier_oauth_links l SET status='disconnected',disconnected_at=NOW(),sealed='',
	    binding=CASE WHEN old.mode='identity' THEN repeat('0',64) ELSE old.binding END
	    FROM old WHERE l.id=old.id RETURNING old.id,old.user_id,old.platform,old.mode,old.status,old.binding,old.sealed`, id, userID))
}

// Serialize use of one-time refresh tokens across application replicas.
// A crashed process cannot block an account indefinitely.
func (r *personalOAuthRepository) ClaimLink(ctx context.Context, id, userID int64, lease string) (*service.PersonalOAuthLink, error) {
	return scanPersonalGrant(r.db.QueryRowContext(ctx, `UPDATE supplier_oauth_links SET lease_id=$3,lease_until=NOW()+interval '2 minutes'
		WHERE id=$1 AND user_id=$2 AND status='approved' AND (lease_until IS NULL OR lease_until<NOW())
		RETURNING id,user_id,platform,mode,status,binding,sealed`, id, userID, lease))
}

func (r *personalOAuthRepository) SaveLinkGrant(ctx context.Context, id, userID int64, lease, sealed string) error {
	return linkError(r.db.QueryRowContext(ctx, `UPDATE supplier_oauth_links SET sealed=$4 WHERE id=$1 AND user_id=$2
	  AND status='approved' AND lease_id=$3 AND lease_until>NOW() RETURNING id`, id, userID, lease, sealed).Scan(&id))
}

func (r *personalOAuthRepository) FinishLink(ctx context.Context, id, userID int64, lease string, usage *service.PersonalOAuthAnswer) error {
	var requests, input, output int64
	var at *time.Time
	if usage != nil {
		now := time.Now()
		requests, input, output, at = 1, usage.InputTokens, usage.OutputTokens, &now
	}
	// A request that finished during withdrawal may still have been billed.
	// Only update counters and clear our own lease. Never restore credentials.
	return linkError(r.db.QueryRowContext(ctx, `UPDATE supplier_oauth_links SET lease_id=NULL,lease_until=NULL,
		requests=requests+$4,input_tokens=input_tokens+$5,output_tokens=output_tokens+$6,
		last_used_at=COALESCE($7,last_used_at) WHERE id=$1 AND user_id=$2 AND lease_id=$3 RETURNING id`,
		id, userID, lease, requests, input, output, at).Scan(&id))
}
