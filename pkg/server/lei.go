package server

import (
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/trisacrypto/lei"
	"github.com/trisacrypto/leidex/pkg/api/v1"
	"github.com/trisacrypto/leidex/pkg/gleif"
)

func (s *Server) ValidateLEI(c *gin.Context) {
	leis := c.QueryArray("lei")
	if len(leis) == 0 || slices.Contains(leis, "") {
		c.JSON(http.StatusBadRequest, api.Error(ErrMissingLEI))
		return
	}

	out := make([]*api.LEIValidation, 0, len(leis))
	for _, q := range leis {
		v := &api.LEIValidation{
			LEI: q,
		}
		if err := lei.LEI(q).Check(); err != nil {
			v.Valid = false
			v.Error = err.Error()
		} else {
			v.Valid = true
		}
		out = append(out, v)
	}

	if len(out) == 1 {
		c.JSON(http.StatusOK, out[0])
	} else {
		c.JSON(http.StatusOK, out)
	}
}

// LookupLEI fetches the GLEIF records for the LEIs in the lei query parameter, which
// can be repeated to look up more than one LEI, e.g. /v1/lei/lookup?lei=A&lei=B. The
// GLEIF reply is returned as is; if GLEIF does not reply with a 200 then the status
// that GLEIF replied with is returned instead.
func (s *Server) LookupLEI(c *gin.Context) {
	var (
		err error
		req *http.Request
		rep *http.Response
	)

	leis := c.QueryArray("lei")
	if len(leis) == 0 || slices.Contains(leis, "") {
		c.JSON(http.StatusBadRequest, api.Error(ErrMissingLEI))
		return
	}

	ctx := c.Request.Context()
	if len(leis) == 1 {
		req, err = gleif.LEILookupRequest(ctx, leis[0])
	} else {
		req, err = gleif.BatchLEILookupRequest(ctx, leis)
	}

	if err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, api.InternalError)
		return
	}

	if rep, err = gleif.Do(req); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, api.InternalError)
		return
	}
	defer rep.Body.Close()

	if rep.StatusCode != http.StatusOK {
		c.JSON(rep.StatusCode, api.Error(gleif.StatusError(rep.StatusCode)))
		return
	}

	c.DataFromReader(http.StatusOK, rep.ContentLength, rep.Header.Get("Content-Type"), rep.Body, nil)
}

// LookupEntity fetches the GLEIF records for the entity whose legal name is in the
// name query parameter, which must be specified exactly once, e.g.
// /v1/entity/lookup?name=A. The GLEIF reply is returned as is; if GLEIF does not
// reply with a 200 then the status that GLEIF replied with is returned instead.
func (s *Server) LookupEntity(c *gin.Context) {
	var (
		err error
		req *http.Request
		rep *http.Response
	)

	names := c.QueryArray("name")
	if len(names) != 1 || names[0] == "" {
		c.JSON(http.StatusBadRequest, api.Error(ErrInvalidName))
		return
	}

	if req, err = gleif.EntityLookupRequest(c.Request.Context(), names[0]); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, api.InternalError)
		return
	}

	if rep, err = gleif.Do(req); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, api.InternalError)
		return
	}
	defer rep.Body.Close()

	if rep.StatusCode != http.StatusOK {
		c.JSON(rep.StatusCode, api.Error(gleif.StatusError(rep.StatusCode)))
		return
	}

	c.DataFromReader(http.StatusOK, rep.ContentLength, rep.Header.Get("Content-Type"), rep.Body, nil)
}

// SearchEntity fetches the GLEIF fuzzy completions for entities whose legal name is
// similar to the name query parameter, which must be specified exactly once, e.g.
// /v1/entity/search?name=A. The GLEIF reply is returned as is; if GLEIF does not
// reply with a 200 then the status that GLEIF replied with is returned instead.
func (s *Server) SearchEntity(c *gin.Context) {
	var (
		err error
		req *http.Request
		rep *http.Response
	)

	names := c.QueryArray("name")
	if len(names) != 1 || names[0] == "" {
		c.JSON(http.StatusBadRequest, api.Error(ErrInvalidName))
		return
	}

	if req, err = gleif.EntitySearchRequest(c.Request.Context(), names[0]); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, api.InternalError)
		return
	}

	if rep, err = gleif.Do(req); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, api.InternalError)
		return
	}
	defer rep.Body.Close()

	if rep.StatusCode != http.StatusOK {
		c.JSON(rep.StatusCode, api.Error(gleif.StatusError(rep.StatusCode)))
		return
	}

	c.DataFromReader(http.StatusOK, rep.ContentLength, rep.Header.Get("Content-Type"), rep.Body, nil)
}
