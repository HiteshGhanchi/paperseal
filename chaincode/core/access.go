package core

// Roles.
const (
	RoleBoard        = "board"
	RoleCustodian    = "custodian"
	RoleCourier      = "courier"
	RoleCentre       = "centre"
	RoleInvestigator = "investigator"
)

// roleMSPs lists which organisations may hold each role.
var roleMSPs = map[string][]string{
	RoleBoard:        {"Org1MSP"},
	RoleCustodian:    {"Org1MSP", "Org2MSP"},
	RoleCourier:      {"Org1MSP"},
	RoleCentre:       {"Org1MSP"},
	RoleInvestigator: {"Org1MSP", "Org2MSP"},
}

// RoleMSPAllowed reports whether a role may be held by an identity from msp.
func RoleMSPAllowed(role, msp string) bool {
	for _, m := range roleMSPs[role] {
		if m == msp {
			return true
		}
	}
	return false
}

// caller returns the identity, rejecting identities without role/pid or from a
// disallowed MSP.
func caller(s Stub) (Identity, error) {
	id, err := s.Caller()
	if err != nil {
		return Identity{}, errf(CodeForbidden, "cannot read caller identity: %v", err)
	}
	if id.Role == "" || id.PID == "" {
		return Identity{}, errf(CodeForbidden, "identity has no role/pid attributes")
	}
	if !RoleMSPAllowed(id.Role, id.MSPID) {
		return Identity{}, errf(CodeForbidden, "role %s not allowed for %s", id.Role, id.MSPID)
	}
	return id, nil
}

func requireRole(s Stub, roles ...string) (Identity, error) {
	id, err := caller(s)
	if err != nil {
		return id, err
	}
	for _, r := range roles {
		if id.Role == r {
			return id, nil
		}
	}
	return id, errf(CodeForbidden, "role %s may not perform this action", id.Role)
}

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

// canView reports whether an identity may read an exam: board, investigators
// and couriers see every exam; custodians and centres only their own.
func canView(id Identity, e *Exam) bool {
	switch id.Role {
	case RoleCustodian:
		return contains(e.Custodians, id.PID)
	case RoleCentre:
		return contains(e.Centres, id.PID)
	}
	return true
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
