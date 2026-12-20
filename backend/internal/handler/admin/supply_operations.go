package admin

import (
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *SupplierHandler) SupplyReport(c *gin.Context) {
	var params service.SupplyReportParams
	if err := c.ShouldBindQuery(&params); err != nil {
		response.BadRequest(c, "Invalid report parameters")
		return
	}
	report, err := h.supplierService.SupplyReport(c.Request.Context(), params)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, report)
}

func (h *SupplierHandler) SupplyDetail(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	var params service.SupplyReportParams
	if err != nil || id <= 0 || c.ShouldBindQuery(&params) != nil {
		response.BadRequest(c, "Invalid supplier or report parameters")
		return
	}
	detail, err := h.supplierService.SupplyDetail(c.Request.Context(), id, params)
	if response.ErrorFrom(c, err) {
		return
	}
	response.Success(c, detail)
}
