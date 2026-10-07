package main

import (
	"net/http"

	conflictv1 "filevault/gen/conflict/v1"
	teamv1 "filevault/gen/team/v1"
)

func (g *gateway) handleListTeams(w http.ResponseWriter, r *http.Request) {
	resp, err := g.teams.ListTeams(svcCtx(r), &teamv1.ListTeamsRequest{})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	teams := make([]teamDTO, 0, len(resp.Teams))
	for _, t := range resp.Teams {
		teams = append(teams, toTeamDTO(t))
	}
	writeJSON(w, http.StatusOK, map[string]any{"teams": teams})
}

func (g *gateway) handleCreateTeam(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	resp, err := g.teams.CreateTeam(svcCtx(r), &teamv1.CreateTeamRequest{
		Name: req.Name, Description: req.Description,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"team": toTeamDTO(resp.Team)})
}

func (g *gateway) handleGetTeam(w http.ResponseWriter, r *http.Request) {
	resp, err := g.teams.GetTeam(svcCtx(r), &teamv1.GetTeamRequest{TeamId: r.PathValue("id")})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"team": toTeamDTO(resp.Team)})
}

func (g *gateway) handleListMembers(w http.ResponseWriter, r *http.Request) {
	resp, err := g.teams.ListMembers(svcCtx(r), &teamv1.ListMembersRequest{TeamId: r.PathValue("id")})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	members := make([]memberDTO, 0, len(resp.Members))
	for _, m := range resp.Members {
		members = append(members, toMemberDTO(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

func (g *gateway) handleAddMember(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Role     string `json:"role"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	resp, err := g.teams.AddMember(svcCtx(r), &teamv1.AddMemberRequest{
		TeamId: r.PathValue("id"), Username: req.Username, Role: req.Role,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"member": toMemberDTO(resp.Member)})
}

func (g *gateway) handleUpdateMemberRole(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role string `json:"role"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	resp, err := g.teams.UpdateMemberRole(svcCtx(r), &teamv1.UpdateMemberRoleRequest{
		TeamId: r.PathValue("id"), UserId: r.PathValue("userId"), Role: req.Role,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"member": toMemberDTO(resp.Member)})
}

func (g *gateway) handleRemoveMember(w http.ResponseWriter, r *http.Request) {
	resp, err := g.teams.RemoveMember(svcCtx(r), &teamv1.RemoveMemberRequest{
		TeamId: r.PathValue("id"), UserId: r.PathValue("userId"),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"removed": resp.Removed})
}

func (g *gateway) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	resp, err := g.teams.ListPermissions(svcCtx(r), &teamv1.ListPermissionsRequest{
		FileId: r.PathValue("id"),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	perms := make([]permissionDTO, 0, len(resp.Permissions))
	for _, p := range resp.Permissions {
		perms = append(perms, toPermissionDTO(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": perms})
}

func (g *gateway) handleGrantPermission(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID   string `json:"userId"`
		Username string `json:"username"`
		TeamID   string `json:"teamId"`
		Role     string `json:"role"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Username != "" && req.UserID == "" {
		id, err := g.lookupUser(r, req.Username)
		if err != nil {
			writeGRPCErr(w, err)
			return
		}
		req.UserID = id
	}
	resp, err := g.teams.GrantPermission(svcCtx(r), &teamv1.GrantPermissionRequest{
		FileId: r.PathValue("id"),
		UserId: req.UserID,
		TeamId: req.TeamID,
		Role:   req.Role,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"permission": toPermissionDTO(resp.Permission)})
}

func (g *gateway) handleRevokePermission(w http.ResponseWriter, r *http.Request) {
	resp, err := g.teams.RevokePermission(svcCtx(r), &teamv1.RevokePermissionRequest{
		PermissionId: r.PathValue("id"),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": resp.Revoked})
}

func (g *gateway) handleFileConflicts(w http.ResponseWriter, r *http.Request) {
	onlyOpen := r.URL.Query().Get("all") != "true"
	resp, err := g.conflicts.ListConflicts(svcCtx(r), &conflictv1.ListConflictsRequest{
		FileId:   r.PathValue("id"),
		OnlyOpen: onlyOpen,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	items := make([]conflictDTO, 0, len(resp.Conflicts))
	for _, c := range resp.Conflicts {
		items = append(items, toConflictDTO(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": items})
}
