package sudoapi

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/util/slicealg"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/KiloProjects/kilonova"
	"github.com/bwmarrin/discordgo"
	"golang.org/x/crypto/bcrypt"
)

func (s *BaseAPI) UserBrief(ctx context.Context, id int) (*kilonova.UserBrief, error) {
	userFull, err := s.UserFull(ctx, id)
	if err != nil {
		return nil, err
	}
	return &userFull.UserBrief, nil
}

func (s *BaseAPI) UserFull(ctx context.Context, id int) (*kilonova.UserFull, error) {
	userFull, err := s.userRepo.User(ctx, s.pgx.Pool(), kilonova.UserFilter{ID: &id})
	if err != nil || !userFull.IsSome() {
		if err != nil {
			slog.WarnContext(ctx, "Couldn't get user", slog.Any("err", err))
		}
		if errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, fmt.Errorf("user not found: %w", ErrNotFound)
	}
	return userFull.AsPtr(), nil
}

func (s *BaseAPI) UserBriefByName(ctx context.Context, name string) (*kilonova.UserBrief, error) {
	userFull, err := s.UserFullByName(ctx, name)
	if err != nil {
		return nil, err
	}
	return &userFull.UserBrief, nil
}

func (s *BaseAPI) UserFullByName(ctx context.Context, name string) (*kilonova.UserFull, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, Statusf(400, "Username not specified")
	}
	userFull, err := s.userRepo.User(ctx, s.pgx.Pool(), kilonova.UserFilter{Name: &name})
	if err != nil || !userFull.IsSome() {
		return nil, fmt.Errorf("user not found: %w", ErrNotFound)
	}
	return userFull.AsPtr(), nil
}

func (s *BaseAPI) UserFullByEmail(ctx context.Context, email string) (*kilonova.UserFull, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return nil, Statusf(400, "Email not specified")
	}
	userFull, err := s.userRepo.User(ctx, s.pgx.Pool(), kilonova.UserFilter{Email: &email})
	if err != nil || !userFull.IsSome() {
		return nil, fmt.Errorf("user not found: %w", ErrNotFound)
	}
	return userFull.AsPtr(), nil
}

func (s *BaseAPI) UsersBrief(ctx context.Context, filter kilonova.UserFilter) ([]*kilonova.UserBrief, error) {
	users, err := s.userRepo.Users(ctx, s.pgx.Pool(), filter)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get users", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get users: %w", err)
	}
	return slicealg.Map(users, (*kilonova.UserFull).Brief), nil
}

func (s *BaseAPI) CountUsers(ctx context.Context, filter kilonova.UserFilter) (int, error) {
	cnt, err := s.userRepo.CountUsers(ctx, s.pgx.Pool(), filter)
	if err != nil {
		return -1, fmt.Errorf("couldn't get user count: %w", err)
	}
	return cnt, nil
}

func (s *BaseAPI) UpdateUser(ctx context.Context, userID int, upd kilonova.UserUpdate) error {
	return s.updateUser(ctx, userID, kilonova.UserFullUpdate{UserUpdate: upd})
}

func (s *BaseAPI) updateUser(ctx context.Context, userID int, upd kilonova.UserFullUpdate) error {
	if err := s.userRepo.UpdateUser(ctx, s.pgx.Pool(), userID, upd); err != nil {
		slog.WarnContext(ctx, "Couldn't update user", slog.Any("err", err))
		return fmt.Errorf("couldn't update user: %w", err)
	}
	s.dropCachedUser(ctx, userID)
	return nil
}

// dropCachedUser makes the user's sessions load them again on the next request.
func (s *BaseAPI) dropCachedUser(ctx context.Context, userID int) {
	sessions, err := s.UserSessions(ctx, userID)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get user sessions", slog.Any("err", err))
		return
	}
	for _, sess := range sessions {
		s.sessionUserCache.Delete(sess.ID)
	}
}

// Since it's a check-update situation, use a mutex to synchronize eventual double updates
var usernameChangeMu sync.Mutex

