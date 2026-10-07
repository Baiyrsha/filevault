package main

// Access-control helpers shared by the team service RPCs.

const (
	roleRead  = "read"
	roleEdit  = "edit"
	roleAdmin = "admin"

	teamRoleOwner  = "owner"
	teamRoleAdmin  = "admin"
	teamRoleMember = "member"
)

// rank orders file roles; higher includes lower.
func rank(role string) int {
	switch role {
	case roleRead:
		return 1
	case roleEdit:
		return 2
	case roleAdmin:
		return 3
	}
	return 0
}

// grants reports whether holding have satisfies need.
func grants(have, need string) bool { return rank(have) >= rank(need) && rank(need) > 0 }

// validFileRole and validTeamRole validate the wire values.
func validFileRole(r string) bool { return rank(r) > 0 }

func validTeamRole(r string) bool {
	return r == teamRoleOwner || r == teamRoleAdmin || r == teamRoleMember
}

// teamRoleToFileRole maps a membership role to the file role it confers
// on files owned by that team.
func teamRoleToFileRole(r string) string {
	switch r {
	case teamRoleOwner, teamRoleAdmin:
		return roleAdmin
	case teamRoleMember:
		return roleEdit
	}
	return ""
}
