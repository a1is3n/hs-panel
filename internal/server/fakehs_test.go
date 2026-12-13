package server

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	v1 "github.com/juanfont/headscale/gen/go/headscale/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/a1is3n/hs-panel/internal/headscale"
	"github.com/a1is3n/hs-panel/internal/hsdb"
)

// fakeAPI is an in-memory stand-in for Headscale's gRPC API. Methods not
// overridden panic through the nil embedded interface, so an unexpected
// call fails the test loudly.
type fakeAPI struct {
	v1.HeadscaleServiceClient
	mu      sync.Mutex
	users   map[uint64]*v1.User
	nodes   map[uint64]*v1.Node
	keys    map[uint64]*v1.PreAuthKey
	apiKeys []*v1.ApiKey
	nextID  uint64
	calls   []string
	// lastAuthID is the auth ID of the last AuthRegister call.
	lastAuthID string
	// duringExpire runs inside ExpireNode; expireCtxErr is the context
	// error seen right after it.
	duringExpire func()
	expireCtxErr error
	// policy state; policyFile simulates policy.mode: file.
	policy     string
	policyAt   *timestamppb.Timestamp
	policyFile bool
}

func newFakeAPI() *fakeAPI {
	f := &fakeAPI{users: map[uint64]*v1.User{}, nodes: map[uint64]*v1.Node{}, keys: map[uint64]*v1.PreAuthKey{}, nextID: 100}
	f.users[1] = &v1.User{Id: 1, Name: "alice"}
	f.users[2] = &v1.User{Id: 2, Name: "empty"}
	f.nodes[10] = &v1.Node{Id: 10, GivenName: "alice-laptop", User: f.users[1], IpAddresses: []string{"100.64.0.1"},
		AvailableRoutes: []string{"10.0.0.0/8", "0.0.0.0/0"}, ApprovedRoutes: []string{"10.0.0.0/8"},
		SubnetRoutes: []string{"10.0.0.0/8"}, Online: true}
	f.policy = "// seeded\n{\"acls\": []}\n"
	f.policyAt = timestamppb.Now()
	f.apiKeys = []*v1.ApiKey{{Id: 1, Prefix: "ownprefix123"}, {Id: 2, Prefix: "otherprefix1"}}
	return f
}

func (f *fakeAPI) call(name string) {
	f.calls = append(f.calls, name)
}

func (f *fakeAPI) ListNodes(_ context.Context, _ *v1.ListNodesRequest, _ ...grpc.CallOption) (*v1.ListNodesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("ListNodes")
	out := &v1.ListNodesResponse{}
	for _, n := range f.nodes {
		out.Nodes = append(out.Nodes, proto.Clone(n).(*v1.Node))
	}
	return out, nil
}

func (f *fakeAPI) GetNode(_ context.Context, in *v1.GetNodeRequest, _ ...grpc.CallOption) (*v1.GetNodeResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n, ok := f.nodes[in.GetNodeId()]
	if !ok {
		return nil, status.Error(codes.NotFound, "node not found")
	}
	return &v1.GetNodeResponse{Node: proto.Clone(n).(*v1.Node)}, nil
}

func (f *fakeAPI) RenameNode(_ context.Context, in *v1.RenameNodeRequest, _ ...grpc.CallOption) (*v1.RenameNodeResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("RenameNode")
	if in.GetNewName() == "BAD NAME" {
		return nil, status.Error(codes.InvalidArgument, "name is not a valid DNS label")
	}
	n := f.nodes[in.GetNodeId()]
	n.GivenName = in.GetNewName()
	return &v1.RenameNodeResponse{Node: n}, nil
}

