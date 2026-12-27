package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"image/jpeg"
	"image/png"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/archive/test"
	"github.com/KiloProjects/kilonova/domain/signals"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/internal/util"
	"github.com/KiloProjects/kilonova/sudoapi"
	"github.com/Yiling-J/theine-go"
	"github.com/disintegration/gift"
	"github.com/go-chi/chi/v5"
	"github.com/shopspring/decimal"
)

type Assets struct {
	base *sudoapi.BaseAPI
	api  *API
}

func NewAssets(base *sudoapi.BaseAPI) *Assets {
	return &Assets{base, New(base, nil)}
}

func (s *Assets) initSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionUser, err := s.base.SessionUser(r.Context(), s.base.GetSessCookie(r), r)
		if err != nil || sessionUser == nil {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), user.AuthedUserKey, sessionUser)))
	})
}

func (s *Assets) AssetsRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(s.initSession)

	r.Route("/problem/{problemID}", func(r chi.Router) {
		r.Use(s.api.validateProblemID)
		r.Use(s.api.validateProblemVisible)

		r.With(s.api.validateVisibleTests, s.api.validateTestID).Get("/test/{tID}/input", s.ServeTestInput)
		r.With(s.api.validateVisibleTests, s.api.validateTestID).Get("/test/{tID}/output", s.ServeTestOutput)

		// Enforce authed user for rate limit
		r.With(s.api.MustBeAuthed, s.api.validateProblemFullyVisible).Get("/problemArchive", s.ServeProblemArchive())

		r.With(s.api.validateAttachmentName).Get("/attachment/{aName}", s.ServeAttachment)
		r.With(s.api.validateAttachmentID).Get("/attachmentByID/{aID}", s.ServeAttachment)
	})

	r.Route("/blogPost/{bpName}", func(r chi.Router) {
		r.Use(s.api.validateBlogPostName)
		r.Use(s.api.validateBlogPostVisible)

		r.With(s.api.validateAttachmentName).Get("/attachment/{aName}", s.ServeAttachment)
		r.With(s.api.validateAttachmentID).Get("/attachmentByID/{aID}", s.ServeAttachment)
	})

	r.With(s.api.MustBeAdmin).Get("/submissions/export", s.ExportSubmissions())

	r.With(s.api.MustBeProposer).Get("/subtest/{subtestID}", s.ServeSubtest)

	r.With(s.api.validateContestID).Get("/contest/{contestID}/leaderboard.csv", s.ServeContestLeaderboard)

	return r
}

func (s *Assets) ServeAttachment(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("X-Robots-Tag", "noindex, nofollow, noarchive")
	att := util.Attachment(r)

	attData, err := s.base.AttachmentData(r.Context(), att.ID)
	if err != nil {
		slog.WarnContext(r.Context(), "Could not load attachment data", slog.Any("err", err))
		http.Error(w, "Couldn't get attachment data", 500)
		return
	}

	w.Header().Set("Cache-Control", `public, max-age=3600`)
	// Attachments are user uploads served from our own origin: never let the browser guess a type,
	// and give HTML/SVG an opaque origin with scripts off so they can't act as the viewer.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if path.Ext(att.Name) != ".pdf" { // Chrome's PDF viewer refuses to load under a sandbox CSP
		w.Header().Set("Content-Security-Policy", "sandbox")
	}

	// If the format renders to HTML and the client asks for it, serve the (cached) render
	if r.FormValue("format") == "html" && kilonova.StatementFormatOf(strings.TrimPrefix(path.Ext(att.Name), ".")).View == kilonova.StatementViewHTML {
		data, err := s.base.RenderedAttachment(r.Context(), att, &kilonova.MarkdownRenderContext{Problem: util.Problem(r), BlogPost: util.BlogPost(r)})
		if err != nil {
			slog.WarnContext(r.Context(), "Could not render attachment contents", slog.Any("err", err))
			http.Error(w, "Could not render file", 500)
			return
		}
		http.ServeContent(w, r, att.Name+".html", att.LastUpdatedAt, bytes.NewReader(data))
		return
	}

	mimeType := http.DetectContentType(attData)
	if (mimeType == "image/png" || mimeType == "image/jpeg") && (r.FormValue("w") != "" || r.FormValue("h") != "" || r.FormValue("rmTransparency") == "true") {
		var ok = true
		cfg, _, err := image.DecodeConfig(bytes.NewReader(attData))
		if err != nil {
			slog.DebugContext(r.Context(), "Could not decode image config", slog.Any("err", err))
			ok = false
		}

		width, height := cfg.Width, cfg.Height
		if r.FormValue("w") != "" {
			width2, err := strconv.Atoi(r.FormValue("w"))
			if err != nil {
				ok = false
			}
			width = width2
		}
		if r.FormValue("h") != "" {
			height2, err := strconv.Atoi(r.FormValue("h"))
			if err != nil {
				ok = false
			}
			height = height2
		}
		if width > 6000 || height > 6000 {
			// if it's too big, it's just eating up resources
			ok = false
		}

		renderType := fmt.Sprintf("img_%dx%d_%t", width, height, r.FormValue("rmTransparency") == "true")
		data, err := s.base.GetAttachmentRender(att.ID, renderType)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				slog.WarnContext(r.Context(), "Could not load attachment render cache", slog.Any("err", err))
			}
		} else {
			defer data.Close()
			http.ServeContent(w, r, att.Name, att.LastUpdatedAt, data)
			return
		}

		src, _, err := image.Decode(bytes.NewReader(attData))
		if err != nil {
			slog.DebugContext(r.Context(), "Could not decode image data", slog.Any("err", err))
			ok = false
		}
		if ok {
			g := gift.New(gift.Resize(width, height, gift.LanczosResampling))
			dst := image.NewRGBA(g.Bounds(src.Bounds()))
			if r.FormValue("rmTransparency") == "true" {
				draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
				g.DrawAt(dst, src, image.Point{}, gift.OverOperator)
			} else {
				g.Draw(dst, src)
			}
			var buf bytes.Buffer
			switch mimeType {
			case "image/png":
				png.Encode(&buf, dst)
			case "image/jpeg":
				jpeg.Encode(&buf, dst, nil)
			default:
				slog.WarnContext(r.Context(), "Unknown mimeType", slog.String("mimeType", mimeType))
			}
			// Also cache it if's relatively small
			if width <= 4000 && height <= 4000 {
				s.base.SaveAttachmentRender(att.ID, renderType, buf.Bytes())
			}
			http.ServeContent(w, r, att.Name, att.LastUpdatedAt, bytes.NewReader(buf.Bytes()))
			return
		}
	}

	http.ServeContent(w, r, att.Name, att.LastUpdatedAt, bytes.NewReader(attData))
}

