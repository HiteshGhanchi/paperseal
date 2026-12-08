package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/paperseal/backend/internal/service"
	"github.com/paperseal/backend/internal/store"
	"golang.org/x/crypto/bcrypt"
)

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("paperseal-dummy-password"), 10)

func (s *Server) login(c *fiber.Ctx) error {
	var in struct{ Username, Password string }
	if err := c.BodyParser(&in); err != nil {
		return badRequest("invalid JSON body")
	}
	u, err := s.Svc.DB.GetUser(c.Context(), in.Username)
	hash := dummyHash // compare even for unknown users so timing does not reveal valid usernames
	if err == nil {
		hash = []byte(u.PasswordHash)
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(in.Password)) != nil || err != nil {
		return &service.Error{Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", Msg: "invalid username or password"}
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": u.ID, "role": u.Role, "msp": u.MSPID,
		"iat": time.Now().Unix(), "exp": time.Now().Add(s.TokenTTL).Unix(),
	})
	signed, err := tok.SignedString(s.JWTSecret)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"token": signed, "user": u})
}

// auth validates the bearer token and loads the user into c.Locals("user").
func (s *Server) auth(c *fiber.Ctx) error {
	h := c.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return &service.Error{Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", Msg: "missing bearer token"}
	}
	tok, err := jwt.Parse(strings.TrimPrefix(h, "Bearer "), func(t *jwt.Token) (any, error) { return s.JWTSecret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if err != nil || !tok.Valid {
		return &service.Error{Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", Msg: "invalid or expired token"}
	}
	sub, _ := tok.Claims.GetSubject()
	u, err := s.Svc.DB.GetUser(c.Context(), sub)
	if err != nil {
		return &service.Error{Status: http.StatusUnauthorized, Code: "UNAUTHORIZED", Msg: "unknown user"}
	}
	c.Locals("user", u)
	return c.Next()
}

func (s *Server) role(roles ...string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		u := user(c)
		for _, r := range roles {
			if u.Role == r {
				return c.Next()
			}
		}
		return &service.Error{Status: http.StatusForbidden, Code: "FORBIDDEN", Msg: "role " + u.Role + " may not access this endpoint"}
	}
}

func user(c *fiber.Ctx) *store.User { return c.Locals("user").(*store.User) }