// fromAdmin also should include the forced username changes
func (s *BaseAPI) UpdateUsername(ctx context.Context, targetUser *kilonova.UserFull, newName string, checkUsed bool, fromAdmin bool) error {
	usernameChangeMu.Lock()
	defer usernameChangeMu.Unlock()

	if !(flags.UserCanChangeNames.Of(s.flagset) || fromAdmin) {
		return Statusf(401, "Username changes have been disabled by administrator")
	}

	if err := user.ValidUsername(newName); err != nil {
		return err
	}

	if !fromAdmin {
		//nolint:staticcheck
		chAt, err := s.userRepo.LastUsernameChange(ctx, s.pgx.Pool(), targetUser.ID)
		if err != nil {
			slog.WarnContext(ctx, "Couldn't get last username change date", slog.Any("err", err))
			return fmt.Errorf("couldn't get last change date: %w", err)
		}
		var nextEligibleDate time.Time
		if !chAt.Equal(targetUser.CreatedAt) {
			nextEligibleDate = chAt.Add(14 * 24 * time.Hour)
		}
		if nextEligibleDate.After(time.Now()) {
			return Statusf(400, "You can only change your username at most once every 14 days. You may change it again on %s", nextEligibleDate.Format(time.DateTime))
		}
	}

	if _, err := s.UserBriefByName(ctx, newName); err == nil {
		return Statusf(400, "Name must not be used by anyone currently")
	}

	if checkUsed {
		used, err := s.userRepo.NameUsedBefore(ctx, s.pgx.Pool(), newName)
		if err != nil {
			slog.WarnContext(ctx, "Couldn't check if name was used before", slog.Any("err", err))
		}
		if used {
			//nolint:staticcheck
			userIDs, err := s.userRepo.HistoricalUsernameHolders(ctx, s.pgx.Pool(), newName)
			if err != nil && !errors.Is(err, context.Canceled) {
				userIDs = []int{-1, -2}
			}
			if !(len(userIDs) == 0 || (len(userIDs) == 1 && userIDs[0] == targetUser.ID)) {
				return Statusf(400, "New name must have never been used by anyone else. Contact us on Discord if you want to take the name for yourself.")
			}
		}
	}

	if err := s.updateUser(ctx, targetUser.ID, kilonova.UserFullUpdate{Name: &newName, NameChangeRequired: new(false)}); err != nil {
		return err
	}

	s.LogInfo(ctx, "Username was changed", slog.Any("user", targetUser), slog.String("new_name", newName))
	return nil
}

func (s *BaseAPI) SetForceUsernameChange(ctx context.Context, userID int, force bool) error {
	return s.updateUser(ctx, userID, kilonova.UserFullUpdate{NameChangeRequired: &force})
}
func (s *BaseAPI) SetUserLockout(ctx context.Context, userID int, lockout bool) error {
	return s.updateUser(ctx, userID, kilonova.UserFullUpdate{LockedLogin: &lockout})
}

func (s *BaseAPI) UsernameChangeHistory(ctx context.Context, userID int) ([]*kilonova.UsernameChange, error) {
	//nolint:staticcheck
	changes, err := s.userRepo.UsernameChangeHistory(ctx, s.pgx.Pool(), userID)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get username change history", slog.Any("err", err))
		return []*kilonova.UsernameChange{}, fmt.Errorf("couldn't get change history: %w", err)
	}
	return changes, nil
}

// Returns the people that last held the given username
// Used for redirecting on the frontend the profile page
func (s *BaseAPI) HistoricalUsernameHolder(ctx context.Context, name string) (*kilonova.UserBrief, error) {
	//nolint:staticcheck
	userIDs, err := s.userRepo.HistoricalUsernameHolders(ctx, s.pgx.Pool(), name)
	if err != nil {
		return nil, fmt.Errorf("couldn't get username holders: %w", err)
	}
	if len(userIDs) == 0 {
		return nil, nil
	}
	return s.UserBrief(ctx, userIDs[0])
}

func (s *BaseAPI) VerifyUserPassword(ctx context.Context, uid int, password string) error {
	hashedPassword, err := s.userRepo.HashedPassword(ctx, s.pgx.Pool(), uid)
	if err != nil || hashedPassword == "" {
		return fmt.Errorf("user not found: %w", ErrNotFound)
	}

	err = bcrypt.CompareHashAndPassword([]byte(hashedPassword), []byte(password))
	if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
		return Statusf(400, "Invalid password")
	} else if err != nil {
		return ErrUnknownError
	}

	return nil
}

func (s *BaseAPI) DeleteUser(ctx context.Context, user *kilonova.UserBrief) error {
	if err := s.userRepo.DeleteUser(ctx, s.pgx.Pool(), user.ID); err != nil {
		return fmt.Errorf("couldn't delete user: %w", err)
	}
	s.LogUserAction(ctx, "Deleted user", slog.Any("user", user))
	return nil
}

