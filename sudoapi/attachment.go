package sudoapi

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/KiloProjects/kilonova"
	"github.com/KiloProjects/kilonova/domain/user"
	"github.com/KiloProjects/kilonova/eval/language"
	"github.com/KiloProjects/kilonova/eval/tasks"
	"github.com/KiloProjects/kilonova/sudoapi/flags"
	"github.com/KiloProjects/kilonova/sudoapi/mdrenderer"
)

// Expected attachment behavior:
//   - Private = true => Visible = false

func (s *BaseAPI) Attachment(ctx context.Context, id int) (*kilonova.Attachment, error) {
	attachment, err := s.db.Attachment(ctx, &kilonova.AttachmentFilter{ID: &id})
	return found(ctx, "attachment", attachment, err)
}

func (s *BaseAPI) ProblemAttachment(ctx context.Context, problemID, attachmentID int) (*kilonova.Attachment, error) {
	attachment, err := s.db.Attachment(ctx, &kilonova.AttachmentFilter{ProblemID: &problemID, ID: &attachmentID})
	return found(ctx, "attachment", attachment, err)
}

func (s *BaseAPI) BlogPostAttachment(ctx context.Context, postID, attachmentID int) (*kilonova.Attachment, error) {
	attachment, err := s.db.Attachment(ctx, &kilonova.AttachmentFilter{BlogPostID: &postID, ID: &attachmentID})
	return found(ctx, "attachment", attachment, err)
}

func (s *BaseAPI) ProblemAttByName(ctx context.Context, problemID int, name string) (*kilonova.Attachment, error) {
	attachment, err := s.db.Attachment(ctx, &kilonova.AttachmentFilter{ProblemID: &problemID, Name: &name})
	return found(ctx, "attachment", attachment, err)
}

func (s *BaseAPI) BlogPostAttByName(ctx context.Context, postID int, name string) (*kilonova.Attachment, error) {
	attachment, err := s.db.Attachment(ctx, &kilonova.AttachmentFilter{BlogPostID: &postID, Name: &name})
	return found(ctx, "attachment", attachment, err)
}

func (s *BaseAPI) CreateProblemAttachment(ctx context.Context, att *kilonova.Attachment, problemID int, r io.Reader, authorID *int) error {
	// since we store the attachment in the database (hopefully, just for now),
	// we need to read the data into a byte array and send it over.
	// I cannot emphasize how inefficient this is.
	data, err := io.ReadAll(r)
	if err != nil {
		slog.WarnContext(ctx, "Could not read attachment data", slog.Any("err", err))
		return fmt.Errorf("couldn't read attachment data: %w", err)
	}

	if att.Private {
		att.Visible = false
	}
	if err := s.db.CreateProblemAttachment(ctx, att, problemID, data, authorID); err != nil {
		slog.WarnContext(ctx, "Could not create attachment", slog.Any("err", err))
		return fmt.Errorf("couldn't create attachment: %w", err)
	}
	return nil
}

func (s *BaseAPI) CreateBlogPostAttachment(ctx context.Context, att *kilonova.Attachment, postID int, r io.Reader, authorID *int) error {
	// since we store the attachment in the database (hopefully, just for now),
	// we need to read the data into a byte array and send it over.
	// I cannot emphasize how inefficient this is.
	data, err := io.ReadAll(r)
	if err != nil {
		slog.WarnContext(ctx, "Could not read attachment data", slog.Any("err", err))
		return fmt.Errorf("couldn't read attachment data: %w", err)
	}

	if att.Private {
		att.Visible = false
	}
	if err := s.db.CreateBlogPostAttachment(ctx, att, postID, data, authorID); err != nil {
		slog.WarnContext(ctx, "Could not create attachment", slog.Any("err", err))
		return fmt.Errorf("couldn't create attachment: %w", err)
	}
	return nil
}

