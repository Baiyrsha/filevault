package main

import (
	"net/http"

	conflictv1 "filevault/gen/conflict/v1"
)

func (g *gateway) handleGetConflict(w http.ResponseWriter, r *http.Request) {
	resp, err := g.conflicts.GetConflict(svcCtx(r), &conflictv1.GetConflictRequest{
		ConflictId: r.PathValue("id"),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflict": toConflictDTO(resp.Conflict)})
}

// handlePreviewMerge runs the three-way merge without committing, so the
// UI can show the merged result (with markers) before resolving.
func (g *gateway) handlePreviewMerge(w http.ResponseWriter, r *http.Request) {
	resp, err := g.conflicts.Resolve(svcCtx(r), &conflictv1.ResolveRequest{
		ConflictId: r.PathValue("id"),
		Strategy:   "auto_merge",
		DryRun:     true,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conflict":      toConflictDTO(resp.Conflict),
		"autoMerged":    resp.AutoMerged,
		"mergedContent": string(resp.MergedContent),
		"fileId":        resp.FileId,
	})
}

// handleResolveConflict applies a resolution strategy:
// auto_merge | manual | overwrite | keep_current.
func (g *gateway) handleResolveConflict(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Strategy string `json:"strategy"`
		Content  string `json:"content"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Strategy == "" {
		req.Strategy = "auto_merge"
	}
	resp, err := g.conflicts.Resolve(svcCtx(r), &conflictv1.ResolveRequest{
		ConflictId:    r.PathValue("id"),
		Strategy:      req.Strategy,
		MergedContent: []byte(req.Content),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"conflict":      toConflictDTO(resp.Conflict),
		"autoMerged":    resp.AutoMerged,
		"mergedContent": string(resp.MergedContent),
		"newVersion":    resp.NewVersion,
		"fileId":        resp.FileId,
	})
}