func (s *Assets) ServeContestLeaderboard(w http.ResponseWriter, r *http.Request) {
	var args contestLeaderboardParams
	if err := parseRequest(r, &args); err != nil {
		http.Error(w, "Can't decode parameters", 400)
		return
	}

	ld, err := s.api.leaderboard(r.Context(), util.Contest(r), user.UserBrief(r), &args)
	if err != nil {
		http.Error(w, err.Error(), kilonova.ErrorCode(err))
		return
	}
	var buf bytes.Buffer
	wr := csv.NewWriter(&buf)

	var hasDisplayName bool
	for _, entry := range ld.Entries {
		if entry.User != nil && entry.User.DisplayName != "" {
			hasDisplayName = true
			break
		}
	}

	// Header
	header := []string{"username"}
	if hasDisplayName {
		header = append(header, "display_name")
	}
	for _, pb := range ld.ProblemOrder {
		name, ok := ld.ProblemNames[pb]
		if !ok {
			slog.WarnContext(r.Context(), "Invalid s.base.ContestLeaderboard output")
			http.Error(w, "Invalid internal data", 500)
			continue
		}
		header = append(header, name)
	}
	if util.Contest(r).LeaderboardStyle == kilonova.LeaderboardTypeICPC {
		header = append(header, "num_solved")
		header = append(header, "penalty")
	} else {
		header = append(header, "total")
	}
	if err := wr.Write(header); err != nil {
		slog.WarnContext(r.Context(), "Could not write CSV header", slog.Any("err", err))
		http.Error(w, "Couldn't write CSV", 500)
		return
	}
	for _, entry := range ld.Entries {
		line := []string{entry.User.Name}
		if hasDisplayName {
			line = append(line, entry.User.DisplayName)
		}
		if util.Contest(r).LeaderboardStyle == kilonova.LeaderboardTypeICPC {
			for _, pb := range ld.ProblemOrder {
				score, ok := entry.ProblemScores[pb]
				if !ok || score.Equal(decimal.NewFromInt(-1)) {
					line = append(line, "-")
					continue
				}
				if score.LessThan(decimal.NewFromInt(100)) {
					if val, ok := entry.ProblemAttempts[pb]; ok {
						line = append(line, strconv.Itoa(-val))
					} else {
						line = append(line, "-")
					}
				} else {
					col := "+"
					if val, ok := entry.ProblemAttempts[pb]; ok && val > 1 {
						col += strconv.Itoa(val)
					}
					if dur, ok := entry.ProblemTimes[pb]; ok {
						dur = math.Floor(dur)
						h, m := int(dur)/60, int(dur)%60
						col += fmt.Sprintf(" / %02d:%02d", h, m)
					}
					line = append(line, col)
				}
			}
			line = append(line, strconv.Itoa(entry.NumSolved), strconv.Itoa(entry.Penalty))
		} else {
			for _, pb := range ld.ProblemOrder {
				score, ok := entry.ProblemScores[pb]
				if !ok || score.Equal(decimal.NewFromInt(-1)) {
					line = append(line, "-")
				} else {
					line = append(line, score.String())
				}
			}
			line = append(line, entry.TotalScore.String())
		}

		if err := wr.Write(line); err != nil {
			slog.WarnContext(r.Context(), "Could not write CSV line", slog.Any("err", err))
			http.Error(w, "Couldn't write CSV", 500)
			return
		}
	}

	wr.Flush()
	if err := wr.Error(); err != nil {
		slog.WarnContext(r.Context(), "Error writing CSV", slog.Any("err", err))
		http.Error(w, "Couldn't write CSV", 500)
		return
	}

	http.ServeContent(w, r, "leaderboard.csv", time.Now(), bytes.NewReader(buf.Bytes()))
}

