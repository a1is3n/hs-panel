package server

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/a1is3n/hs-panel/internal/hsdb"
	"github.com/a1is3n/hs-panel/internal/insight"
	"github.com/a1is3n/hs-panel/internal/store"
)

// hsCall bounds a call to Headscale. It is not cancelled when the client
// disconnects: a change Headscale is applying must finish and be audited.
func (s *Server) hsCall(r *http.Request) (context.Context, context.CancelFunc) {
	t := s.HeadscaleTimeout
	if t <= 0 {
		t = 10 * time.Second
	}
	return context.WithTimeout(context.WithoutCancel(r.Context()), t)
}

// writeHSError maps a Headscale gRPC error to an HTTP response. Headscale's
// own message is passed on for client errors (it explains e.g. an invalid
// name); server-side failures only get a code.
func (s *Server) writeHSError(w http.ResponseWriter, op string, err error) {
	st, _ := status.FromError(err)
	type body struct {
		Error   string `json:"error"`
		Message string `json:"message,omitempty"`
	}
	switch st.Code() {
	case codes.InvalidArgument, codes.OutOfRange:
		writeJSON(w, http.StatusBadRequest, body{"invalid", st.Message()})
	case codes.NotFound:
		writeJSON(w, http.StatusNotFound, body{"not_found", st.Message()})
	case codes.AlreadyExists:
		writeJSON(w, http.StatusConflict, body{"already_exists", st.Message()})
	case codes.FailedPrecondition, codes.Aborted:
		writeJSON(w, http.StatusConflict, body{"conflict", st.Message()})
	case codes.PermissionDenied, codes.Unauthenticated:
		s.log().Error("headscale rejected the panel's API key", "op", op, "err", err)
		writeError(w, http.StatusBadGateway, "headscale_auth")
	case codes.Unavailable, codes.DeadlineExceeded:
		s.log().Error("headscale unavailable", "op", op, "err", err)
		writeError(w, http.StatusBadGateway, "headscale_unavailable")
	default:
		// Headscale often returns codes.Unknown with a useful message for
		// user mistakes (e.g. "user not found"); show it, it holds no secrets.
		s.log().Warn("headscale error", "op", op, "err", err)
		writeJSON(w, http.StatusBadGateway, body{"headscale_error", st.Message()})
	}
}

// hsErrorMessage is a short, secret-free description of a Headscale error.
func hsErrorMessage(err error) string {
	st, _ := status.FromError(err)
	if m := st.Message(); m != "" {
		return m
	}
	return st.Code().String()
}

// decodeJSON reads a small JSON body strictly.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeJSONMax(w, r, v, 64<<10)
}

// decodeJSONMax reads a JSON body of at most max bytes strictly.
func decodeJSONMax(w http.ResponseWriter, r *http.Request, v any, max int64) bool {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, max))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (uint64, bool) {
	id, err := strconv.ParseUint(chi.URLParam(r, name), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "bad_id")
		return 0, false
	}
	return id, true
}

// auditWrite records a change made by the current session. A successful
// change also asks the poller for a fresh snapshot.
func (s *Server) auditWrite(r *http.Request, action, target string, err error, detail any) {
	if err == nil && s.Feed != nil {
		defer s.Feed.Kick()
	}
	s.auditAction(r, action, target, err, detail)
}

// auditAction records an action of the current session that changes nothing
// in Headscale.
func (s *Server) auditAction(r *http.Request, action, target string, err error, detail any) {
	sess := sessionFrom(r.Context())
	e := store.AuditEntry{Actor: sess.Username, Role: sess.Role, Action: action, Target: target, Result: store.ResultOK}
	if err != nil {
		e.Result = store.ResultError
		st, _ := status.FromError(err)
		detail = map[string]any{"request": detail, "error": st.Message()}
	}
	s.audit(r, e, detail)
}

// ---- JSON views of Headscale objects ----

func ts(t *timestamppb.Timestamp) *time.Time {
	if t == nil || t.GetSeconds() <= 0 {
		return nil // Headscale uses year 1 for "unset"
	}
	v := t.AsTime().UTC()
	return &v
}

// UserRef identifies a user inside other objects.
type UserRef struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
}

func userRef(u *v1.User) UserRef { return UserRef{ID: u.GetId(), Name: u.GetName()} }

