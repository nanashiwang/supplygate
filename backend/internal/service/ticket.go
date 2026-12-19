package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

var (
	ErrTicketNotFound = infraerrors.NotFound("TICKET_NOT_FOUND", "Ticket not found")
	errTicketStatus   = infraerrors.BadRequest("INVALID_TICKET_STATUS", "Invalid ticket status")
	errTicketMessage  = infraerrors.BadRequest("INVALID_TICKET_MESSAGE", "Enter a message of 1 to 4000 characters")
)

type Ticket struct {
	ID        int64     `json:"id"`
	Subject   string    `json:"subject"`
	Status    string    `json:"status"`
	Email     string    `json:"email,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type TicketMessage struct {
	ID        int64     `json:"id"`
	FromAdmin bool      `json:"from_admin"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// TicketActor is derived only from the authenticated route, never from a request body.
type TicketActor struct {
	UserID int64
	Admin  bool
}

type TicketRepository interface {
	Create(ctx context.Context, userID int64, subject, body string) (int64, error)
	List(ctx context.Context, actor TicketActor, status string, page pagination.PaginationParams) ([]Ticket, int64, error)
	Messages(ctx context.Context, actor TicketActor, ticketID, before int64) ([]TicketMessage, error)
	Reply(ctx context.Context, actor TicketActor, ticketID int64, body string) error
	SetStatus(ctx context.Context, ticketID int64, status string) error
}

type TicketService struct{ repo TicketRepository }

func NewTicketService(repo TicketRepository) *TicketService { return &TicketService{repo: repo} }

func validTicketStatus(status string) bool {
	switch status {
	case "pending", "accepted", "developing", "scheduled", "released", "declined", "duplicate":
		return true
	default:
		return false
	}
}

func validTicketText(s string, limit int) bool {
	return s != "" && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= limit
}

func (s *TicketService) Create(ctx context.Context, userID int64, subject, body string) (int64, error) {
	subject = strings.TrimSpace(subject)
	body = strings.TrimSpace(body)
	if !validTicketText(subject, 120) {
		return 0, infraerrors.BadRequest("INVALID_TICKET_SUBJECT", "Enter a subject of 1 to 120 characters")
	}
	if !validTicketText(body, 4000) {
		return 0, errTicketMessage
	}
	return s.repo.Create(ctx, userID, subject, body)
}

func (s *TicketService) List(ctx context.Context, actor TicketActor, status string, page pagination.PaginationParams) ([]Ticket, int64, error) {
	if status != "" && !validTicketStatus(status) {
		return nil, 0, errTicketStatus
	}
	return s.repo.List(ctx, actor, status, page)
}

func (s *TicketService) Messages(ctx context.Context, actor TicketActor, ticketID, before int64) ([]TicketMessage, error) {
	return s.repo.Messages(ctx, actor, ticketID, before)
}

func (s *TicketService) Reply(ctx context.Context, actor TicketActor, ticketID int64, body string) error {
	body = strings.TrimSpace(body)
	if !validTicketText(body, 4000) {
		return errTicketMessage
	}
	return s.repo.Reply(ctx, actor, ticketID, body)
}

func (s *TicketService) SetStatus(ctx context.Context, actor TicketActor, ticketID int64, status string) error {
	if !actor.Admin {
		return infraerrors.Forbidden("TICKET_FORBIDDEN", "Admin access required")
	}
	if !validTicketStatus(status) {
		return errTicketStatus
	}
	return s.repo.SetStatus(ctx, ticketID, status)
}
