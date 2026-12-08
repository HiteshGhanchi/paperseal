// Package api exposes the PaperSeal REST API and serves the web frontend.
package api

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/paperseal/backend/internal/service"
	"github.com/paperseal/chaincode/core"
)

// Server holds API dependencies.
type Server struct {
	Svc       *service.Service
	JWTSecret []byte
	TokenTTL  time.Duration
}

// Options configures static file serving.
type Options struct {
	FrontendDir string
	SampleDir   string
	Quiet       bool
}

// New builds the Fiber app.
func New(s *Server, opt Options) *fiber.App {
	if s.TokenTTL == 0 {
		s.TokenTTL = 8 * time.Hour
	}
	app := fiber.New(fiber.Config{ErrorHandler: errorHandler, BodyLimit: 4 << 20, AppName: "PaperSeal"})
	app.Use(recover.New())
	if !opt.Quiet {
		app.Use(logger.New(logger.Config{Format: "${time} ${status} ${method} ${path} ${latency}\n"}))
	}

	api := app.Group("/api")
	api.Get("/health", s.health)
	api.Post("/auth/login", s.login)

	a := api.Group("", s.auth)
	a.Get("/me", s.me)
	a.Get("/users", s.role(core.RoleBoard), s.listUsers)
	a.Get("/exams", s.listExams)
	a.Post("/exams", s.role(core.RoleBoard), s.createExam)
	a.Get("/exams/:id", s.getExam)
	a.Post("/exams/:id/paper", s.role(core.RoleBoard), s.uploadPaper)
	a.Get("/exams/:id/my-share", s.role(core.RoleCustodian), s.myShare)
	a.Post("/exams/:id/release", s.role(core.RoleCustodian), s.release)
	a.Get("/exams/:id/attempts", s.role(core.RoleBoard, core.RoleInvestigator), s.attempts)
	a.Get("/exams/:id/variant", s.role(core.RoleCentre), s.variant)
	a.Post("/exams/:id/custody/:centre/handover", s.role(core.RoleBoard, core.RoleCourier, core.RoleCentre), s.handover)
	a.Get("/exams/:id/custody/:centre", s.role(core.RoleBoard, core.RoleInvestigator, core.RoleCourier, core.RoleCentre), s.custody)
	a.Post("/exams/:id/leak-trace", s.role(core.RoleInvestigator), s.leakTrace)
	a.Get("/exams/:id/leak-traces", s.role(core.RoleBoard, core.RoleInvestigator), s.leakTraces)
	a.Get("/exams/:id/audit", s.role(core.RoleBoard, core.RoleInvestigator), s.audit)
	a.Get("/dev/clock", s.role(core.RoleBoard), s.getClock)
	a.Post("/dev/clock", s.role(core.RoleBoard), s.advanceClock)

	if opt.SampleDir != "" {
		app.Static("/sample", opt.SampleDir)
	}
	if opt.FrontendDir != "" {
		app.Static("/", opt.FrontendDir)
	}
	return app
}
