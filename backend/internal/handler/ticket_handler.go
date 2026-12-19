package handler

import (
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type TicketHandler struct{ tickets *service.TicketService }

func NewTicketHandler(tickets *service.TicketService) *TicketHandler {
	return &TicketHandler{tickets: tickets}
}

func ticketActor(c *gin.Context, admin bool) (service.TicketActor, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 {
		response.Unauthorized(c, "Unauthorized")
		return service.TicketActor{}, false
	}
	if admin {
		role, _ := middleware.GetUserRoleFromContext(c)
		if role != service.RoleAdmin {
			response.Forbidden(c, "Admin access required")
			return service.TicketActor{}, false
		}
	}
	return service.TicketActor{UserID: subject.UserID, Admin: admin}, true
}

func ticketID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid ticket ID")
		return 0, false
	}
	return id, true
}

func bindTicket(c *gin.Context, dest any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if err := c.ShouldBindJSON(dest); err != nil {
		response.BadRequest(c, "Invalid ticket request")
		return false
	}
	return true
}

func (h *TicketHandler) Create(c *gin.Context) {
	actor, ok := ticketActor(c, false)
	if !ok {
		return
	}
	var req struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	if !bindTicket(c, &req) {
		return
	}
	id, err := h.tickets.Create(c.Request.Context(), actor.UserID, req.Subject, req.Body)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Created(c, gin.H{"id": id})
}

func (h *TicketHandler) List(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, ok := ticketActor(c, admin)
		if !ok {
			return
		}
		page, size := response.ParsePagination(c)
		p := pagination.PaginationParams{Page: page, PageSize: size}
		items, total, err := h.tickets.List(c.Request.Context(), actor, c.Query("status"), p)
		if response.ErrorFrom(c, err) {
			return
		}
		response.Paginated(c, items, total, page, size)
	}
}

func (h *TicketHandler) Messages(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, ok := ticketActor(c, admin)
		if !ok {
			return
		}
		id, ok := ticketID(c)
		if !ok {
			return
		}
		before, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
		if err != nil || before < 0 {
			response.BadRequest(c, "Invalid message cursor")
			return
		}
		items, err := h.tickets.Messages(c.Request.Context(), actor, id, before)
		if response.ErrorFrom(c, err) {
			return
		}
		response.Success(c, items)
	}
}

func (h *TicketHandler) Reply(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor, ok := ticketActor(c, admin)
		if !ok {
			return
		}
		id, ok := ticketID(c)
		if !ok {
			return
		}
		var req struct {
			Body string `json:"body"`
		}
		if !bindTicket(c, &req) {
			return
		}
		if response.ErrorFrom(c, h.tickets.Reply(c.Request.Context(), actor, id, req.Body)) {
			return
		}
		response.Success(c, gin.H{"id": id})
	}
}

func (h *TicketHandler) SetStatus(c *gin.Context) {
	actor, ok := ticketActor(c, true)
	if !ok {
		return
	}
	id, ok := ticketID(c)
	if !ok {
		return
	}
	var req struct {
		Status string `json:"status"`
	}
	if !bindTicket(c, &req) {
		return
	}
	if response.ErrorFrom(c, h.tickets.SetStatus(c.Request.Context(), actor, id, req.Status)) {
		return
	}
	response.Success(c, gin.H{"id": id})
}
