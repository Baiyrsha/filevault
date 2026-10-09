package main

import (
	auditv1 "filevault/gen/audit/v1"
	authv1 "filevault/gen/auth/v1"
	conflictv1 "filevault/gen/conflict/v1"
	filev1 "filevault/gen/file/v1"
	teamv1 "filevault/gen/team/v1"
	versionv1 "filevault/gen/version/v1"
)

// DTOs are the JSON contract consumed by the frontend.

type userDTO struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email"`
	CreatedAt int64  `json:"createdAt"`
}

type fileDTO struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	OwnerID        string `json:"ownerId"`
	OwnerName      string `json:"ownerName"`
	TeamID         string `json:"teamId"`
	CurrentVersion int32  `json:"currentVersion"`
	ContentHash    string `json:"contentHash"`
	SizeBytes      int64  `json:"sizeBytes"`
	MimeType       string `json:"mimeType"`
	CreatedAt      int64  `json:"createdAt"`
	UpdatedAt      int64  `json:"updatedAt"`
}

type versionDTO struct {
	Number        int32  `json:"number"`
	ContentHash   string `json:"contentHash"`
	SizeBytes     int64  `json:"sizeBytes"`
	CreatedBy     string `json:"createdBy"`
	CreatedByName string `json:"createdByName"`
	Comment       string `json:"comment"`
	CreatedAt     int64  `json:"createdAt"`
}

type diffLineDTO struct {
	Op       string `json:"op"`
	FromLine int32  `json:"fromLine"`
	ToLine   int32  `json:"toLine"`
	Text     string `json:"text"`
}

type teamDTO struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	CreatedBy     string `json:"createdBy"`
	CreatedByName string `json:"createdByName"`
	CreatedAt     int64  `json:"createdAt"`
	Role          string `json:"role"`
}

type memberDTO struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
	Role     string `json:"role"`
	JoinedAt int64  `json:"joinedAt"`
}

type permissionDTO struct {
	ID        string `json:"id"`
	FileID    string `json:"fileId"`
	FileName  string `json:"fileName"`
	UserID    string `json:"userId"`
	Username  string `json:"username"`
	TeamID    string `json:"teamId"`
	TeamName  string `json:"teamName"`
	Role      string `json:"role"`
	GrantedBy string `json:"grantedBy"`
	CreatedAt int64  `json:"createdAt"`
}

type conflictDTO struct {
	ID             string `json:"id"`
	FileID         string `json:"fileId"`
	FileName       string `json:"fileName"`
	BaseVersion    int32  `json:"baseVersion"`
	CurrentVersion int32  `json:"currentVersion"`
	IncomingHash   string `json:"incomingHash"`
	IncomingSize   int64  `json:"incomingSize"`
	Status         string `json:"status"`
	DetectedBy     string `json:"detectedBy"`
	DetectedAt     int64  `json:"detectedAt"`
	ResolvedBy     string `json:"resolvedBy"`
	ResolvedAt     int64  `json:"resolvedAt"`
	Resolution     string `json:"resolution"`
}

type auditDTO struct {
	ID           int64  `json:"id"`
	ActorID      string `json:"actorId"`
	ActorName    string `json:"actorName"`
	Action       string `json:"action"`
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId"`
	Detail       string `json:"detail"`
	At           int64  `json:"at"`
}

func toUserDTO(u *authv1.User) userDTO {
	if u == nil {
		return userDTO{}
	}
	return userDTO{ID: u.Id, Username: u.Username, Email: u.Email, CreatedAt: u.CreatedAtUnix}
}

func toFileDTO(f *filev1.FileMetadata) fileDTO {
	if f == nil {
		return fileDTO{}
	}
	return fileDTO{
		ID: f.Id, Name: f.Name, OwnerID: f.OwnerId, OwnerName: f.OwnerName,
		TeamID: f.TeamId, CurrentVersion: f.CurrentVersion, ContentHash: f.ContentHash,
		SizeBytes: f.SizeBytes, MimeType: f.MimeType,
		CreatedAt: f.CreatedAtUnix, UpdatedAt: f.UpdatedAtUnix,
	}
}

func toVersionDTO(v *versionv1.FileVersion) versionDTO {
	if v == nil {
		return versionDTO{}
	}
	return versionDTO{
		Number: v.Number, ContentHash: v.ContentHash, SizeBytes: v.SizeBytes,
		CreatedBy: v.CreatedBy, CreatedByName: v.CreatedByName,
		Comment: v.Comment, CreatedAt: v.CreatedAtUnix,
	}
}

func toTeamDTO(t *teamv1.Team) teamDTO {
	if t == nil {
		return teamDTO{}
	}
	return teamDTO{
		ID: t.Id, Name: t.Name, Description: t.Description,
		CreatedBy: t.CreatedBy, CreatedByName: t.CreatedByName,
		CreatedAt: t.CreatedAtUnix, Role: t.Role,
	}
}

func toMemberDTO(m *teamv1.TeamMember) memberDTO {
	if m == nil {
		return memberDTO{}
	}
	return memberDTO{UserID: m.UserId, Username: m.Username, Role: m.Role, JoinedAt: m.JoinedAtUnix}
}

func toPermissionDTO(p *teamv1.Permission) permissionDTO {
	if p == nil {
		return permissionDTO{}
	}
	return permissionDTO{
		ID: p.Id, FileID: p.FileId, FileName: p.FileName,
		UserID: p.UserId, Username: p.Username,
		TeamID: p.TeamId, TeamName: p.TeamName,
		Role: p.Role, GrantedBy: p.GrantedBy, CreatedAt: p.CreatedAtUnix,
	}
}

func toConflictDTO(c *conflictv1.Conflict) conflictDTO {
	if c == nil {
		return conflictDTO{}
	}
	return conflictDTO{
		ID: c.Id, FileID: c.FileId, FileName: c.FileName,
		BaseVersion: c.BaseVersion, CurrentVersion: c.CurrentVersion,
		IncomingHash: c.IncomingHash, IncomingSize: c.IncomingSize,
		Status: c.Status, DetectedBy: c.DetectedBy, DetectedAt: c.DetectedAtUnix,
		ResolvedBy: c.ResolvedBy, ResolvedAt: c.ResolvedAtUnix, Resolution: c.Resolution,
	}
}

func toAuditDTO(e *auditv1.AuditEntry) auditDTO {
	if e == nil {
		return auditDTO{}
	}
	return auditDTO{
		ID: e.Id, ActorID: e.ActorId, ActorName: e.ActorName, Action: e.Action,
		ResourceType: e.ResourceType, ResourceID: e.ResourceId,
		Detail: e.Detail, At: e.AtUnix,
	}
}
