package repository

import (
	"context"
	"database/sql"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type ticketDB interface {
	sqlExecutor
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type ticketRepository struct{ db ticketDB }

func NewTicketRepository(db *sql.DB) service.TicketRepository {
	return &ticketRepository{db: db}
}

// A ticket and its first message are always written together.
func (r *ticketRepository) Create(ctx context.Context, userID int64, subject, body string) (int64, error) {
	var id int64
	err := r.db.QueryRowContext(ctx, `
		WITH opened AS (
			INSERT INTO support_tickets (user_id, subject) VALUES ($1, $2) RETURNING id, user_id
		)
		INSERT INTO support_messages (ticket_id, author_id, from_admin, body)
		SELECT id, user_id, false, $3 FROM opened RETURNING ticket_id`, userID, subject, body).Scan(&id)
	return id, err
}

func (r *ticketRepository) List(ctx context.Context, actor service.TicketActor, status string, page pagination.PaginationParams) ([]service.Ticket, int64, error) {
	const filter = ` WHERE (t.user_id = $1 OR $2) AND ($3 = '' OR t.status = $3)`
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM support_tickets t"+filter, actor.UserID, actor.Admin, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT t.id, t.subject, t.status, t.created_at, t.updated_at, CASE WHEN $2 THEN u.email ELSE '' END
		FROM support_tickets t JOIN users u ON u.id = t.user_id`+filter+`
		ORDER BY t.updated_at DESC, t.id DESC LIMIT $4 OFFSET $5`,
		actor.UserID, actor.Admin, status, page.Limit(), page.Offset())
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.Ticket, 0)
	for rows.Next() {
		var t service.Ticket
		if err := rows.Scan(&t.ID, &t.Subject, &t.Status, &t.CreatedAt, &t.UpdatedAt, &t.Email); err != nil {
			return nil, 0, err
		}
		items = append(items, t)
	}
	return items, total, rows.Err()
}

func (r *ticketRepository) Messages(ctx context.Context, actor service.TicketActor, ticketID, before int64) ([]service.TicketMessage, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT m.id, m.from_admin, m.body, m.created_at
		FROM support_messages m JOIN support_tickets t ON t.id = m.ticket_id
		WHERE t.id = $1 AND (t.user_id = $2 OR $3) AND ($4::bigint = 0 OR m.id < $4)
		ORDER BY m.id DESC LIMIT 50`, ticketID, actor.UserID, actor.Admin, before)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]service.TicketMessage, 0)
	for rows.Next() {
		var m service.TicketMessage
		if err := rows.Scan(&m.ID, &m.FromAdmin, &m.Body, &m.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 && before == 0 {
		return nil, service.ErrTicketNotFound
	}
	return items, nil
}

func (r *ticketRepository) Reply(ctx context.Context, actor service.TicketActor, ticketID int64, body string) error {
	result, err := r.db.ExecContext(ctx, `
		WITH updated AS (
			UPDATE support_tickets SET updated_at = NOW()
			WHERE id = $1 AND (user_id = $2 OR $3) RETURNING id
		)
		INSERT INTO support_messages (ticket_id, author_id, from_admin, body)
		SELECT id, $2, $3, $4 FROM updated`, ticketID, actor.UserID, actor.Admin, body)
	return ticketResult(result, err)
}

func (r *ticketRepository) SetStatus(ctx context.Context, ticketID int64, status string) error {
	result, err := r.db.ExecContext(ctx, "UPDATE support_tickets SET status = $2, updated_at = NOW() WHERE id = $1", ticketID, status)
	return ticketResult(result, err)
}

func ticketResult(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return service.ErrTicketNotFound
	}
	return nil
}
