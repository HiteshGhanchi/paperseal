package api

import (
	"net/http"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/backend/internal/paper"
	"github.com/paperseal/backend/internal/service"
	"github.com/paperseal/chaincode/core"
)

func (s *Server) health(c *fiber.Ctx) error {
	out := fiber.Map{"mode": s.Svc.Ledger.Mode(), "ledgerTime": s.Svc.Ledger.Now(c.Context()).Format(time.RFC3339), "clockOffsetSeconds": 0}
	if dc, ok := s.Svc.Ledger.(ledger.DevClock); ok {
		out["clockOffsetSeconds"] = int64(dc.Offset() / time.Second)
	}
	return c.JSON(out)
}

func (s *Server) me(c *fiber.Ctx) error { return c.JSON(user(c)) }

func (s *Server) listUsers(c *fiber.Ctx) error {
	us, err := s.Svc.DB.ListUsers(c.Context(), c.Query("role"))
	if err != nil {
		return err
	}
	return c.JSON(us)
}

func (s *Server) listExams(c *fiber.Ctx) error {
	ex, err := s.Svc.ExamsFor(c.Context(), user(c))
	if err != nil {
		return err
	}
	return c.JSON(ex)
}

func (s *Server) createExam(c *fiber.Ctx) error {
	var in core.CreateExamInput
	if err := c.BodyParser(&in); err != nil {
		return badRequest("invalid JSON body")
	}
	e, err := s.Svc.CreateExam(c.Context(), user(c), in)
	if err != nil {
		return err
	}
	return c.Status(http.StatusCreated).JSON(e)
}

func (s *Server) getExam(c *fiber.Ctx) error {
	d, err := s.Svc.Detail(c.Context(), user(c), c.Params("id"))
	if err != nil {
		return err
	}
	return c.JSON(d)
}

func (s *Server) uploadPaper(c *fiber.Ctx) error {
	var p paper.Paper
	if err := c.BodyParser(&p); err != nil {
		return badRequest("invalid paper JSON")
	}
	r, err := s.Svc.UploadPaper(c.Context(), user(c), c.Params("id"), p)
	if err != nil {
		return err
	}
	return c.JSON(r)
}

func (s *Server) myShare(c *fiber.Ctx) error {
	r, err := s.Svc.GetMyShare(c.Context(), user(c), c.Params("id"))
	if err != nil {
		return err
	}
	return c.JSON(r)
}

var outcomeStatus = map[string]int{
	core.OutcomeAccepted:     http.StatusOK,
	core.OutcomeTimelock:     http.StatusLocked,
	core.OutcomeDuplicate:    http.StatusConflict,
	core.OutcomeState:        http.StatusConflict,
	core.OutcomeClockSkew:    http.StatusConflict,
	core.OutcomeBadShare:     http.StatusUnprocessableEntity,
	core.OutcomeUnauthorized: http.StatusForbidden,
}

func (s *Server) release(c *fiber.Ctx) error {
	var in struct{ Password string }
	if err := c.BodyParser(&in); err != nil {
		return badRequest("invalid JSON body")
	}
	r, err := s.Svc.ReleaseShare(c.Context(), user(c), c.Params("id"), in.Password)
	if err != nil {
		return err
	}
	return c.Status(outcomeStatus[r.Outcome]).JSON(r)
}

func (s *Server) attempts(c *fiber.Ctx) error {
	a, err := s.Svc.Ledger.GetReleaseAttempts(c.Context(), service.Caller(user(c)), c.Params("id"))
	if err != nil {
		return err
	}
	return c.JSON(a)
}

func (s *Server) variant(c *fiber.Ctx) error {
	v, err := s.Svc.DecryptVariant(c.Context(), user(c), c.Params("id"))
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (s *Server) handover(c *fiber.Ctx) error {
	var in core.HandoverInput
	if err := c.BodyParser(&in); err != nil {
		return badRequest("invalid JSON body")
	}
	in.ExamID, in.CentreID = c.Params("id"), c.Params("centre")
	ev, err := s.Svc.Ledger.Handover(c.Context(), service.Caller(user(c)), in)
	if err != nil {
		return err
	}
	return c.JSON(ev)
}

func (s *Server) custody(c *fiber.Ctx) error {
	l, err := s.Svc.Ledger.GetCustodyLog(c.Context(), service.Caller(user(c)), c.Params("id"), c.Params("centre"))
	if err != nil {
		return err
	}
	return c.JSON(l)
}

func (s *Server) leakTrace(c *fiber.Ctx) error {
	var req service.LeakRequest
	if err := c.BodyParser(&req); err != nil {
		return badRequest("invalid JSON body")
	}
	r, err := s.Svc.TraceLeak(c.Context(), user(c), c.Params("id"), req)
	if err != nil {
		return err
	}
	return c.JSON(r)
}

func (s *Server) leakTraces(c *fiber.Ctx) error {
	l, err := s.Svc.Ledger.GetLeakTraces(c.Context(), service.Caller(user(c)), c.Params("id"))
	if err != nil {
		return err
	}
	return c.JSON(l)
}

func (s *Server) audit(c *fiber.Ctx) error {
	cl := service.Caller(user(c))
	ev, err := s.Svc.Ledger.GetAuditTrail(c.Context(), cl, c.Params("id"))
	if err != nil {
		return err
	}
	h, err := s.Svc.Ledger.GetExamHistory(c.Context(), cl, c.Params("id"))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"events": ev, "history": h})
}

func (s *Server) devClock() (ledger.DevClock, error) {
	dc, ok := s.Svc.Ledger.(ledger.DevClock)
	if !ok {
		return nil, &service.Error{Status: http.StatusNotFound, Code: "NOT_FOUND", Msg: "dev clock is only available in dev mode"}
	}
	return dc, nil
}

func (s *Server) getClock(c *fiber.Ctx) error {
	dc, err := s.devClock()
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"offsetSeconds": int64(dc.Offset() / time.Second), "ledgerTime": s.Svc.Ledger.Now(c.Context()).Format(time.RFC3339)})
}

func (s *Server) advanceClock(c *fiber.Ctx) error {
	dc, err := s.devClock()
	if err != nil {
		return err
	}
	var in struct {
		AdvanceSeconds int64 `json:"advanceSeconds"`
	}
	if err := c.BodyParser(&in); err != nil || in.AdvanceSeconds <= 0 || in.AdvanceSeconds > 30*24*3600 {
		return badRequest("advanceSeconds must be 1..2592000")
	}
	if err := dc.Advance(c.Context(), time.Duration(in.AdvanceSeconds)*time.Second); err != nil {
		return err
	}
	return s.getClock(c)
}
