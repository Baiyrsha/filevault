package main

import (
	"net/http"
	"strings"

	authv1 "filevault/gen/auth/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type credentials struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (g *gateway) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if !readJSON(w, r, &req) {
		return
	}
	resp, err := g.auth.Register(r.Context(), &authv1.RegisterRequest{
		Username: req.Username,
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": toUserDTO(resp.User)})
}

func (g *gateway) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	resp, err := g.auth.Login(r.Context(), &authv1.LoginRequest{
		Username: req.Username,
		Password: req.Password,
	})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": resp.Token, "user": toUserDTO(resp.User)})
}

func (g *gateway) handleMe(w http.ResponseWriter, r *http.Request) {
	id, _ := actorFrom(r)
	resp, err := g.auth.GetUser(svcCtx(r), &authv1.GetUserRequest{UserId: id})
	if err != nil {
		writeGRPCErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": toUserDTO(resp.User)})
}

// lookupUser resolves a username through the auth service.
func (g *gateway) lookupUser(r *http.Request, username string) (string, error) {
	resp, err := g.auth.GetUserByUsername(svcCtx(r), &authv1.GetUserByUsernameRequest{
		Username: strings.TrimSpace(username),
	})
	if err != nil {
		return "", err
	}
	if resp.User == nil {
		return "", status.Error(codes.NotFound, "user not found")
	}
	return resp.User.Id, nil
}