func (s *Assets) ServeSubtest(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("subtestID"))
	if err != nil {
		http.Error(w, "Bad ID", 400)
		return
	}
	subtest, err := s.base.SubTest(r.Context(), id)
	if err != nil {
		http.Error(w, "Invalid subtest", 400)
		return
	}
	sub, err := s.base.Submission(r.Context(), subtest.SubmissionID, user.UserBrief(r))
	if err != nil {
		slog.WarnContext(r.Context(), "Error loading submission", slog.Any("err", err))
		http.Error(w, "Couldn't get submission", 500)
		return
	}

	if !s.base.IsProblemEditor(user.UserBrief(r), sub.Problem) {
		http.Error(w, "You aren't allowed to do that!", http.StatusUnauthorized)
		return
	}

	rc, err := s.base.SubtestReader(subtest.ID)
	if err != nil {
		http.Error(w, "The subtest may have been purged as a routine data-saving process", 404)
		return
	}
	defer rc.Close()
	w.WriteHeader(200)
	io.Copy(w, rc)
}

func (s *Assets) ServeTestInput(w http.ResponseWriter, r *http.Request) {
	rr, err := s.base.TestInput(util.Test(r).ID)
	if err != nil {
		slog.WarnContext(r.Context(), "Error getting test input data", slog.Any("err", err))
		http.Error(w, "Couldn't get test input", 500)
		return
	}
	defer rr.Close()

	tname := fmt.Sprintf("%d-%s.in", util.Test(r).VisibleID, util.Problem(r).TestName)

	w.Header().Add("Content-Disposition", fmt.Sprintf("attachment; filename=%q", tname))
	w.WriteHeader(200)
	io.Copy(w, rr)
}

func (s *Assets) ServeTestOutput(w http.ResponseWriter, r *http.Request) {
	rr, err := s.base.TestOutput(util.Test(r).ID)
	if err != nil {
		slog.WarnContext(r.Context(), "Error getting test output data", slog.Any("err", err))
		http.Error(w, "Couldn't get test output", 500)
		return
	}
	defer rr.Close()

	tname := fmt.Sprintf("%d-%s.out", util.Test(r).VisibleID, util.Problem(r).TestName)

	w.Header().Add("Content-Disposition", fmt.Sprintf("attachment; filename=%q", tname))
	w.WriteHeader(200)
	io.Copy(w, rr)
}

