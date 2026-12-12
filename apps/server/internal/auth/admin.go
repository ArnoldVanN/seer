package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"

	"connectrpc.com/connect"
	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/seer/apps/server/internal/session"
)

// Editors lets signed-in viewers use the admin API, for the web app's config
// editor: their token is checked like a private-port call's, and their
// session must be the admin login's.
type Editors struct {
	Secret   string
	Sessions *session.Store
}

// Allowed reports whether the session for subject may edit. Only the admin
// login may, until there are users with roles: the web app gives its sessions
// subjects starting "admin:", and OIDC ones "oidc:".
func (e *Editors) Allowed(subject string) bool {
	return e != nil && strings.HasPrefix(subject, "admin:")
}

// AdminInterceptor admits calls that carry one of the admin API keys as a
// bearer token, or with editors set, an editor's viewer token.
type AdminInterceptor struct {
	hashes  [][32]byte
	editors *Editors
}

func NewAdminInterceptor(keys []string, editors *Editors) *AdminInterceptor {
	i := &AdminInterceptor{editors: editors}
	for _, k := range keys {
		i.hashes = append(i.hashes, sha256.Sum256([]byte(k)))
	}
	return i
}

// Comparing hashes keeps the time taken independent of the keys' contents
// and lengths. Every key is compared, so it doesn't depend on which matched.
func (i *AdminInterceptor) check(ctx context.Context, header, procedure string) (context.Context, error) {
	raw, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || raw == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("missing bearer token"))
	}
	got := sha256.Sum256([]byte(raw))
	match := 0
	for _, h := range i.hashes {
		match |= subtle.ConstantTimeCompare(got[:], h[:])
	}
	if match == 1 {
		return ctx, nil
	}
	if i.editors == nil {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid admin API key"))
	}
	v, err := viewer(ctx, i.editors.Secret, i.editors.Sessions, header)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeUnauthenticated {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid admin API key or session token"))
		}
		return nil, err
	}
	if !i.editors.Allowed(v.Subject) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only the admin login may edit config"))
	}
	if writes(procedure) {
		log.Info().Str("subject", v.Subject).Str("call", procedure).Msg("config edited in the web app")
	}
	return context.WithValue(ctx, ctxKey{}, v), nil
}

// writes reports whether an admin API call changes anything, from its name.
func writes(procedure string) bool {
	_, method, _ := strings.Cut(strings.TrimPrefix(procedure, "/"), "/")
	return strings.HasPrefix(method, "Put") || strings.HasPrefix(method, "Delete")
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