func (s *BaseAPI) UpdateUserPassword(ctx context.Context, uid int, password string) error {
	if err := s.CheckValidPassword(password); err != nil {
		return err
	}

	hash, err := hashPassword(password)
	if err != nil {
		return fmt.Errorf("couldn't generate hash: %w", err)
	}

	// TODO: Replace UpdateUserPasswordHash with a key in UserFullUpdate
	//nolint:staticcheck
	if err := s.userRepo.UpdateUserPasswordHash(ctx, s.pgx.Pool(), uid, hash); err != nil {
		return fmt.Errorf("couldn't update password: %w", err)
	}
	// A new password must lock out whoever holds an old session (this one included)
	return s.RemoveUserSessions(ctx, uid)
}

// ResetUserPassword gives the user a new random password and returns it, for an admin to pass on.
func (s *BaseAPI) ResetUserPassword(ctx context.Context, user *kilonova.UserBrief) (string, error) {
	if user.Admin {
		return "", Statusf(400, "You can't reset the password of an admin account!")
	}
	pwd := s.RandomPassword()
	if err := s.UpdateUserPassword(ctx, user.ID, pwd); err != nil {
		return "", err
	}
	s.LogUserAction(ctx, "Reset user password", slog.Any("user", user))
	return pwd, nil
}

// PlaceholderEmail is the address of a generated account that was given none.
// The .invalid domain can never receive mail (RFC 2606), so nobody can recover the account through it.
func PlaceholderEmail(username string) string {
	return "email_" + username + "@generated.invalid"
}

// emailBranding is the name emails are signed with.
func (s *BaseAPI) emailBranding() string {
	return cmp.Or(flags.EmailBranding.Of(s.flagset), flags.NavbarBranding.Of(s.flagset), "Kilonova")
}

// TODO: displayName probably doesn't have to be *string, can be just string, but this was implemented quickly
func (s *BaseAPI) GenerateUser(ctx context.Context, uname, pwd, lang string, theme kilonova.PreferredTheme, displayName *string, email *string, bio string) (*kilonova.UserFull, error) {
	uname = strings.TrimSpace(uname)
	if err := user.ValidUsername(uname); err != nil {
		return nil, err
	}
	if err := s.CheckValidPassword(pwd); err != nil {
		return nil, err
	}
	if !(lang == "" || lang == "en" || lang == "ro") {
		return nil, Statusf(400, "Invalid language.")
	}
	if !(theme == kilonova.PreferredThemeNone || theme == kilonova.PreferredThemeLight || theme == kilonova.PreferredThemeDark) {
		return nil, Statusf(400, "Invalid theme.")
	}

	if exists, err := s.userRepo.UserExists(ctx, s.pgx.Pool(), uname, "INVALID_EMAIL"); err != nil || exists {
		return nil, Statusf(400, "User matching username already exists!")
	}

	if lang == "" {
		lang = flags.DefaultLanguage(ctx)
	}
	if theme == kilonova.PreferredThemeNone {
		theme = kilonova.PreferredThemeDark
	}

	if email == nil {
		email = new(PlaceholderEmail(uname))
	}

	dName := ""
	if displayName != nil && len(*displayName) > 0 {
		dName = *displayName
	}

	id, err := s.createUser(ctx, uname, *email, pwd, lang, theme, dName, bio, true)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't create user", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't create user: %w", err)
	}

	userFull, err := s.UserFull(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't get full user", slog.Any("err", err))
	}

	return userFull, err
}

// Basically [a-zA-Z0-9] but exclude i/I/l/L and 0/o/O since they may be easily mistaken
const userPasswordAlphabet = "abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ123456789"

type UserGenerationRequest struct {
	Name     string `json:"username"`
	Password string `json:"password" required:"false"`
	Lang     string `json:"language" required:"false"`

	Bio string `json:"bio" required:"false"`

	Email       *string `json:"email,omitempty" required:"false"`
	DisplayName *string `json:"display_name,omitempty" required:"false"`

	ContestID *int `json:"contest_id,omitempty" required:"false"`

	PasswordByMail bool `json:"password_by_mail" required:"false"`
	// PasswordByMailTo overrides whom to send the email to
	PasswordByMailTo *string `json:"password_by_mail_to,omitempty" required:"false"`

	MailSubject *string `json:"mail_subject,omitempty" required:"false"`
}

func (s *BaseAPI) RandomPassword() string {
	return kilonova.RandomStringChars(7, userPasswordAlphabet)
}

