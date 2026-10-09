package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"

	filev1 "filevault/gen/file/v1"
	versionv1 "filevault/gen/version/v1"
)

func (g *gateway) handleListFiles(w http.ResponseWriter, r *http.Request) {
	resp, err := g.files.ListFiles(svcCtx(r), &filev1.ListFilesRequest{})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	files := make([]fileDTO, 0, len(resp.Files))
	for _, f := range resp.Files {
		files = append(files, toFileDTO(f))
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (g *gateway) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	file, mime, name, teamID, comment, ok := parseUpload(w, r)
	if !ok {
		return
	}
	defer file.Close()

	content, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read upload")
		return
	}
	resp, err := g.files.UploadFile(svcCtx(r), &filev1.UploadFileRequest{
		Name:     name,
		Content:  content,
		MimeType: mime,
		TeamId:   teamID,
		Comment:  comment,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"file": toFileDTO(resp.File)})
}

// parseUpload reads a multipart upload: the file part plus optional
// name / team_id / comment (and base_version for edits).
func parseUpload(w http.ResponseWriter, r *http.Request) (multipart.File, string, string, string, string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "upload too large (max 64 MiB)")
			return nil, "", "", "", "", false
		}
		writeError(w, http.StatusBadRequest, "malformed multipart upload")
		return nil, "", "", "", "", false
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "multipart field 'file' is required")
		return nil, "", "", "", "", false
	}
	name := r.FormValue("name")
	if name == "" {
		name = filepath.Base(header.Filename)
	}
	mime := header.Header.Get("Content-Type")
	return file, mime, name, r.FormValue("team_id"), r.FormValue("comment"), true
}

func (g *gateway) handleGetFile(w http.ResponseWriter, r *http.Request) {
	resp, err := g.files.GetFile(svcCtx(r), &filev1.GetFileRequest{FileId: r.PathValue("id")})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": toFileDTO(resp.File)})
}

func (g *gateway) handleDeleteFile(w http.ResponseWriter, r *http.Request) {
	resp, err := g.files.DeleteFile(svcCtx(r), &filev1.DeleteFileRequest{FileId: r.PathValue("id")})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": resp.Deleted})
}

func (g *gateway) handleDownloadFile(w http.ResponseWriter, r *http.Request) {
	version := 0
	if v := r.URL.Query().Get("version"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > math.MaxInt32 {
			writeError(w, http.StatusBadRequest, "invalid version")
			return
		}
		version = n
	}
	resp, err := g.files.DownloadFile(svcCtx(r), &filev1.DownloadFileRequest{
		FileId:  r.PathValue("id"),
		Version: int32(version),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	serveDownload(w, resp.File.Name, resp.File.MimeType, resp.Content)
}

func (g *gateway) handleDownloadVersion(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 1 || n > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "invalid version number")
		return
	}
	resp, err := g.files.DownloadFile(svcCtx(r), &filev1.DownloadFileRequest{
		FileId:  r.PathValue("id"),
		Version: int32(n),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	serveDownload(w, fmt.Sprintf("%s.v%d", resp.File.Name, n), resp.File.MimeType, resp.Content)
}

func serveDownload(w http.ResponseWriter, name, mime string, content []byte) {
	if mime == "" {
		mime = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filepath.Base(name)))
	w.Header().Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

// handleEditFile commits a new version; an optimistic-concurrency failure
// returns HTTP 409 with the conflict id for the UI to resolve.
func (g *gateway) handleEditFile(w http.ResponseWriter, r *http.Request) {
	file, _, _, _, comment, ok := parseUpload(w, r)
	if !ok {
		return
	}
	defer file.Close()

	baseVersion, err := strconv.Atoi(r.FormValue("base_version"))
	if err != nil || baseVersion < 0 || baseVersion > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "base_version must be a non-negative integer")
		return
	}
	content, err := io.ReadAll(file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read upload")
		return
	}

	resp, err := g.files.CommitEdit(svcCtx(r), &filev1.CommitEditRequest{
		FileId:      r.PathValue("id"),
		Content:     content,
		BaseVersion: int32(baseVersion),
		Comment:     comment,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	if resp.Conflict {
		writeJSON(w, http.StatusConflict, map[string]any{
			"conflict":       true,
			"conflictId":     resp.ConflictId,
			"currentVersion": resp.CurrentVersion,
			"message":        "the file changed while you were editing",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": toFileDTO(resp.File)})
}

func (g *gateway) handleHistory(w http.ResponseWriter, r *http.Request) {
	resp, err := g.versions.GetHistory(svcCtx(r), &versionv1.GetHistoryRequest{FileId: r.PathValue("id")})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	versions := make([]versionDTO, 0, len(resp.Versions))
	for _, v := range resp.Versions {
		versions = append(versions, toVersionDTO(v))
	}
	writeJSON(w, http.StatusOK, map[string]any{"versions": versions})
}

func (g *gateway) handleDiff(w http.ResponseWriter, r *http.Request) {
	from, err1 := strconv.Atoi(r.URL.Query().Get("from"))
	to, err2 := strconv.Atoi(r.URL.Query().Get("to"))
	if err1 != nil || err2 != nil || from < 1 || to < 1 || from > math.MaxInt32 || to > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "from and to version numbers are required")
		return
	}
	resp, err := g.versions.CompareVersions(svcCtx(r), &versionv1.CompareVersionsRequest{
		FileId: r.PathValue("id"),
		From:   int32(from),
		To:     int32(to),
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	lines := make([]diffLineDTO, 0, len(resp.Lines))
	for _, l := range resp.Lines {
		lines = append(lines, diffLineDTO{Op: l.Op, FromLine: l.FromLine, ToLine: l.ToLine, Text: l.Text})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"lines": lines, "additions": resp.Additions, "deletions": resp.Deletions,
	})
}

func (g *gateway) handleRevert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int32  `json:"version"`
		Comment string `json:"comment"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.Version < 1 {
		writeError(w, http.StatusBadRequest, "version must be >= 1")
		return
	}
	resp, err := g.versions.RevertToVersion(svcCtx(r), &versionv1.RevertToVersionRequest{
		FileId:  r.PathValue("id"),
		Version: req.Version,
		Comment: req.Comment,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": toVersionDTO(resp.Version)})
}
