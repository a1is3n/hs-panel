package server

import (
	"fmt"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"

	"github.com/a1is3n/hs-panel/internal/hsdb"
)

func (s *Server) extras(r *http.Request) map[uint64]hsdb.NodeExtra {
	if s.DB == nil {
		return nil
	}
	x, err := s.DB.NodeExtras(r.Context())
	if err != nil {
		// Extras are optional; the list still works without them.
		s.log().Warn("read-only database: node extras unavailable", "err", err)
		return nil
	}
	return x
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	body, err := s.currentNodes(r)
	if err != nil {
		s.writeHSError(w, "list nodes", err)
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// currentNodes returns the node list: the poller's snapshot when fresh (it
// serves every browser without another Headscale call), else a new read.
func (s *Server) currentNodes(r *http.Request) (nodesBody, error) {
	if s.Feed != nil {
		if snap, ok := s.Feed.Latest(); ok {
			return s.nodesFromSnapshot(snap), nil
		}
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().ListNodes(ctx, &v1.ListNodesRequest{})
	if err != nil {
		return nodesBody{}, err
	}
	extras := s.extras(r)
	out := make([]NodeView, 0, len(res.GetNodes()))
	for _, n := range res.GetNodes() {
		out = append(out, s.nodeView(n, extras))
	}
	sortNodes(out)
	return nodesBody{Nodes: out, At: s.now().UTC()}, nil
}

func sortNodes(n []NodeView) {
	sort.Slice(n, func(i, j int) bool { return n[i].ID < n[j].ID })
}

func (s *Server) getNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	n, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.nodeView(n, s.extras(r)))
}

func (s *Server) fetchNode(w http.ResponseWriter, r *http.Request, id uint64) (*v1.Node, bool) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().GetNode(ctx, &v1.GetNodeRequest{NodeId: id})
	if err != nil {
		s.writeHSError(w, "get node", err)
		return nil, false
	}
	return res.GetNode(), true
}

func nodeTarget(n *v1.Node) string {
	return fmt.Sprintf("node:%d:%s", n.GetId(), n.GetGivenName())
}

func (s *Server) renameNode(w http.ResponseWriter, r *http.Request) {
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
	before, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	target, oldName := nodeTarget(before), before.GetGivenName()
	res, err := s.Headscale.API().RenameNode(ctx, &v1.RenameNodeRequest{NodeId: id, NewName: req.Name})
	s.auditWrite(r, "node.rename", target, err, map[string]string{"before": oldName, "after": req.Name})
	if err != nil {
		s.writeHSError(w, "rename node", err)
		return
	}
	writeJSON(w, http.StatusOK, s.nodeView(res.GetNode(), nil))
}

func (s *Server) expireNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	before, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	target, oldExpiry := nodeTarget(before), ts(before.GetExpiry())
	res, err := s.Headscale.API().ExpireNode(ctx, &v1.ExpireNodeRequest{NodeId: id})
	s.auditWrite(r, "node.expire", target, err, map[string]any{"expiry_before": oldExpiry})
	if err != nil {
		s.writeHSError(w, "expire node", err)
		return
	}
	writeJSON(w, http.StatusOK, s.nodeView(res.GetNode(), nil))
}

