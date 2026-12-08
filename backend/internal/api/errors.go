package api

import (
	"errors"
	"log"
	"net/http"

	"github.com/gofiber/fiber/v2"
	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/backend/internal/service"
	"github.com/paperseal/chaincode/core"
)

var codeStatus = map[string]int{
	core.CodeInvalid:   http.StatusBadRequest,
	core.CodeForbidden: http.StatusForbidden,
	core.CodeNotFound:  http.StatusNotFound,
	core.CodeConflict:  http.StatusConflict,
	core.CodeState:     http.StatusConflict,
}

type errBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeErr(c *fiber.Ctx, status int, code, msg string) error {
	var b errBody
	b.Error.Code, b.Error.Message = code, msg
	return c.Status(status).JSON(b)
}

func errorHandler(c *fiber.Ctx, err error) error {
	var se *service.Error
	if errors.As(err, &se) {
		return writeErr(c, se.Status, se.Code, se.Msg)
	}
	if ce := ledger.ParseError(err); ce != nil {
		st, ok := codeStatus[ce.Code]
		if !ok {
			st = http.StatusInternalServerError
		}
		return writeErr(c, st, ce.Code, ce.Msg)
	}
	var fe *fiber.Error
	if errors.As(err, &fe) {
		return writeErr(c, fe.Code, "HTTP", fe.Message)
	}
	log.Printf("internal error on %s %s: %v", c.Method(), c.Path(), err)
	return writeErr(c, http.StatusInternalServerError, "INTERNAL", "internal error")
}

func badRequest(msg string) error {
	return &service.Error{Status: http.StatusBadRequest, Code: core.CodeInvalid, Msg: msg}
}
