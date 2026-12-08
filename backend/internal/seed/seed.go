// Package seed creates the demo users.
package seed

import (
	"context"

	"github.com/paperseal/backend/internal/pcrypto"
	"github.com/paperseal/backend/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// DemoPassword is the password of every seeded user.
const DemoPassword = "paperseal"

// DemoUser describes one seeded user.
type DemoUser struct{ ID, Name, Role, MSP string }

// Users is the demo cast.
var Users = []DemoUser{
	{"board1", "Examination Board", "board", "Org1MSP"},
	{"custodian1", "Custodian - Exam Board Vault", "custodian", "Org1MSP"},
	{"custodian2", "Custodian - Testing Agency", "custodian", "Org2MSP"},
	{"custodian3", "Custodian - Independent Observer", "custodian", "Org2MSP"},
	{"courier1", "Secure Courier", "courier", "Org1MSP"},
	{"centre1", "Centre 1 - Mumbai", "centre", "Org1MSP"},
	{"centre2", "Centre 2 - Pune", "centre", "Org1MSP"},
	{"centre3", "Centre 3 - Nagpur", "centre", "Org1MSP"},
	{"investigator1", "Cyber Cell Investigator", "investigator", "Org2MSP"},
}

// EnsureUsers inserts missing demo users (idempotent).
func EnsureUsers(ctx context.Context, s *store.Store) error {
	for _, d := range Users {
		if _, err := s.GetUser(ctx, d.ID); err == nil {
			continue
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(DemoPassword), 10)
		if err != nil {
			return err
		}
		u := &store.User{ID: d.ID, DisplayName: d.Name, Role: d.Role, MSPID: d.MSP, PasswordHash: string(hash)}
		if d.Role == "custodian" {
			kp, err := pcrypto.NewBoxKeyPair()
			if err != nil {
				return err
			}
			wrapped, salt, err := pcrypto.WrapPrivateKey(kp.Private, DemoPassword)
			if err != nil {
				return err
			}
			u.BoxPublic, u.BoxPrivateEnc, u.KDFSalt = kp.Public[:], wrapped, salt
		}
		if err := s.UpsertUserIfMissing(ctx, u); err != nil {
			return err
		}
	}
	return nil
}
