package server

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/trisacrypto/leidex/pkg/api/v1"
)

var (
	ErrNotFound   = errors.New("resource not found")
	ErrNotAllowed = errors.New("method not allowed")
)

// Render the not found error page
func (s *Server) NotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, api.NotFound)
}

// Render the not allowed error page
func (s *Server) NotAllowed(c *gin.Context) {
	c.JSON(http.StatusMethodNotAllowed, api.NotAllowed)
}

// Render the internal server error page
func (s *Server) InternalError(c *gin.Context) {
	c.JSON(http.StatusInternalServerError, api.InternalError)
}
