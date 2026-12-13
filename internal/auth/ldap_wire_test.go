package auth

// End-to-end test of the LDAP provider over a real LDAPS connection to an
// in-process fake directory (github.com/jimlambrt/gldap), including
// certificate verification.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/go-ldap/ldap/v3"
	"github.com/jimlambrt/gldap"
)

// testPKI returns a server TLS config for 127.0.0.1 and a pool trusting it.
func testPKI(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, _ := x509.ParseCertificate(caDER)

	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")},
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		KeyUsage:    x509.KeyUsageDigitalSignature,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS12,
	}, pool
}

func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// startWireDir serves dir over LDAPS and returns its address.
func startWireDir(t *testing.T, dir *fakeDir, serverTLS *tls.Config) string {
	t.Helper()
	var mu sync.Mutex
	bound := map[int]string{}

	mux, _ := gldap.NewMux()
	_ = mux.Bind(func(w *gldap.ResponseWriter, r *gldap.Request) {
		resp := r.NewBindResponse(gldap.WithResponseCode(gldap.ResultInvalidCredentials))
		defer func() { _ = w.Write(resp) }()
		m, err := r.GetSimpleBindMessage()
		if err != nil {
			return
		}
		if dir.bind(m.UserName, string(m.Password)) == nil {
			mu.Lock()
			bound[r.ConnectionID()] = m.UserName
			mu.Unlock()
			resp.SetResultCode(gldap.ResultSuccess)
		}
	})
	_ = mux.Search(func(w *gldap.ResponseWriter, r *gldap.Request) {
		done := r.NewSearchDoneResponse(gldap.WithResponseCode(gldap.ResultSuccess))
		defer func() { _ = w.Write(done) }()
		m, err := r.GetSearchMessage()
		if err != nil {
			done.SetResultCode(gldap.ResultProtocolError)
			return
		}
		mu.Lock()
		as := bound[r.ConnectionID()]
		mu.Unlock()
		res, err := dir.search(as, &ldap.SearchRequest{
			BaseDN: m.BaseDN, Scope: int(m.Scope), Filter: m.Filter, SizeLimit: int(m.SizeLimit),
		})
		var le *ldap.Error
		if errors.As(err, &le) {
			done.SetResultCode(int(le.ResultCode))
			return
		}
		for _, e := range res.Entries {
			attrs := map[string][]string{}
			for _, a := range e.Attributes {
				attrs[a.Name] = a.Values
			}
			_ = w.Write(r.NewSearchResponseEntry(e.DN, gldap.WithAttributes(attrs)))
		}
	})

	s, err := gldap.NewServer()
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Router(mux)
	addr := freePort(t)
	go func() { _ = s.Run(addr, gldap.WithTLSConfig(serverTLS)) }()
	t.Cleanup(func() { _ = s.Stop() })
	for i := 0; i < 100 && !s.Ready(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	return addr
}

func wireProvider(t *testing.T, addr string, pool *x509.CertPool, dir *fakeDir) *LDAP {
	t.Helper()
	p, err := NewLDAP(LDAPConfig{
		URL: "ldaps://" + addr, TLS: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		BindDN: dir.svcDN, BindPassword: dir.svcPW, BaseDN: base, UserFilter: dir.filter,
		GroupMode: "ad_chain", DisplayAttr: "displayName", EmailAttr: "mail", Timeout: 5 * time.Second,
	}, []string{admins, viewers})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLDAPOverTLS(t *testing.T) {
	dir := newFakeDir()
	serverTLS, pool := testPKI(t)
	addr := startWireDir(t, dir, serverTLS)
	p := wireProvider(t, addr, pool, dir)

	id, err := p.Authenticate(context.Background(), "bob", "bob-pass")
	if err != nil {
		t.Fatal(err)
	}
	if roles.Resolve(id.Groups) != RoleViewer || id.DisplayName != "Bob Viewer" {
		t.Fatalf("unexpected identity over the wire: %+v", id)
	}
	if _, err := p.Authenticate(context.Background(), "bob", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password over the wire: %v", err)
	}
}

func TestLDAPRejectsUntrustedCertificate(t *testing.T) {
	dir := newFakeDir()
	serverTLS, _ := testPKI(t)
	_, otherPool := testPKI(t) // a CA that did not sign the server certificate
	addr := startWireDir(t, dir, serverTLS)
	p := wireProvider(t, addr, otherPool, dir)
	if _, err := p.Authenticate(context.Background(), "alice", "alice-pass"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("untrusted certificate accepted: %v", err)
	}
}