// returns password, UserFull and eventual error
func (s *BaseAPI) GenerateUserFlow(ctx context.Context, args UserGenerationRequest) (string, *kilonova.UserFull, error) {

	if args.PasswordByMail {
		if !s.MailerEnabled() {
			return "", nil, kilonova.Statusf(400, "Mailer has been disabled, but sending password by email was enabled.")
		}
		if args.Email == nil && args.PasswordByMailTo == nil {
			return "", nil, kilonova.Statusf(400, "Cannot send password by email if no address was given")
		}
	}

	if args.Password == "" {
		args.Password = s.RandomPassword()
	}

	var contest *kilonova.Contest
	if args.ContestID != nil && *args.ContestID > 0 {
		contest2, err := s.Contest(ctx, *args.ContestID)
		if err != nil {
			return "", nil, err
		}
		contest = contest2
	}

	userFull, err := s.GenerateUser(ctx, args.Name, args.Password, args.Lang, kilonova.PreferredThemeDark, args.DisplayName, args.Email, args.Bio)
	if err != nil {
		return "", nil, err
	}

	if contest != nil {
		if err := s.RegisterContestUser(ctx, contest, userFull.ID, nil, true); err != nil {
			return args.Password, userFull, err
		}
	}

	if args.PasswordByMail {
		var sendTo string
		if args.Email != nil {
			sendTo = *args.Email
		}
		if args.PasswordByMailTo != nil {
			sendTo = *args.PasswordByMailTo
		}

		mail := generatedUserEmail{
			Subject:  kilonova.GetText(userFull.PreferredLanguage, "mail.subject.generated", s.emailBranding()),
			Lang:     userFull.PreferredLanguage,
			Name:     cmp.Or(userFull.DisplayName, userFull.Name),
			Username: userFull.Name,
			Password: args.Password,
			Contest:  contest,
			Host:     s.hostURL.String(),
			Branding: s.emailBranding(),
		}
		if args.MailSubject != nil {
			mail.Subject = *args.MailSubject
		}
		msg, err := mail.message(sendTo)
		if err != nil {
			slog.ErrorContext(ctx, "Error rendering password send email", slog.Any("err", err))
			return args.Password, userFull, fmt.Errorf("could not render email: %w", err)
		}
		if err := s.SendMail(ctx, msg); err != nil {
			slog.WarnContext(ctx, "Could not send email", slog.Any("err", err))
			return args.Password, userFull, err
		}
	}

	return args.Password, userFull, nil
}

func (s *BaseAPI) createUser(ctx context.Context, username, email, password, lang string, theme kilonova.PreferredTheme, displayName string, bio string, generated bool) (int, error) {
	hash, err := hashPassword(password)
	if err != nil {
		return -1, err
	}

	id, err := s.userRepo.CreateUser(ctx, s.pgx.Pool(), username, hash, email, lang, theme, displayName, bio, generated)
	if err != nil {
		slog.WarnContext(ctx, "Couldn't create user", slog.Any("err", err))
		return -1, err
	}

	if id == 1 {
		if err := s.updateUser(ctx, id, kilonova.UserFullUpdate{Admin: new(true), Proposer: new(true)}); err != nil {
			slog.WarnContext(ctx, "Couldn't set first user as admin", slog.Any("err", err))
			return id, err
		}
	}

	return id, nil
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), err
}

var gravatarClient *http.Client

func init() {
	gravatarClient = &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport, otelhttp.WithServerName("gravatar"))}
}

func getGravatar(ctx context.Context, email string, size int) (io.ReadSeekCloser, time.Time, error) {
	v := url.Values{}
	v.Add("s", strconv.Itoa(size))
	v.Add("d", "identicon")
	bSum := md5.Sum([]byte(email))

	req, _ := http.NewRequestWithContext(context.WithoutCancel(ctx), "GET", fmt.Sprintf("https://gravatar.com/avatar/%s.png?%s", hex.EncodeToString(bSum[:]), v.Encode()), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	resp, err := gravatarClient.Do(req)
	if err != nil {
		return nil, time.Unix(0, 0), err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") == "text/html" {
		return nil, time.Unix(0, 0), Statusf(resp.StatusCode, "Invalid gravatar response")
	}

	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, time.Unix(0, 0), err
	}
	modTime, _ := http.ParseTime(resp.Header.Get("last-modified"))
	return &bytesReaderCloser{bytes.NewReader(buf)}, modTime, nil
}

func gravatarBucketName(email string, size int) string {
	bSum := sha256.Sum256([]byte(email))
	return fmt.Sprintf("%s-%d.png", hex.EncodeToString(bSum[:]), size)
}

