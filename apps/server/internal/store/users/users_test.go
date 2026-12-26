package users_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/testdb"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/users"
)

func TestSignIn(t *testing.T) {
	d := testdb.New(t)
	ctx := context.Background()
	store := users.New(d)

	// Simultaneous first sign-ins of one new user all succeed.
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for range 10 {
		wg.Go(func() {
			errs <- store.SignIn(ctx, session.User{Subject: "oidc:new", Name: "New"})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("concurrent first sign-in: %v", err)
		}
	}

	if _, err := store.SetBlocked(ctx, "oidc:new", true); err != nil {
		t.Fatal(err)
	}
	before, err := store.Get(ctx, "oidc:new")
	if err != nil {
		t.Fatal(err)
	}
	err = store.SignIn(ctx, session.User{Subject: "oidc:new", Name: "Renamed"})
	if !errors.Is(err, users.ErrBlocked) {
		t.Fatalf("blocked sign-in: %v, want ErrBlocked", err)
	}
	after, err := store.Get(ctx, "oidc:new")
	if err != nil {
		t.Fatal(err)
	}
	if after.Name != "New" || !after.LastSignInAt.Equal(before.LastSignInAt) {
		t.Errorf("blocked sign-in changed the user: name %q, last sign-in %v -> %v", after.Name, before.LastSignInAt, after.LastSignInAt)
	}
}
