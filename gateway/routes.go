package main

import (
	"net/http"
	"path/filepath"
	"strings"
)

// routes registers every API endpoint plus the static frontend.
func (g *gateway) routes(mux *http.ServeMux) {
	// Auth (public)
	mux.HandleFunc("POST /api/auth/register", g.handleRegister)
	mux.HandleFunc("POST /api/auth/login", g.handleLogin)

	// Session
	mux.HandleFunc("GET /api/me", g.authHandler(g.handleMe))

	// Files
	mux.HandleFunc("GET /api/files", g.authHandler(g.handleListFiles))
	mux.HandleFunc("POST /api/files", g.authHandler(g.handleUploadFile))
	mux.HandleFunc("GET /api/files/{id}", g.authHandler(g.handleGetFile))
	mux.HandleFunc("DELETE /api/files/{id}", g.authHandler(g.handleDeleteFile))
	mux.HandleFunc("GET /api/files/{id}/download", g.authHandler(g.handleDownloadFile))
	mux.HandleFunc("POST /api/files/{id}/edit", g.authHandler(g.handleEditFile))
	mux.HandleFunc("GET /api/files/{id}/versions", g.authHandler(g.handleHistory))
	mux.HandleFunc("GET /api/files/{id}/versions/{n}/download", g.authHandler(g.handleDownloadVersion))
	mux.HandleFunc("GET /api/files/{id}/diff", g.authHandler(g.handleDiff))
	mux.HandleFunc("POST /api/files/{id}/revert", g.authHandler(g.handleRevert))
	mux.HandleFunc("GET /api/files/{id}/permissions", g.authHandler(g.handleListPermissions))
	mux.HandleFunc("POST /api/files/{id}/permissions", g.authHandler(g.handleGrantPermission))
	mux.HandleFunc("GET /api/files/{id}/conflicts", g.authHandler(g.handleFileConflicts))

	// Permissions (revocation)
	mux.HandleFunc("DELETE /api/permissions/{id}", g.authHandler(g.handleRevokePermission))

	// Conflicts
	mux.HandleFunc("GET /api/conflicts/{id}", g.authHandler(g.handleGetConflict))
	mux.HandleFunc("GET /api/conflicts/{id}/preview", g.authHandler(g.handlePreviewMerge))
	mux.HandleFunc("POST /api/conflicts/{id}/resolve", g.authHandler(g.handleResolveConflict))

	// Teams
	mux.HandleFunc("GET /api/teams", g.authHandler(g.handleListTeams))
	mux.HandleFunc("POST /api/teams", g.authHandler(g.handleCreateTeam))
	mux.HandleFunc("GET /api/teams/{id}", g.authHandler(g.handleGetTeam))
	mux.HandleFunc("GET /api/teams/{id}/members", g.authHandler(g.handleListMembers))
	mux.HandleFunc("POST /api/teams/{id}/members", g.authHandler(g.handleAddMember))
	mux.HandleFunc("PUT /api/teams/{id}/members/{userId}", g.authHandler(g.handleUpdateMemberRole))
	mux.HandleFunc("DELETE /api/teams/{id}/members/{userId}", g.authHandler(g.handleRemoveMember))

	// Audit
	mux.HandleFunc("GET /api/audit", g.authHandler(g.handleAudit))

	// Frontend
	mux.HandleFunc("/", g.handleStatic)
}

// handleStatic serves the frontend, falling back to index.html.
func (g *gateway) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	clean := filepath.Clean(strings.TrimPrefix(r.URL.Path, "/"))
	if clean == "." || clean == "" {
		clean = "index.html"
	}
	if strings.HasPrefix(clean, "..") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(g.frontend, clean))
}