// if r is nil, it fetches the gravatar from the web
func (s *BaseAPI) saveGravatar(ctx context.Context, email string, size int, r io.Reader) error {
	if r != nil {
		return s.avatarBucket.WriteFile(gravatarBucketName(email, size), r)
	}

	r, _, err := getGravatar(ctx, email, size)
	if err != nil {
		return err
	}
	return s.avatarBucket.WriteFile(gravatarBucketName(email, size), r)
}

// valid is true only if maxLastMod is greater than the saved value and if the avatar is saved
func (s *BaseAPI) avatarFromBucket(filename string, maxLastMod time.Time) (io.ReadSeekCloser, time.Time, bool, error) {
	f, err := s.avatarBucket.Reader(filename)
	if err != nil {
		return nil, time.Unix(0, 0), false, err
	}
	modtime, err := s.avatarBucket.Modtime(filename)
	if err != nil {
		f.Close()
		return nil, time.Unix(0, 0), false, err
	}
	if modtime.Before(maxLastMod) {
		return f, modtime, false, nil
	}
	return f, modtime, true, nil
}

// if manager.GetGravatar errors out or is not valid, it fetches the gravatar from the web
func (s *BaseAPI) GetGravatar(ctx context.Context, email string, size int, maxLastMod time.Time) (io.ReadSeekCloser, time.Time, bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if r, t, valid, err := s.avatarFromBucket(gravatarBucketName(email, size), maxLastMod); valid && err == nil {
		return r, t, valid, err
	}
	r, t, err := getGravatar(ctx, email, size)
	if err != nil {
		return r, t, false, err
	}
	if err := s.saveGravatar(ctx, email, size, r); err != nil {
		slog.WarnContext(ctx, "Could not save avatar", slog.Any("err", err))
	}
	r.Seek(0, io.SeekStart)
	return r, t, true, nil
}

func discordAvatarBucketName(user *kilonova.UserFull, size int) string {
	bSum := sha256.Sum256([]byte(*user.DiscordID))
	return fmt.Sprintf("%s-%d.png", hex.EncodeToString(bSum[:]), size)
}

func getDiscordAvatar(ctx context.Context, dUser *discordgo.User, size int) (io.ReadSeekCloser, time.Time, error) {
	req, _ := http.NewRequestWithContext(context.WithoutCancel(ctx), "GET", dUser.AvatarURL(strconv.Itoa(size)), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	resp, err := gravatarClient.Do(req)
	if err != nil {
		return nil, time.Unix(0, 0), err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") == "text/html" {
		return nil, time.Unix(0, 0), Statusf(resp.StatusCode, "Invalid discord avatar response")
	}

	buf, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, time.Unix(0, 0), err
	}
	modTime, _ := http.ParseTime(resp.Header.Get("last-modified"))
	return &bytesReaderCloser{bytes.NewReader(buf)}, modTime, nil
}

// if r is nil, it fetches the gravatar from the web
func (s *BaseAPI) saveDiscordAvatar(ctx context.Context, user *kilonova.UserFull, dUser *discordgo.User, size int, r io.Reader) error {
	if r != nil {
		return s.avatarBucket.WriteFile(discordAvatarBucketName(user, size), r)
	}

	r, _, err := getDiscordAvatar(ctx, dUser, size)
	if err != nil {
		return err
	}
	return s.avatarBucket.WriteFile(discordAvatarBucketName(user, size), r)
}

// if manager.GetDiscordAvatar errors out or is not valid, it fetches the gravatar from the web
func (s *BaseAPI) GetDiscordAvatar(ctx context.Context, user *kilonova.UserFull, size int, maxLastMod time.Time) (io.ReadSeekCloser, time.Time, bool, error) {
	if user.DiscordID == nil {
		return nil, time.Time{}, false, nil
	}
	if r, t, valid, err := s.avatarFromBucket(discordAvatarBucketName(user, size), maxLastMod); valid && err == nil {
		return r, t, valid, err
	}

	dUser, err := s.GetDiscordIdentity(ctx, user.ID)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if dUser == nil {
		return nil, time.Time{}, false, nil
	}

	r, t, err := getDiscordAvatar(ctx, dUser, size)
	if err != nil {
		return r, t, false, err
	}
	if err := s.saveDiscordAvatar(ctx, user, dUser, size, r); err != nil {
		slog.WarnContext(ctx, "Could not save avatar", slog.Any("err", err))
	}
	r.Seek(0, io.SeekStart)
	return r, t, true, nil
}

type bytesReaderCloser struct{ *bytes.Reader }

func (r *bytesReaderCloser) Close() error { return nil }