func (s *Server) deleteNode(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	before, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()
	backup, ok := s.backupBeforeDelete(w, r, nodeTarget(before))
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	_, err := s.Headscale.API().DeleteNode(ctx, &v1.DeleteNodeRequest{NodeId: id})
	detail := map[string]any{
		"user": before.GetUser().GetName(), "ips": before.GetIpAddresses(), "tags": before.GetTags(),
		"approved_routes": before.GetApprovedRoutes(),
	}
	if backup != "" {
		detail["backup"] = backup
	}
	s.auditWrite(r, "node.delete", nodeTarget(before), err, detail)
	if err != nil {
		s.writeHSError(w, "delete node", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setNodeTags(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Tags []string `json:"tags"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	tags, ok := cleanTags(req.Tags)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_tag")
		return
	}
	before, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	target, oldTags := nodeTarget(before), append([]string{}, before.GetTags()...)
	res, err := s.Headscale.API().SetTags(ctx, &v1.SetTagsRequest{NodeId: id, Tags: tags})
	s.auditWrite(r, "node.tags", target, err, map[string]any{"before": oldTags, "after": tags})
	if err != nil {
		s.writeHSError(w, "set tags", err)
		return
	}
	writeJSON(w, http.StatusOK, s.nodeView(res.GetNode(), nil))
}

// cleanTags validates "tag:name" entries and removes duplicates.
func cleanTags(in []string) ([]string, bool) {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		name, found := strings.CutPrefix(t, "tag:")
		if !found || name == "" || len(t) > 64 || strings.ContainsAny(name, " ,:\t") {
			return nil, false
		}
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, true
}

func (s *Server) setNodeRoutes(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var req struct {
		Routes []string `json:"routes"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	routes := []string{}
	for _, rt := range req.Routes {
		p, err := netip.ParsePrefix(strings.TrimSpace(rt))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_route")
			return
		}
		routes = append(routes, p.Masked().String())
	}
	before, ok := s.fetchNode(w, r, id)
	if !ok {
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	target, oldRoutes := nodeTarget(before), append([]string{}, before.GetApprovedRoutes()...)
	res, err := s.Headscale.API().SetApprovedRoutes(ctx, &v1.SetApprovedRoutesRequest{NodeId: id, Routes: routes})
	s.auditWrite(r, "node.routes", target, err, map[string]any{"before": oldRoutes, "after": routes})
	if err != nil {
		s.writeHSError(w, "set routes", err)
		return
	}
	writeJSON(w, http.StatusOK, s.nodeView(res.GetNode(), nil))
}

// registerNode completes a pending interactive login ("headscale auth register").
func (s *Server) registerNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		User   string `json:"user"`
		AuthID string `json:"auth_id"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	req.User, req.AuthID = strings.TrimSpace(req.User), strings.TrimSpace(req.AuthID)
	// Users often paste the whole URL or command; keep only the ID.
	if i := strings.LastIndex(req.AuthID, "/"); i >= 0 {
		req.AuthID = req.AuthID[i+1:]
	}
	if f := strings.Fields(req.AuthID); len(f) > 0 {
		req.AuthID = f[len(f)-1]
	}
	if req.User == "" || req.AuthID == "" {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().AuthRegister(ctx, &v1.AuthRegisterRequest{User: req.User, AuthId: req.AuthID})
	target := "node:new"
	if err == nil {
		target = nodeTarget(res.GetNode())
	}
	s.auditWrite(r, "node.register", target, err, map[string]string{"user": req.User})
	if err != nil {
		s.writeHSError(w, "register node", err)
		return
	}
	writeJSON(w, http.StatusOK, s.nodeView(res.GetNode(), nil))
}

// RouteView is one advertised or approved route of a node.
type RouteView struct {
	NodeID     uint64  `json:"node_id"`
	NodeName   string  `json:"node_name"`
	User       UserRef `json:"user"`
	Online     bool    `json:"online"`
	Prefix     string  `json:"prefix"`
	ExitNode   bool    `json:"exit_node"`
	Advertised bool    `json:"advertised"`
	Approved   bool    `json:"approved"`
	// Serving: approved, advertised and chosen as primary by Headscale.
	Serving bool `json:"serving"`
}

func (s *Server) listRoutes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := s.hsCall(r)
	defer cancel()
	res, err := s.Headscale.API().ListNodes(ctx, &v1.ListNodesRequest{})
	if err != nil {
		s.writeHSError(w, "list nodes", err)
		return
	}
	out := []RouteView{}
	for _, n := range res.GetNodes() {
		set := map[string]*RouteView{}
		get := func(p string) *RouteView {
			if v, ok := set[p]; ok {
				return v
			}
			v := &RouteView{NodeID: n.GetId(), NodeName: n.GetGivenName(), User: userRef(n.GetUser()),
				Online: n.GetOnline(), Prefix: p, ExitNode: p == "0.0.0.0/0" || p == "::/0"}
			set[p] = v
			return v
		}
		for _, p := range n.GetAvailableRoutes() {
			get(p).Advertised = true
		}
		for _, p := range n.GetApprovedRoutes() {
			get(p).Approved = true
		}
		for _, p := range n.GetSubnetRoutes() {
			get(p).Serving = true
		}
		for _, v := range set {
			out = append(out, *v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NodeName != out[j].NodeName {
			return out[i].NodeName < out[j].NodeName
		}
		return out[i].Prefix < out[j].Prefix
	})
	writeJSON(w, http.StatusOK, map[string]any{"routes": out})
}

// itoa is a small helper for targets.
func itoa(n uint64) string { return strconv.FormatUint(n, 10) }