func (s *BaseAPI) UpdateAttachment(ctx context.Context, aid int, upd *kilonova.AttachmentUpdate) error {
	if err := s.db.UpdateAttachment(ctx, aid, upd); err != nil {
		return fmt.Errorf("couldn't update attachment: %w", err)
	}
	s.DelAttachmentRenders(aid)
	return nil
}

func (s *BaseAPI) UpdateAttachmentData(ctx context.Context, aid int, data []byte, author *kilonova.UserBrief) error {
	var authorID *int
	if author != nil {
		authorID = &author.ID
	}
	if err := s.db.UpdateAttachmentData(ctx, aid, data, authorID); err != nil {
		return fmt.Errorf("couldn't update attachment contents: %w", err)
	}
	s.DelAttachmentRenders(aid)
	go func() {
		ctx = context.WithValue(context.WithoutCancel(ctx), user.AuthedUserKey, author)
		att, err := s.Attachment(ctx, aid)
		if err != nil {
			slog.WarnContext(ctx, "Could not get attachment", slog.Any("err", err), slog.Int("attachmentID", aid))
			return
		}
		attrs := []slog.Attr{}

		pbs, _ := s.Problems(ctx, kilonova.ProblemFilter{AttachmentID: &aid})
		if len(pbs) == 0 {
			posts, _ := s.BlogPosts(ctx, kilonova.BlogPostFilter{AttachmentID: &aid})
			if len(posts) == 0 {
				attrs = append(attrs, slog.String("error", "Orphaned"))
			} else if len(posts) == 1 {
				attrs = append(attrs, slog.Any("post", posts[0]))
			} else {
				attrs = append(attrs, slog.String("error", "In multiple posts"))
			}
		} else if len(pbs) == 1 {
			attrs = append(attrs, slog.Any("problem", pbs[0]))
		} else {
			attrs = append(attrs, slog.String("error", "In multiple problems"))
		}

		attrs = append(attrs, slog.String("attachment_name", att.Name))

		s.LogVerbose(ctx, "Attachment updated", attrs...)
	}()
	return nil
}

func (s *BaseAPI) DeleteProblemAtts(ctx context.Context, problemID int, attIDs []int) (int, error) {
	num, err := s.db.DeleteAttachments(ctx, &kilonova.AttachmentFilter{ProblemID: &problemID, IDs: attIDs})
	if err != nil {
		slog.WarnContext(ctx, "Could not delete problem attachments", slog.Any("err", err))
		return -1, fmt.Errorf("couldn't delete attachments: %w", err)
	}
	for _, att := range attIDs {
		s.DelAttachmentRenders(att)
	}
	return num, nil
}

func (s *BaseAPI) DeleteBlogPostAtts(ctx context.Context, postID int, attIDs []int) (int, error) {
	num, err := s.db.DeleteAttachments(ctx, &kilonova.AttachmentFilter{BlogPostID: &postID, IDs: attIDs})
	if err != nil {
		slog.WarnContext(ctx, "Could not delete blog post attachments", slog.Any("err", err))
		return -1, fmt.Errorf("couldn't delete attachments: %w", err)
	}
	for _, att := range attIDs {
		s.DelAttachmentRenders(att)
	}
	return num, nil
}

