package status

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"connectrpc.com/connect"

	"github.com/rs/zerolog/log"

	"github.com/ArnoldVanN/argus/apps/server/internal/store/sites"
)

type siteKey struct{}

// SiteHeader lets the web app name the site directly. Browsers calling /rpc
// don't send it, so for them the site comes from the hostname.
const SiteHeader = "X-Argus-Site"

// WithSite resolves which site a request is for and stores it in the
// context. Sites scope what's listed, not who may see it: on the public port
// anyone can name any site, and private access is still decided by
// allowedGroups.
func WithSite(st *sites.Store, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site, err := st.ByKey(r.Context(), r.Header.Get(SiteHeader))
		if err == nil && site == nil {
			host := r.Header.Get("X-Forwarded-Host")
			if host == "" {
				host = r.Host
			}
			site, err = st.ForHost(r.Context(), host)
		}
		if err != nil {
			log.Error().Err(err).Msg("resolve site")
			http.Error(w, "site lookup failed", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), siteKey{}, site)))
	})
}

// siteFrom returns the request's site as currently stored, so a long-lived
// stream sees changes to it, and a removed site looks missing. Callers that
// skipped WithSite (tests, mostly) get the default site.
func (s *Service) siteFrom(ctx context.Context) (*sites.Site, error) {
	site, ok := ctx.Value(siteKey{}).(*sites.Site)
	if !ok {
		return s.Sites.Default(ctx)
	}
	cur, err := s.Sites.ByKey(ctx, site.Key)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, errNotFound
	}
	return cur, nil
}

// RequireSite takes the site from SiteHeader alone, for callers that aren't a
// page on a hostname, such as the admin API. A call without the header fails
// with INVALID_ARGUMENT, and one naming an unknown site with NOT_FOUND.
func RequireSite(st *sites.Store) connect.Interceptor { return requireSite{st} }

type requireSite struct{ st *sites.Store }

func (i requireSite) resolve(ctx context.Context, h http.Header) (context.Context, error) {
	key := h.Get(SiteHeader)
	if key == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("name the site in the "+SiteHeader+" header"))
	}
	site, err := i.st.ByKey(ctx, key)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("resolve site: %w", err))
	}
	if site == nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no site %s", key))
	}
	return context.WithValue(ctx, siteKey{}, site), nil
}

func (i requireSite) WrapUnary(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		ctx, err := i.resolve(ctx, req.Header())
		if err != nil {
			return nil, err
		}
		return next(ctx, req)
	}
}

func (i requireSite) WrapStreamingClient(next connect.StreamingClientFunc) connect.StreamingClientFunc {
	return next
}

func (i requireSite) WrapStreamingHandler(next connect.StreamingHandlerFunc) connect.StreamingHandlerFunc {
	return func(ctx context.Context, conn connect.StreamingHandlerConn) error {
		ctx, err := i.resolve(ctx, conn.RequestHeader())
		if err != nil {
			return err
		}
		return next(ctx, conn)
	}
}