func (f *fakeAPI) ExpireNode(ctx context.Context, in *v1.ExpireNodeRequest, _ ...grpc.CallOption) (*v1.ExpireNodeResponse, error) {
	if f.duringExpire != nil {
		f.duringExpire()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.expireCtxErr = ctx.Err()
	f.call("ExpireNode")
	n := f.nodes[in.GetNodeId()]
	n.Expiry = timestamppb.New(timestamppb.Now().AsTime().Add(-1))
	return &v1.ExpireNodeResponse{Node: n}, nil
}

func (f *fakeAPI) DeleteNode(_ context.Context, in *v1.DeleteNodeRequest, _ ...grpc.CallOption) (*v1.DeleteNodeResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("DeleteNode")
	delete(f.nodes, in.GetNodeId())
	return &v1.DeleteNodeResponse{}, nil
}

func (f *fakeAPI) SetTags(_ context.Context, in *v1.SetTagsRequest, _ ...grpc.CallOption) (*v1.SetTagsResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("SetTags")
	n := f.nodes[in.GetNodeId()]
	n.Tags = in.GetTags()
	return &v1.SetTagsResponse{Node: n}, nil
}

func (f *fakeAPI) SetApprovedRoutes(_ context.Context, in *v1.SetApprovedRoutesRequest, _ ...grpc.CallOption) (*v1.SetApprovedRoutesResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("SetApprovedRoutes")
	n := f.nodes[in.GetNodeId()]
	n.ApprovedRoutes = in.GetRoutes()
	return &v1.SetApprovedRoutesResponse{Node: n}, nil
}

func (f *fakeAPI) ListUsers(_ context.Context, in *v1.ListUsersRequest, _ ...grpc.CallOption) (*v1.ListUsersResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := &v1.ListUsersResponse{}
	for _, u := range f.users {
		if in.GetId() == 0 || in.GetId() == u.GetId() {
			out.Users = append(out.Users, u)
		}
	}
	return out, nil
}

func (f *fakeAPI) CreateUser(_ context.Context, in *v1.CreateUserRequest, _ ...grpc.CallOption) (*v1.CreateUserResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("CreateUser")
	for _, u := range f.users {
		if u.GetName() == in.GetName() {
			return nil, status.Error(codes.AlreadyExists, "user already exists")
		}
	}
	f.nextID++
	u := &v1.User{Id: f.nextID, Name: in.GetName(), DisplayName: in.GetDisplayName(), Email: in.GetEmail()}
	f.users[u.Id] = u
	return &v1.CreateUserResponse{User: u}, nil
}

func (f *fakeAPI) RenameUser(_ context.Context, in *v1.RenameUserRequest, _ ...grpc.CallOption) (*v1.RenameUserResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("RenameUser")
	u := f.users[in.GetOldId()]
	u.Name = in.GetNewName()
	return &v1.RenameUserResponse{User: u}, nil
}

func (f *fakeAPI) DeleteUser(_ context.Context, in *v1.DeleteUserRequest, _ ...grpc.CallOption) (*v1.DeleteUserResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("DeleteUser")
	delete(f.users, in.GetId())
	return &v1.DeleteUserResponse{}, nil
}

func (f *fakeAPI) ListPreAuthKeys(_ context.Context, _ *v1.ListPreAuthKeysRequest, _ ...grpc.CallOption) (*v1.ListPreAuthKeysResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := &v1.ListPreAuthKeysResponse{}
	for _, k := range f.keys {
		out.PreAuthKeys = append(out.PreAuthKeys, k)
	}
	return out, nil
}

func (f *fakeAPI) CreatePreAuthKey(_ context.Context, in *v1.CreatePreAuthKeyRequest, _ ...grpc.CallOption) (*v1.CreatePreAuthKeyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("CreatePreAuthKey")
	f.nextID++
	k := &v1.PreAuthKey{Id: f.nextID, Key: fmt.Sprintf("hskey-auth-fakeprefix%d-SECRETVALUE", f.nextID), // gitleaks:allow (test fixture)
		User: f.users[in.GetUser()], Reusable: in.GetReusable(), Ephemeral: in.GetEphemeral(),
		Expiration: in.GetExpiration(), AclTags: in.GetAclTags()}
	f.keys[k.Id] = k
	return &v1.CreatePreAuthKeyResponse{PreAuthKey: k}, nil
}

func (f *fakeAPI) ListApiKeys(_ context.Context, _ *v1.ListApiKeysRequest, _ ...grpc.CallOption) (*v1.ListApiKeysResponse, error) {
	return &v1.ListApiKeysResponse{ApiKeys: f.apiKeys}, nil
}

func (f *fakeAPI) ExpireApiKey(_ context.Context, in *v1.ExpireApiKeyRequest, _ ...grpc.CallOption) (*v1.ExpireApiKeyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("ExpireApiKey:" + in.GetPrefix())
	return &v1.ExpireApiKeyResponse{}, nil
}

func (f *fakeAPI) DeleteApiKey(_ context.Context, in *v1.DeleteApiKeyRequest, _ ...grpc.CallOption) (*v1.DeleteApiKeyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("DeleteApiKey:" + in.GetPrefix())
	return &v1.DeleteApiKeyResponse{}, nil
}

func (f *fakeAPI) AuthRegister(_ context.Context, in *v1.AuthRegisterRequest, _ ...grpc.CallOption) (*v1.AuthRegisterResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("AuthRegister")
	f.lastAuthID = in.GetAuthId()
	f.nextID++
	n := &v1.Node{Id: f.nextID, GivenName: "new-node", User: f.users[1]}
	return &v1.AuthRegisterResponse{Node: n}, nil
}

func (f *fakeAPI) GetPolicy(_ context.Context, _ *v1.GetPolicyRequest, _ ...grpc.CallOption) (*v1.GetPolicyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.policyFile {
		return &v1.GetPolicyResponse{Policy: f.policy}, nil
	}
	return &v1.GetPolicyResponse{Policy: f.policy, UpdatedAt: f.policyAt}, nil
}

// fakeInvalid marks a policy text the fake Headscale rejects.
const fakeInvalid = "INVALID"

func (f *fakeAPI) CheckPolicy(_ context.Context, in *v1.CheckPolicyRequest, _ ...grpc.CallOption) (*v1.CheckPolicyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("CheckPolicy")
	if strings.Contains(in.GetPolicy(), fakeInvalid) {
		return nil, status.Error(codes.InvalidArgument, `group "group:nope" is not defined`)
	}
	return &v1.CheckPolicyResponse{}, nil
}

func (f *fakeAPI) SetPolicy(_ context.Context, in *v1.SetPolicyRequest, _ ...grpc.CallOption) (*v1.SetPolicyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.call("SetPolicy")
	if f.policyFile {
		return nil, status.Error(codes.Unknown, "update is disabled for modes other than 'database'")
	}
	f.policy = in.GetPolicy()
	f.policyAt = timestamppb.Now()
	return &v1.SetPolicyResponse{Policy: f.policy, UpdatedAt: f.policyAt}, nil
}

func (f *fakeAPI) setOnline(id uint64, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nodes[id].Online = on
}

// setExternal changes the policy as the Headscale CLI would.
func (f *fakeAPI) setExternal(p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.policy = p
	f.policyAt = timestamppb.Now()
}

func (f *fakeAPI) called(name string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == name {
			return true
		}
	}
	return false
}

type fakeHS struct {
	h   headscale.Health
	api *fakeAPI
}

func (f fakeHS) Health(context.Context) headscale.Health { return f.h }
func (f fakeHS) API() v1.HeadscaleServiceClient          { return f.api }

type fakeDB struct {
	n      int
	err    error
	extras map[uint64]hsdb.NodeExtra // nil: one default entry for node 10
	// backup is called by Backup; nil returns a fixed name.
	backup func(dir string) (string, error)
}

func (f fakeDB) NodeCount(context.Context) (int, error) { return f.n, f.err }
func (f fakeDB) NodeExtras(context.Context) (map[uint64]hsdb.NodeExtra, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.extras != nil {
		return f.extras, nil
	}
	return map[uint64]hsdb.NodeExtra{10: {Hostname: "ALICE-LAPTOP", OS: "windows", ClientVersion: "1.92.3", Endpoints: []string{"192.0.2.7:41641"}}}, nil
}

func (f fakeDB) Backup(_ context.Context, dir string, _ time.Time) (string, error) {
	if f.backup != nil {
		return f.backup(dir)
	}
	return dir + "/headscale-test.sqlite", nil
}