func (s *BaseAPI) ProblemAttachments(ctx context.Context, problemID int) ([]*kilonova.Attachment, error) {
	atts, err := s.db.Attachments(ctx, &kilonova.AttachmentFilter{ProblemID: &problemID})
	if err != nil {
		slog.WarnContext(ctx, "Could not get problem attachments", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get attachments: %w", err)
	}
	return atts, nil
}

func (s *BaseAPI) BlogPostAttachments(ctx context.Context, postID int) ([]*kilonova.Attachment, error) {
	atts, err := s.db.Attachments(ctx, &kilonova.AttachmentFilter{BlogPostID: &postID})
	if err != nil {
		slog.WarnContext(ctx, "Could not get blog post attachments", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get attachments: %w", err)
	}
	return atts, nil
}

func (s *BaseAPI) AttachmentData(ctx context.Context, id int) ([]byte, error) {
	data, err := s.db.AttachmentData(ctx, &kilonova.AttachmentFilter{ID: &id})
	if err != nil {
		slog.WarnContext(ctx, "Could not get attachment data", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't read attachment data: %w", err)
	}
	return data, nil
}

func (s *BaseAPI) ProblemAttDataByName(ctx context.Context, problemID int, name string) ([]byte, error) {
	data, err := s.db.AttachmentData(ctx, &kilonova.AttachmentFilter{ProblemID: &problemID, Name: &name})
	if err != nil {
		slog.WarnContext(ctx, "Could not get problem attachment data", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't read attachment data: %w", err)
	}
	return data, nil
}

var statementRegex = regexp.MustCompile(`statement-([a-z]+)(?:-([a-z]+))?\.([a-z]+)`)

func (s *BaseAPI) parseVariants(atts []*kilonova.Attachment, getPrivate bool) []*kilonova.StatementVariant {
	variants := []*kilonova.StatementVariant{}

	for _, att := range atts {
		matches := statementRegex.FindStringSubmatch(att.Name)
		if len(matches) == 0 {
			continue
		}
		if att.Private && !getPrivate {
			continue
		}
		variants = append(variants, &kilonova.StatementVariant{
			Language: matches[1],
			Type:     matches[2],
			Format:   matches[3],
			Private:  att.Private,

			AttachmentName: att.Name,
			LastUpdatedAt:  att.LastUpdatedAt,
		})
	}

	return variants
}

func (s *BaseAPI) ProblemDescVariants(ctx context.Context, problemID int, getPrivate bool) ([]*kilonova.StatementVariant, error) {
	atts, err := s.ProblemAttachments(ctx, problemID)
	if err != nil {
		slog.WarnContext(ctx, "Could not get problem statement variants", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get problem statement variants: %w", err)
	}

	return s.parseVariants(atts, getPrivate), nil
}

func (s *BaseAPI) BlogPostDescVariants(ctx context.Context, problemID int, getPrivate bool) ([]*kilonova.StatementVariant, error) {
	atts, err := s.BlogPostAttachments(ctx, problemID)
	if err != nil {
		slog.WarnContext(ctx, "Could not get blog post statement variants", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get blog post statement variants: %w", err)
	}

	return s.parseVariants(atts, getPrivate), nil
}

func (s *BaseAPI) getCachedAttachment(attID int, renderType string) ([]byte, bool) {
	r, err := s.GetAttachmentRender(attID, renderType)
	if err == nil {
		data, err := io.ReadAll(r)
		if err == nil {
			return data, true
		} else {
			slog.WarnContext(context.Background(), "Error reading attachment cache", slog.Any("err", err))
		}
	}
	return nil, false
}

func (s *BaseAPI) FormatDescName(variant *kilonova.StatementVariant) string {
	if variant.Type == "" {
		return fmt.Sprintf("statement-%s.%s", variant.Language, variant.Format)
	} else {
		return fmt.Sprintf("statement-%s-%s.%s", variant.Language, variant.Type, variant.Format)
	}
}

// statementRenderer renders a statement format to trusted HTML.
// cacheName is the render type its output is cached under. Change it when the
// output stops matching the current CSS (KaTeX 0.18 renamed its classes).
type statementRenderer struct {
	render    func(src []byte, ctx *kilonova.MarkdownRenderContext) ([]byte, error)
	cacheName string
}

func newStatementRenderers(md *mdrenderer.Renderer) map[string]statementRenderer {
	return map[string]statementRenderer{
		"md": {render: md.Render, cacheName: "mdhtml-katex018"},
	}
}

// RenderedAttachment returns the attachment rendered to HTML, from the cache when possible.
// If its extension has no HTML rendering, the attachment's data is returned unchanged.
// On a render error the raw data is returned alongside the error.
func (s *BaseAPI) RenderedAttachment(ctx context.Context, att *kilonova.Attachment, rc *kilonova.MarkdownRenderContext) ([]byte, error) {
	rd, ok := s.stmtRenderers[strings.TrimPrefix(path.Ext(att.Name), ".")]
	if !ok {
		return s.AttachmentData(ctx, att.ID)
	}
	if d, ok := s.getCachedAttachment(att.ID, rd.cacheName); ok {
		return d, nil
	}
	data, err := s.db.AttachmentData(ctx, &kilonova.AttachmentFilter{ID: &att.ID})
	if err != nil {
		return nil, fmt.Errorf("couldn't get statement: %w", err)
	}
	buf, err := rd.render(data, rc)
	if err != nil {
		return data, fmt.Errorf("couldn't render statement: %w", err)
	}
	if err := s.SaveAttachmentRender(att.ID, rd.cacheName, buf); err != nil {
		slog.WarnContext(ctx, "Couldn't save attachment to cache", slog.Any("err", err))
	}
	return buf, nil
}

func (s *BaseAPI) RenderedProblemDesc(ctx context.Context, problem *kilonova.Problem, variant *kilonova.StatementVariant) ([]byte, error) {
	att, err := s.ProblemAttByName(ctx, problem.ID, s.FormatDescName(variant))
	if err != nil {
		return nil, err
	}
	return s.RenderedAttachment(ctx, att, &kilonova.MarkdownRenderContext{Problem: problem})
}

func (s *BaseAPI) RenderedBlogPostDesc(ctx context.Context, post *kilonova.BlogPost, variant *kilonova.StatementVariant) ([]byte, error) {
	att, err := s.BlogPostAttByName(ctx, post.ID, s.FormatDescName(variant))
	if err != nil {
		return nil, err
	}
	return s.RenderedAttachment(ctx, att, &kilonova.MarkdownRenderContext{BlogPost: post})
}

func (s *BaseAPI) ProblemSettings(ctx context.Context, problem *kilonova.Problem) (*kilonova.ProblemEvalSettings, error) {
	var settings = &kilonova.ProblemEvalSettings{}
	atts, err := s.ProblemAttachments(ctx, problem.ID)
	if err != nil {
		slog.WarnContext(ctx, "Could not get problem settings", slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get problem settings: %w", err)
	}

	var whitelistC, whitelistCPP bool
	var biggestCPP string
	// Matched in any case: a public Java class must be in a file with its exact name, usually Checker.java.
	checkerStem := "checker"
	if problem.TaskType == kilonova.TaskTypeCommunication {
		checkerStem = "manager"
	}

	for _, att := range atts {
		if !att.Exec {
			continue
		}
		filename := path.Base(att.Name)
		filename = strings.TrimSuffix(filename, path.Ext(filename))
		if strings.EqualFold(filename, checkerStem+"_legacy") && s.LanguageFromFilename(att.Name) != "" {
			settings.CheckerName = att.Name
			settings.LegacyChecker = true
			continue
		}
		if strings.EqualFold(filename, checkerStem) && s.LanguageFromFilename(att.Name) != "" {
			settings.CheckerName = att.Name
			settings.LegacyChecker = false
			continue
		}

		if att.Name[0] == '_' {
			continue
		}

		// If not checker and not skipped, continue searching

		if path.Ext(att.Name) == ".h" {
			whitelistC = true
			settings.HeaderFiles = append(settings.HeaderFiles, att.Name)
		}

		if path.Ext(att.Name) == ".hpp" {
			whitelistCPP = true
			settings.HeaderFiles = append(settings.HeaderFiles, att.Name)
		}

		if att.Name == "pyproject.toml" || att.Name == "uv.lock" {
			settings.HasUv = true
		}

		if lang := s.LanguageFromFilename(att.Name); lang != "" {
			if strings.HasPrefix(lang, "cpp") {
				whitelistCPP = true
				if lang > biggestCPP {
					biggestCPP = lang
				}
			} else if lang == "c" {
				whitelistC = true
			} else {
				settings.LanguageWhitelist = append(settings.LanguageWhitelist, lang)
			}
			if att.Size > 0 && att.Name != ".output_only" {
				// .output_only is special since it's just a flag file, but the others should be included
				settings.GraderFiles = append(settings.GraderFiles, att.Name)
			}
		}
	}

	if whitelistCPP {
		// limit cpp version to the ones >= the grader has
		for name := range s.EnabledLanguages() {
			if strings.HasPrefix(name, "cpp") && name >= biggestCPP {
				settings.LanguageWhitelist = append(settings.LanguageWhitelist, name)
			}
		}
	} else if whitelistC {
		// Allow C and don't limit cpp version
		settings.LanguageWhitelist = append(settings.LanguageWhitelist, "c")
		for name := range s.EnabledLanguages() {
			if strings.HasPrefix(name, "cpp") {
				settings.LanguageWhitelist = append(settings.LanguageWhitelist, name)
			}
		}
	}

	return settings, nil
}

// ProblemProgram is source together with the problem's grader files for its language and header files.
func (s *BaseAPI) ProblemProgram(ctx context.Context, problem *kilonova.Problem, settings *kilonova.ProblemEvalSettings, lang language.GraderLang, filename string, source []byte) (*tasks.Program, error) {
	program := &tasks.Program{Lang: lang, Filename: filename, Source: source}
	if len(settings.GraderFiles)+len(settings.HeaderFiles) == 0 {
		return program, nil
	}
	atts, err := s.ProblemAttachments(ctx, problem.ID)
	if err != nil {
		return nil, err
	}
	for _, att := range atts {
		isGrader, isHeader := slices.Contains(settings.GraderFiles, att.Name), slices.Contains(settings.HeaderFiles, att.Name)
		if !isGrader && !isHeader {
			continue
		}
		data, err := s.AttachmentData(ctx, att.ID)
		if err != nil {
			return nil, fmt.Errorf("couldn't get grader data: %w", err)
		}
		if isGrader {
			program.AddGrader(s.langMgr.LanguageFromFilename(att.Name), att.Name, data)
		}
		if isHeader {
			program.AddHeader(att.Name, data)
		}
	}
	return program, nil
}

// isAdminOrListed reports whether user is an admin or on a whitelist of usernames.
func isAdminOrListed(user *kilonova.UserBrief, whitelist []string) bool {
	if user == nil {
		return false
	}
	return user.IsAdmin() || slices.ContainsFunc(whitelist, func(name string) bool { return strings.EqualFold(name, user.Name) })
}

// ProblemLanguages wraps around ProblemSettings to provide a better interface to expose to the API
// And deduplicate separate code that handles allowed submission languages
// Restricted languages (see flags.RestrictedLanguages) are left out unless user may submit in them.
func (s *BaseAPI) ProblemLanguages(ctx context.Context, problem *kilonova.Problem, user *kilonova.UserBrief) ([]language.Lang, error) {
	if problem.TaskType == kilonova.TaskTypeAI {
		return []language.Lang{language.AI()}, nil
	}

	settings, err := s.ProblemSettings(ctx, problem)
	if err != nil {
		return nil, err
	}
	langs := make([]language.Lang, 0, len(s.EnabledLanguages()))
	if len(settings.LanguageWhitelist) == 0 {
		for name := range s.EnabledLanguages() {
			langs = append(langs, s.Language(name))
		}
	} else {
		for _, val := range settings.LanguageWhitelist {
			v := s.Language(val)
			if v == nil {
				slog.WarnContext(ctx, "Language found in whitelist but not enabled", slog.String("wh_value", val))
			}
			langs = append(langs, v)
		}
	}
	if !isAdminOrListed(user, flags.RestrictedLanguageUsers.Of(s.flagset)) {
		restricted := flags.RestrictedLanguages.Of(s.flagset)
		langs = slices.DeleteFunc(langs, func(l language.Lang) bool {
			return l != nil && slices.Contains(restricted, l.InternalName())
		})
	}

	slices.SortFunc(langs, func(a, b language.Lang) int { return cmp.Compare(a.InternalName(), b.InternalName()) })
	return langs, nil
}
