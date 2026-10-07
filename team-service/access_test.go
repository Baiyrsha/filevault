package main

import "testing"

func TestRank(t *testing.T) {
	cases := map[string]int{"": 0, "read": 1, "edit": 2, "admin": 3, "superuser": 0}
	for role, want := range cases {
		if got := rank(role); got != want {
			t.Errorf("rank(%q) = %d, want %d", role, got, want)
		}
	}
}

func TestGrants(t *testing.T) {
	cases := []struct {
		have, need string
		want       bool
	}{
		{"admin", "read", true},
		{"admin", "edit", true},
		{"admin", "admin", true},
		{"edit", "read", true},
		{"edit", "admin", false},
		{"read", "edit", false},
		{"read", "read", true},
		{"", "read", false},
		{"admin", "", false},
	}
	for _, tc := range cases {
		if got := grants(tc.have, tc.need); got != tc.want {
			t.Errorf("grants(%q, %q) = %v, want %v", tc.have, tc.need, got, tc.want)
		}
	}
}

func TestTeamRoleToFileRole(t *testing.T) {
	cases := map[string]string{
		"owner":  "admin",
		"admin":  "admin",
		"member": "edit",
		"ghost":  "",
	}
	for in, want := range cases {
		if got := teamRoleToFileRole(in); got != want {
			t.Errorf("teamRoleToFileRole(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRoleValidators(t *testing.T) {
	if validFileRole("owner") {
		t.Error("owner is not a file role")
	}
	if !validFileRole("edit") {
		t.Error("edit should be a valid file role")
	}
	if validTeamRole("read") {
		t.Error("read is not a team role")
	}
	if !validTeamRole("member") {
		t.Error("member should be a valid team role")
	}
}
