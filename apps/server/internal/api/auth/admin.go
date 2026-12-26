package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/internal/audit"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
)

// Signed lets signed-in viewers use the admin API from the web app: their
// token is checked like a private-port call's, and their user's role must
// allow the service.
type Signed struct {
	Secret   string
	Sessions *session.Store
	Users    *users.Store
}

// AdminInterceptor admits calls that carry one of the admin API keys as a
// bearer token, or with signed set, the viewer token of a user with role
// need or higher.
type AdminInterceptor struct {
	hashes       [][32]byte
	fingerprints []string
	signed       *Signed
	need         users.Role
}

func NewAdminInterceptor(keys []string, signed *Signed, need users.Role) *AdminInterceptor {
	i := &AdminInterceptor{signed: signed, need: need}
	for _, k := range keys {
		h := sha256.Sum256([]byte(k))
		i.hashes = append(i.hashes, h)
		i.fingerprints = append(i.fingerprints, audit.KeyFingerprint(h))
	}
	return i
}

// Comparing hashes keeps the time taken independent of the keys' contents
// and lengths. Every key is compared, so the time also doesn't depend on
// which key matched.
func (i *AdminInterceptor) check(ctx context.Context, header, procedure string) (context.Context, error) {
	raw, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || raw == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("missing bearer token"))
	}
	got := sha256.Sum256([]byte(raw))
	match, which := 0, 0
	for n, h := range i.hashes {
		eq := subtle.ConstantTimeCompare(got[:], h[:])
		match |= eq
		which = subtle.ConstantTimeSelect(eq, n, which)
	}
	if match == 1 {
		fp := i.fingerprints[which]
		return audit.WithActor(ctx, audit.Actor{Kind: audit.ActorAPIKey, ID: fp, Name: "API key " + fp}), nil
	}
	if i.signed == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid admin API key"))
	}
	v, err := viewer(ctx, i.signed.Secret, i.signed.Sessions, header)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeUnauthenticated {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid admin API key or session token"))
		}
		return nil, err
	}
	role, err := i.signed.Users.Role(ctx, v.Subject)
	if err != nil {
		log.Error().Err(err).Str("subject", v.Subject).Msg("role lookup failed")
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("looking up the user failed"))
	}
	if !users.Allows(role, i.need) {
		return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("this needs the %s role", i.need))
	}
	if writes(procedure) {
		log.Info().Str("subject", v.Subject).Str("call", procedure).Msg("changed in the web app")
	}
	ctx = audit.WithActor(ctx, audit.Actor{Kind: audit.ActorUser, ID: v.Subject, Name: v.Name})
	return context.WithValue(ctx, ctxKey{}, v), nil
}

// writes reports whether an admin API call changes anything, from its name:
// every call but List and Get does.
func writes(procedure string) bool {
	_, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
	return !strings.HasPrefix(method, "List") && !strings.HasPrefix(method, "Get")
}

func (i *AdminInterceptor) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		ctx, err := i.check(ctx, req.Header().Get("Authorization"), req.Spec().Procedure)
		if err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

func (i *AdminInterceptor) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (i *AdminInterceptor) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		ctx, err := i.check(ctx, conn.RequestHeader().Get("Authorization"), conn.Spec().Procedure)
		if err != nil {
			return err
		}
		return next(ctx, conn)
	}
}
