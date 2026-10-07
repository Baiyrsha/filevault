package main

import (
	"net/http"
	"strconv"

	auditv1 "filevault/gen/audit/v1"
)

// handleAudit returns the caller's own audit trail (enforced server-side
// by the audit service for non-service actors).
func (g *gateway) handleAudit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	resp, err := g.audit.List(svcCtx(r), &auditv1.ListAuditRequest{
		ActorId:    r.URL.Query().Get("actor_id"),
		Action:     r.URL.Query().Get("action"),
		ResourceId: r.URL.Query().Get("resource_id"),
		Limit:      int32(limit),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	entries := make([]auditDTO, 0, len(resp.Entries))
	for _, e := range resp.Entries {
		entries = append(entries, toAuditDTO(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}