func (s *Assets) ServeProblemArchive() http.HandlerFunc {
	// If people try to download archives on 1000 different accounts at the same time i think we have a different problem
	pbArchiveUserCache, err := theine.NewBuilder[int, *sync.Mutex](1000).BuildWithLoader(func(ctx context.Context, key int) (theine.Loaded[*sync.Mutex], error) {
		var mu sync.Mutex
		return theine.Loaded[*sync.Mutex]{
			Value: &mu,
			Cost:  1,
			TTL:   1 * time.Hour,
		}, nil
	})
	if err != nil {
		slog.ErrorContext(context.Background(), "Could not initialize problem archive user cache", slog.Any("err", err))
		os.Exit(1)
	}

	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Can't decode parameters", 400)
			return
		}
		// Checked before the captcha so a missing acknowledgement doesn't burn a solved one
		if r.Form.Get("license_ack") != "true" {
			http.Error(w, "You must agree to respect the problem's license and credit its authors before downloading", http.StatusBadRequest)
			return
		}
		// Remove so the schema decoder below doesn't reject the unknown key
		r.Form.Del("license_ack")

		if s.base.CaptchaEnabled() {
			if !s.base.CheckCaptcha(r.Form.Get("captcha_id"), r.Form.Get("captcha_response")) && !user.UserBrief(r).IsAdmin() {
				http.Error(w, "Invalid CAPTCHA response", http.StatusBadRequest)
				return
			}
			// Remove so the schema decoder below doesn't reject the unknown keys
			r.Form.Del("captcha_id")
			r.Form.Del("captcha_response")
		}

		mu, err := pbArchiveUserCache.Get(r.Context(), user.UserBrief(r).ID)
		if err != nil || mu == nil {
			slog.WarnContext(r.Context(), "Could hit archive cache", slog.Any("err", err))
			http.Error(w, "Could not aquire mutex", 500)
			return
		}
		if !mu.TryLock() {
			http.Error(w, "You cannot download more than one archive at once!", http.StatusForbidden)
			return
		}
		defer mu.Unlock()
		var args test.ArchiveGenOptions
		if err := parseRequest(r, &args); err != nil {
			http.Error(w, "Can't decode parameters", 400)
			return
		}

		args.Tests = args.Tests && s.base.CanViewTests(user.UserBrief(r), util.Problem(r))
		args.PrivateAttachments = args.PrivateAttachments && s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r))
		args.AllSubmissions = args.AllSubmissions && s.base.IsProblemEditor(user.UserBrief(r), util.Problem(r))
		args.SubsLook = true
		args.SubsLookingUser = user.UserBrief(r)
		args.OnReveal = func(kind signals.Kind) {
			s.base.RecordReveal(r.Context(), user.UserFull(r), util.Problem(r), kind)
		}

		// Logged after the permission downgrades above, so it records what was actually served
		s.base.LogQuietAction(r.Context(), "Problem archive downloaded",
			slog.Any("problem", util.Problem(r)),
			slog.Group("options",
				slog.Bool("tests", args.Tests),
				slog.Bool("attachments", args.Attachments),
				slog.Bool("private_attachments", args.PrivateAttachments),
				slog.Bool("details", args.ProblemDetails),
				slog.Bool("tags", args.Tags),
				slog.Bool("editors", args.Editors),
				slog.Bool("submissions", args.Submissions),
				slog.Bool("all_submissions", args.AllSubmissions),
			),
		)

		w.Header().Add("Content-Type", "application/zip")
		w.Header().Add("Content-Disposition", fmt.Sprintf(`attachment; filename="%d-%s.zip"`, util.Problem(r).ID, kilonova.MakeSlug(util.Problem(r).Name)))
		w.WriteHeader(200)

		wr := bufio.NewWriter(w)
		if err := test.GenerateArchive(r.Context(), util.Problem(r), wr, s.base, &args); err != nil {
			slog.WarnContext(r.Context(), "Could not generate problem archive", slog.Any("err", err))
			fmt.Fprint(w, err)
		}
		if err := wr.Flush(); err != nil {
			slog.WarnContext(r.Context(), "Could not finish writing problem archive", slog.Any("err", err))
		}
	}
}

// For tamio

func (s *Assets) ExportSubmissions() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var args kilonova.SubmissionFilter
		if err := parseRequest(r, &args); err != nil {
			errorData(w, err, http.StatusBadRequest)
			return
		}

		subs, err := s.base.RawSubmissions(r.Context(), args)
		if err != nil {
			statusError(w, err)
			return
		}

		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		if err := cw.Write([]string{"user", "problem", "score", "timestamp"}); err != nil {
			statusError(w, err)
			return
		}

		var userCache = make(map[int]*kilonova.UserBrief)
		var problemCache = make(map[int]*kilonova.Problem)

		for _, sub := range subs {
			userBrief, ok := userCache[sub.UserID]
			if !ok {
				userBrief, err = s.base.UserBrief(r.Context(), sub.UserID)
				if err != nil {
					statusError(w, err)
					return
				}
				userCache[sub.UserID] = userBrief
			}

			problem, ok := problemCache[sub.ProblemID]
			if !ok {
				problem, err = s.base.Problem(r.Context(), sub.ProblemID)
				if err != nil {
					statusError(w, err)
					return
				}
				problemCache[sub.ProblemID] = problem
			}

			if err := cw.Write([]string{
				userBrief.Name,
				problem.Name,
				sub.Score.StringFixed(sub.ScorePrecision),
				sub.CreatedAt.Format(time.RFC3339),
			}); err != nil {
				statusError(w, err)
				return
			}
		}

		cw.Flush()

		http.ServeContent(w, r, "export.csv", time.Now(), bytes.NewReader(buf.Bytes()))
	}
}
