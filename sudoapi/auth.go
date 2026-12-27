package sudoapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/Yiling-J/theine-go"
	"github.com/asaskevich/govalidator"
	"golang.org/x/crypto/bcrypt"
)

// Login

func (s *BaseAPI) Login(ctx context.Context, uname, pwd string) (*kilonova.UserFull, error) {
	ipKey := "ip|"
	if ip := user.IPContext(ctx); ip != nil {
		ipKey += ip.String()
	}
	userKey := ipKey + "|" + strings.ToLower(uname)
	if n, _ := loginFailures.Get(userKey); n >= maxLoginFailsPerUser {
		return nil, Statusf(429, "Too many failed login attempts, try again later")
	}
	if n, _ := loginFailures.Get(ipKey); n >= maxLoginFailsPerIP {
		return nil, Statusf(429, "Too many failed login attempts, try again later")
	}

	userFull, err := s.checkLogin(ctx, uname, pwd)
	if err != nil && kilonova.ErrorCode(err) == 400 {
		for _, key := range []string{userKey, ipKey} {
			n, _ := loginFailures.Get(key)
			loginFailures.SetWithTTL(key, n+1, 1, loginFailWindow)
		}
	}
	return userFull, err
}

// loginFailures counts recent failed logins per (ip, username) and per ip.
// The per-ip limit is loose because a whole contest lab can sit behind one address.
// ponytail: in-memory and per process, so it resets on restart and isn't shared between replicas; move to Postgres if that matters.
var loginFailures = func() *theine.Cache[string, int] {
	c, err := theine.NewBuilder[string, int](10000).Build()
	if err != nil {
		panic(err)
	}
	return c
}()

const (
	loginFailWindow      = 10 * time.Minute
	maxLoginFailsPerUser = 10
	maxLoginFailsPerIP   = 100
)

// dummyHash is compared against when the account doesn't exist, so a miss costs the same as a wrong password.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("kilonova"), bcrypt.DefaultCost)

func (s *BaseAPI) checkLogin(ctx context.Context, uname, pwd string) (*kilonova.UserFull, error) {
	lookup, err := s.userRepo.User(ctx, s.pgx.Pool(), kilonova.UserFilter{Name: &uname})
	if err != nil {
		slog.WarnContext(ctx, "Could not get user by username", slog.Any("err", err))
		return nil, Statusf(400, "Invalid login details")
	}
	// Maybe the user is trying to log in by email
	if !lookup.IsSome() {
		lookup, err = s.userRepo.User(ctx, s.pgx.Pool(), kilonova.UserFilter{Email: &uname})
		if err != nil {
			slog.WarnContext(ctx, "Could not get user by email", slog.Any("err", err))
			return nil, Statusf(400, "Invalid login details")
		}
	}

	userFull, ok := lookup.Get()
	if !ok {
		bcrypt.CompareHashAndPassword(dummyHash, []byte(pwd))
		return nil, Statusf(400, "Invalid login details")
	}

	hashedPassword, err := s.userRepo.HashedPassword(ctx, s.pgx.Pool(), userFull.ID)
	if err != nil {
		return nil, Statusf(400, "Invalid login details")
	}
	err = bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(pwd))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return nil, Statusf(400, "Invalid login details")
	} else if err != nil {
		// This should never happen. It means that bcrypt suffered something
		slog.WarnContext(ctx, "Error comparing password", slog.Any("err", err))
		return nil, ErrUnknownError
	}

	return &userFull, nil
}

// Signup

func (s *BaseAPI) Signup(ctx context.Context, email, uname, pwd, lang string, theme kilonova.PreferredTheme, ip *netip.Addr, userAgent *string) (int, error) {
	if !flags.SignupEnabled.Of(s.flagset) {
		return -1, kilonova.ErrFeatureDisabled
	}

	uname = strings.TrimSpace(uname)
	if err := user.ValidUsername(uname); err != nil {
		return -1, err
	}
	if err := s.CheckValidPassword(pwd); err != nil {
		return -1, err
	}
	if !(lang == "" || lang == "en" || lang == "ro") {
		return -1, Statusf(400, "Invalid language.")
	}
	if !(theme == kilonova.PreferredThemeNone || theme == kilonova.PreferredThemeLight || theme == kilonova.PreferredThemeDark) {
		return -1, Statusf(400, "Invalid theme.")
	}
	if !govalidator.IsExistingEmail(email) {
		return -1, Statusf(400, "Invalid email.")
	}

	if exists, err := s.userRepo.UserExists(ctx, s.pgx.Pool(), uname, email); err != nil {
		slog.WarnContext(ctx, "Couldn't check if the user already exists", slog.Any("err", err))
		return -1, errors.New("couldn't check if the user already exists") // shown to visitors
	} else if exists {
		return -1, Statusf(400, "User matching email or username already exists!")
	}

	if lang == "" {
		lang = flags.DefaultLanguage(ctx)
	}
	if theme == kilonova.PreferredThemeNone {
		theme = kilonova.PreferredThemeDark
	}

	id, err := s.createUser(ctx, uname, email, pwd, lang, theme, "", "", false)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't create user", slog.Any("err", err))
		return -1, fmt.Errorf("couldn't create user")
	}

	userFull, err := s.UserFull(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get user", slog.Any("err", err))
		return -1, err
	}

	if err := s.LogSignup(context.WithoutCancel(ctx), userFull.ID, ip, userAgent); err != nil {
		slog.WarnContext(ctx, "Couldn't log signup", slog.Any("err", err))
	}

	go func() {
		if err := s.SendVerificationEmail(context.WithoutCancel(ctx), userFull.ID, userFull.Name, userFull.Email, userFull.PreferredLanguage); err != nil {
			slog.WarnContext(ctx, "Couldn't send user verification email", slog.Any("err", err))
		}
	}()

	return id, nil
}

func (s *BaseAPI) LogSignup(ctx context.Context, userID int, ip *netip.Addr, userAgent *string) error {
	//nolint:staticcheck
	if err := s.userRepo.LogSignup(ctx, s.pgx.Pool(), userID, ip, userAgent); err != nil {
		return fmt.Errorf("could not log signup: %w", err)
	}
	return nil
}

func (s *BaseAPI) CheckValidPassword(pwd string) error {
	if len(pwd) < 6 || len(pwd) > 72 {
		return Statusf(400, "Invalid password length.")
	}
	return nil
}
