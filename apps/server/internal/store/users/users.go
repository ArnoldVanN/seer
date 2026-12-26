// Package users keeps everyone who has signed in to the web app, with the
// role that decides what they may change: editors use the config editor,
// admins also manage users.
package users

import (
	"context"
	stdsql "database/sql"
	"errors"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"

	"github.com/ArnoldVanN/argus/apps/server/ent"
	entuser "github.com/ArnoldVanN/argus/apps/server/ent/user"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/db"
	"github.com/ArnoldVanN/argus/apps/server/internal/store/session"
	commonv1 "github.com/ArnoldVanN/argus/packages/protos/gen/go/argus/common/v1"
)

type Role = entuser.Role

const (
	None   = entuser.RoleNone
	Editor = entuser.RoleEditor
	Admin  = entuser.RoleAdmin
)

var rank = map[Role]int{None: 0, Editor: 1, Admin: 2}

// Allows reports whether a user with role have may do what needs role need.
func Allows(have, need Role) bool {
	return rank[have] >= rank[need]
}

var (
	ErrBlocked  = errors.New("this account is blocked")
	ErrNotFound = errors.New("no such user")
	// The admin login always has the admin role and can't be blocked, so
	// there's always a way to sign in and manage users.
	ErrAdminLogin = errors.New("the admin login's role and access can't be changed")
)

// AdminLogin reports whether subject is the web app's admin login.
func AdminLogin(subject string) bool {
	return strings.HasPrefix(subject, "admin:")
}

type Store struct {
	db *db.DB
}

func New(d *db.DB) *Store {
	return &Store{db: d}
}

// SignIn records a sign-in, creating the user on their first sign-in. It
// returns ErrBlocked for a blocked user, without recording anything. A
// single upsert, so simultaneous first sign-ins don't collide.
func (s *Store) SignIn(ctx context.Context, u session.User) error {
	err := s.db.Ent.User.Create().
		SetID(u.Subject).
		SetName(u.Name).
		SetEmail(u.Email).
		SetUsername(u.Username).
		SetLastSignInAt(time.Now()).
		OnConflict(
			sql.ConflictColumns(entuser.FieldID),
			sql.ResolveWith(func(set *sql.UpdateSet) {
				set.SetExcluded(entuser.FieldName)
				set.SetExcluded(entuser.FieldEmail)
				set.SetExcluded(entuser.FieldUsername)
				set.SetExcluded(entuser.FieldLastSignInAt)
			}),
			sql.UpdateWhere(sql.EQ(entuser.FieldBlocked, false)),
		).
		Exec(ctx)
	// No row comes back when the update is skipped for a blocked user.
	if err != nil && !errors.Is(err, stdsql.ErrNoRows) {
		return err
	}
	if blocked, err := s.Blocked(ctx, u.Subject); err != nil {
		return err
	} else if blocked {
		return ErrBlocked
	}
	return nil
}

// Blocked reports whether subject is blocked.
func (s *Store) Blocked(ctx context.Context, subject string) (bool, error) {
	u, err := s.db.Ent.User.Get(ctx, subject)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return u.Blocked, nil
}

// RoleOf returns u's role: the stored one, or Admin for the admin login.
// Unlike Role it ignores blocking, so a blocked user's role is still shown.
func RoleOf(u *ent.User) Role {
	if AdminLogin(u.ID) {
		return Admin
	}
	return u.Role
}

// Role returns the role of the user with subject. A blocked or unknown user
// has None, and the admin login always has Admin.
func (s *Store) Role(ctx context.Context, subject string) (Role, error) {
	if AdminLogin(subject) {
		return Admin, nil
	}
	u, err := s.db.Ent.User.Get(ctx, subject)
	if ent.IsNotFound(err) {
		return None, nil
	}
	if err != nil {
		return None, err
	}
	if u.Blocked {
		return None, nil
	}
	return RoleOf(u), nil
}

func (s *Store) Get(ctx context.Context, subject string) (*ent.User, error) {
	u, err := s.db.Ent.User.Get(ctx, subject)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return u, err
}

// List returns every user, most recent sign-in first.
func (s *Store) List(ctx context.Context) ([]*ent.User, error) {
	return s.db.Ent.User.Query().Order(ent.Desc(entuser.FieldLastSignInAt)).All(ctx)
}

func (s *Store) SetRole(ctx context.Context, subject string, role Role) (*ent.User, error) {
	return s.update(ctx, subject, func(u *ent.UserUpdateOne) { u.SetRole(role) })
}

// SetBlocked blocks or unblocks a user. Blocking doesn't end their
// sessions: the caller revokes them.
func (s *Store) SetBlocked(ctx context.Context, subject string, blocked bool) (*ent.User, error) {
	return s.update(ctx, subject, func(u *ent.UserUpdateOne) { u.SetBlocked(blocked) })
}

func (s *Store) update(ctx context.Context, subject string, set func(*ent.UserUpdateOne)) (*ent.User, error) {
	if AdminLogin(subject) {
		return nil, ErrAdminLogin
	}
	q := s.db.Ent.User.UpdateOneID(subject)
	set(q)
	u, err := q.Save(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrNotFound
	}
	return u, err
}

func ToProto(r Role) commonv1.Role {
	switch r {
	case Editor:
		return commonv1.Role_ROLE_EDITOR
	case Admin:
		return commonv1.Role_ROLE_ADMIN
	}
	return commonv1.Role_ROLE_NONE
}

// FromProto returns false for ROLE_UNSPECIFIED and unknown values.
func FromProto(r commonv1.Role) (Role, bool) {
	switch r {
	case commonv1.Role_ROLE_NONE:
		return None, true
	case commonv1.Role_ROLE_EDITOR:
		return Editor, true
	case commonv1.Role_ROLE_ADMIN:
		return Admin, true
	}
	return None, false
}
