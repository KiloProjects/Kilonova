package flags

import (
	"cmp"
	"context"
	"strings"

	"github.com/KiloProjects/kilonova/domain/config"
)

var (
	CCDisclaimer    = config.GenFlag("frontend.footer.cc_disclaimer", true, "CC disclaimer in footer")
	DiscordInviteID = config.GenFlag("frontend.footer.discord_id", "Qa6Ytgh", "Invite ID for Discord server")

	SourceCodeURL = config.GenFlag("frontend.footer.source_url", "https://github.com/KiloProjects/kilonova", "Source code link in footer. An instance running a modified version must link its own source (AGPL-3.0, section 13)")
	ContactEmail  = config.GenFlag("frontend.footer.contact_email", "admin@kilonova.ro", "Contact address in footer (empty hides the link)")
	TermsURL      = config.GenFlag("frontend.legal.terms_url", "", "Page to redirect the terms of service to, such as a blog post (empty shows the ones of kilonova.ro)")
	PrivacyURL    = config.GenFlag("frontend.legal.privacy_url", "", "Page to redirect the privacy policy to, such as a blog post (empty shows the one of kilonova.ro)")

	AllSubsPage       = config.GenFlag("feature.frontend.all_subs_page", true, "Anyone can view all submissions")
	ViewOtherProfiles = config.GenFlag("feature.frontend.view_other_profiles", true, "Allow anyone to view other profiles")

	FrontPageLatestProblems = config.GenFlag("feature.frontend.front_page_latest_pbs", true, "Show list with latest published problems on front page")
	FrontPageProblems       = config.GenFlag("feature.frontend.front_page_pbs", true, "Show problems on front page")
	FrontPagePbDetails      = config.GenFlag("feature.frontend.front_page_pbs_links", true, "On the front page problems, show links to other resources")
	FrontPageRandomProblem  = config.GenFlag("feature.frontend.front_page_random_pb", true, "On the front page problems, show buttons to draw a random problem")

	FrontPageContestsAscending = config.GenFlag[bool]("feature.frontend.ascending_contests", true, "Show contests in ascending order of start time on front page")

	FrontPageAnnouncement = config.GenFlag("frontend.front_page_announcement", "default", `Custom front page announcement ("default" = default text)`)

	SidebarContests = config.GenFlag("feature.frontend.front_page_csidebar", true, "Show contests in sidebar on the front page")
	ShowTrending    = config.GenFlag("frontend.front_page.show_trending", true, "Show trending problems on the front page sidebar")

	ForceLogin = config.GenFlag("behavior.force_authed", false, "Force authentication when accessing website")

	GoatCounterDomain = config.GenFlag("feature.analytics.goat_prefix", "", "URL prefix for GoatCounter analytics, such as https://goat.example.com (empty disables them)")

	NavbarBranding = config.GenFlag("frontend.navbar.branding", "Kilonova", "Site name (navbar, page titles, front page, emails)")

	FeedbackURL    = config.GenFlag("feature.frontend.feedback_url", "", "Feedback URL for main page")
	QuickSearchBox = config.GenFlag("feature.frontend.quick_search", false, "Quick search box on main page")

	Sentry    = config.GenFlag("feature.frontend.sentry", false, "Enable Sentry error reporting")
	SentryDSN = config.GenFlag("feature.frontend.sentry_dsn", "", "DSN for sentry error reporting")
)

var (
	DonationsEnabled = config.GenFlag("frontend.donations.enabled", true, "Donations page enabled")
	DonationsNag     = config.GenFlag("frontend.donation.frontpage_nag", true, "Donations front page notification")
	PaypalID         = config.GenFlag("frontend.donation.paypal_btn_id", "", "Paypal Donate button ID")
	BuyMeACoffeeName = config.GenFlag("frontend.donation.bmac_name", "", "Name of Buy Me a Coffee page")

	StripeButtonID    = config.GenFlag("frontend.donation.stripe_button_id", "", "Stripe donation button ID")
	StripePK          = config.GenFlag("frontend.donation.stripe_publishable_key", "", "Stripe Publishable Key")
	StripePaymentLink = config.GenFlag("frontend.donation.stripe_payment_link", "", "Stripe donation payment link URL")

	MainPageLogin = config.GenFlag("feature.frontend.main_page_login", false, "Login modal on front page")

	NavbarProblems    = config.GenFlag("feature.frontend.navbar.problems_btn", true, "Navbar button: Problems")
	NavbarContests    = config.GenFlag("feature.frontend.navbar.contests_btn", false, "Navbar button: Contests")
	NavbarSubmissions = config.GenFlag("feature.frontend.navbar.submissions_btn", true, "Navbar button: Submissions")

	FooterTimings = config.GenFlag("feature.frontend.footer.time_statistics", true, "Show measurements about time taken to render pages in footer")

	PinnedProblemList = config.GenFlag("frontend.front_page.pinned_problem_list", 0, "Pinned problem list (front page sidebar)")
	RootProblemList   = config.GenFlag("frontend.front_page.root_problem_list", 0, "Root problem list (front page main content)")

	ProblemStatistics = config.GenFlag("frontend.problem_statistics", true, "Show problem statistics on problem page")
)

var (
	AnyoneTags = config.GenFlag("feature.frontend.anyone_tags", true, "Anyone can view the list of tags")
)

var (
	DefaultSourceSize = config.GenFlag[int]("behavior.problem.default_source_size", 30000, "Default maximum source code size for problems")
)

// Admin-editable instance settings, formerly in config.toml.
var (
	DefaultLang       = config.GenFlag("frontend.default_language", "en", "Default UI language (en/ro)")
	BannedHotProblems = config.GenFlag("frontend.banned_hot_problems", []int{}, "Problem IDs excluded from the hot problems list")
	HiddenFlashes     = config.GenFlag("frontend.flashes.hidden", []string{}, "Flash announcements hidden on this instance (see /admin/flashes)")
)

// Renamed reports whether the instance runs under a name of its own.
// A decorated "Kilonova" is still Kilonova.
func Renamed(ctx context.Context) bool {
	return !strings.Contains(strings.ToLower(NavbarBranding.Get(ctx)), "kilonova")
}

func DefaultLanguage(ctx context.Context) string {
	return cmp.Or(DefaultLang.Get(ctx), "en")
}
