package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/danvei233/OpenICE-controller/Controller/internal/application"
	"github.com/gin-gonic/gin"
)

func (h *Server) vmConsoleRoutes(router *gin.Engine, admin *gin.RouterGroup) {
	const vm = "/agents/:id/vms/:vm"
	admin.GET(vm, func(c *gin.Context) {
		snapshot, err := h.svc.VMConsole(c, c.Param("id"), c.Param("vm"))
		output(c, 200, snapshot, err)
	})
	admin.GET(vm+"/console-links", func(c *gin.Context) {
		links, err := h.consoles.Links(c, c.Param("id"), c.Param("vm"))
		output(c, 200, links, err)
	})
	admin.POST(vm+"/console-links", func(c *gin.Context) {
		var q struct {
			Power bool `json:"power"`
		}
		if !h.read(c, &q, 1024) {
			return
		}
		link, err := h.consoles.Issue(c, actor(c), c.Param("id"), c.Param("vm"), q.Power)
		output(c, 201, link, err)
	})
	admin.DELETE(vm+"/console-links/:grant", func(c *gin.Context) {
		output(c, 204, nil, h.consoles.Revoke(c, actor(c), c.Param("id"), c.Param("vm"), c.Param("grant")))
	})
	guest := router.Group("/api/v1/vm-console")
	guest.GET("", func(c *gin.Context) {
		snapshot, err := h.consoles.Snapshot(c, consoleToken(c.Request))
		consoleOutput(c, 200, snapshot, err)
	})
	guest.POST("/power", func(c *gin.Context) {
		var q struct {
			Action string `json:"action" validate:"required,oneof=start shutdown restart pause resume power_off"`
		}
		if !h.read(c, &q, 1024) {
			return
		}
		task, err := h.consoles.Power(c, consoleToken(c.Request), q.Action)
		consoleOutput(c, 202, task, err)
	})
	guest.GET("/tasks/:task", func(c *gin.Context) {
		task, err := h.consoles.Task(c, consoleToken(c.Request), c.Param("task"))
		consoleOutput(c, 200, task, err)
	})
}
func consoleToken(r *http.Request) string {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Console ")
	if !ok {
		return ""
	}
	return token
}
func consoleOutput(c *gin.Context, status int, data any, err error) {
	switch {
	case errors.Is(err, application.ErrConsoleAccess):
		problem(c, 401, "CONSOLE_EXPIRED", "控制台链接已过期或已撤销，请联系管理员获取新的链接")
	case errors.Is(err, application.ErrConsoleReadOnly):
		problem(c, 403, "CONSOLE_READ_ONLY", "此链接仅允许查看虚拟机")
	default:
		// Agent errors can include internal topology or diagnostics; those belong in the admin view.
		var remote *application.RemoteError
		if errors.As(err, &remote) {
			problem(c, 503, "CONSOLE_UNAVAILABLE", "虚拟机暂时无法连接，请稍后刷新")
			return
		}
		output(c, status, data, err)
	}
}