// NodeView is a node as the UI sees it.
type NodeView struct {
	ID              uint64     `json:"id"`
	Name            string     `json:"name"`
	User            UserRef    `json:"user"`
	IPs             []string   `json:"ips"`
	Online          bool       `json:"online"`
	LastSeen        *time.Time `json:"last_seen"`
	Expiry          *time.Time `json:"expiry"`
	Expired         bool       `json:"expired"`
	CreatedAt       *time.Time `json:"created_at"`
	RegisterMethod  string     `json:"register_method"`
	Tags            []string   `json:"tags"`
	ApprovedRoutes  []string   `json:"approved_routes"`
	AvailableRoutes []string   `json:"available_routes"`
	SubnetRoutes    []string   `json:"subnet_routes"`
	// From the read-only database, when configured.
	Extra *hsdb.NodeExtra `json:"extra,omitempty"`
	// Location is where the client's last reported endpoints place it (needs
	// the database).
	Location *insight.Place `json:"location,omitempty"`
	// VersionStatus compares the client version with the latest stable
	// release: current, outdated or unknown (needs the database).
	VersionStatus string `json:"version_status,omitempty"`
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s *Server) nodeView(n *v1.Node, extras map[uint64]hsdb.NodeExtra) NodeView {
	v := NodeView{
		ID: n.GetId(), Name: n.GetGivenName(), User: userRef(n.GetUser()),
		IPs: nonNil(n.GetIpAddresses()), Online: n.GetOnline(),
		LastSeen: ts(n.GetLastSeen()), Expiry: ts(n.GetExpiry()), CreatedAt: ts(n.GetCreatedAt()),
		RegisterMethod:  registerMethod(n.GetRegisterMethod()),
		Tags:            nonNil(n.GetTags()),
		ApprovedRoutes:  nonNil(n.GetApprovedRoutes()),
		AvailableRoutes: nonNil(n.GetAvailableRoutes()),
		SubnetRoutes:    nonNil(n.GetSubnetRoutes()),
	}
	if v.Expiry != nil && !v.Expiry.After(s.now()) {
		v.Expired = true
	}
	if x, ok := extras[v.ID]; ok {
		v.Extra = &x
		place := insight.Locate(x.Endpoints, s.Locations)
		v.Location = &place
		v.VersionStatus = s.latest().Status(x.ClientVersion, x.OS)
	}
	return v
}

// latest returns the release to compare client versions with, or nil.
func (s *Server) latest() *insight.Latest {
	if s.Releases == nil {
		return nil
	}
	return s.Releases.Latest().Latest
}

func registerMethod(m v1.RegisterMethod) string {
	switch m {
	case v1.RegisterMethod_REGISTER_METHOD_AUTH_KEY:
		return "auth_key"
	case v1.RegisterMethod_REGISTER_METHOD_CLI:
		return "cli"
	case v1.RegisterMethod_REGISTER_METHOD_OIDC:
		return "oidc"
	}
	return "unspecified"
}

// UserView is a Headscale user.
type UserView struct {
	ID          uint64     `json:"id"`
	Name        string     `json:"name"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	Provider    string     `json:"provider"`
	CreatedAt   *time.Time `json:"created_at"`
	NodeCount   int        `json:"node_count"`
}

// PreAuthKeyView never contains the key itself.
type PreAuthKeyView struct {
	ID         uint64     `json:"id"`
	User       *UserRef   `json:"user"`
	Reusable   bool       `json:"reusable"`
	Ephemeral  bool       `json:"ephemeral"`
	Used       bool       `json:"used"`
	Expiration *time.Time `json:"expiration"`
	Expired    bool       `json:"expired"`
	CreatedAt  *time.Time `json:"created_at"`
	Tags       []string   `json:"tags"`
}

func (s *Server) preAuthKeyView(k *v1.PreAuthKey) PreAuthKeyView {
	v := PreAuthKeyView{
		ID: k.GetId(), Reusable: k.GetReusable(), Ephemeral: k.GetEphemeral(), Used: k.GetUsed(),
		Expiration: ts(k.GetExpiration()), CreatedAt: ts(k.GetCreatedAt()), Tags: nonNil(k.GetAclTags()),
	}
	if k.GetUser() != nil && k.GetUser().GetId() != 0 {
		u := userRef(k.GetUser())
		v.User = &u
	}
	if v.Expiration != nil && !v.Expiration.After(s.now()) {
		v.Expired = true
	}
	return v
}

// APIKeyView describes a Headscale API key (prefix only).
type APIKeyView struct {
	ID         uint64     `json:"id"`
	Prefix     string     `json:"prefix"`
	Expiration *time.Time `json:"expiration"`
	Expired    bool       `json:"expired"`
	CreatedAt  *time.Time `json:"created_at"`
	LastSeen   *time.Time `json:"last_seen"`
	// Current marks the key this panel itself uses; it cannot be revoked here.
	Current bool `json:"current"`
}
