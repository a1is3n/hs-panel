package server

import (
	"net/http"
	"sort"
	"strings"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
)

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	users, err := s.Headscale.API().ListUsers(ctx, &v1.ListUsersRequest{})
	if err != nil {
		s.writeHSError(w, "list users", err)
		return
	}
	nodes, err := s.Headscale.API().ListNodes(ctx, &v1.ListNodesRequest{})
	if err != nil {
		s.writeHSError(w, "list nodes", err)
		return
	}
	count := map[uint64]int{}
	for _, n := range nodes.GetNodes() {
		count[n.GetUser().GetId()]++
	}
	out := make([]UserView, 0, len(users.GetUsers()))
	for _, u := range users.GetUsers() {
		out = append(out, UserView{
			ID: u.GetId(), Name: u.GetName(), DisplayName: u.GetDisplayName(), Email: u.GetEmail(),
			Provider: u.GetProvider(), CreatedAt: ts(u.GetCreatedAt()), NodeCount: count[u.GetId()],
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		DisplayName string `json:"display_name"`
		Email       string `json:"email"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 63 {
		writeError(w, http.StatusBadRequest, "invalid_name")
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().CreateUser(ctx, &v1.CreateUserRequest{
		Name: req.Name, DisplayName: strings.TrimSpace(req.DisplayName), Email: strings.TrimSpace(req.Email),
	})
	s.auditWrite(r, "user.create", "user:"+req.Name, err, req)
	if err != nil {
		s.writeHSError(w, "create user", err)
		return
	}
	u := res.GetUser()
	writeJSON(w, http.StatusCreated, UserView{ID: u.GetId(), Name: u.GetName(), DisplayName: u.GetDisplayName(),
		Email: u.GetEmail(), Provider: u.GetProvider(), CreatedAt: ts(u.GetCreatedAt())})
}

func (s *Server) findUser(w http.ResponseWriter, r *http.Request, id uint64) (*v1.User, bool) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().ListUsers(ctx, &v1.ListUsersRequest{Id: id})
	if err != nil {
		s.writeHSError(w, "get user", err)
		return nil, false
	}
	if len(res.GetUsers()) != 1 {
		writeError(w, http.StatusNotFound, "not_found")
		return nil, false
	}
	return res.GetUsers()[0], true
}

func (s *Server) renameUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 63 {
		writeError(w, http.StatusBadRequest, "invalid_name")
		return
	}
	before, ok := s.findUser(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	oldName := before.GetName()
	res, err := s.Headscale.API().RenameUser(ctx, &v1.RenameUserRequest{OldId: id, NewName: req.Name})
	s.auditWrite(r, "user.rename", "user:"+itoa(id)+":"+oldName, err,
		map[string]string{"before": oldName, "after": req.Name})
	if err != nil {
		s.writeHSError(w, "rename user", err)
		return
	}
	u := res.GetUser()
	writeJSON(w, http.StatusOK, UserView{ID: u.GetId(), Name: u.GetName(), DisplayName: u.GetDisplayName(),
		Email: u.GetEmail(), Provider: u.GetProvider(), CreatedAt: ts(u.GetCreatedAt())})
}

// deleteUser refuses users that still own nodes: Headscale's database
// deletes a user's nodes together with the user (ON DELETE CASCADE).
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	u, ok := s.findUser(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	nodes, err := s.Headscale.API().ListNodes(ctx, &v1.ListNodesRequest{})
	if err != nil {
		s.writeHSError(w, "list nodes", err)
		return
	}
	owned := 0
	for _, n := range nodes.GetNodes() {
		if n.GetUser().GetId() == id {
			owned++
		}
	}
	target := "user:" + itoa(id) + ":" + u.GetName()
	if owned > 0 {
		e := map[string]any{"reason": "user_has_nodes", "nodes": owned}
		s.auditDenied(r, "user.delete", target, e)
		writeJSON(w, http.StatusConflict, map[string]any{"error": "user_has_nodes", "nodes": owned})
		return
	}
	_, err = s.Headscale.API().DeleteUser(ctx, &v1.DeleteUserRequest{Id: id})
	s.auditWrite(r, "user.delete", target, err, map[string]string{"name": u.GetName(), "email": u.GetEmail()})
	if err != nil {
		s.writeHSError(w, "delete user", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
